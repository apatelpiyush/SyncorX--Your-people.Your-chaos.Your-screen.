package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		// Allow browsers and Tauri WebViews connecting from LAN/localhost/deployed origins.
		return true
	},
}

func main() {
	addr := flag.String("addr", envOrDefault("SYNCORX_ADDR", ":8080"), "HTTP listen address")
	staticDir := flag.String("static", envOrDefault("SYNCORX_STATIC", detectStaticDir()), "Static frontend directory")
	useTLS := flag.Bool("tls", envOrDefault("SYNCORX_TLS", "") == "1", "Enable built-in self-signed HTTPS for LAN camera/mic testing")
	flag.Parse()

	hub := newHub()
	defer hub.close()

	mux := http.NewServeMux()

	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, hub.stats())
	})

	// Optional TURN credentials from env vars for reliable cross-network WebRTC.
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		servers := []map[string]any{
			{"urls": "stun:stun.l.google.com:19302"},
			{"urls": "stun:stun1.l.google.com:19302"},
		}
		if turnURL := envOrDefault("SYNCORX_TURN_URL", ""); turnURL != "" {
			entry := map[string]any{"urls": turnURL}
			if u := envOrDefault("SYNCORX_TURN_USER", ""); u != "" {
				entry["username"] = u
			}
			if p := envOrDefault("SYNCORX_TURN_PASS", ""); p != "" {
				entry["credential"] = p
			}
			servers = append(servers, entry)
		}
		writeJSON(w, http.StatusOK, map[string]any{"iceServers": servers})
	})

	mux.HandleFunc("/api/invite/", func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.URL.Path, "/api/invite/")
		if token == "" || strings.Contains(token, "/") {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found"})
			return
		}
		info, ok := hub.invitePreview(token)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "invite_not_found"})
			return
		}
		writeJSON(w, http.StatusOK, info)
	})

	mux.HandleFunc("/api/code/", func(w http.ResponseWriter, r *http.Request) {
		code := strings.TrimPrefix(r.URL.Path, "/api/code/")
		if code == "" || strings.Contains(code, "/") {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found"})
			return
		}
		info, ok := hub.codePreview(code)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
			return
		}
		writeJSON(w, http.StatusOK, info)
	})

	uploadDir := filepath.Join(os.TempDir(), "syncorx-uploads")
	_ = os.MkdirAll(uploadDir, 0o700)

	mux.HandleFunc("/api/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method_not_allowed"})
			return
		}
		memberToken := r.Header.Get("X-Member-Token")
		room, ok := hub.roomForMemberToken(memberToken)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}

		// Hard 10 MB cap streamed to disk so chat uploads never overload RAM or the call.
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+64*1024)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "File too large (max 10 MB)."})
			return
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()

		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing file."})
			return
		}
		defer file.Close()

		if header.Size > maxUploadBytes {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "File too large (max 10 MB)."})
			return
		}

		fileID := randomToken(16)
		diskPath := filepath.Join(uploadDir, fileID)
		dst, err := os.OpenFile(diskPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Upload failed."})
			return
		}
		written, err := io.Copy(dst, io.LimitReader(file, maxUploadBytes+1))
		_ = dst.Close()
		if err != nil || written > maxUploadBytes {
			_ = os.Remove(diskPath)
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "File too large (max 10 MB)."})
			return
		}

		cleanName := filepath.Base(strings.TrimSpace(header.Filename))
		if cleanName == "" || cleanName == "." {
			cleanName = "file"
		}
		if len(cleanName) > 80 {
			cleanName = cleanName[:80]
		}
		mType := header.Header.Get("Content-Type")
		if mType == "" {
			mType = mime.TypeByExtension(filepath.Ext(cleanName))
		}
		if mType == "" {
			mType = "application/octet-stream"
		}

		att := ChatAttachment{
			ID:       fileID,
			Name:     cleanName,
			MimeType: mType,
			Size:     written,
			URL:      "/api/files/" + fileID,
		}
		hub.registerUpload(room.id, att, diskPath)
		writeJSON(w, http.StatusOK, att)
	})

	mux.HandleFunc("/api/files/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/files/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		up, ok := hub.lookupUpload(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", up.meta.MimeType)
		disposition := "attachment"
		switch up.meta.MimeType {
		case "image/png", "image/jpeg", "image/webp", "image/gif":
			disposition = "inline"
		}
		safeName := strings.ReplaceAll(up.meta.Name, `"`, "")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, safeName))
		http.ServeFile(w, r, up.diskPath)
	})

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c := newClient(hub, conn)
		go c.writePump()
		go c.readPump()
	})

	if *staticDir != "" {
		if info, err := os.Stat(*staticDir); err == nil && info.IsDir() {
			log.Printf("serving static UI from %s", *staticDir)
			fileServer := http.FileServer(http.Dir(*staticDir))
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				clean := filepath.Clean(r.URL.Path)
				full := filepath.Join(*staticDir, clean)
				if fi, err := os.Stat(full); err == nil && !fi.IsDir() {
					fileServer.ServeHTTP(w, r)
					return
				}
				http.ServeFile(w, r, filepath.Join(*staticDir, "index.html"))
			})
		}
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           withCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	if *useTLS {
		cert, err := generateSelfSignedCert()
		if err != nil {
			log.Fatalf("failed to generate TLS cert: %v", err)
		}
		server.TLSConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
		log.Printf("SyncorX HTTPS server listening on https://%s (self-signed cert for LAN camera/mic)", *addr)
		if err := server.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
		return
	}

	log.Printf("SyncorX server listening on %s", *addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func generateSelfSignedCert() (tls.Certificate, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}

	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
				if v4 := ipNet.IP.To4(); v4 != nil {
					ips = append(ips, v4)
				}
			}
		}
	}

	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"SyncorX Local"},
			CommonName:   "SyncorX LAN",
		},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           ips,
		DNSNames:              []string{"localhost"},
	}

	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}, nil
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Member-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func detectStaticDir() string {
	candidates := []string{
		"web/dist",
		"../web/dist",
		"dist",
	}
	for _, dir := range candidates {
		if fi, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && !fi.IsDir() {
			return dir
		}
	}
	return ""
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

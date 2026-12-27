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
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var allowedOrigins = map[string]bool{}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return isOriginAllowed(r, allowedOrigins)
	},
}

func main() {
	addr := flag.String("addr", envOrDefault("SYNCORX_ADDR", ":8080"), "HTTP listen address")
	staticDir := flag.String("static", envOrDefault("SYNCORX_STATIC", detectStaticDir()), "Static frontend directory")
	useTLS := flag.Bool("tls", envOrDefault("SYNCORX_TLS", "") == "1", "Enable built-in self-signed HTTPS for LAN camera/mic testing")
	flag.Parse()

	allowedOrigins = parseAllowedOrigins()
	codeLimiter := newIPRateLimiter(15, time.Minute)
	inviteLimiter := newIPRateLimiter(30, time.Minute)
	uploadLimiter := newIPRateLimiter(20, time.Minute)
	wsLimiter := newIPRateLimiter(40, time.Minute)
	wsConns := newIPConnTracker(20)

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
		if !inviteLimiter.allow(clientIP(r)) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "rate_limited"})
			return
		}
		token := strings.TrimPrefix(r.URL.Path, "/api/invite/")
		if token == "" || strings.Contains(token, "/") || len(token) > 128 {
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
		if !codeLimiter.allow(clientIP(r)) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "rate_limited"})
			return
		}
		code := strings.TrimPrefix(r.URL.Path, "/api/code/")
		if code == "" || strings.Contains(code, "/") || len(code) > 16 {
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

	// Check invite validity & room password BEFORE leaving Lobby for the Mic/Video preflight screen.
	mux.HandleFunc("/api/verify-password", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method_not_allowed"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var req struct {
			InviteToken string `json:"inviteToken"`
			RoomID      string `json:"roomId"`
			OwnerToken  string `json:"ownerToken"`
			Password    string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request."})
			return
		}
		status, errMsg := hub.verifyRoomPassword(clientIP(r), req.InviteToken, req.RoomID, req.OwnerToken, req.Password)
		if status != http.StatusOK {
			writeJSON(w, status, map[string]any{"error": errMsg})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	uploadDir := filepath.Join(os.TempDir(), "syncorx-uploads")
	_ = os.MkdirAll(uploadDir, 0o700)

	mux.HandleFunc("/api/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method_not_allowed"})
			return
		}
		if !uploadLimiter.allow(clientIP(r)) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many uploads. Please wait a moment."})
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

		// Sniff actual magic bytes instead of trusting client Content-Type header.
		sniffBuf := make([]byte, 512)
		nSniff, _ := io.ReadFull(file, sniffBuf)
		sniffedType := http.DetectContentType(sniffBuf[:nSniff])
		// Normalize charset suffix (e.g. "text/plain; charset=utf-8").
		if semi := strings.Index(sniffedType, ";"); semi > 0 {
			sniffedType = strings.TrimSpace(sniffedType[:semi])
		}

		fileID := randomToken(16)
		diskPath := filepath.Join(uploadDir, fileID)
		dst, err := os.OpenFile(diskPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Upload failed."})
			return
		}
		var written int64
		if nSniff > 0 {
			wn, werr := dst.Write(sniffBuf[:nSniff])
			written += int64(wn)
			err = werr
		}
		if err == nil {
			rest, copyErr := io.Copy(dst, io.LimitReader(file, maxUploadBytes-written+1))
			written += rest
			err = copyErr
		}
		_ = dst.Close()
		if err != nil || written > maxUploadBytes {
			_ = os.Remove(diskPath)
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "File too large (max 10 MB)."})
			return
		}

		cleanName := sanitizeFilename(header.Filename)
		att := ChatAttachment{
			ID:       fileID,
			Name:     cleanName,
			MimeType: sniffedType,
			Size:     written,
			URL:      "/api/files/" + fileID,
		}
		if !hub.registerUpload(room.id, att, diskPath) {
			_ = os.Remove(diskPath)
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Room upload limit reached (50 MB / 15 files)."})
			return
		}
		writeJSON(w, http.StatusOK, att)
	})

	mux.HandleFunc("/api/files/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/files/")
		if id == "" || strings.Contains(id, "/") || len(id) > 64 {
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
		safeName := sanitizeFilename(up.meta.Name)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, safeName))
		http.ServeFile(w, r, up.diskPath)
	})

	// Never let unknown /api/* paths fall through to index.html.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found"})
	})

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !wsLimiter.allow(ip) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "rate_limited"})
			return
		}
		if !wsConns.acquire(ip) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too_many_connections"})
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			wsConns.release(ip)
			return
		}
		c := newClient(hub, conn)
		c.ip = ip
		c.onClose = func() { wsConns.release(ip) }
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
		Handler:           withSecurity(mux, allowedOrigins),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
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

func withSecurity(next http.Handler, allowlist map[string]bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Baseline browser hardening headers
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(self), microphone=(self), display-capture=(self), geolocation=(), payment=(), usb=()")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' https://www.youtube.com https://s.ytimg.com; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https://i.ytimg.com https://*.ytimg.com https://*.vimeocdn.com; media-src 'self' blob: https: http:; connect-src 'self' ws: wss: https://www.youtube.com https://vimeo.com; frame-src https://www.youtube.com https://www.youtube-nocookie.com https://player.vimeo.com; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")

		// Restrictive CORS: echo Origin only when same-origin or explicitly allowlisted.
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" && isOriginAllowed(r, allowlist) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Member-Token")
		}
		if r.Method == http.MethodOptions {
			if origin != "" && !isOriginAllowed(r, allowlist) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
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

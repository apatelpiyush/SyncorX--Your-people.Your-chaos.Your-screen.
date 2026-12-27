package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

// hashToken hashes secret bearer tokens with SHA-256 before storing them in memory
// so memory dumps or accidental debug logs never expose reusable tokens.
func hashToken(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func constantTimeEqual(a, b string) bool {
	if len(a) == 0 || len(b) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

const passwordHashRounds = 100_000

// hashPassword stores a salted, iterated SHA-256 digest (pure Go stdlib, zero extra deps).
func hashPassword(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len([]rune(s)) > 64 {
		s = string([]rune(s)[:64])
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	digest := derivePasswordHash(salt, s)
	return hex.EncodeToString(salt) + "$" + hex.EncodeToString(digest)
}

func verifyPassword(raw, stored string) bool {
	parts := strings.SplitN(stored, "$", 2)
	if len(parts) != 2 {
		return false
	}
	salt, err1 := hex.DecodeString(parts[0])
	want, err2 := hex.DecodeString(parts[1])
	if err1 != nil || err2 != nil || len(salt) != 16 || len(want) != 32 {
		return false
	}
	got := derivePasswordHash(salt, strings.TrimSpace(raw))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func derivePasswordHash(salt []byte, password string) []byte {
	buf := make([]byte, 0, len(salt)+len(password))
	buf = append(buf, salt...)
	buf = append(buf, password...)
	sum := sha256.Sum256(buf)
	for i := 1; i < passwordHashRounds; i++ {
		h := sha256.New()
		h.Write(sum[:])
		h.Write(salt)
		copy(sum[:], h.Sum(nil))
	}
	return sum[:]
}

// isSafeMediaURL allows only http/https URLs with a non-empty host.
func isSafeMediaURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 1000 {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

// sanitizeText removes control characters, trims whitespace, and truncates safely on UTF-8 rune boundaries.
func sanitizeText(raw, fallback string, maxRunes int, allowNewline bool) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == '\n' && allowNewline {
			b.WriteRune(r)
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	s := strings.TrimSpace(b.String())
	if s == "" {
		return fallback
	}
	runes := []rune(s)
	if maxRunes > 0 && len(runes) > maxRunes {
		s = strings.TrimSpace(string(runes[:maxRunes]))
	}
	if s == "" {
		return fallback
	}
	return s
}

// sanitizeFilename strips directory paths, quotes, CRLF, and control characters for safe Content-Disposition headers.
func sanitizeFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range base {
		if unicode.IsControl(r) || r == '"' || r == '\\' || r == '/' || r == ';' {
			continue
		}
		b.WriteRune(r)
	}
	s := strings.TrimSpace(b.String())
	if s == "" || s == "." || s == ".." {
		return "file"
	}
	runes := []rune(s)
	if len(runes) > 80 {
		s = string(runes[:80])
	}
	return s
}

// ipRateLimiter is a lightweight fixed-window per-IP rate limiter with automatic cleanup.
type ipRateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string]*rateBucket
}

type rateBucket struct {
	count   int
	resetAt time.Time
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		limit:   limit,
		window:  window,
		entries: make(map[string]*rateBucket),
	}
}

func (l *ipRateLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	// Lazy prune if map grows large.
	if len(l.entries) > 2048 {
		for k, b := range l.entries {
			if now.After(b.resetAt) {
				delete(l.entries, k)
			}
		}
	}

	b, ok := l.entries[key]
	if !ok || now.After(b.resetAt) {
		l.entries[key] = &rateBucket{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}

// ipConnTracker caps simultaneous open WebSocket connections per IP.
type ipConnTracker struct {
	mu     sync.Mutex
	max    int
	counts map[string]int
}

func newIPConnTracker(max int) *ipConnTracker {
	return &ipConnTracker{
		max:    max,
		counts: make(map[string]int),
	}
}

func (t *ipConnTracker) acquire(ip string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.counts[ip] >= t.max {
		return false
	}
	t.counts[ip]++
	return true
}

func (t *ipConnTracker) release(ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n := t.counts[ip]; n <= 1 {
		delete(t.counts, ip)
	} else {
		t.counts[ip] = n - 1
	}
}

func clientIP(r *http.Request) string {
	if envOrDefault("SYNCORX_TRUST_PROXY", "") == "1" {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if first != "" {
				return first
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func parseAllowedOrigins() map[string]bool {
	out := make(map[string]bool)
	raw := envOrDefault("SYNCORX_ALLOWED_ORIGINS", "")
	if raw == "" {
		return out
	}
	for _, part := range strings.Split(raw, ",") {
		o := strings.TrimRight(strings.TrimSpace(part), "/")
		if o != "" {
			out[strings.ToLower(o)] = true
		}
	}
	return out
}

// defaultAppOrigins are the built-in WebView origins used by official Tauri 2
// desktop and mobile builds (Linux/macOS/iOS + Windows/Android).
var defaultAppOrigins = map[string]bool{
	"tauri://localhost":       true,
	"http://tauri.localhost":  true,
	"https://tauri.localhost": true,
}

func isOriginAllowed(r *http.Request, allowlist map[string]bool) bool {
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	if origin == "" {
		return true // Non-browser clients / same-origin requests without Origin header
	}
	lower := strings.ToLower(origin)
	if defaultAppOrigins[lower] || allowlist[lower] {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

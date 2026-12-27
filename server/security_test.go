package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHashTokenAndConstantTimeEqual(t *testing.T) {
	raw := randomToken(24)
	h := hashToken(raw)
	if h == "" || h == raw {
		t.Fatal("expected non-empty hashed token distinct from raw")
	}
	if len(h) != 64 {
		t.Fatalf("expected SHA-256 hex length 64, got %d", len(h))
	}
	if !constantTimeEqual(h, hashToken(raw)) {
		t.Fatal("expected matching hashes to compare equal")
	}
	if constantTimeEqual(h, hashToken("different")) {
		t.Fatal("expected different hashes not to compare equal")
	}
	if constantTimeEqual("", "") {
		t.Fatal("expected empty strings not to compare equal")
	}
}

func TestIsSafeMediaURL(t *testing.T) {
	safe := []string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"http://example.com/video.mp4",
		"https://music.youtube.com/watch?v=abc",
	}
	for _, u := range safe {
		if !isSafeMediaURL(u) {
			t.Fatalf("expected safe URL: %q", u)
		}
	}

	unsafe := []string{
		"",
		"javascript:alert(1)",
		"JAVASCRIPT:alert(1)",
		"data:text/html,hi",
		"vbscript:msgbox(1)",
		"file:///etc/passwd",
		"ftp://example.com/file.mp4",
		"https://",
		strings.Repeat("https://a.com/", 100),
	}
	for _, u := range unsafe {
		if isSafeMediaURL(u) {
			t.Fatalf("expected unsafe URL rejected: %q", u)
		}
	}
}

func TestSanitizeTextRuneSafeAndControlStrip(t *testing.T) {
	// Strips null/CRLF/control chars and caps length safely on rune boundaries.
	dirty := "Alice\x00\r\n" + strings.Repeat("🔥", 40)
	got := sanitizeText(dirty, "Guest", maxNameLen, false)
	if !utf8.ValidString(got) {
		t.Fatal("sanitized text is not valid UTF-8")
	}
	if utf8.RuneCountInString(got) != maxNameLen {
		t.Fatalf("expected %d runes, got %d", maxNameLen, utf8.RuneCountInString(got))
	}
	if strings.ContainsAny(got, "\x00\r\n") {
		t.Fatal("control chars were not stripped")
	}

	if got := sanitizeText("\x00\r\n   ", "Guest", maxNameLen, false); got != "Guest" {
		t.Fatalf("expected fallback Guest, got %q", got)
	}

	// Room name limit is 48 runes.
	longRoom := strings.Repeat("R", 120)
	if got := sanitizeText(longRoom, "Room", maxRoomNameLen, false); utf8.RuneCountInString(got) != maxRoomNameLen {
		t.Fatalf("expected room name capped at %d runes, got %d", maxRoomNameLen, utf8.RuneCountInString(got))
	}
}

func TestSanitizeFilenameCRLFAndTraversal(t *testing.T) {
	got := sanitizeFilename("../../evil\"\r\nX-Injected: 1;bad.txt")
	if strings.ContainsAny(got, "/\\\"\r\n;") {
		t.Fatalf("unsafe chars remained in filename: %q", got)
	}
	if got := sanitizeFilename(".."); got != "file" {
		t.Fatalf("expected fallback 'file', got %q", got)
	}
}

func TestTokensAreHashedInHub(t *testing.T) {
	h := newHub()
	defer h.close()

	owner := newClient(h, nil)
	// Manually invoke create logic without a live conn — createClient with buffered send avoids blocking.
	h.createRoom(owner, createRoomPayload{
		Name:     "Alice",
		RoomID:   "111111", // must be ignored!
		RoomName: strings.Repeat("X", 200),
	})

	if _, squatted := h.rooms["111111"]; squatted {
		t.Fatal("client-supplied RoomID 111111 should be ignored")
	}
	r := owner.room
	if r == nil {
		t.Fatal("room not created")
	}
	if utf8.RuneCountInString(r.name) != maxRoomNameLen {
		t.Fatalf("room name not capped: %d", utf8.RuneCountInString(r.name))
	}
	if len(r.ownerToken) != 64 {
		t.Fatalf("expected SHA-256 hashed ownerToken (64 hex chars), got len %d", len(r.ownerToken))
	}
	if len(owner.memberToken) != 64 {
		t.Fatalf("expected SHA-256 hashed memberToken (64 hex chars), got len %d", len(owner.memberToken))
	}
}

func TestCreateRoomRateLimitConnTrackerAndGlobalUploadCap(t *testing.T) {
	// 1. create_room per-IP rate limit: 3 allowed, 4th rejected.
	h := newHub()
	defer h.close()
	for i := 0; i < 3; i++ {
		c := newClient(h, nil)
		c.ip = "203.0.113.10"
		h.createRoom(c, createRoomPayload{Name: "Host"})
		if c.room == nil {
			t.Fatalf("expected room %d to succeed", i+1)
		}
	}
	fourth := newClient(h, nil)
	fourth.ip = "203.0.113.10"
	h.createRoom(fourth, createRoomPayload{Name: "Host"})
	if fourth.room != nil {
		t.Fatal("expected 4th create_room from same IP to be rate limited")
	}
	// Different IP still succeeds.
	otherIP := newClient(h, nil)
	otherIP.ip = "203.0.113.11"
	h.createRoom(otherIP, createRoomPayload{Name: "Other"})
	if otherIP.room == nil {
		t.Fatal("expected create_room from different IP to succeed")
	}

	// 2. Concurrent WS connection tracker: max 20 allowed, 21st rejected, release frees slot.
	tracker := newIPConnTracker(20)
	for i := 0; i < 20; i++ {
		if !tracker.acquire("198.51.100.5") {
			t.Fatalf("expected conn %d to be acquired", i+1)
		}
	}
	if tracker.acquire("198.51.100.5") {
		t.Fatal("expected 21st concurrent conn to be rejected")
	}
	tracker.release("198.51.100.5")
	if !tracker.acquire("198.51.100.5") {
		t.Fatal("expected slot to reopen after release")
	}

	// 3. Global upload disk cap (500 MB).
	h.uploads["big_seed"] = &storedUpload{
		meta:      ChatAttachment{ID: "big_seed", Size: maxGlobalUploadBytes - 10},
		diskPath:  "/tmp/nonexistent",
		roomID:    "OTHER_ROOM",
		createdAt: nowMs(),
	}
	if h.registerUpload("NEW_ROOM", ChatAttachment{ID: "over", Size: 20}, "/tmp/nonexistent2") {
		t.Fatal("expected registerUpload to fail when global 500 MB cap exceeded")
	}
}

func TestPasswordHashingAndInviteExpiryAndMaxUses(t *testing.T) {
	// 1. Salted iterated SHA-256 password hash verification.
	h1 := hashPassword("mySecret!23")
	h2 := hashPassword("mySecret!23")
	if h1 == h2 {
		t.Fatal("expected unique random salt per password hash")
	}
	if !verifyPassword("mySecret!23", h1) {
		t.Fatal("expected correct password to verify")
	}
	if verifyPassword("wrongPass", h1) {
		t.Fatal("expected wrong password to fail verification")
	}

	// 2. Expiring (5m) and max-N-users invite links.
	hub := newHub()
	defer hub.close()
	owner := newClient(hub, nil)
	hub.createRoom(owner, createRoomPayload{
		Name:     "Host",
		Password: "room-password-1",
	})
	r := owner.room
	if r.passwordHash == "" {
		t.Fatal("expected passwordHash to be set")
	}

	// Create 5-min link and force expiry in the past.
	hub.createInviteLink(owner, createInvitePayload{TTLMinutes: 5})
	var expTok string
	for tok, l := range hub.invites {
		if !l.IsDefault {
			expTok = tok
			l.ExpiresAt = nowMs() - 1000
		}
	}
	if expTok == "" {
		t.Fatal("expected temporary invite link created")
	}
	if _, ok := hub.invitePreview(expTok); ok {
		t.Fatal("expected expired link preview to return false")
	}
	gExp := newClient(hub, nil)
	hub.joinRoom(gExp, joinRoomPayload{Name: "Late", InviteToken: expTok, Password: "room-password-1"})
	if gExp.room != nil {
		t.Fatal("expected expired invite link join to fail")
	}

	// Create max-2-users link: 1st & 2nd pass (with right password), 3rd rejected.
	hub.createInviteLink(owner, createInvitePayload{MaxUses: 2})
	var limTok string
	for tok, l := range hub.invites {
		if !l.IsDefault && l.MaxUses == 2 {
			limTok = tok
		}
	}
	if limTok == "" {
		t.Fatal("expected limited invite link created")
	}

	// Wrong password must NOT consume a link use slot!
	gBad := newClient(hub, nil)
	hub.joinRoom(gBad, joinRoomPayload{Name: "Bad", InviteToken: limTok, Password: "nope"})
	if gBad.room != nil {
		t.Fatal("expected wrong password to be rejected")
	}
	if hub.invites[limTok].Uses != 0 {
		t.Fatal("wrong password should not burn an invite link slot")
	}

	// Correct password consumes slot 1 & 2, then invalidates link for #3.
	for i := 1; i <= 2; i++ {
		g := newClient(hub, nil)
		hub.joinRoom(g, joinRoomPayload{Name: "Guest", InviteToken: limTok, Password: "room-password-1"})
		if g.room == nil {
			t.Fatalf("expected guest %d to join with valid password & link", i)
		}
	}
	g3 := newClient(hub, nil)
	hub.joinRoom(g3, joinRoomPayload{Name: "Third", InviteToken: limTok, Password: "room-password-1"})
	if g3.room != nil {
		t.Fatal("expected 3rd user to be rejected after maxUses=2")
	}
}

func TestIsOriginAllowedForTauriAndBlocksEvil(t *testing.T) {
	allow := map[string]bool{"https://allowed.example.com": true}
	cases := []struct {
		origin string
		want   bool
	}{
		{"", true},
		{"https://syncorx.onrender.com", true},
		{"tauri://localhost", true},
		{"http://tauri.localhost", true},
		{"https://tauri.localhost", true},
		{"https://allowed.example.com", true},
		{"https://evil.example.com", false},
		{"https://tauri.localhost.evil.com", false},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("OPTIONS", "https://syncorx.onrender.com/api/verify-password", nil)
		req.Host = "syncorx.onrender.com"
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if got := isOriginAllowed(req, allow); got != tc.want {
			t.Fatalf("isOriginAllowed(%q) = %v, want %v", tc.origin, got, tc.want)
		}
	}
}

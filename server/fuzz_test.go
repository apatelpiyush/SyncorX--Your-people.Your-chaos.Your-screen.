package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func FuzzSanitizeText(f *testing.F) {
	seeds := []string{
		"",
		"   ",
		"Alice",
		"Alice\x00\r\nBob",
		strings.Repeat("🔥", 50),
		"<script>alert(1)</script>",
		"' OR 1=1;--",
		string([]byte{0xff, 0xfe, 0xfd}),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		out := sanitizeText(raw, "Fallback", maxNameLen, false)
		if out == "" {
			t.Fatal("sanitizeText returned empty despite non-empty fallback")
		}
		if utf8.ValidString(raw) && !utf8.ValidString(out) {
			t.Fatalf("sanitizeText produced invalid UTF-8 from valid input: %q -> %q", raw, out)
		}
		if utf8.RuneCountInString(out) > maxNameLen {
			t.Fatalf("sanitizeText exceeded max runes: %d > %d", utf8.RuneCountInString(out), maxNameLen)
		}
		for _, r := range out {
			if unicode.IsControl(r) {
				t.Fatalf("control rune %U leaked into output %q", r, out)
			}
		}
	})
}

func FuzzSanitizeFilename(f *testing.F) {
	seeds := []string{
		"",
		".",
		"..",
		"../../etc/passwd",
		"evil\"\r\nX-Test:1;foo.txt",
		"pic.png",
		strings.Repeat("a", 200) + ".mp4",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		out := sanitizeFilename(raw)
		if out == "" || out == "." || out == ".." {
			t.Fatalf("invalid sanitized filename: %q", out)
		}
		if strings.ContainsAny(out, "/\\\"\r\n;") {
			t.Fatalf("unsafe character in sanitized filename: %q", out)
		}
		for _, r := range out {
			if unicode.IsControl(r) {
				t.Fatalf("control rune %U in filename %q", r, out)
			}
		}
		if utf8.RuneCountInString(out) > 80 {
			t.Fatalf("filename exceeded 80 runes: %d", utf8.RuneCountInString(out))
		}
	})
}

func FuzzIsSafeMediaURL(f *testing.F) {
	seeds := []string{
		"",
		"https://www.youtube.com/watch?v=abc",
		"http://example.com/a.mp4",
		"javascript:alert(1)",
		"data:text/html,hi",
		"vbscript:x",
		"file:///etc/passwd",
		"https://",
		"http://[::1]:8080/a.mp4",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if isSafeMediaURL(raw) {
			low := strings.ToLower(strings.TrimSpace(raw))
			if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
				t.Fatalf("isSafeMediaURL accepted non-http(s) URL: %q", raw)
			}
			if len(strings.TrimSpace(raw)) > 1000 {
				t.Fatalf("isSafeMediaURL accepted URL > 1000 bytes: %d", len(raw))
			}
		}
	})
}

func FuzzNormalizeRoomCode(f *testing.F) {
	seeds := []string{"", "abc123", "  ab-cd!@#1234567890  ", "🔥🎉"}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		out := normalizeRoomCode(raw)
		if len(out) > 12 {
			t.Fatalf("normalizeRoomCode exceeded 12 chars: %d", len(out))
		}
		for i := 0; i < len(out); i++ {
			c := out[i]
			if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
				t.Fatalf("unexpected byte %q in normalized code %q", c, out)
			}
		}
	})
}

func FuzzEnvelopeDispatch(f *testing.F) {
	seeds := []string{
		`{}`,
		`{"type":"create_room","payload":{"name":"A","roomName":"B","scheduledFor":999999999999999}}`,
		`{"type":"join_room","payload":{"inviteToken":"x","ownerToken":"y","password":"z"}}`,
		`{"type":"set_media","payload":{"type":"direct","url":"javascript:alert(1)"}}`,
		`{"type":"chat","payload":{"text":"hi","__proto__":{"a":1}}}`,
		`{"type":"playback","payload":{"action":"seek","time":-999999,"rate":999}}`,
		`{"type":"create_invite","payload":{"ttlMinutes":-5,"maxUses":99999}}`,
		`{"type":"signal","payload":{"to":"p1","channel":"screen","kind":"offer","data":{}}}`,
		`not json`,
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	h := newHub()
	defer h.close()

	f.Fuzz(func(t *testing.T, raw []byte) {
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return
		}
		c := newClient(h, nil)
		c.dispatch(env)
		h.leave(c)
	})
}

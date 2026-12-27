package main

import (
	"math"
	"strings"
	"testing"
)

func TestMediaStateCurrentTime(t *testing.T) {
	now := int64(100_000)

	// Paused returns anchor unchanged.
	paused := MediaState{IsPlaying: false, TimeAtAnchor: 42.5, ServerTimestamp: now - 10_000, PlaybackRate: 1}
	if got := paused.CurrentTime(now); got != 42.5 {
		t.Fatalf("paused CurrentTime = %v, want 42.5", got)
	}

	// Zero timestamp returns anchor unchanged.
	noTS := MediaState{IsPlaying: true, TimeAtAnchor: 12, ServerTimestamp: 0, PlaybackRate: 1}
	if got := noTS.CurrentTime(now); got != 12 {
		t.Fatalf("zero-ts CurrentTime = %v, want 12", got)
	}

	// Playing advances at playback rate.
	playing := MediaState{IsPlaying: true, TimeAtAnchor: 10, ServerTimestamp: now - 5_000, PlaybackRate: 1.5}
	if got := playing.CurrentTime(now); math.Abs(got-17.5) > 0.001 {
		t.Fatalf("playing CurrentTime = %v, want 17.5", got)
	}

	// Future anchor timestamp clamps elapsed to 0 (no rewinding on clock skew).
	future := MediaState{IsPlaying: true, TimeAtAnchor: 30, ServerTimestamp: now + 5_000, PlaybackRate: 1}
	if got := future.CurrentTime(now); got != 30 {
		t.Fatalf("future-ts CurrentTime = %v, want 30", got)
	}

	// Invalid rate <= 0 defaults to 1.
	badRate := MediaState{IsPlaying: true, TimeAtAnchor: 5, ServerTimestamp: now - 2_000, PlaybackRate: 0}
	if got := badRate.CurrentTime(now); math.Abs(got-7.0) > 0.001 {
		t.Fatalf("badRate CurrentTime = %v, want 7.0", got)
	}
}

func TestNormalizeRoomCodeAndSanitizeName(t *testing.T) {
	if got := normalizeRoomCode(" ab-cd 12!@# "); got != "ABCD12" {
		t.Fatalf("normalizeRoomCode = %q, want ABCD12", got)
	}
	if got := normalizeRoomCode("ABCDEFGHIJKLMNO"); len(got) != 12 {
		t.Fatalf("normalizeRoomCode long len = %d, want 12", len(got))
	}

	if got := sanitizeName("   "); got != "Guest" {
		t.Fatalf("sanitizeName blank = %q, want Guest", got)
	}
	long := strings.Repeat("a", 50)
	if got := sanitizeName(long); len(got) != 28 {
		t.Fatalf("sanitizeName long len = %d, want 28", len(got))
	}
}

func TestRandomTokensAndRoomCodes(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		tok := randomToken(24)
		if len(tok) < 30 {
			t.Fatalf("token too short: %d chars", len(tok))
		}
		if seen[tok] {
			t.Fatal("duplicate randomToken generated")
		}
		seen[tok] = true
	}

	for i := 0; i < 50; i++ {
		code := generateRoomCode()
		if len(code) != roomCodeLen {
			t.Fatalf("room code len = %d, want %d", len(code), roomCodeLen)
		}
		for _, ch := range code {
			if !strings.ContainsRune(roomCodeAlphabet, ch) {
				t.Fatalf("unexpected char %q in room code %q", ch, code)
			}
		}
	}
}

func TestInviteAndCodePrivacyModes(t *testing.T) {
	h := newHub()
	defer h.close()

	urlOnlyRoom := &Room{
		id:           "URL123",
		inviteToken:  "inv_url_only",
		ownerToken:   "own_url",
		memberTokens: map[string]bool{},
		name:         "Private",
		ownerName:    "Alice",
		options:      RoomOptions{InviteMode: "url_only"},
		peers:        map[string]*Client{},
		knocks:       map[string]*Client{},
	}
	codeRoom := &Room{
		id:           "COD456",
		inviteToken:  "inv_code_mode",
		ownerToken:   "own_code",
		memberTokens: map[string]bool{},
		name:         "PublicCode",
		ownerName:    "Bob",
		options:      RoomOptions{InviteMode: "code_and_link"},
		peers:        map[string]*Client{},
		knocks:       map[string]*Client{},
	}
	h.rooms[urlOnlyRoom.id] = urlOnlyRoom
	h.invites[urlOnlyRoom.inviteToken] = &InviteLink{Token: urlOnlyRoom.inviteToken, Room: urlOnlyRoom, IsDefault: true}
	h.rooms[codeRoom.id] = codeRoom
	h.invites[codeRoom.inviteToken] = &InviteLink{Token: codeRoom.inviteToken, Room: codeRoom, IsDefault: true}

	// invitePreview works for both, without leaking internal room id or ownerToken.
	prev, ok := h.invitePreview("inv_url_only")
	if !ok {
		t.Fatal("expected invitePreview ok for url_only")
	}
	if _, leaked := prev["ownerToken"]; leaked {
		t.Fatal("ownerToken leaked in invitePreview")
	}
	if _, leaked := prev["roomCode"]; leaked {
		t.Fatal("roomCode leaked in invitePreview")
	}

	// codePreview blocked for url_only, allowed for code_and_link.
	if _, ok := h.codePreview("URL123"); ok {
		t.Fatal("expected codePreview to reject url_only room")
	}
	if _, ok := h.codePreview("COD456"); !ok {
		t.Fatal("expected codePreview to allow code_and_link room")
	}

	// snapshotLocked hides inviteToken & roomCode from non-owner.
	urlOnlyRoom.hostID = "owner_id"
	ownerSnap := urlOnlyRoom.snapshotLocked(true)
	guestSnap := urlOnlyRoom.snapshotLocked(false)
	if ownerSnap.InviteToken == "" || ownerSnap.RoomCode != "" {
		t.Fatalf("unexpected url_only owner snapshot: invite=%q code=%q", ownerSnap.InviteToken, ownerSnap.RoomCode)
	}
	if guestSnap.InviteToken != "" || guestSnap.RoomCode != "" {
		t.Fatalf("non-owner snapshot leaked secrets: invite=%q code=%q", guestSnap.InviteToken, guestSnap.RoomCode)
	}

	codeRoom.hostID = "bob_id"
	bobSnap := codeRoom.snapshotLocked(true)
	guestCodeSnap := codeRoom.snapshotLocked(false)
	if bobSnap.RoomCode != "COD456" || bobSnap.InviteToken == "" {
		t.Fatalf("expected owner in code_and_link to receive roomCode & inviteToken")
	}
	if guestCodeSnap.RoomCode != "" || guestCodeSnap.InviteToken != "" {
		t.Fatalf("non-owner in code_and_link leaked code/invite: %q / %q", guestCodeSnap.RoomCode, guestCodeSnap.InviteToken)
	}
}

func TestStatsCount(t *testing.T) {
	h := newHub()
	defer h.close()

	h.rooms["R1"] = &Room{
		id:     "R1",
		peers:  map[string]*Client{"p1": {}, "p2": {}},
		knocks: map[string]*Client{},
	}
	h.rooms["R2"] = &Room{
		id:     "R2",
		peers:  map[string]*Client{"p3": {}},
		knocks: map[string]*Client{},
	}
	st := h.stats()
	if st["ok"] != true || st["rooms"] != 2 || st["peers"] != 3 {
		t.Fatalf("unexpected stats: %#v", st)
	}
}

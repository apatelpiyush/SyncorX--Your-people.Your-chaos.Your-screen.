package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRoomAutoExpiryPurgesEverything(t *testing.T) {
	h := newHub()
	defer h.close()

	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Normal room empty for 29 min stays alive; at 30 min is completely purged.
	r := &Room{
		id:           "ABC123",
		inviteToken:  "inv_abc",
		ownerToken:   "own_abc",
		memberTokens: map[string]bool{"mem_abc": true},
		name:         "Temp",
		peers:        map[string]*Client{},
		knocks:       map[string]*Client{},
		emptySince:   nowMs() - 29*60*1000,
	}
	h.rooms[r.id] = r
	h.invites[r.inviteToken] = &InviteLink{Token: r.inviteToken, Room: r, IsDefault: true}
	h.members["mem_abc"] = r
	h.uploads["file_1"] = &storedUpload{
		meta:      ChatAttachment{ID: "file_1", Name: "test.txt"},
		diskPath:  tmpFile,
		roomID:    r.id,
		createdAt: nowMs(),
	}

	h.cleanupStaleRooms()
	if _, ok := h.rooms["ABC123"]; !ok {
		t.Fatal("expected room empty for 29m to stay alive")
	}

	r.emptySince = nowMs() - 31*60*1000
	h.cleanupStaleRooms()
	if _, ok := h.rooms["ABC123"]; ok {
		t.Fatal("expected expired room to be deleted from rooms")
	}
	if _, ok := h.invites["inv_abc"]; ok {
		t.Fatal("expected invite token to be invalidated")
	}
	if _, ok := h.members["mem_abc"]; ok {
		t.Fatal("expected member token to be invalidated")
	}
	if _, ok := h.uploads["file_1"]; ok {
		t.Fatal("expected upload metadata to be purged")
	}
	if _, err := os.Stat(tmpFile); !os.IsNotExist(err) {
		t.Fatal("expected uploaded file to be removed from disk")
	}

	// 2. Scheduled room stays alive before start time, then expires 30m after start with no users.
	sr := &Room{
		id:           "SCH999",
		inviteToken:  "inv_sch",
		ownerToken:   "own_sch",
		memberTokens: map[string]bool{},
		name:         "Later",
		scheduledFor: nowMs() + 10*60*1000,
		peers:        map[string]*Client{},
		knocks:       map[string]*Client{},
		emptySince:   nowMs() - 60*60*1000,
	}
	h.rooms[sr.id] = sr
	h.invites[sr.inviteToken] = &InviteLink{Token: sr.inviteToken, Room: sr, IsDefault: true}

	h.cleanupStaleRooms()
	if _, ok := h.rooms["SCH999"]; !ok {
		t.Fatal("expected future scheduled room to remain alive")
	}

	// Start time passes -> flips scheduledFor to 0 and resets emptySince to now.
	sr.scheduledFor = nowMs() - 1000
	h.cleanupStaleRooms()
	if sr.scheduledFor != 0 {
		t.Fatal("expected scheduled room to become live after start time")
	}
	if _, ok := h.rooms["SCH999"]; !ok {
		t.Fatal("expected newly-started scheduled room to have 30m grace period")
	}

	// 31 minutes past start with nobody inside -> purged!
	sr.emptySince = nowMs() - 31*60*1000
	h.cleanupStaleRooms()
	if _, ok := h.rooms["SCH999"]; ok {
		t.Fatal("expected empty scheduled room 30m past start to be purged")
	}
	if _, ok := h.invites["inv_sch"]; ok {
		t.Fatal("expected scheduled room invite URL to be invalidated")
	}
}

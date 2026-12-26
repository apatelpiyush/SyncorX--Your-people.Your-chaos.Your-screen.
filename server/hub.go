package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	roomCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	roomCodeLen      = 6
	emptyRoomTTLMs   = 30 * 60 * 1000   // Auto-delete any room empty for 30 min after start time
	maxUploadBytes   = 10 * 1024 * 1024 // 10 MB per chat attachment (disk-backed, zero RAM bloat)
	uploadTTLMs      = 2 * 60 * 60 * 1000
)

type storedUpload struct {
	meta      ChatAttachment
	diskPath  string
	roomID    string
	createdAt int64
}

var (
	roomCodeSanitizer = regexp.MustCompile(`[^A-Z0-9]+`)
	allowedReactions  = map[string]bool{
		"🔥": true, "😂": true, "❤️": true, "😮": true, "👏": true, "💀": true, "🎉": true, "👍": true,
	}
	allowedMediaTypes = map[string]bool{
		"none": true, "youtube": true, "vimeo": true, "direct": true, "screen": true, "local": true,
	}
	allowedSyncStates = map[string]bool{
		"synced": true, "behind": true, "ahead": true, "buffering": true, "live": true,
	}
)

// Room holds ephemeral state for one conference/watch-party session.
type Room struct {
	id           string // Internal room code (never exposed to clients)
	inviteToken  string // Opaque random share token used in invite URLs
	ownerToken   string // Secret token held only by the real room owner
	memberTokens map[string]bool
	ownerName    string
	ownerAway    bool
	scheduledFor int64 // Unix ms; 0 means live now
	emptySince   int64
	name         string
	hostID       string
	presenterID  string
	options      RoomOptions
	media        MediaState
	peers        map[string]*Client
	knocks       map[string]*Client
}

// Hub manages all active rooms in memory.
type Hub struct {
	mu      sync.RWMutex
	rooms   map[string]*Room // keyed by internal room id
	invites map[string]*Room // keyed by opaque inviteToken
	members map[string]*Room // keyed by private per-tab memberToken (for reload/Desktop-site reconnect)
	uploads map[string]*storedUpload
	stop    chan struct{}
}

func newHub() *Hub {
	h := &Hub{
		rooms:   make(map[string]*Room),
		invites: make(map[string]*Room),
		members: make(map[string]*Room),
		uploads: make(map[string]*storedUpload),
		stop:    make(chan struct{}),
	}
	go h.heartbeatLoop()
	return h
}

func (h *Hub) close() {
	close(h.stop)
}

func (h *Hub) heartbeatLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-h.stop:
			return
		case <-ticker.C:
			h.broadcastHeartbeats()
			h.cleanupStaleRooms()
		}
	}
}

func (h *Hub) cleanupStaleRooms() {
	ts := nowMs()
	h.mu.Lock()
	defer h.mu.Unlock()

	for id, r := range h.rooms {
		if r.scheduledFor > 0 {
			if ts < r.scheduledFor {
				// Still before scheduled start time — keep alive.
				continue
			}
			// Scheduled start time arrived — go live and start the 30-min empty timer if nobody is inside.
			r.scheduledFor = 0
			if len(r.peers) == 0 {
				r.emptySince = ts
			} else {
				r.emptySince = 0
			}
			r.broadcast("room_started", map[string]any{"serverTime": ts}, "")
			r.broadcastRoomUpdateLocked()
			r.sendSystemChat("Scheduled room is now live")
			continue
		}

		if len(r.peers) == 0 && r.emptySince > 0 && ts-r.emptySince >= emptyRoomTTLMs {
			h.purgeRoomLocked(id, r, "Room expired after 30 minutes of inactivity.")
		}
	}

	// Expire any stale uploads older than 2 hours.
	for fid, up := range h.uploads {
		if ts-up.createdAt >= uploadTTLMs {
			_ = os.Remove(up.diskPath)
			delete(h.uploads, fid)
		}
	}
}

func (h *Hub) purgeRoomLocked(id string, r *Room, reason string) {
	for _, k := range r.knocks {
		k.knockRoom = nil
		k.sendJSON("knock_denied", map[string]any{"reason": reason})
	}
	for mt := range r.memberTokens {
		delete(h.members, mt)
	}
	for fid, up := range h.uploads {
		if up.roomID == id {
			_ = os.Remove(up.diskPath)
			delete(h.uploads, fid)
		}
	}
	delete(h.invites, r.inviteToken)
	delete(h.rooms, id)
}

func (h *Hub) broadcastHeartbeats() {
	ts := nowMs()
	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, r := range h.rooms {
		if r.media.Type == "none" || r.media.Type == "screen" || r.media.Type == "local" {
			continue
		}
		if !r.media.IsPlaying {
			continue
		}
		msg, err := encodeEnvelope("sync_heartbeat", map[string]any{
			"media":      r.media,
			"serverTime": ts,
		})
		if err != nil {
			continue
		}
		r.broadcastRaw(msg, "")
	}
}

func (r *Room) broadcastRaw(data []byte, excludeID string) {
	for id, c := range r.peers {
		if excludeID != "" && id == excludeID {
			continue
		}
		c.enqueue(data)
	}
}

func (r *Room) broadcast(msgType string, payload any, excludeID string) {
	data, err := encodeEnvelope(msgType, payload)
	if err != nil {
		return
	}
	r.broadcastRaw(data, excludeID)
}

func (r *Room) sendSystemChat(text string) {
	msg := ChatMessage{
		ID:         randomID("sys"),
		SenderID:   "system",
		SenderName: "SyncorX",
		Text:       text,
		System:     true,
		TS:         nowMs(),
	}
	r.broadcast("chat_message", msg, "")
}

func (r *Room) snapshotLocked(isOwner bool) RoomSnapshot {
	peers := make([]PeerInfo, 0, len(r.peers))
	for _, c := range r.peers {
		p := c.info
		p.IsHost = r.hostID != "" && p.ID == r.hostID
		peers = append(peers, p)
	}
	sort.Slice(peers, func(i, j int) bool {
		return peers[i].JoinedAtMs < peers[j].JoinedAtMs
	})

	media := r.media
	queueCopy := make([]QueueItem, len(r.media.Queue))
	copy(queueCopy, r.media.Queue)
	media.Queue = queueCopy

	inviteTok := ""
	roomCode := ""
	if isOwner {
		inviteTok = r.inviteToken
		if r.options.InviteMode == "code_and_link" {
			roomCode = r.id
		}
	}

	snap := RoomSnapshot{
		InviteToken:  inviteTok,
		RoomCode:     roomCode,
		Name:         r.name,
		OwnerName:    r.ownerName,
		OwnerAway:    r.ownerAway,
		ScheduledFor: r.scheduledFor,
		HostID:       r.hostID,
		PresenterID:  r.presenterID,
		Options:      r.options,
		Media:        media,
		Peers:        peers,
	}

	if isOwner && len(r.knocks) > 0 {
		knocks := make([]KnockPeer, 0, len(r.knocks))
		for _, k := range r.knocks {
			knocks = append(knocks, KnockPeer{ID: k.id, Name: k.info.Name})
		}
		sort.Slice(knocks, func(i, j int) bool { return knocks[i].ID < knocks[j].ID })
		snap.Knocks = knocks
	}
	return snap
}

func (r *Room) broadcastRoomUpdateLocked() {
	for id, c := range r.peers {
		snap := r.snapshotLocked(r.hostID != "" && id == r.hostID)
		c.sendJSON("room_update", map[string]any{"room": snap})
	}
}

func (h *Hub) createRoom(host *Client, req createRoomPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if host.room != nil {
		h.leaveLocked(host)
	}

	roomID := normalizeRoomCode(req.RoomID)
	if roomID == "" || h.rooms[roomID] != nil {
		for {
			roomID = generateRoomCode()
			if h.rooms[roomID] == nil {
				break
			}
		}
	}

	var inviteToken string
	for {
		inviteToken = randomToken(18)
		if h.invites[inviteToken] == nil {
			break
		}
	}
	ownerToken := randomToken(24)
	name := sanitizeName(req.Name)

	roomName := strings.TrimSpace(req.RoomName)
	if roomName == "" {
		roomName = name + "'s Room"
	} else if len(roomName) > 48 {
		roomName = roomName[:48]
	}

	host.info = PeerInfo{
		ID:         host.id,
		Name:       name,
		IsHost:     true,
		Muted:      false,
		CamOff:     false,
		LowData:    req.Options.DefaultLowData,
		SyncState:  "live",
		JoinedAtMs: nowMs(),
	}

	scheduledFor := int64(0)
	now := nowMs()
	if req.ScheduledFor > now+10000 {
		scheduledFor = req.ScheduledFor
	}

	opts := req.Options
	if opts.InviteMode != "code_and_link" {
		opts.InviteMode = "url_only"
	}

	r := &Room{
		id:           roomID,
		inviteToken:  inviteToken,
		ownerToken:   ownerToken,
		memberTokens: make(map[string]bool),
		ownerName:    name,
		ownerAway:    false,
		scheduledFor: scheduledFor,
		name:         roomName,
		hostID:       host.id,
		presenterID:  host.id,
		options:      opts,
		media: MediaState{
			Type:         "none",
			PlaybackRate: 1,
			Queue:        []QueueItem{},
		},
		peers:  map[string]*Client{host.id: host},
		knocks: make(map[string]*Client),
	}
	memberToken := randomToken(18)
	r.memberTokens[memberToken] = true
	host.memberToken = memberToken
	h.rooms[roomID] = r
	h.invites[inviteToken] = r
	h.members[memberToken] = r
	host.room = r
	host.knockRoom = nil

	host.sendJSON("room_joined", map[string]any{
		"selfId":      host.id,
		"ownerToken":  ownerToken,
		"memberToken": memberToken,
		"room":        r.snapshotLocked(true),
		"serverTime":  now,
	})
	if scheduledFor > 0 {
		r.sendSystemChat(fmt.Sprintf("%s scheduled the room", name))
	} else {
		r.sendSystemChat(fmt.Sprintf("%s created the room", name))
	}
}

func (h *Hub) lookupRoomLocked(inviteToken, roomID, memberToken string) (*Room, bool, bool) {
	if mt := strings.TrimSpace(memberToken); mt != "" {
		if r, ok := h.members[mt]; ok {
			return r, true, true
		}
	}
	if tok := strings.TrimSpace(inviteToken); tok != "" {
		r, ok := h.invites[tok]
		return r, ok, false
	}
	if code := normalizeRoomCode(roomID); code != "" {
		r, ok := h.rooms[code]
		// Privacy-URL-only rooms cannot be entered via raw room code.
		if !ok || r.options.InviteMode != "code_and_link" {
			return nil, false, false
		}
		return r, true, false
	}
	return nil, false, false
}

func (h *Hub) codePreview(code string) (map[string]any, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	r, ok := h.rooms[normalizeRoomCode(code)]
	if !ok || r.options.InviteMode != "code_and_link" {
		return nil, false
	}
	return map[string]any{
		"name":         r.name,
		"ownerName":    r.ownerName,
		"ownerAway":    r.ownerAway,
		"scheduledFor": r.scheduledFor,
		"locked":       r.options.Locked,
		"members":      len(r.peers),
	}, true
}

func (h *Hub) joinRoom(c *Client, req joinRoomPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if c.room != nil {
		h.leaveLocked(c)
	}
	if c.knockRoom != nil {
		delete(c.knockRoom.knocks, c.id)
		c.knockRoom = nil
	}

	r, ok, isReturningMember := h.lookupRoomLocked(req.InviteToken, req.RoomID, req.MemberToken)
	if !ok {
		c.sendJSON("error", map[string]any{
			"code":    "room_not_found",
			"message": "Invalid or expired invite link.",
		})
		return
	}

	isReturningOwner := req.OwnerToken != "" && req.OwnerToken == r.ownerToken
	name := sanitizeName(req.Name)
	c.info = PeerInfo{
		ID:         c.id,
		Name:       name,
		IsHost:     isReturningOwner,
		Muted:      false,
		CamOff:     req.LowData || r.options.DefaultLowData,
		LowData:    req.LowData || r.options.DefaultLowData,
		SyncState:  "live",
		JoinedAtMs: nowMs(),
	}

	// Returning owner bypasses knock-to-join and always reclaims ownership!
	if isReturningOwner {
		r.hostID = c.id
		r.ownerName = name
		r.ownerAway = false
		r.emptySince = 0
		if r.presenterID == "" || r.peers[r.presenterID] == nil {
			r.presenterID = c.id
		}
		h.admitLocked(r, c, true, req.MemberToken)
		r.broadcastRoomUpdateLocked()
		r.sendSystemChat(fmt.Sprintf("%s returned and reclaimed ownership", name))
		return
	}

	// Returning member (e.g. mobile "Desktop site" reload or accidental refresh) re-enters directly.
	if isReturningMember {
		h.admitLocked(r, c, false, req.MemberToken)
		return
	}

	if r.options.Locked {
		r.knocks[c.id] = c
		c.knockRoom = r
		c.sendJSON("knock_waiting", map[string]any{
			"roomName":  r.name,
			"ownerName": r.ownerName,
		})
		if r.hostID != "" {
			if host, ok := r.peers[r.hostID]; ok {
				host.sendJSON("knock_request", map[string]any{
					"peer": KnockPeer{ID: c.id, Name: name},
				})
			}
		}
		return
	}

	h.admitLocked(r, c, false, "")
}

func (h *Hub) admitLocked(r *Room, c *Client, isOwner bool, existingMemberToken string) {
	c.info.JoinedAtMs = nowMs()
	c.info.IsHost = isOwner
	r.peers[c.id] = c
	r.emptySince = 0
	c.room = r
	c.knockRoom = nil

	memberToken := strings.TrimSpace(existingMemberToken)
	if memberToken == "" || !r.memberTokens[memberToken] {
		memberToken = randomToken(18)
		r.memberTokens[memberToken] = true
		h.members[memberToken] = r
	}
	c.memberToken = memberToken

	payload := map[string]any{
		"selfId":      c.id,
		"memberToken": memberToken,
		"room":        r.snapshotLocked(isOwner),
		"serverTime":  nowMs(),
	}
	if isOwner {
		payload["ownerToken"] = r.ownerToken
	}
	c.sendJSON("room_joined", payload)

	r.broadcast("peer_joined", map[string]any{"peer": c.info}, c.id)
	if !isOwner {
		r.sendSystemChat(fmt.Sprintf("%s joined the room", c.info.Name))
	}
}

func (h *Hub) resolveKnock(host *Client, peerID string, approve bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := host.room
	if r == nil || r.hostID == "" || r.hostID != host.id {
		return
	}
	target, ok := r.knocks[peerID]
	if !ok {
		return
	}
	delete(r.knocks, peerID)
	target.knockRoom = nil

	host.sendJSON("knock_resolved", map[string]any{
		"peerId":   peerID,
		"approved": approve,
	})

	if !approve {
		target.sendJSON("knock_denied", map[string]any{
			"reason": "The host declined your request to join.",
		})
		return
	}
	h.admitLocked(r, target, false, "")
}

func (h *Hub) leave(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.leaveLocked(c)
}

func (h *Hub) leaveLocked(c *Client) {
	if c.knockRoom != nil {
		kr := c.knockRoom
		delete(kr.knocks, c.id)
		if kr.hostID != "" {
			if host, ok := kr.peers[kr.hostID]; ok {
				host.sendJSON("knock_resolved", map[string]any{
					"peerId":   c.id,
					"approved": false,
				})
			}
		}
		c.knockRoom = nil
	}

	r := c.room
	if r == nil {
		return
	}
	c.room = nil
	delete(r.peers, c.id)

	wasOwner := r.hostID != "" && r.hostID == c.id
	if wasOwner {
		// Ownership is NEVER automatically handed to someone else.
		// Reserve it until the real owner reconnects with their secret ownerToken.
		r.hostID = ""
		r.ownerAway = true
	}

	if r.presenterID == c.id {
		if r.media.Type == "screen" || r.media.Type == "local" {
			r.media.Type = "none"
			r.media.URL = ""
			r.media.Title = ""
			r.media.IsPlaying = false
			r.media.TimeAtAnchor = 0
			r.media.ServerTimestamp = 0
		}
		if r.hostID != "" && r.peers[r.hostID] != nil {
			r.presenterID = r.hostID
		} else {
			r.presenterID = ""
		}
	}

	if len(r.peers) == 0 {
		// Keep empty room alive briefly (5 min) so accidental refresh lets the owner return.
		r.emptySince = nowMs()
		return
	}

	r.broadcast("peer_left", map[string]any{
		"peerId": c.id,
	}, "")
	r.broadcastRoomUpdateLocked()
	if wasOwner {
		r.sendSystemChat(fmt.Sprintf("%s stepped out — ownership stays reserved until they return", c.info.Name))
	} else {
		r.sendSystemChat(fmt.Sprintf("%s left the room", c.info.Name))
	}
}

func (h *Hub) transferOwner(owner *Client, peerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := owner.room
	if r == nil || r.hostID == "" || r.hostID != owner.id || peerID == owner.id {
		return
	}
	target, ok := r.peers[peerID]
	if !ok {
		return
	}

	// Rotate ownerToken so ONLY the newly selected owner holds ownership going forward.
	newToken := randomToken(24)
	r.ownerToken = newToken
	r.hostID = target.id
	r.ownerName = target.info.Name
	r.ownerAway = false
	owner.info.IsHost = false
	target.info.IsHost = true

	owner.sendJSON("owner_token", map[string]any{
		"inviteToken": r.inviteToken,
		"ownerToken":  "",
	})
	target.sendJSON("owner_token", map[string]any{
		"inviteToken": r.inviteToken,
		"ownerToken":  newToken,
	})

	r.broadcastRoomUpdateLocked()
	r.sendSystemChat(fmt.Sprintf("%s transferred room ownership to %s", owner.info.Name, target.info.Name))
}

func (h *Hub) kickPeer(owner *Client, peerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := owner.room
	if r == nil || r.hostID == "" || r.hostID != owner.id || peerID == owner.id {
		return
	}
	target, ok := r.peers[peerID]
	if !ok {
		return
	}

	// Invalidate this user's private memberToken so they cannot auto-rejoin via reload.
	if target.memberToken != "" {
		delete(r.memberTokens, target.memberToken)
		delete(h.members, target.memberToken)
		target.memberToken = ""
	}

	targetName := target.info.Name
	target.sendJSON("kicked", map[string]any{
		"reason": "You were removed by the room owner.",
	})
	h.leaveLocked(target)
	r.sendSystemChat(fmt.Sprintf("%s was removed by %s", targetName, owner.info.Name))
}

func (h *Hub) setPresenter(host *Client, peerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := host.room
	if r == nil || r.hostID == "" || r.hostID != host.id {
		return
	}
	target, ok := r.peers[peerID]
	if !ok {
		return
	}
	if r.presenterID == peerID {
		return
	}
	oldType := r.media.Type
	r.presenterID = peerID
	if oldType == "screen" || oldType == "local" {
		r.media.Type = "none"
		r.media.URL = ""
		r.media.Title = ""
		r.media.IsPlaying = false
		r.media.TimeAtAnchor = 0
		r.media.ServerTimestamp = 0
	}
	r.broadcastRoomUpdateLocked()
	r.sendSystemChat(fmt.Sprintf("%s now controls the stream", target.info.Name))
}

func (h *Hub) setOptions(host *Client, req setOptionsPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := host.room
	if r == nil || r.hostID == "" || r.hostID != host.id {
		return
	}

	var notes []string
	if req.AutoSync != nil && *req.AutoSync != r.options.AutoSync {
		r.options.AutoSync = *req.AutoSync
		if *req.AutoSync {
			if r.media.IsPlaying {
				now := nowMs()
				r.media.TimeAtAnchor = r.media.CurrentTime(now)
				r.media.ServerTimestamp = now
			}
			notes = append(notes, "enabled auto-sync")
		} else {
			notes = append(notes, "disabled auto-sync (free mode)")
		}
	}
	if req.AllowSyncButton != nil {
		r.options.AllowSyncButton = *req.AllowSyncButton
	}
	if req.ShowSyncStatus != nil {
		r.options.ShowSyncStatus = *req.ShowSyncStatus
	}
	if req.DefaultLowData != nil {
		r.options.DefaultLowData = *req.DefaultLowData
	}
	if req.Locked != nil && *req.Locked != r.options.Locked {
		r.options.Locked = *req.Locked
		if *req.Locked {
			notes = append(notes, "locked the room (knock to join)")
		} else {
			notes = append(notes, "unlocked the room")
		}
	}

	r.broadcastRoomUpdateLocked()
	for _, n := range notes {
		r.sendSystemChat(fmt.Sprintf("%s %s", host.info.Name, n))
	}
}

func (h *Hub) setMedia(c *Client, req setMediaPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil || r.presenterID != c.id {
		c.sendJSON("error", map[string]any{
			"code":    "not_presenter",
			"message": "Only the active presenter can change the stream.",
		})
		return
	}
	mType := strings.ToLower(strings.TrimSpace(req.Type))
	if !allowedMediaTypes[mType] {
		return
	}

	url := strings.TrimSpace(req.URL)
	if len(url) > 1000 {
		url = url[:1000]
	}
	title := strings.TrimSpace(req.Title)
	if len(title) > 120 {
		title = title[:120]
	}

	now := nowMs()
	r.media.Type = mType
	r.media.URL = url
	r.media.Title = title
	r.media.PlaybackRate = 1
	r.media.TimeAtAnchor = maxFloat(0, req.StartAt)
	r.media.ServerTimestamp = now
	r.media.IsPlaying = mType != "none"

	r.broadcastRoomUpdateLocked()
	switch mType {
	case "none":
		r.sendSystemChat(fmt.Sprintf("%s stopped the stream", c.info.Name))
	case "screen":
		r.sendSystemChat(fmt.Sprintf("%s started sharing their screen", c.info.Name))
	case "local":
		label := title
		if label == "" {
			label = "a local video"
		}
		r.sendSystemChat(fmt.Sprintf("%s started streaming %s", c.info.Name, label))
	default:
		label := title
		if label == "" {
			label = mType + " video"
		}
		r.sendSystemChat(fmt.Sprintf("%s loaded %s", c.info.Name, label))
	}
}

func (h *Hub) handlePlayback(c *Client, req playbackPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil {
		return
	}
	if r.presenterID != c.id {
		return
	}

	now := nowMs()
	switch req.Action {
	case "play":
		r.media.IsPlaying = true
		r.media.TimeAtAnchor = maxFloat(0, req.Time)
		r.media.ServerTimestamp = now
	case "pause":
		r.media.IsPlaying = false
		r.media.TimeAtAnchor = maxFloat(0, req.Time)
		r.media.ServerTimestamp = now
	case "seek":
		r.media.TimeAtAnchor = maxFloat(0, req.Time)
		r.media.ServerTimestamp = now
	case "rate":
		rate := req.Rate
		if rate < 0.25 || rate > 2.5 {
			rate = 1
		}
		r.media.TimeAtAnchor = maxFloat(0, req.Time)
		r.media.ServerTimestamp = now
		r.media.PlaybackRate = rate
	default:
		return
	}

	r.broadcast("playback_sync", map[string]any{
		"media":      r.media,
		"serverTime": now,
		"byId":       c.id,
	}, c.id)
}

func (h *Hub) pauseAll(host *Client, req pauseAllPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := host.room
	if r == nil || r.hostID == "" || r.hostID != host.id {
		return
	}
	now := nowMs()
	r.media.IsPlaying = false
	if req.Time >= 0 {
		r.media.TimeAtAnchor = req.Time
	}
	r.media.ServerTimestamp = now

	r.broadcast("playback_sync", map[string]any{
		"media":       r.media,
		"serverTime":  now,
		"byId":        host.id,
		"forcedPause": true,
	}, "")
	r.sendSystemChat(fmt.Sprintf("%s paused playback for everyone", host.info.Name))
}

func (h *Hub) muteAll(host *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := host.room
	if r == nil || r.hostID == "" || r.hostID != host.id {
		return
	}
	r.broadcast("mute_all", map[string]any{"byName": host.info.Name}, host.id)
	r.sendSystemChat(fmt.Sprintf("%s muted everyone", host.info.Name))
}

func (h *Hub) queueAdd(c *Client, req queueAddPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil || r.presenterID != c.id {
		return
	}
	if len(r.media.Queue) >= 50 {
		return
	}
	url := strings.TrimSpace(req.URL)
	if url == "" || len(url) > 1000 {
		return
	}
	mType := strings.ToLower(strings.TrimSpace(req.Type))
	if mType != "youtube" && mType != "vimeo" && mType != "direct" {
		mType = "youtube"
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = url
	}
	if len(title) > 120 {
		title = title[:120]
	}

	r.media.Queue = append(r.media.Queue, QueueItem{
		ID:      randomID("q"),
		Type:    mType,
		URL:     url,
		Title:   title,
		AddedBy: c.info.Name,
	})
	r.broadcastRoomUpdateLocked()
}

func (h *Hub) queueRemove(c *Client, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil || r.presenterID != c.id {
		return
	}
	for i, item := range r.media.Queue {
		if item.ID == id {
			r.media.Queue = append(r.media.Queue[:i], r.media.Queue[i+1:]...)
			r.broadcastRoomUpdateLocked()
			return
		}
	}
}

func (h *Hub) queuePlay(c *Client, id string, popFirst bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil || r.presenterID != c.id {
		return
	}
	if len(r.media.Queue) == 0 {
		return
	}

	idx := -1
	if popFirst {
		idx = 0
	} else {
		for i, item := range r.media.Queue {
			if item.ID == id {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		return
	}

	next := r.media.Queue[idx]
	r.media.Queue = append(r.media.Queue[:idx], r.media.Queue[idx+1:]...)
	r.media.Type = next.Type
	r.media.URL = next.URL
	r.media.Title = next.Title
	r.media.IsPlaying = true
	r.media.PlaybackRate = 1
	r.media.TimeAtAnchor = 0
	r.media.ServerTimestamp = nowMs()

	r.broadcastRoomUpdateLocked()
	r.sendSystemChat(fmt.Sprintf("Now playing: %s", next.Title))
}

func (h *Hub) sendChat(c *Client, req chatPayload) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	r := c.room
	if r == nil {
		return
	}
	text := strings.TrimSpace(req.Text)
	if len(text) > 500 {
		text = text[:500]
	}

	var att *ChatAttachment
	if req.AttachmentID != "" {
		if up, ok := h.uploads[req.AttachmentID]; ok && up.roomID == r.id {
			copyAtt := up.meta
			att = &copyAtt
		}
	}
	if text == "" && att == nil {
		return
	}

	msg := ChatMessage{
		ID:         randomID("m"),
		SenderID:   c.id,
		SenderName: c.info.Name,
		Text:       text,
		Attachment: att,
		System:     false,
		TS:         nowMs(),
	}
	r.broadcast("chat_message", msg, "")
}

func (h *Hub) sendDM(c *Client, req dmPayload) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	r := c.room
	if r == nil || req.To == "" || req.To == c.id {
		return
	}
	target, ok := r.peers[req.To]
	if !ok {
		return
	}
	text := strings.TrimSpace(req.Text)
	if len(text) > 500 {
		text = text[:500]
	}

	var att *ChatAttachment
	if req.AttachmentID != "" {
		if up, ok := h.uploads[req.AttachmentID]; ok && up.roomID == r.id {
			copyAtt := up.meta
			att = &copyAtt
		}
	}
	if text == "" && att == nil {
		return
	}

	dm := DirectMessage{
		ID:         randomID("dm"),
		SenderID:   c.id,
		SenderName: c.info.Name,
		ToID:       target.id,
		ToName:     target.info.Name,
		Text:       text,
		Attachment: att,
		TS:         nowMs(),
	}
	c.sendJSON("dm_message", dm)
	target.sendJSON("dm_message", dm)
}

func (h *Hub) roomForMemberToken(memberToken string) (*Room, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	r, ok := h.members[strings.TrimSpace(memberToken)]
	return r, ok
}

func (h *Hub) registerUpload(roomID string, att ChatAttachment, diskPath string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.uploads[att.ID] = &storedUpload{
		meta:      att,
		diskPath:  diskPath,
		roomID:    roomID,
		createdAt: nowMs(),
	}
}

func (h *Hub) lookupUpload(id string) (*storedUpload, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	up, ok := h.uploads[strings.TrimSpace(id)]
	if !ok {
		return nil, false
	}
	// Ensure path is safe
	if filepath.Base(up.diskPath) == "" {
		return nil, false
	}
	return up, true
}

func (h *Hub) setHandRaised(c *Client, raised bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil || c.info.HandRaised == raised {
		return
	}
	c.info.HandRaised = raised
	if raised {
		c.info.HandRaisedAt = nowMs()
	} else {
		c.info.HandRaisedAt = 0
	}
	r.broadcast("peer_updated", map[string]any{"peer": c.info}, "")
	if raised {
		r.sendSystemChat(fmt.Sprintf("%s raised their hand", c.info.Name))
	}
}

func (h *Hub) lowerHand(host *Client, peerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := host.room
	if r == nil || r.hostID == "" || r.hostID != host.id {
		return
	}
	target, ok := r.peers[peerID]
	if !ok || !target.info.HandRaised {
		return
	}
	target.info.HandRaised = false
	target.info.HandRaisedAt = 0
	r.broadcast("peer_updated", map[string]any{"peer": target.info}, "")
}

func (h *Hub) sendReaction(c *Client, emoji string) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	r := c.room
	if r == nil || !allowedReactions[emoji] {
		return
	}
	ev := ReactionEvent{
		ID:         randomID("r"),
		SenderID:   c.id,
		SenderName: c.info.Name,
		Emoji:      emoji,
		TS:         nowMs(),
	}
	r.broadcast("reaction", ev, "")
}

func (h *Hub) updateSyncStatus(c *Client, req syncStatusPayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil {
		return
	}
	state := strings.ToLower(strings.TrimSpace(req.State))
	if !allowedSyncStates[state] {
		return
	}
	c.info.SyncState = state
	c.info.SyncDrift = req.Drift
	r.broadcast("peer_updated", map[string]any{"peer": c.info}, "")
}

func (h *Hub) updateMediaState(c *Client, req mediaStatePayload) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := c.room
	if r == nil {
		return
	}
	if req.Muted != nil {
		c.info.Muted = *req.Muted
	}
	if req.CamOff != nil {
		c.info.CamOff = *req.CamOff
	}
	if req.LowData != nil {
		c.info.LowData = *req.LowData
	}
	r.broadcast("peer_updated", map[string]any{"peer": c.info}, "")
}

func (h *Hub) relaySignal(c *Client, req signalPayload) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	r := c.room
	if r == nil {
		return
	}
	target, ok := r.peers[req.To]
	if !ok {
		return
	}
	channel := req.Channel
	if channel != "screen" {
		channel = "cam"
	}
	if channel == "screen" && req.Kind == "offer" && r.presenterID != c.id {
		return
	}

	target.sendJSON("signal", map[string]any{
		"from":    c.id,
		"channel": channel,
		"kind":    req.Kind,
		"data":    req.Data,
	})
}

func (h *Hub) startRoom(owner *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := owner.room
	if r == nil || r.hostID == "" || r.hostID != owner.id || r.scheduledFor == 0 {
		return
	}
	ts := nowMs()
	r.scheduledFor = 0
	r.broadcast("room_started", map[string]any{"serverTime": ts}, "")
	r.broadcastRoomUpdateLocked()
	r.sendSystemChat(fmt.Sprintf("%s started the room early", owner.info.Name))
}

func (h *Hub) invitePreview(token string) (map[string]any, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	r, ok := h.invites[strings.TrimSpace(token)]
	if !ok {
		return nil, false
	}
	return map[string]any{
		"name":         r.name,
		"ownerName":    r.ownerName,
		"ownerAway":    r.ownerAway,
		"scheduledFor": r.scheduledFor,
		"locked":       r.options.Locked,
		"members":      len(r.peers),
	}, true
}

func (h *Hub) stats() map[string]any {
	h.mu.RLock()
	defer h.mu.RUnlock()
	totalPeers := 0
	for _, r := range h.rooms {
		totalPeers += len(r.peers)
	}
	return map[string]any{
		"ok":    true,
		"rooms": len(h.rooms),
		"peers": totalPeers,
	}
}

func normalizeRoomCode(raw string) string {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	cleaned = roomCodeSanitizer.ReplaceAllString(cleaned, "")
	if len(cleaned) > 12 {
		cleaned = cleaned[:12]
	}
	return cleaned
}

func generateRoomCode() string {
	out := make([]byte, roomCodeLen)
	max := big.NewInt(int64(len(roomCodeAlphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			out[i] = roomCodeAlphabet[i%len(roomCodeAlphabet)]
			continue
		}
		out[i] = roomCodeAlphabet[n.Int64()]
	}
	return string(out)
}

func randomToken(numBytes int) string {
	buf := make([]byte, numBytes)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func randomID(prefix string) string {
	buf := make([]byte, 5)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("%s_%x", prefix, buf)
}

func sanitizeName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "Guest"
	}
	if len(s) > 28 {
		s = s[:28]
	}
	return s
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

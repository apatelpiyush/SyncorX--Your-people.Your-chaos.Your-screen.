package main

import (
	"encoding/json"
	"time"
)

// Envelope is the lightweight JSON wire wrapper for every WebSocket message.
type Envelope struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// RoomOptions stores host-configurable behavior both before launch and live.
type RoomOptions struct {
	AutoSync        bool   `json:"autoSync"`
	AllowSyncButton bool   `json:"allowSyncButton"`
	ShowSyncStatus  bool   `json:"showSyncStatus"`
	DefaultLowData  bool   `json:"defaultLowData"`
	Locked          bool   `json:"locked"`
	InviteMode      string `json:"inviteMode"` // "url_only" | "code_and_link"
}

// QueueItem is a queued watch-party link.
type QueueItem struct {
	ID      string `json:"id"`
	Type    string `json:"type"` // youtube | vimeo | direct
	URL     string `json:"url"`
	Title   string `json:"title"`
	AddedBy string `json:"addedBy"`
}

// MediaState holds the single active stage source and anchor-based sync clock.
type MediaState struct {
	Type            string      `json:"type"` // none | youtube | vimeo | direct | screen | local
	URL             string      `json:"url"`
	Title           string      `json:"title"`
	IsPlaying       bool        `json:"isPlaying"`
	TimeAtAnchor    float64     `json:"timeAtAnchor"`
	ServerTimestamp int64       `json:"serverTimestamp"`
	PlaybackRate    float64     `json:"playbackRate"`
	Queue           []QueueItem `json:"queue"`
}

// CurrentTime extrapolates playback time at nowMs.
func (m MediaState) CurrentTime(nowMs int64) float64 {
	if !m.IsPlaying || m.ServerTimestamp <= 0 {
		return m.TimeAtAnchor
	}
	rate := m.PlaybackRate
	if rate <= 0 {
		rate = 1
	}
	elapsed := float64(nowMs-m.ServerTimestamp) / 1000.0
	if elapsed < 0 {
		elapsed = 0
	}
	return m.TimeAtAnchor + elapsed*rate
}

// PeerInfo is the public snapshot of a participant in a room.
type PeerInfo struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	IsHost     bool    `json:"isHost"`
	Muted      bool    `json:"muted"`
	CamOff     bool    `json:"camOff"`
	LowData      bool    `json:"lowData"`
	HandRaised   bool    `json:"handRaised"`
	HandRaisedAt int64   `json:"handRaisedAt"`
	SyncState    string  `json:"syncState"` // synced | behind | ahead | buffering | live
	SyncDrift  float64 `json:"syncDrift"`
	JoinedAtMs int64   `json:"joinedAtMs"`
}

// KnockPeer represents a user waiting in the knock-to-join lobby.
type KnockPeer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ChatAttachment describes a lightweight disk-backed file shared in chat or DM.
type ChatAttachment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
	URL      string `json:"url"`
}

// ChatMessage is a room message or lightweight system notification.
type ChatMessage struct {
	ID         string          `json:"id"`
	SenderID   string          `json:"senderId"`
	SenderName string          `json:"senderName"`
	Text       string          `json:"text"`
	Attachment *ChatAttachment `json:"attachment,omitempty"`
	System     bool            `json:"system"`
	TS         int64           `json:"ts"`
}

// DirectMessage is a private 1-to-1 message delivered only to sender and recipient.
type DirectMessage struct {
	ID         string          `json:"id"`
	SenderID   string          `json:"senderId"`
	SenderName string          `json:"senderName"`
	ToID       string          `json:"toId"`
	ToName     string          `json:"toName"`
	Text       string          `json:"text"`
	Attachment *ChatAttachment `json:"attachment,omitempty"`
	TS         int64           `json:"ts"`
}

// ReactionEvent is a transient floating emoji pop.
type ReactionEvent struct {
	ID         string `json:"id"`
	SenderID   string `json:"senderId"`
	SenderName string `json:"senderName"`
	Emoji      string `json:"emoji"`
	TS         int64  `json:"ts"`
}

// RoomSnapshot is sent to clients whenever room metadata updates.
// InviteToken and RoomCode are only sent to the room owner (and RoomCode only when InviteMode == "code_and_link").
type RoomSnapshot struct {
	InviteToken  string      `json:"inviteToken"`
	RoomCode     string      `json:"roomCode,omitempty"`
	Name         string      `json:"name"`
	OwnerName    string      `json:"ownerName"`
	OwnerAway    bool        `json:"ownerAway"`
	HasPassword  bool        `json:"hasPassword"`
	ScheduledFor int64       `json:"scheduledFor"` // Unix ms; 0 means live now
	HostID       string      `json:"hostId"`
	PresenterID string      `json:"presenterId"`
	Options     RoomOptions `json:"options"`
	Media       MediaState  `json:"media"`
	Peers       []PeerInfo  `json:"peers"`
	Knocks      []KnockPeer `json:"knocks,omitempty"`
}

// Incoming payload structs.
type createRoomPayload struct {
	Name         string      `json:"name"`
	RoomID       string      `json:"roomId"`
	RoomName     string      `json:"roomName"`
	Password     string      `json:"password,omitempty"`
	ScheduledFor int64       `json:"scheduledFor"`
	Options      RoomOptions `json:"options"`
}

type joinRoomPayload struct {
	RoomID      string `json:"roomId"`
	InviteToken string `json:"inviteToken"`
	OwnerToken  string `json:"ownerToken"`
	MemberToken string `json:"memberToken"`
	Password    string `json:"password,omitempty"`
	Name        string `json:"name"`
	LowData     bool   `json:"lowData"`
}

type createInvitePayload struct {
	TTLMinutes int `json:"ttlMinutes"` // 0 = never expires, 5 = 5 minutes
	MaxUses    int `json:"maxUses"`    // 0 = unlimited, 1..50
}

type pingPayload struct {
	ClientTime int64 `json:"clientTime"`
}

type peerTargetPayload struct {
	PeerID string `json:"peerId"`
}

type setOptionsPayload struct {
	AutoSync        *bool `json:"autoSync"`
	AllowSyncButton *bool `json:"allowSyncButton"`
	ShowSyncStatus  *bool `json:"showSyncStatus"`
	DefaultLowData  *bool `json:"defaultLowData"`
	Locked          *bool `json:"locked"`
}

type setMediaPayload struct {
	Type    string  `json:"type"`
	URL     string  `json:"url"`
	Title   string  `json:"title"`
	StartAt float64 `json:"startAt"`
}

type playbackPayload struct {
	Action string  `json:"action"` // play | pause | seek | rate
	Time   float64 `json:"time"`
	Rate   float64 `json:"rate"`
}

type pauseAllPayload struct {
	Time float64 `json:"time"`
}

type queueAddPayload struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

type queueIDPayload struct {
	ID string `json:"id"`
}

type chatPayload struct {
	Text         string `json:"text"`
	AttachmentID string `json:"attachmentId,omitempty"`
}

type dmPayload struct {
	To           string `json:"to"`
	Text         string `json:"text"`
	AttachmentID string `json:"attachmentId,omitempty"`
}

type raiseHandPayload struct {
	Raised bool `json:"raised"`
}

type reactionPayload struct {
	Emoji string `json:"emoji"`
}

type syncStatusPayload struct {
	State string  `json:"state"`
	Drift float64 `json:"drift"`
}

type mediaStatePayload struct {
	Muted   *bool `json:"muted"`
	CamOff  *bool `json:"camOff"`
	LowData *bool `json:"lowData"`
}

type signalPayload struct {
	To      string          `json:"to"`
	Channel string          `json:"channel"` // cam | screen
	Kind    string          `json:"kind"`    // offer | answer | ice
	Data    json.RawMessage `json:"data"`
}

func nowMs() int64 {
	return time.Now().UnixMilli()
}

func encodeEnvelope(msgType string, payload any) ([]byte, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	return json.Marshal(Envelope{
		Type:    msgType,
		Payload: raw,
	})
}

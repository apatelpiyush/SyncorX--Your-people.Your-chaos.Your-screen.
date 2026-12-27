package main

import (
	"encoding/json"
	"log"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 90 * time.Second // Forgiving for backgrounded mobile tabs
	pingPeriod     = 30 * time.Second
	maxMessageSize = 64 * 1024 // 64 KB
	maxMsgPerSec   = 45
)

// Client wraps one WebSocket connection with buffered non-blocking writes.
type Client struct {
	id               string
	ip               string
	memberToken      string // stored hashed (SHA-256) to match hub/room maps
	knockInviteToken string
	hub              *Hub
	conn        *websocket.Conn
	send        chan []byte
	room        *Room
	knockRoom   *Room
	info        PeerInfo
	msgCount    int
	msgWindow   time.Time
	onClose     func()
}

func newClient(hub *Hub, conn *websocket.Conn) *Client {
	return &Client{
		id:   randomID("p"),
		hub:  hub,
		conn: conn,
		send: make(chan []byte, 64),
	}
}

func (c *Client) enqueue(data []byte) {
	select {
	case c.send <- data:
	default:
		// Drop slow client gracefully so it never stalls a room.
		log.Printf("dropping slow client %s", c.id)
		_ = c.conn.Close()
	}
}

func (c *Client) sendJSON(msgType string, payload any) {
	data, err := encodeEnvelope(msgType, payload)
	if err != nil {
		return
	}
	c.enqueue(data)
}

func (c *Client) readPump() {
	defer func() {
		c.hub.leave(c)
		if c.onClose != nil {
			c.onClose()
		}
		_ = c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			break
		}
		// Simple per-client sliding window rate limit to prevent WS message flooding.
		now := time.Now()
		if now.Sub(c.msgWindow) >= time.Second {
			c.msgWindow = now
			c.msgCount = 0
		}
		c.msgCount++
		if c.msgCount > maxMsgPerSec {
			continue
		}
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		c.dispatch(env)
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *Client) dispatch(env Envelope) {
	switch env.Type {
	case "ping":
		var req pingPayload
		_ = json.Unmarshal(env.Payload, &req)
		c.sendJSON("pong", map[string]any{
			"clientTime": req.ClientTime,
			"serverTime": nowMs(),
		})
	case "create_room":
		var req createRoomPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.createRoom(c, req)
		}
	case "join_room":
		var req joinRoomPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.joinRoom(c, req)
		}
	case "approve_knock":
		var req peerTargetPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.resolveKnock(c, req.PeerID, true)
		}
	case "deny_knock":
		var req peerTargetPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.resolveKnock(c, req.PeerID, false)
		}
	case "set_presenter":
		var req peerTargetPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.setPresenter(c, req.PeerID)
		}
	case "transfer_owner":
		var req peerTargetPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.transferOwner(c, req.PeerID)
		}
	case "kick_peer":
		var req peerTargetPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.kickPeer(c, req.PeerID)
		}
	case "create_invite":
		var req createInvitePayload
		_ = json.Unmarshal(env.Payload, &req)
		c.hub.createInviteLink(c, req)
	case "start_room":
		c.hub.startRoom(c)
	case "set_options":
		var req setOptionsPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.setOptions(c, req)
		}
	case "set_media":
		var req setMediaPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.setMedia(c, req)
		}
	case "playback":
		var req playbackPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.handlePlayback(c, req)
		}
	case "pause_all":
		var req pauseAllPayload
		_ = json.Unmarshal(env.Payload, &req)
		c.hub.pauseAll(c, req)
	case "mute_all":
		c.hub.muteAll(c)
	case "queue_add":
		var req queueAddPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.queueAdd(c, req)
		}
	case "queue_remove":
		var req queueIDPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.queueRemove(c, req.ID)
		}
	case "queue_next":
		c.hub.queuePlay(c, "", true)
	case "queue_play_item":
		var req queueIDPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.queuePlay(c, req.ID, false)
		}
	case "chat":
		var req chatPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.sendChat(c, req)
		}
	case "dm":
		var req dmPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.sendDM(c, req)
		}
	case "raise_hand":
		var req raiseHandPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.setHandRaised(c, req.Raised)
		}
	case "lower_hand":
		var req peerTargetPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.lowerHand(c, req.PeerID)
		}
	case "reaction":
		var req reactionPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.sendReaction(c, req.Emoji)
		}
	case "sync_status":
		var req syncStatusPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.updateSyncStatus(c, req)
		}
	case "media_state":
		var req mediaStatePayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.updateMediaState(c, req)
		}
	case "signal":
		var req signalPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			c.hub.relaySignal(c, req)
		}
	}
}

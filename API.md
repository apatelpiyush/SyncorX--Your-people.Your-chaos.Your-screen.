# API & WebSocket Protocol Reference

SyncorX exposes a small set of HTTP REST endpoints and a single JSON WebSocket endpoint (`/ws`). All responses use standard JSON unless serving static UI assets or uploaded files.

---

## Global Limits & Quotas

| Limit | Value |
| :--- | :--- |
| Max rooms (server-wide) | `200` |
| Max peers per room | `20` |
| Max pending knocks per room | `25` |
| Max custom invite links per room | `25` (`maxUses`: `1–50`) |
| `create_room` rate limit | `3 / min` per IP |
| `/ws` upgrade rate limit | `40 / min` per IP |
| Concurrent `/ws` sockets | `20` per IP |
| WS message rate limit | `45 msg / sec` per client |
| WS max frame size | `64 KB` |
| Password verification rate limit | `10 / min` per IP |
| Max chat/DM upload size | `10 MB` per file |
| Upload quota | `15 files / 50 MB` per room, `500 MB` global |
| Empty room auto-expiry | `30 min` (after start time for scheduled rooms) |
| Uploaded file TTL | `2 hours` (or purged immediately on room expiry) |
| Input lengths (rune-safe) | Name `28`, Room Name `48`, Password `64`, Title `120`, Chat/DM `500`, URL `1000` |
| Max schedule ahead | `30 days` |

---

## HTTP Endpoints

### `GET /api/health`
Returns server liveness and aggregate counts.
- **Auth:** None
- **Response (`200`):**
```json
{ "ok": true, "rooms": 1, "peers": 2 }
```

### `GET /api/config`
Returns WebRTC ICE servers (default Google STUN + optional env-configured TURN).
- **Auth:** None
- **Response (`200`):**
```json
{
  "iceServers": [
    { "urls": "stun:stun.l.google.com:19302" },
    { "urls": "stun:stun1.l.google.com:19302" }
  ]
}
```

### `GET /api/invite/{token}`
Public preview for an opaque invite link. Fails with `404` if invalid, expired (`ttlMinutes`), or exhausted (`maxUses`).
- **Auth:** 144-bit opaque token · Rate limit: `30 / min` per IP
- **Response (`200`):**
```json
{
  "name": "Friday Chaos",
  "ownerName": "Piyush",
  "ownerAway": false,
  "hasPassword": true,
  "scheduledFor": 0,
  "locked": false,
  "members": 2
}
```

### `GET /api/code/{code}`
Public preview for a 6-character room code. **Only active when the room uses `code_and_link`** — returns `404` for `url_only` rooms.
- **Auth:** None · Rate limit: `15 / min` per IP
- **Response (`200`):** Same safe preview object as `/api/invite/{token}`.

### `POST /api/verify-password`
Pre-validates an invite/code and room password before leaving the Lobby for Mic/Video preflight.
- **Auth:** None · Max body: `4 KB` · Rate limit: `10 / min` per IP (wrong guesses)
- **Request:**
```json
{ "inviteToken": "...", "roomId": "", "ownerToken": "", "password": "secret" }
```
- **Responses:**
  - `200`: `{ "ok": true }`
  - `401`: `{ "error": "Incorrect room password." }` or `{ "error": "This room requires a password." }`
  - `404`: `{ "error": "Invalid or expired invite link." }`
  - `405`: method not allowed
  - `429`: rate limited

### `POST /api/upload`
Streams a multipart `file` field to disk (max `10 MB`), sniffs magic bytes via `http.DetectContentType`, and strips unsafe filename characters.
- **Auth:** Header `X-Member-Token: <memberToken>` · Rate limit: `20 / min` per IP
- **Responses:**
  - `200`: `{ "id": "...", "name": "pic.png", "mimeType": "image/png", "size": 12345, "url": "/api/files/..." }`
  - `400`: missing file
  - `401`: missing/invalid member token
  - `405`: method not allowed
  - `413`: exceeds 10 MB
  - `429`: rate limited or room/global upload quota reached

### `GET /api/files/{id}`
Serves a previously uploaded file with `X-Content-Type-Options: nosniff`.
- **Disposition:** `inline` for verified `image/png`, `image/jpeg`, `image/webp`, `image/gif`; **`attachment`** for everything else (blocks HTML/SVG execution).
- **Responses:** `200` file stream, or `404` if expired/purged/unknown.

### Unknown `/api/*`
Always returns `404` `{ "error": "not_found" }` (never falls through to `index.html`).

---

## WebSocket Protocol (`GET /ws`)

Every message uses the JSON envelope:
```json
{ "type": "message_type", "payload": { } }
```

### Client → Server

| Type | Auth | Payload Summary |
| :--- | :--- | :--- |
| `ping` | Any | `{ clientTime }` |
| `create_room` | Any (`3/min/IP`) | `{ name, roomName, password?, scheduledFor, options }` (`roomId` ignored) |
| `join_room` | Any | `{ inviteToken, roomId, ownerToken, memberToken, password?, name, lowData }` |
| `create_invite` | **Owner** | `{ ttlMinutes, maxUses }` (`0` = unlimited, `ttlMinutes`: `5`, `maxUses`: `1..50`) |
| `approve_knock` / `deny_knock` | **Owner** | `{ peerId }` |
| `set_presenter` | **Owner** | `{ peerId }` (pass or reclaim stream lock) |
| `transfer_owner` | **Owner** | `{ peerId }` (permanently rotates `ownerToken`) |
| `kick_peer` | **Owner** | `{ peerId }` (invalidates target's `memberToken`) |
| `start_room` | **Owner** | `{}` (starts a scheduled room early) |
| `set_options` | **Owner** | `{ autoSync?, allowSyncButton?, showSyncStatus?, defaultLowData?, locked? }` |
| `pause_all` | **Owner** | `{ time }` |
| `mute_all` | **Owner** | `{}` |
| `lower_hand` | **Owner** | `{ peerId }` |
| `set_media` | **Presenter** | `{ type, url, title, startAt }` (`http`/`https` only for link types) |
| `playback` | **Presenter** | `{ action: "play"\|"pause"\|"seek"\|"rate", time, rate }` |
| `queue_add` / `queue_remove` / `queue_play_item` / `queue_next` | **Presenter** | Manage watch queue (max 50 items) |
| `chat` | Member | `{ text, attachmentId? }` (max 500 chars) |
| `dm` | Member | `{ to, text, attachmentId? }` (delivered strictly to sender & recipient) |
| `raise_hand` | Member | `{ raised }` |
| `reaction` | Member | `{ emoji }` (allowlisted emojis only) |
| `sync_status` | Member | `{ state, drift }` |
| `media_state` | Member | `{ muted?, camOff?, lowData? }` |
| `signal` | Member | `{ to, channel: "cam"\|"screen", kind, data }` (`screen` offer requires **Presenter**) |

### Server → Client

| Type | Description |
| :--- | :--- |
| `pong` | `{ clientTime, serverTime }` (used for RTT ping dot & sync clock offset) |
| `room_joined` | `{ selfId, memberToken, ownerToken?, room, serverTime }` |
| `room_update` | `{ room }` (`inviteToken` & `roomCode` populated **only** for owner) |
| `invite_created` | `{ inviteToken, expiresAt, maxUses }` (sent only to owner) |
| `peer_joined` / `peer_updated` / `peer_left` | Participant lifecycle updates |
| `knock_waiting` / `knock_request` / `knock_resolved` / `knock_denied` | Locked-room waiting lobby flow |
| `playback_sync` / `sync_heartbeat` | Anchor-based drift-correction playback sync |
| `room_started` | Scheduled room transitioned to live |
| `chat_message` / `dm_message` / `reaction` | Room chat, isolated 1-to-1 DMs, floating reactions |
| `mute_all` | Host requested all participants mute |
| `owner_token` | Sent on permanent ownership transfer |
| `kicked` | `{ reason }` — target removed & `memberToken` revoked |
| `signal` | Relayed WebRTC SDP/ICE message |
| `error` | `{ code, message }` (`room_not_found`, `room_full`, `server_full`, `not_presenter`, `invalid_url`, `password_required`, `wrong_password`, `rate_limited`, `invite_limit`) |

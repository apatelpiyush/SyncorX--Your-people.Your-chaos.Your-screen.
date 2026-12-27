# Architecture

SyncorX is designed to stay **fast, tiny, and cheap to host** — one compiled Go binary (~12 MB) serving a lightweight Svelte 5 SPA (~75 kB gzipped), using peer-to-peer WebRTC mesh for audio/video/screen so the server never relays heavy media.

```mermaid
flowchart LR
    subgraph Clients["Clients (Browser / PWA / Tauri 2)"]
        A["Host / Presenter"]
        B["Participant 1"]
        C["Participant N (max 20)"]
    end

    subgraph Server["Go Binary (~19 MB RSS)"]
        HTTP["HTTP API + Static UI"]
        WS["WebSocket Hub (sync.RWMutex)"]
        DISK["/tmp/syncorx-uploads (2h TTL)"]
    end

    EXT["YouTube / YT Music / Vimeo / Direct URL"]

    A <-->|"WSS /ws (Signaling, Sync, Chat, DM)"| WS
    B <-->|"WSS /ws"| WS
    C <-->|"WSS /ws"| WS
    A & B & C <-->|"HTTPS /api/* & UI"| HTTP
    HTTP --> DISK
    A <-.->|"WebRTC DTLS-SRTP (cam + screen mesh)"| B
    A <-.->|"WebRTC DTLS-SRTP"| C
    B <-.->|"WebRTC DTLS-SRTP"| C
    A & B & C -->|"Direct embed / stream"| EXT
```

---

## Components

### 1. Backend (`server/`)
- **`main.go`** — HTTP router, security headers + CSP, origin allowlist, rate limiters, `/api/config`, `/api/invite/*`, `/api/code/*`, `/api/verify-password`, disk-backed `/api/upload` & `/api/files/*`, `/ws` upgrader, static SPA fallback, and built-in self-signed `-tls` LAN HTTPS.
- **`hub.go`** — In-memory room manager with `sync.RWMutex`, 5-second sync heartbeats, 30-minute empty room expiry, strict single-presenter lock, custom `InviteLink` manager (TTL & `maxUses`), persistent `ownerToken` reservation, `memberToken` reconnect, knock-to-join lobby, DM isolation, kick revocation, and room/global upload quotas.
- **`client.go`** — Buffered non-blocking `readPump` / `writePump` goroutines (`64 KB` max frame, `45 msg/s` limit, `90s` mobile-friendly pong timeout).
- **`security.go`** — SHA-256 token hashing, salted 100k-round password hashing, constant-time compare, URL scheme validation, rune-safe text/filename sanitization, per-IP rate limiter, and concurrent WS tracker.
- **`types.go`** — Typed JSON envelopes & structs (immune to JS prototype pollution).

### 2. Frontend (`web/`)
- **Svelte 5 + Vite + TypeScript** — Plain CSS variables (zero CSS framework bloat), Black/Cream/Red dark theme + Brutalist Paper light mode, PWA (`manifest.webmanifest`, `sw.js`, `#05A` icons).
- **`src/lib/ws.ts`** — Raw WebSocket client with RTT clock-offset estimation + `VITE_SERVER_URL` / `localStorage` support for standalone apps.
- **`src/lib/rtc.ts`** — Dual-channel WebRTC (`cam` + `screen`), lazy mic/cam hardware acquisition + immediate `track.stop()` release, `maintain-resolution` + `3.5 Mbps` cap, Low-Data video pause, and voice activity detection (speaking ring + voice ducking).
- **`src/lib/media.ts`** — Parser for YouTube, YouTube Music, Vimeo, and direct video/audio URLs + clickable `mm:ss` timestamp segments.
- **`src/lib/invite.ts`** — Strict client-side invite token & 6-character code validation.

### 3. Desktop & Mobile Shell (`src-tauri/`)
- Minimal **Tauri 2** wrapper reusing `web/dist` directly (Linux `.AppImage`/`.deb`, Windows `.exe`/`.msi`, Android `.apk` via `.github/workflows/build-apps.yml`).

---

## Databases & Storage (What, For What & Why)

SyncorX intentionally uses **no SQL or NoSQL database**:

| Layer | Storage | Stored Data | Why |
| :--- | :--- | :--- | :--- |
| Backend RAM | Go maps (`sync.RWMutex`) | Active rooms, peers, sync anchors, hashed tokens, password hashes, invite TTL/`maxUses` | Microsecond latency, zero DB overhead, immune to SQL injection |
| Backend Temp Disk | `/tmp/syncorx-uploads` | Uploaded files (10 MB max, 2h TTL, 500 MB global cap) | Keeps binary uploads out of RAM |
| Browser `localStorage` | Client device | Name, theme, `ownerToken`, upcoming schedules, custom server URL | Zero-account persistence & owner reclaim |
| Browser `sessionStorage` | Per browser tab | Private `memberToken` | Survives refresh & mobile Desktop-site toggle without leaking `inviteToken` |

---

## Scaling & WebRTC Mesh vs. SFU

Measured locally (`server/load_test.go` + HTTP stress):
- **Signaling server:** `~2.3 KB` heap per peer (`+2.29 MB` for **1,000 peers / 50 rooms**), **`18.98 MB` total RSS** after 5,000 HTTP requests (`1,186–2,093 req/s` on loopback, `0` errors).
- **Real-world media bottleneck:** WebRTC **mesh** requires every user's browser to upload `N − 1` streams directly.
  - **6–10 people** with cameras ON: smooth on typical home Wi-Fi.
  - **10–20 people** (`maxPeersPerRoom = 20`): best with Low-Data / Audio-Only / YouTube watch parties.
  - **Local video/screen stream:** best with **5–8 viewers** depending on the presenter's upload speed.
- Adding an **SFU** (e.g., LiveKit) is intentionally deferred to keep SyncorX free/tiny to host — only consider it if regular meetings exceed **15+ simultaneous cameras**.

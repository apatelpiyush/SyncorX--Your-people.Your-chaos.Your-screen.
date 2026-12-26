<p align="center">
  <img src="web/public/icon.svg" width="96" height="96" alt="SyncorX Logo" />
</p>

<h1 align="center">SyncorX</h1>

<p align="center"><em>Your people. Your chaos. Your screen.</em></p>

This project proposes a lightweight, cross-platform video conferencing and synchronized watch-party app built for minimal RAM and CPU usage. It enforces a host-controlled single-presenter lock so only one authorized user can stream at a time, either from their local device or by pasting and dragging video links like YouTube into a shared embedded frame alongside participant tiles. Before or during a session, hosts can toggle auto-sync, a one-click Sync-to-Host button, per-user sync status badges, and an audio-only low-data mode to keep weak connections smooth. Additional features include a watch queue, voice ducking, timestamped chat with light reactions, pause-for-all, mute-all, room locking with knock-to-join, and cinema mode. Built with Svelte 5 and Tauri 2 for Linux, Windows, Android, and browsers, paired with a fast, low-memory Go WebSocket backend and WebRTC, the app delivers efficient real-time streaming everywhere.

## Architecture

- **`server/`** — Go (`1.27`) + raw WebSockets (`github.com/gorilla/websocket` v1.5.3), compiled to a single ~11–12 MB binary serving `/ws`, `/api/*`, and `web/dist`. Uses in-memory ephemeral room state with 30-minute auto-expiry, RTT-compensated sync heartbeats, single-presenter lock enforcement, persistent owner & per-tab member tokens, knock-to-join lobby, disk-backed 10 MB chat/DM uploads (`/tmp/syncorx-uploads`), dual-channel WebRTC signaling (`cam` + `screen`), and optional built-in self-signed HTTPS (`-tls`) for LAN mobile testing.
- **`web/`** — Svelte 5 + Vite + TypeScript frontend (~72 kB gzipped production bundle, zero runtime CSS framework bloat), custom sharp rectangular Black/Cream/Red dark theme + Brutalist Paper light mode, PWA-installable (`manifest.webmanifest`, `sw.js`, `#05A Bold Chevron Sync` icons), lazy-loaded YouTube IFrame / YouTube Music / Vimeo / direct video & audio players, offscreen `<canvas>` + Web Audio API local media capture, WebRTC mesh with lazy mic/cam hardware release, voice activity detection & voice ducking, and a Tauri 2-ready build target (Linux, Windows, Android).
- **Deploy Pack** — `Dockerfile`, `Caddyfile`, `.env.example`, and env-configurable TURN via `GET /api/config`.

## Features Included

### Core Conferencing & Stage Sync
- **Strict Single-Presenter Stream Lock** — Only the current presenter can load media, control playback, edit the queue, or share a screen/file. Even the owner must click **Reclaim** before overriding a delegated presenter.
- **Multi-Source Stage** — Screen/tab share (auto-hidden on browsers without `getDisplayMedia`, such as phones), local video & music files (`video/*, audio/*` via offscreen `<canvas>` + Web Audio API), or paste / drag-and-drop **YouTube**, **YouTube Music**, **Vimeo**, and direct video/audio links (`.mp4`, `.webm`, `.mp3`, `.wav`, `.m4a`, `.aac`, `.ogg`, `.opus`, `.flac`).
- **Pre-Room Defaults & Weak-Net Controls** — **Auto-Sync**, **Sync-to-Host** button, per-user **Sync Status Pills** (`Synced`, `Xs behind`, `Buffering`, `Live`), **Low-Data / Audio-Only Mode**, and **Lock Room (Knock-to-Join)**.
- **L-Shaped Dynamic Video Grid** — Large tiles for 1–2 members, medium bottom row for 3–4, and 5+ wrapping left→right across the bottom then bottom→top up the right edge; mobile-friendly `4:3` tiles.
- **Minimal Pre-Enter Mic & Video Gate** — Shows only Mic & Video ON/OFF before entering; hardware is lazily acquired only when turned ON and immediately stopped (`track.stop()`) when turned OFF so camera/mic indicator lights turn off cleanly.
- **Cinema / Fullscreen Mode** — Hides navigation/URL/side chrome, keeps user video cards visible, and provides floating Mic/Video controls in the bottom-right corner.
- **Live Ping / Connection Quality Dot** — Topbar RTT indicator powered by WebSocket `ping`/`pong` (green `<120ms`, yellow `120–300ms`, red `>=300ms`).

### Privacy, Ownership & Scheduling
- **Opaque Invite Links & Invite Modes** — Choose **Privacy URL only** (default; hides room codes and blocks code joins) or **Code + Link**. Invite tokens and room codes are sent only to the room owner; non-owners' URLs are stripped automatically.
- **Persistent Host Ownership** — Accidental owner disconnects reserve ownership (`ownerAway: true`) and let the returning owner bypass locks and reclaim automatically (**"Enter again"**). Ownership transfers permanently only via explicit owner action (rotating `ownerToken`).
- **Private Per-Tab Reconnect Token (`memberToken`)** — Lets mobile background switches, refreshes, and "Desktop site" toggles reconnect smoothly without exposing `inviteToken`.
- **Host Kick / Remove User** — Owner can remove any participant; invalidates their `memberToken` so reload cannot bypass the kick.
- **Room Scheduling & Calendar Reminders** — Schedule rooms for later with a countdown screen, **Upcoming Schedules** list with one-click Join/Open, `.ics` download (with 10-minute reminder alarm), and **Google Calendar** link (invite link included only for the owner).
- **30-Minute Auto-Expiry** — Empty rooms (or scheduled rooms 30 minutes past start time) are purged completely along with invite links, room codes, knocks, and uploaded files.

### Chat, Controls & Polish
- **Group Chat & Private 1-to-1 DMs** — Timestamped messages with clickable `mm:ss` jump links, **10 MB file/image uploads** (inline previews + download cards), People search box, and unread red indicator dots on Chat, People, DM back button, and sender rows.
- **Raise Hand** — Toggle button placed right on your own video tile near the mic, with a badge visible to others and host **Lower** action.
- **Watch Queue, Voice Ducking & Reactions** — Auto-advancing watch queue, automatic volume ducking while someone speaks, CSS-only floating emoji reactions, **Pause for Everyone**, **Mute All**, and leave confirmation modal.
- **Searchable Built-In Guide** — Lobby **Guide** modal with category filters and search explaining features and how to reach them.
- **Themes, Skeletons & PWA** — Default **Black / Cream / Signal Red** dark theme + **Brutalist Paper** light toggle, lightweight CSS shimmer skeletons, **Download** install button, and custom **#05A Bold Chevron Sync** icons (`icon.svg`, `icon-192.png`, `icon-512.png`).

## Quick Start

### Prerequisites

- **Go** `1.27+` ([go.dev/dl](https://go.dev/dl/))
- **Node.js** `20+` & `npm` ([nodejs.org](https://nodejs.org/))
- **Git** *(optional: Docker if running via container)*

### 0. Clone the Repository

> **Note:** The repository name ends with a trailing `.` — keep it when cloning.

```bash
# HTTPS
git clone https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen. SyncorX
cd SyncorX

# Or SSH
git clone git@github.com:apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen. SyncorX
cd SyncorX
```

### 1. Run in Dev Mode (Hot Reload)

Terminal 1 — Go backend (`:8080`):
```bash
cd server
go mod download
go run .
```

Terminal 2 — Svelte 5 frontend (`:5173`, proxied to `:8080`):
```bash
cd web
npm install
npm run dev
```

Open **`http://localhost:5173`**.

### 2. Build & Run as a Single Binary (Production HTTP)

```bash
# Build frontend into web/dist
cd web
npm install
npm run build

# Build Go server binary
cd ../server
go build -o syncorx-server .

# Start from repo root (auto-serves web/dist + /ws + /api/*)
cd ..
./server/syncorx-server -addr :8080
```

Open **`http://localhost:8080`**.

### 3. Test on Phones over Local Wi-Fi (Built-in HTTPS)

Mobile browsers require **HTTPS** for camera, microphone, clipboard, and PWA install on non-localhost LAN IPs. Start SyncorX with `-tls` to auto-generate an in-memory self-signed certificate covering your PC's LAN IPs:

```bash
./server/syncorx-server -addr :8443 -tls
```

Find your PC's local IP (`hostname -I` on Linux, `ipconfig` on Windows), then open **`https://<YOUR-PC-LAN-IP>:8443`** on your phone (include **`https://`** explicitly) and accept the self-signed certificate warning once for local testing.

### 4. Run with Docker

```bash
cp .env.example .env
# Edit .env if you want to add TURN credentials or change the port

docker build -t syncorx .
docker run -d -p 8080:8080 --env-file .env --name syncorx syncorx
```

## Configuration

See [`.env.example`](.env.example) for a full template.

| Flag | Env Var | Default | Description |
| :--- | :--- | :--- | :--- |
| `-addr` | `SYNCORX_ADDR` | `:8080` | HTTP/HTTPS listen address |
| `-static` | `SYNCORX_STATIC` | auto (`web/dist`) | Static frontend build directory |
| `-tls` | `SYNCORX_TLS` | `false` (`0`) | Set `-tls` or `SYNCORX_TLS=1` for built-in self-signed HTTPS (LAN testing) |
| — | `SYNCORX_TURN_URL` | *(unset)* | Optional TURN server URL (e.g. `turn:turn.example.com:3478`) |
| — | `SYNCORX_TURN_USER` | *(unset)* | Optional TURN username |
| — | `SYNCORX_TURN_PASS` | *(unset)* | Optional TURN credential |

### HTTP & WebSocket Endpoints

| Endpoint | Description |
| :--- | :--- |
| `GET /ws` | WebSocket signaling, room state, sync, chat, DMs, reactions, kick, raise hand |
| `GET /api/health` | Basic server room/client health stats |
| `GET /api/config` | WebRTC ICE servers (default Google STUN + optional env TURN) |
| `GET /api/invite/{token}` | Public invite preview (`name`, `ownerName`, `scheduledFor`, `locked`, etc.) |
| `GET /api/code/{code}` | Code lookup preview (only enabled when room uses `code_and_link`) |
| `POST /api/upload` | 10 MB max chat/DM attachment upload (requires `X-Member-Token`) |
| `GET /api/files/{id}` | Serves uploaded attachments with `X-Content-Type-Options: nosniff` |

## Testing & Verification

```bash
# Backend unit tests & vet
cd server
go test -v ./...
go vet ./...

# Frontend production build
cd ../web
npm run build
```

## Production Deployment

The repository includes a ready-to-use deploy pack:

- **`Dockerfile`** — Multi-stage build (Node 22 Alpine → Go 1.27 Alpine → minimal Alpine 3.21 runtime image).
- **`Caddyfile`** — Automatic Let's Encrypt HTTPS + WebSocket reverse proxy to `127.0.0.1:8080`.
- **`.env.example`** — Template for port, static dir, TLS, and optional TURN credentials (recommended for reliable WebRTC across strict Wi-Fi / 4G / 5G NATs).

```bash
docker build -t syncorx .
docker run -d -p 8080:8080 --env-file .env --name syncorx syncorx
```

## Next Steps

- End-to-end multi-device testing (PC + Android/iOS)
- Public deployment on a free-tier host with real HTTPS domain (and optional TURN)
- Tauri 2 native wrappers for Linux, Windows, and Android (on Ubuntu 24.04, install WebKitGTK libs once: `sudo apt install libwebkit2gtk-4.1-dev build-essential curl wget file libxdo-dev libssl-dev libayatana-appindicator3-dev librsvg2-dev`)

## License

Copyright (c) 2026 **Piyush Patel (`apatelpiyush`)**. All rights reserved.

SyncorX is licensed for **personal, educational, and non-commercial use only** in its unmodified form. Modifying, redistributing, creating derivative works, or commercial use requires prior written permission. See [`LICENSE`](LICENSE) for full terms.

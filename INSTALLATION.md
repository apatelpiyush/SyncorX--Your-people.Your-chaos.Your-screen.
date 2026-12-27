# Installation Guide

This guide covers every way to run or install **SyncorX** — locally for development, on your home Wi-Fi with phones, via Docker, as a PWA, or as standalone **Linux, Windows, and Android** apps.

---

## Prerequisites

For running/building from source:
- **Go `1.27+`** — [go.dev/dl](https://go.dev/dl/)
- **Node.js `20+` & npm** — [nodejs.org](https://nodejs.org/)
- **Git**
- *(Optional)* **Docker** — if running in a container

---

## 1. Clone the Repository

> **Important:** The GitHub repository name ends with a trailing period (`.`). Keep it when cloning.

```bash
# HTTPS
git clone https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen. SyncorX
cd SyncorX

# Or SSH
git clone git@github.com:apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen. SyncorX
cd SyncorX
```

---

## 2. Run in Development Mode (Hot Reload)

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

---

## 3. Build & Run as a Single Binary (HTTP)

```bash
# Build frontend static bundle into web/dist
cd web
npm ci
npm run build

# Build compiled Go binary (~12 MB)
cd ../server
go build -o syncorx-server .

# Start from repo root (automatically detects & serves web/dist)
cd ..
./server/syncorx-server -addr :8080
```

Open **`http://localhost:8080`**.

---

## 4. Test on Phones over Local Wi-Fi (Built-in HTTPS)

Mobile browsers **block** camera, microphone, clipboard copy, and native PWA install on plain `http://` LAN IPs. Use `-tls` to auto-generate an in-memory self-signed ECDSA certificate covering your PC's LAN IPs:

```bash
./server/syncorx-server -addr :8443 -tls
```

Find your PC's local IP:
- **Linux:** `hostname -I`
- **Windows:** `ipconfig` (IPv4 Address)

Open **`https://<YOUR-PC-LAN-IP>:8443`** on your phone (include **`https://`** explicitly) and accept the self-signed certificate warning once for local testing.

---

## 5. Run with Docker

```bash
cp .env.example .env
# Edit .env to configure port, allowed origins, or optional TURN credentials

docker build -t syncorx .
docker run -d -p 8080:8080 --env-file .env --name syncorx syncorx
```

---

## 6. Install as a Web App (PWA)

When served over **`https://`** (or `http://localhost`):
- **Desktop / Android Chrome & Brave:** Click **Download** in the top bar (or the browser address bar's **Install** icon).
- **iPhone / iPad Safari:** Tap **Share** → **Add to Home Screen**.

---

## 7. Standalone Desktop & Android Apps (Tauri 2)

SyncorX includes a **Tauri 2** wrapper (`src-tauri/`) and a free cloud build workflow (`.github/workflows/build-apps.yml`) that produces:
- **Linux:** `.AppImage` & `.deb`
- **Windows:** `.exe` (NSIS) & `.msi`
- **Android:** arm64 `.apk` (debug-signed for direct testing)

### Option A — Cloud Build via GitHub Actions *(Recommended)*
1. Push the repository to GitHub.
2. Open **Actions** → **Build SyncorX Apps (Linux, Windows, Android)** → **Run workflow**.
3. *(Optional)* Enter your deployed HTTPS server URL (`https://syncorx.example.com`). You can also leave it blank and configure it anytime via the **Settings gear** icon in the app's Lobby.
4. Download the finished installers from the workflow **Artifacts** section.

### Option B — Local Build (Linux)
Install WebKitGTK system libraries once on Ubuntu/Debian:
```bash
sudo apt install libwebkit2gtk-4.1-dev libappindicator3-dev librsvg2-dev patchelf build-essential curl wget file libxdo-dev libssl-dev
```
Then build from repo root (set `CARGO_TARGET_DIR` if `/` is low on disk space):
```bash
cd web && npm ci && VITE_SERVER_URL=https://your-server.example.com npm run build && cd ..
npx @tauri-apps/cli@2 icon web/public/icon-512.png
npx @tauri-apps/cli@2 build --no-sign
```

---

## 8. Running the Automated Test Suites

```bash
# Go unit, security, expiry, load & race detector tests
cd server
go test -race -v ./...
go vet ./...

# Go native fuzzing (optional)
go test -fuzz=FuzzSanitizeFilename -fuzztime=5s .

# Frontend unit tests (Node 20+)
cd ..
node --test scripts/test-media.test.mjs scripts/test-invite.test.mjs

# Full integration, security, password/invite & local resilience suites
node scripts/test-e2e.mjs
node scripts/test-security.mjs
node scripts/test-invites-password.mjs
node scripts/test-resilience.mjs
```

---

## Environment Variables & Flags

See [`.env.example`](.env.example).

| Flag | Env Var | Default | Description |
| :--- | :--- | :--- | :--- |
| `-addr` | `SYNCORX_ADDR` | `:8080` | HTTP/HTTPS listen address |
| `-static` | `SYNCORX_STATIC` | auto (`web/dist`) | Static UI directory |
| `-tls` | `SYNCORX_TLS` | `0` | Set `-tls` or `1` for self-signed LAN HTTPS |
| — | `SYNCORX_TURN_URL` | *(unset)* | Optional TURN server URL |
| — | `SYNCORX_TURN_USER` | *(unset)* | Optional TURN username |
| — | `SYNCORX_TURN_PASS` | *(unset)* | Optional TURN credential |
| — | `SYNCORX_ALLOWED_ORIGINS` | *(same-origin)* | Comma-separated allowed CORS / WS origins |
| — | `SYNCORX_TRUST_PROXY` | `0` | Set `1` **only** behind a trusted reverse proxy (Caddy/Render/Fly) |

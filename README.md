<p align="center">
  <img src="web/public/icon.svg" width="96" height="96" alt="SyncorX Logo" />
</p>

<h1 align="center">SyncorX</h1>

<p align="center"><em>Your people. Your chaos. Your screen.</em></p>

<p align="center">
  <a href="https://syncorx.onrender.com"><strong>Live Web App</strong></a> ·
  <a href="https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen./releases/latest"><strong>Download v1.1.0</strong></a> ·
  <a href="INSTALLATION.md">Installation</a> ·
  <a href="API.md">API & Protocol</a> ·
  <a href="ARCHITECTURE.md">Architecture</a> ·
  <a href="SECURITY.md">Security</a>
</p>

This project proposes a lightweight, cross-platform video conferencing and synchronized watch-party app built for minimal RAM and CPU usage. It enforces a host-controlled single-presenter lock so only one authorized user can stream at a time, either from their local device or by pasting and dragging video links like YouTube into a shared embedded frame alongside participant tiles. Before or during a session, hosts can toggle auto-sync, a one-click Sync-to-Host button, per-user sync status badges, and an audio-only low-data mode to keep weak connections smooth. Additional features include a watch queue, voice ducking, timestamped chat with light reactions, pause-for-all, mute-all, room locking with knock-to-join, and cinema mode. Built with Svelte 5 and Tauri 2 for Linux, Windows, Android, and browsers, paired with a fast, low-memory Go WebSocket backend and WebRTC, the app delivers efficient real-time streaming everywhere.

## Live App & Downloads (`v1.1.0`)

🌐 **Web App (instant, no install):** **[https://syncorx.onrender.com](https://syncorx.onrender.com)**  
📦 **Latest Release:** **[SyncorX v1.1.0](https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen./releases/latest)**

| Platform | Download | Notes |
| :--- | :--- | :--- |
| **Web / PWA** | [Open SyncorX](https://syncorx.onrender.com) | Works in any modern browser; installable as a PWA |
| **Linux** | [`SyncorX_0.1.0_amd64.AppImage`](https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen./releases/download/v1.1.0/SyncorX_0.1.0_amd64.AppImage) (~78 MB) · [`SyncorX_0.1.0_amd64.deb`](https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen./releases/download/v1.1.0/SyncorX_0.1.0_amd64.deb) (~3.0 MB) | Run `chmod +x SyncorX_*.AppImage` or `sudo apt install ./SyncorX_*.deb` |
| **Windows** | [`SyncorX_0.1.0_x64-setup.exe`](https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen./releases/download/v1.1.0/SyncorX_0.1.0_x64-setup.exe) (~1.9 MB) · [`SyncorX_0.1.0_x64_en-US.msi`](https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen./releases/download/v1.1.0/SyncorX_0.1.0_x64_en-US.msi) (~2.8 MB) | Unsigned build — if SmartScreen appears, click **More info → Run anyway** |
| **Android** | [`SyncorX_0.1.0.apk`](https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen./releases/download/v1.1.0/SyncorX_0.1.0.apk) (~118 MB, arm64) | Enable **Install unknown apps** once when installing |

> **Server connection:** Desktop & Android apps connect to `https://syncorx.onrender.com` by default — you can switch to your own self-hosted server anytime via the **Settings (⚙️)** icon on the home screen.  
> **Note:** The live server runs on Render's free tier, so it sleeps after 15 minutes of inactivity and may take **1–2 minutes** to wake up on the first visit.

## Documentation

| Doc | Contents |
| :--- | :--- |
| **[INSTALLATION.md](INSTALLATION.md)** | Prerequisites, `git clone`, Dev mode, single binary, LAN HTTPS (`-tls`), Docker, PWA & Tauri 2 builds |
| **[API.md](API.md)** | Complete HTTP REST & WebSocket protocol reference, auth, rate limits, quotas & error codes |
| **[ARCHITECTURE.md](ARCHITECTURE.md)** | System diagram, zero-DB storage design, benchmarks & WebRTC mesh vs. SFU tradeoffs |
| **[SECURITY.md](SECURITY.md)** | Security policy, hardening controls, fuzz/OWASP/resilience test summary & known limitations |

## Highlights

- **Strict Single-Presenter Lock** — Only one authorized presenter controls media, queue, and screen/file sharing at a time (even the owner must click **Reclaim** to override).
- **Multi-Source Synced Stage** — Screen/tab share, local video & music files (`<canvas>` + Web Audio API), **YouTube**, **YouTube Music**, **Vimeo**, and direct video/audio URLs.
- **Privacy & Ownership** — Default **`Privacy URL only`** mode, owner-only sharing, **5-minute** & **Max-N-user** expiring links, optional **room passwords** (salted SHA-256), persistent `ownerToken`, per-tab `memberToken` reconnect, **Kick / Remove User**, and **30-minute auto-expiry**.
- **Conferencing & Polish** — L-shaped dynamic video grid, minimal Mic/Video pre-enter gate with immediate LED release, Cinema mode, room scheduling (`.ics` + Google Calendar), 1-to-1 DMs + 10 MB uploads, Raise Hand, Watch Queue, Voice Ducking, live ping dot, searchable Guide, Dark/Light themes, and PWA + `#05A` branding.
- **Cross-Platform Ready** — Browser/PWA out of the box plus **Tauri 2** (`src-tauri/`) with a free **GitHub Actions** cloud workflow building **Linux (`.AppImage`/`.deb`)**, **Windows (`.exe`/`.msi`)**, and **Android (`.apk`)**.

## Capacity & Performance Notice

> **Important (Peer-to-Peer WebRTC Mesh):** SyncorX intentionally uses direct peer-to-peer WebRTC mesh (no heavy video SFU server) so it stays tiny and free to host.
> - **Hard room cap:** **`20` users per room** (`maxPeersPerRoom = 20`) and **`200` rooms** server-wide.
> - **Cameras ON (full video mesh):** Smooth for roughly **6–10 people per room** (limited by each user's upload speed & device CPU, not the Go server).
> - **Low-Data / Audio-Only / YouTube Watch Parties:** Smooth up to the full **20 users per room**.
> - **Local video / screen streaming:** Best with **5–8 viewers** over typical home Wi-Fi (YouTube / YT Music / Vimeo have no presenter upload limit).
> - **Measured backend footprint (localhost):** **`~19 MB` total RSS** after 5,000 HTTP requests (`1,186–2,093 req/s`, `0` errors) and **`~2.3 KB` heap/peer** (`+2.29 MB` for 1,000 peers across 50 rooms).

## Quick Start

> **Note:** The repository name ends with a trailing period (`.`) — keep it when cloning.

```bash
git clone https://github.com/apatelpiyush/SyncorX--Your-people.Your-chaos.Your-screen. SyncorX
cd SyncorX

# Dev mode (two terminals)
cd server && go run .        # Go backend on :8080
cd web && npm install && npm run dev   # Svelte 5 UI on :5173

# Or build & test on phones over LAN Wi-Fi (built-in HTTPS)
cd web && npm run build
cd ../server && go build -o syncorx-server .
cd .. && ./server/syncorx-server -addr :8443 -tls
```

For full instructions (Docker, PWA, Tauri 2 PC/Android apps, and test suites), see **[INSTALLATION.md](INSTALLATION.md)**.

## Support

Made with love by **Piyush A Patel**. SyncorX is completely free for personal use — if it helped out, feel free to buy me a coffee:

- **UPI ID:** `apatelpiyush-2@oksbi` *(also available inside the app via the **Coffee** button next to **Guide** with QR code, Copy, and Pay buttons)*
- **GitHub:** [github.com/apatelpiyush](https://github.com/apatelpiyush) · **Email:** `apatelpiyush@gmail.com`

## License

Copyright (c) 2026 **Piyush Patel (`apatelpiyush`)**. All rights reserved.

SyncorX is licensed for **personal, educational, and non-commercial use only** in its unmodified form. Modifying, redistributing, creating derivative works, or commercial use requires prior written permission. See [`LICENSE`](LICENSE) for full terms.

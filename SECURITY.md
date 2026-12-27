# Security Policy

## Reporting a Vulnerability

If you discover a security issue in **SyncorX**, please **do not** open a public issue with exploit details. Contact the repository maintainer (**`@apatelpiyush`**) directly through GitHub private security advisories or email listed on the profile with reproduction steps and impact.

---

## Security Architecture

SyncorX is built around a small attack surface, ephemeral state, and defense in depth:

- **No SQL / NoSQL Database** — Eliminates SQL injection entirely. Room state exists only in memory and expires 30 minutes after going empty.
- **Encrypted Media & Transport** — Production runs over HTTPS/WSS (and LAN testing uses built-in `-tls`). Audio, video, and screen streams are **end-to-end encrypted via WebRTC DTLS-SRTP**.
- **Opaque Tokens & Hashing** —
  - `ownerToken` (`192-bit` CSPRNG) and `memberToken` (`144-bit` CSPRNG) are stored on the server only as **SHA-256 hashes**, compared via `subtle.ConstantTimeCompare`.
  - Optional **room passwords** are hashed with a unique 16-byte random salt and **100,000 iterations of SHA-256**.
  - Default invite mode is **`Privacy URL only`** (`url_only`), hiding room codes and blocking code joins. Guests never receive `inviteToken` or `roomCode`, and `?i=` is stripped from their address bar on join.
  - Owners can generate **5-minute** or **Max-N-user** expiring invite links (wrong passwords and denied knocks never consume a user slot).
- **Strict Authorization** —
  - Host actions (`kick_peer`, `transfer_owner`, `set_options`, `set_presenter`, `approve_knock`, `pause_all`, `mute_all`, `lower_hand`, `create_invite`, `start_room`) require the verified active owner.
  - Media/queue/screen-offer actions strictly enforce `presenterID == client.id` (even the owner is blocked while delegated).
  - Private 1-to-1 DMs are routed strictly to sender and recipient.
  - Uploaded attachments are isolated per room (`up.roomID == room.id`).
- **Browser & Upload Hardening** —
  - Security headers: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Permissions-Policy`, and a YouTube/Vimeo-safe **`Content-Security-Policy`** (`frame-ancestors 'none'`, `object-src 'none'`, `base-uri 'self'`).
  - Restrictive CORS & WebSocket `CheckOrigin` (same-origin by default, configurable via `SYNCORX_ALLOWED_ORIGINS`).
  - Uploads enforce `10 MB` max size, `15 files / 50 MB` per room, **`500 MB` global disk cap**, magic-byte MIME sniffing (`http.DetectContentType`), filename sanitization (strips `/`, `\`, `"`, `;`, CRLF, control chars), and forced `Content-Disposition: attachment` for non-image files.
  - Strict `http://`/`https://` URL validation on both frontend and backend.
  - Rune-safe length caps & control-char stripping on names (`28`), room names (`48`), titles (`120`), and chat/DMs (`500`).
- **Abuse & DoS Limits** — Per-IP rate limiting on `create_room` (`3/min`), `/ws` upgrades (`40/min`), concurrent WS sockets (`20/IP`), WS messages (`45/s/client`), `/api/code/*` (`15/min`), `/api/invite/*` (`30/min`), `/api/verify-password` (`10/min`), and `/api/upload` (`20/min`), plus `maxRooms=200` and `maxPeersPerRoom=20`.

---

## Automated Security & Resilience Testing

Before release, SyncorX passed:
- **73+ automated checks** across Go unit/race tests (`go test -race -v ./...`), frontend unit tests, HTTP/WS E2E, OWASP/common attack checks, and password/expiring-invite E2E (**0 data races**).
- **`736,181` mutated Go fuzz inputs** across 5 fuzz targets (`FuzzSanitizeText`, `FuzzSanitizeFilename`, `FuzzIsSafeMediaURL`, `FuzzNormalizeRoomCode`, `FuzzEnvelopeDispatch`) — fixed one real edge case where `filepath.Base("/")` returned `"/"`.
- **Local DDoS / Chaos / Recovery suite** (`scripts/test-resilience.mjs`): verified `429` throttling under HTTP/WS floods, `0` leaked peers under abrupt churn, aborted upload safety, and **`74 ms` `SIGKILL` recovery**.

---

## Known Limitations (Design Tradeoffs)

- **No antivirus/malware scanner** on uploaded files (would require ~1–1.5 GB RAM for ClamAV or paid APIs). Safety relies on `nosniff`, forced download, `10 MB` cap, and 2-hour expiry.
- **No end-to-end encryption for room chat/DMs** (protected in transit by TLS/WSS; server routes messages in RAM without persistent storage).
- **Forwardable capability URLs:** Standard invite links can be forwarded prior to joining unless **Lock Room (Knock-to-Join)**, a **room password**, a **5-min link**, or a **Max-N-user link** is used.
- **Volumetric internet DDoS** should be handled at the edge (e.g., Cloudflare proxy / WAF).

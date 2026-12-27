import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { resolve } from 'node:path';

const ROOT = resolve(import.meta.dirname, '..');
const BIN = resolve(ROOT, 'server/syncorx-server');
const PORT = 18120;
const BASE = `http://127.0.0.1:${PORT}`;
const WS_URL = `ws://127.0.0.1:${PORT}/ws`;

let passed = 0;
function ok(name) {
  passed++;
  console.log(`  PASS  ${name}`);
}

async function waitFor(url, ms = 5000) {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    try {
      const r = await fetch(url);
      if (r.ok) return r;
    } catch {}
    await new Promise((r) => setTimeout(r, 80));
  }
  throw new Error(`timeout waiting for ${url}`);
}

function connectWs(url = WS_URL) {
  return new Promise((resolveConn, reject) => {
    const ws = new WebSocket(url);
    const msgs = [];
    const waiters = [];
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data);
      const idx = waiters.findIndex((w) => w.pred(m));
      if (idx >= 0) {
        const [w] = waiters.splice(idx, 1);
        w.res(m);
      } else {
        msgs.push(m);
      }
    };
    ws.onopen = () =>
      resolveConn({
        ws,
        msgs,
        send: (type, payload) => ws.send(JSON.stringify({ type, payload })),
        raw: (str) => ws.send(str),
        next: (pred, label = 'msg', timeout = 3000) =>
          new Promise((res, rej) => {
            const i = msgs.findIndex(pred);
            if (i >= 0) return res(msgs.splice(i, 1)[0]);
            const t = setTimeout(
              () => rej(new Error(`ws timeout for ${label}; seen=${JSON.stringify(msgs.map((x) => x.type))}`)),
              timeout
            );
            waiters.push({
              pred,
              res: (m) => {
                clearTimeout(t);
                res(m);
              },
            });
          }),
        expectNone: async (pred, waitMs = 150, label = 'unexpected msg') => {
          if (msgs.find(pred)) throw new Error(`${label}`);
          await new Promise((r) => setTimeout(r, waitMs));
          if (msgs.find(pred)) throw new Error(`${label}`);
        },
        close: () => ws.close(),
      });
    ws.onerror = reject;
  });
}

async function runSecurityTests() {
  const srv = spawn(BIN, ['-addr', `127.0.0.1:${PORT}`], { cwd: ROOT, stdio: 'ignore' });
  const conns = [];
  const track = (c) => {
    conns.push(c);
    return c;
  };

  try {
    await waitFor(`${BASE}/api/health`);
    console.log('\n[Security Audit Verification Suite — OWASP & Common Attacks]');

    // 1. Security Headers + Unknown /api/* returns 404 JSON
    const rootRes = await fetch(`${BASE}/`);
    assert.equal(rootRes.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(rootRes.headers.get('x-frame-options'), 'DENY');
    assert.equal(rootRes.headers.get('referrer-policy'), 'no-referrer');
    assert.ok(rootRes.headers.get('permissions-policy')?.includes('camera=(self)'));
    const csp = rootRes.headers.get('content-security-policy') || '';
    assert.ok(csp.includes("frame-ancestors 'none'") && csp.includes("object-src 'none'"));
    assert.ok(csp.includes('https://www.youtube.com') && csp.includes('https://player.vimeo.com'));
    ok('Baseline security headers & YouTube/Vimeo-safe CSP present');

    const api404 = await fetch(`${BASE}/api/does-not-exist`);
    assert.equal(api404.status, 404);
    assert.ok(api404.headers.get('content-type')?.includes('application/json'));
    ok('Unknown /api/* returns 404 JSON (not index.html)');

    // 2. CORS / Cross-Origin preflight rejection
    const evilOpt = await fetch(`${BASE}/api/health`, {
      method: 'OPTIONS',
      headers: { Origin: 'https://evil.example' },
    });
    assert.equal(evilOpt.status, 403);
    assert.equal(evilOpt.headers.get('access-control-allow-origin'), null);
    const evilGet = await fetch(`${BASE}/api/health`, {
      headers: { Origin: 'https://evil.example' },
    });
    assert.equal(evilGet.headers.get('access-control-allow-origin'), null);
    ok('Cross-origin requests from untrusted origins denied (CORS)');

    // 3. Past & far-future schedule dates rejected cleanly
    const owner = track(await connectWs());
    owner.send('create_room', {
      name: '🔥'.repeat(80) + '\r\n\x00Admin',
      roomName: 'M'.repeat(120) + '\x00\nRoom',
      roomId: '111111',
      scheduledFor: Date.now() - 86_400_000, // 1 day in the past
    });
    const jPast = await owner.next((m) => m.type === 'room_joined', 'past schedule');
    assert.equal(jPast.payload.room.scheduledFor, 0);
    assert.equal([...jPast.payload.room.ownerName].length, 28);
    assert.equal([...jPast.payload.room.name].length, 48);
    ok('Past schedule rejected -> live now; name (28) & roomName (48) capped rune-safely');

    const farOwner = track(await connectWs());
    farOwner.send('create_room', {
      name: "Robert'); DROP TABLE rooms;--",
      roomName: '<script>alert(1)</script>',
      scheduledFor: Date.now() + 365 * 24 * 60 * 60 * 1000, // 1 year > 30-day cap
    });
    const jFar = await farOwner.next((m) => m.type === 'room_joined', 'far schedule');
    assert.equal(jFar.payload.room.scheduledFor, 0);
    assert.equal(jFar.payload.room.ownerName, "Robert'); DROP TABLE rooms;-");
    assert.equal(jFar.payload.room.name, '<script>alert(1)</script>');
    ok('Far-future schedule (>30 days) rejected; SQLi & XSS strings stored inertly');

    // 4. URL scheme injection blocked on backend (set_media + queue_add)
    owner.send('set_media', { type: 'direct', url: 'javascript:alert(1)', title: 'Bad' });
    await owner.next((m) => m.type === 'error' && m.payload.code === 'invalid_url', 'js url blocked');
    owner.send('set_media', { type: 'direct', url: 'data:text/html,hi', title: 'BadData' });
    await owner.next((m) => m.type === 'error' && m.payload.code === 'invalid_url', 'data url blocked');
    owner.send('queue_add', { type: 'direct', url: 'file:///etc/passwd', title: 'BadFile' });
    await owner.expectNone((m) => m.type === 'room_update' && m.payload.room.media.queue.length > 0, 120, 'file url queued');
    ok('Dangerous URL schemes (javascript:, data:, file:) blocked on backend');

    // 5. Ownership takeover attempt with wrong token + non-owner privileged actions
    const inviteToken = jPast.payload.room.inviteToken;
    const ownerToken = jPast.payload.ownerToken;
    const ownerId = jPast.payload.selfId;
    const ownerMemberToken = jPast.payload.memberToken;

    const attacker = track(await connectWs());
    attacker.send('join_room', { name: 'Eve', inviteToken, ownerToken: 'fake-owner-token-123' });
    const aJoin = await attacker.next((m) => m.type === 'room_joined', 'attacker joined');
    assert.notEqual(aJoin.payload.room.hostId, aJoin.payload.selfId);
    assert.equal(aJoin.payload.ownerToken, undefined);
    attacker.send('transfer_owner', { peerId: aJoin.payload.selfId });
    attacker.send('kick_peer', { peerId: ownerId });
    attacker.send('set_options', { locked: true });
    attacker.send('mute_all', {});
    attacker.send('pause_all', { time: 0 });
    await owner.expectNone((m) => m.type === 'kicked' || m.type === 'mute_all', 150, 'attacker executed host action');
    ok('Ownership spoofing & non-owner privileged commands blocked');

    // 6. Malformed JSON + Prototype pollution keys + Oversized (>64 KB) WS frame resilience
    attacker.raw('{not valid json!!!');
    attacker.raw('{"type":"chat","payload":{"text":"ok","__proto__":{"polluted":true},"constructor":{}}}');
    const validChat = await owner.next((m) => m.type === 'chat_message' && m.payload.text === 'ok', 'proto chat safe');
    assert.equal(validChat.payload.polluted, undefined);
    // Test 80 KB payload exceeds 64 KB limit — server closes ONLY that offending socket safely
    attacker.raw('x'.repeat(80 * 1024));
    await new Promise((r) => setTimeout(r, 150));
    const hCheck = await (await fetch(`${BASE}/api/health`)).json();
    assert.equal(hCheck.ok, true);
    ok('Malformed JSON, prototype-pollution keys & >64 KB WS frame handled safely');

    // 7. Upload MIME sniffing (spoofed Content-Type: image/png with HTML bytes!) + CRLF filename strip
    const spoofForm = new FormData();
    spoofForm.append('file', new Blob(['<html><script>alert(1)</script></html>'], { type: 'image/png' }), 'evil"\r\nX-Injected:1.png');
    const spoofRes = await fetch(`${BASE}/api/upload`, {
      method: 'POST',
      headers: { 'X-Member-Token': ownerMemberToken },
      body: spoofForm,
    });
    assert.equal(spoofRes.status, 200);
    const spoofAtt = await spoofRes.json();
    assert.notEqual(spoofAtt.mimeType, 'image/png');
    assert.ok(!/[\r\n";]/.test(spoofAtt.name));
    const dlSpoof = await fetch(`${BASE}${spoofAtt.url}`);
    assert.equal(dlSpoof.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(dlSpoof.headers.get('x-injected'), null);
    assert.ok(dlSpoof.headers.get('content-disposition')?.startsWith('attachment'));
    ok('Upload MIME sniffing defeats spoofed image/png & CRLF header injection stripped');

    // 8. Per-room upload count quota (max 15 files -> 16th rejected with 429)
    let got429 = false;
    for (let i = 0; i < 16; i++) {
      const f = new FormData();
      f.append('file', new Blob(['tiny'], { type: 'text/plain' }), `f${i}.txt`);
      const r = await fetch(`${BASE}/api/upload`, {
        method: 'POST',
        headers: { 'X-Member-Token': ownerMemberToken },
        body: f,
      });
      if (r.status === 429) {
        got429 = true;
        break;
      }
    }
    assert.equal(got429, true, 'expected 429 when exceeding room upload quota');
    ok('Per-room upload quota blocks disk-fill flood (429)');

    // 9. Room code brute-force rate limit (/api/code/* -> 429 after 15/min)
    let code429 = false;
    for (let i = 0; i < 20; i++) {
      const r = await fetch(`${BASE}/api/code/AAA00${i % 10}`);
      if (r.status === 429) {
        code429 = true;
        break;
      }
    }
    assert.equal(code429, true, 'expected 429 on /api/code/* brute-force');
    ok('/api/code/* brute-force rate limited (429)');

    // 10. create_room per-IP rate limit (already created 2 rooms above -> 3rd succeeds, 4th rejected)
    const thirdOwner = track(await connectWs());
    thirdOwner.send('create_room', { name: 'Third', roomName: 'Room3' });
    await thirdOwner.next((m) => m.type === 'room_joined', '3rd room ok');
    thirdOwner.send('create_room', { name: 'Fourth', roomName: 'Room4' });
    await thirdOwner.next((m) => m.type === 'error' && m.payload.code === 'rate_limited', '4th room rate limited');
    ok('create_room per-IP rate limit enforces max 3 rooms/min');

    // 11. Verify ownership still intact & server healthy
    assert.ok(ownerToken.length >= 30);
    const finalHealth = await (await fetch(`${BASE}/api/health`)).json();
    assert.equal(finalHealth.ok, true);
    ok('Server healthy & responsive after all security probes');

    console.log(`\nALL ${passed} SECURITY VERIFICATION CHECKS PASSED!\n`);
  } finally {
    for (const c of conns) {
      try { c.close(); } catch {}
    }
    srv.kill('SIGTERM');
  }
}

runSecurityTests().catch((err) => {
  console.error('\nSECURITY TEST FAIL:', err);
  process.exit(1);
});

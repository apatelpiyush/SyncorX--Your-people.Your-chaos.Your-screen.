import assert from 'node:assert/strict';
import { spawn, execSync } from 'node:child_process';
import { resolve } from 'node:path';
import http from 'node:http';

const ROOT = resolve(import.meta.dirname, '..');
const BIN = resolve(ROOT, 'server/syncorx-server');
const PORT = 18150;
const BASE = `http://127.0.0.1:${PORT}`;
const WS_URL = `ws://127.0.0.1:${PORT}/ws`;

let passed = 0;
function ok(name, detail = '') {
  passed++;
  console.log(`  PASS  ${name}${detail ? ` (${detail})` : ''}`);
}

async function waitFor(url, ms = 5000) {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    try {
      const r = await fetch(url);
      if (r.ok) return r;
    } catch {}
    await new Promise((r) => setTimeout(r, 60));
  }
  throw new Error(`timeout waiting for ${url}`);
}

function getRSSMB(pid) {
  try {
    const kb = Number(execSync(`ps -o rss= -p ${pid}`).toString().trim());
    return kb / 1024;
  } catch {
    return 0;
  }
}

function openWs() {
  return new Promise((resolveConn, reject) => {
    const ws = new WebSocket(WS_URL);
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
        raw: (s) => ws.send(s),
        next: (pred, label = 'msg', timeout = 3000) =>
          new Promise((res, rej) => {
            const i = msgs.findIndex(pred);
            if (i >= 0) return res(msgs.splice(i, 1)[0]);
            const t = setTimeout(
              () => rej(new Error(`ws timeout for ${label}`)),
              timeout
            );
            waiters.push({ pred, res: (m) => { clearTimeout(t); res(m); } });
          }),
        close: () => { try { ws.close(); } catch {} },
      });
    ws.onerror = (err) => reject(err);
  });
}

async function run() {
  let srv = spawn(BIN, ['-addr', `127.0.0.1:${PORT}`], { cwd: ROOT, stdio: 'ignore' });
  try {
    await waitFor(`${BASE}/api/health`);
    const rssStart = getRSSMB(srv.pid);
    console.log(`\n[Resilience Suite — Local DDoS, Chaos & Recovery] (baseline RSS: ${rssStart.toFixed(2)} MB)`);

    // 1. Simulated HTTP DDoS burst on /api/code/* and /api/invite/*
    console.log('\n[1/4] Local DDoS / Flood Simulation');
    const codeStatuses = await Promise.all(
      Array.from({ length: 120 }, (_, i) => fetch(`${BASE}/api/code/AAA${String(i).padStart(3, '0')}`).then((r) => r.status))
    );
    const code429 = codeStatuses.filter((s) => s === 429).length;
    assert.ok(code429 >= 100, `expected >=100 rate-limited /api/code reqs, got ${code429}`);
    ok('HTTP flood on /api/code/* absorbed', `${code429}/120 blocked with 429`);

    const invStatuses = await Promise.all(
      Array.from({ length: 80 }, (_, i) => fetch(`${BASE}/api/invite/fakeTokenNumber_${i}_pad`).then((r) => r.status))
    );
    const inv429 = invStatuses.filter((s) => s === 429).length;
    assert.ok(inv429 >= 45, `expected >=45 rate-limited /api/invite reqs, got ${inv429}`);
    ok('HTTP flood on /api/invite/* absorbed', `${inv429}/80 blocked with 429`);

    // Server /api/health still responds fast while rate limiters are saturated
    const tHealth = performance.now();
    const hRes = await fetch(`${BASE}/api/health`);
    assert.equal(hRes.status, 200);
    ok('/api/health remains fast under HTTP flood', `${(performance.now() - tHealth).toFixed(1)} ms`);

    // 2. Concurrent WebSocket connection flood (35 simultaneous attempts -> capped at 20)
    const wsFlood = [];
    let rejectedWs = 0;
    const results = await Promise.allSettled(
      Array.from({ length: 35 }, () => openWs())
    );
    for (const r of results) {
      if (r.status === 'fulfilled') wsFlood.push(r.value);
      else rejectedWs++;
    }
    assert.ok(wsFlood.length <= 20, `expected <=20 open WS conns, got ${wsFlood.length}`);
    assert.ok(rejectedWs >= 15, `expected >=15 rejected WS conns, got ${rejectedWs}`);
    ok('WS connection flood capped at 20/IP', `${wsFlood.length} opened, ${rejectedWs} rejected`);
    for (const c of wsFlood) c.close();
    await new Promise((r) => setTimeout(r, 250));

    // Restart server cleanly for fresh per-IP WS upgrade window to test message flood & chaos
    srv.kill('SIGTERM');
    await new Promise((r) => setTimeout(r, 200));
    srv = spawn(BIN, ['-addr', `127.0.0.1:${PORT}`], { cwd: ROOT, stdio: 'ignore' });
    await waitFor(`${BASE}/api/health`);

    // 3. WS Message Flood + Legitimate Neighbor Latency
    console.log('\n[2/4] Message Flood Isolation & Destruction / Chaos Test');
    const host = await openWs();
    host.send('create_room', { name: 'Host', roomName: 'Chaos Room' });
    const oJoin = await host.next((m) => m.type === 'room_joined', 'host joined');
    const inv = oJoin.payload.room.inviteToken;

    const spammer = await openWs();
    spammer.send('join_room', { name: 'Spammer', inviteToken: inv });
    await spammer.next((m) => m.type === 'room_joined', 'spammer joined');

    // Blast 300 chat messages instantly (per-client limit is 45/s)
    const floodStart = performance.now();
    for (let i = 0; i < 300; i++) {
      spammer.send('chat', { text: `spam-${i}` });
    }
    // Also inject garbage frames & malformed payloads
    spammer.raw('{{{bad-json');
    spammer.raw('{"type":"playback","payload":{"action":"seek","time":-9999,"rate":999}}');
    await new Promise((r) => setTimeout(r, 250));
    const spamReceived = host.msgs.filter((m) => m.type === 'chat_message' && m.payload.text?.startsWith('spam-')).length;
    assert.ok(spamReceived <= 50, `expected message rate limit to drop most spam, got ${spamReceived}/300`);
    ok('WS message flood throttled (~45 msg/s)', `${spamReceived}/300 forwarded in ${(performance.now() - floodStart).toFixed(0)} ms`);

    // Legitimate host message still flows cleanly
    host.send('chat', { text: 'alive-check' });
    await host.next((m) => m.type === 'chat_message' && m.payload.text === 'alive-check', 'host alive msg');
    ok('Legitimate user chat unaffected during spammer flood');

    // Aborted / truncated multipart upload mid-stream (must not hang or crash)
    await new Promise((res) => {
      const req = http.request(`${BASE}/api/upload`, {
        method: 'POST',
        headers: {
          'X-Member-Token': oJoin.payload.memberToken,
          'Content-Type': 'multipart/form-data; boundary=----syncorx',
          'Content-Length': 5 * 1024 * 1024,
        },
      });
      req.on('error', () => res());
      req.write('------syncorx\r\nContent-Disposition: form-data; name="file"; filename="cut.bin"\r\n\r\npartial');
      setTimeout(() => { req.destroy(); res(); }, 80);
    });
    await new Promise((r) => setTimeout(r, 150));
    assert.equal((await fetch(`${BASE}/api/health`)).status, 200);
    ok('Aborted mid-stream upload handled gracefully without crash');

    // Chaos churn: 10 peers rapidly join, spam hands/chat/bad JSON, and abruptly vanish
    const churnPeers = [];
    for (let i = 0; i < 10; i++) {
      const p = await openWs();
      p.send('join_room', { name: `Churn${i}`, inviteToken: inv });
      p.send('raise_hand', { raised: true });
      p.send('chat', { text: `hi-${i}` });
      p.raw('corrupt!');
      churnPeers.push(p);
    }
    await new Promise((r) => setTimeout(r, 150));
    for (const p of churnPeers) p.close();
    spammer.close();
    host.close();
    await new Promise((r) => setTimeout(r, 350));

    const postChaos = await (await fetch(`${BASE}/api/health`)).json();
    assert.equal(postChaos.ok, true);
    assert.equal(postChaos.peers, 0, `expected 0 leaked peers after chaos disconnect, got ${postChaos.peers}`);
    const rssEnd = getRSSMB(srv.pid);
    ok('Chaos churn cleaned up completely', `peers=${postChaos.peers}, RSS=${rssEnd.toFixed(2)} MB`);

    // 4. Hard Crash (SIGKILL) & Restart Recovery Test
    console.log('\n[3/4] Crash (SIGKILL) & Restart Recovery Test');
    const oldPid = srv.pid;
    process.kill(oldPid, 'SIGKILL');
    await new Promise((r) => setTimeout(r, 200));
    const restartStart = performance.now();
    srv = spawn(BIN, ['-addr', `127.0.0.1:${PORT}`], { cwd: ROOT, stdio: 'ignore' });
    await waitFor(`${BASE}/api/health`);
    const bootMs = performance.now() - restartStart;

    const fresh = await openWs();
    fresh.send('create_room', { name: 'Recovered', roomName: 'After Crash' });
    const fJoin = await fresh.next((m) => m.type === 'room_joined', 'post-crash room');
    assert.ok(fJoin.payload.room.inviteToken);
    fresh.close();
    ok('SIGKILL hard-crash recovery & fresh room creation', `back online in ${bootMs.toFixed(0)} ms`);

    console.log('\n[4/4] Final Memory & Health Sanity');
    const finalHealth = await (await fetch(`${BASE}/api/health`)).json();
    assert.equal(finalHealth.ok, true);
    ok('Final server health OK', `RSS=${getRSSMB(srv.pid).toFixed(2)} MB`);

    console.log(`\nALL ${passed} RESILIENCE, DDOS, CHAOS & RECOVERY CHECKS PASSED!\n`);
  } finally {
    try { srv.kill('SIGTERM'); } catch {}
  }
}

run().catch((err) => {
  console.error('\nRESILIENCE TEST FAIL:', err);
  process.exit(1);
});

import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { resolve } from 'node:path';

const ROOT = resolve(import.meta.dirname, '..');
const BIN = resolve(ROOT, 'server/syncorx-server');
const PORT = 18110;
const TLS_PORT = 18111;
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
          const hit = msgs.find(pred);
          if (hit) throw new Error(`${label}: ${JSON.stringify(hit)}`);
          await new Promise((r) => setTimeout(r, waitMs));
          const hitAfter = msgs.find(pred);
          if (hitAfter) throw new Error(`${label}: ${JSON.stringify(hitAfter)}`);
        },
        close: () => ws.close(),
      });
    ws.onerror = reject;
  });
}

async function runSuite() {
  const srv = spawn(BIN, ['-addr', `127.0.0.1:${PORT}`], { cwd: ROOT, stdio: 'ignore' });
  const conns = [];
  const track = (c) => {
    conns.push(c);
    return c;
  };

  try {
    console.log('\n[1/4] Static UI, PWA & HTTP API Integration');
    const healthRes = await waitFor(`${BASE}/api/health`);
    const health = await healthRes.json();
    assert.equal(health.ok, true);
    ok('GET /api/health');

    const rootHtml = await (await fetch(`${BASE}/`)).text();
    assert.ok(rootHtml.includes('SyncorX'), 'index.html missing SyncorX');
    ok('GET / serves built web/dist/index.html');

    const spaHtml = await (await fetch(`${BASE}/some/unknown/route`)).text();
    assert.ok(spaHtml.includes('SyncorX'));
    ok('SPA fallback serves index.html');

    for (const asset of ['/manifest.webmanifest', '/icon.svg', '/icon-192.png', '/icon-512.png', '/sw.js']) {
      const r = await fetch(`${BASE}${asset}`);
      assert.equal(r.status, 200, `${asset} returned ${r.status}`);
    }
    ok('PWA manifest, #05A icons & sw.js served (200)');

    const cfg = await (await fetch(`${BASE}/api/config`)).json();
    assert.ok(Array.isArray(cfg.iceServers) && cfg.iceServers.length >= 1);
    ok('GET /api/config returns STUN iceServers');

    assert.equal((await fetch(`${BASE}/api/invite/does-not-exist`)).status, 404);
    assert.equal((await fetch(`${BASE}/api/code/ZZZZZZ`)).status, 404);
    assert.equal((await fetch(`${BASE}/api/upload`, { method: 'GET' })).status, 405);
    assert.equal((await fetch(`${BASE}/api/upload`, { method: 'POST' })).status, 401);
    assert.equal(
      (await fetch(`${BASE}/api/upload`, { method: 'POST', headers: { 'X-Member-Token': 'bogus' } })).status,
      401
    );
    // Normalized traversal hits SPA fallback (never leaks /etc/passwd); encoded traversal returns 404.
    const travRaw = await fetch(`${BASE}/api/files/../../etc/passwd`);
    const travBody = await travRaw.text();
    assert.ok(!travBody.includes('root:x:0:0'), 'path traversal leaked /etc/passwd!');
    assert.equal((await fetch(`${BASE}/api/files/..%2F..%2Fetc%2Fpasswd`)).status, 404);
    ok('Invalid API calls return 401/404/405 & path traversal blocked');

    console.log('\n[2/4] WebSocket Multi-User E2E & Single-Presenter Lock');
    const owner = track(await connectWs());
    owner.send('create_room', {
      name: 'Owner',
      roomName: 'E2E Room',
      options: { autoSync: true, allowSyncButton: true, showSyncStatus: true, inviteMode: 'url_only' },
    });
    const oJoin = await owner.next((m) => m.type === 'room_joined', 'owner joined');
    const inviteToken = oJoin.payload.room.inviteToken;
    const ownerToken = oJoin.payload.ownerToken;
    const ownerMemberToken = oJoin.payload.memberToken;
    const ownerId = oJoin.payload.selfId;
    assert.ok(inviteToken && ownerToken && ownerMemberToken);
    assert.equal(oJoin.payload.room.roomCode, undefined);
    ok('create_room (url_only) issues owner secrets & hides roomCode');

    const prev = await (await fetch(`${BASE}/api/invite/${inviteToken}`)).json();
    assert.equal(prev.name, 'E2E Room');
    assert.equal(prev.ownerName, 'Owner');
    assert.equal(prev.ownerToken, undefined);
    ok('GET /api/invite/{token} returns safe preview');

    const g1 = track(await connectWs());
    g1.send('join_room', { name: 'Guest1', inviteToken });
    const g1Join = await g1.next((m) => m.type === 'room_joined', 'g1 joined');
    assert.equal(g1Join.payload.room.inviteToken, '');
    assert.equal(g1Join.payload.room.roomCode, undefined);
    const g1Id = g1Join.payload.selfId;
    const g1MemberToken = g1Join.payload.memberToken;
    ok('guest joins via inviteToken without receiving inviteToken/roomCode');

    const g2 = track(await connectWs());
    g2.send('join_room', { name: 'Guest2', inviteToken });
    const g2Join = await g2.next((m) => m.type === 'room_joined', 'g2 joined');
    const g2Id = g2Join.payload.selfId;
    ok('second guest joins room');

    // Code-based join must fail on url_only
    const codeSpy = track(await connectWs());
    codeSpy.send('join_room', { name: 'Spy', roomId: 'ABCDEF' });
    await codeSpy.next((m) => m.type === 'error', 'spy rejected');
    ok('code-based join rejected on url_only room');

    // Delegate presenter to g1 -> owner MUST be locked out of media/playback/queue/screen-offer
    owner.send('set_presenter', { peerId: g1Id });
    await owner.next((m) => m.type === 'room_update' && m.payload.room.presenterId === g1Id, 'presenter -> g1');
    owner.send('set_media', { type: 'youtube', url: 'https://youtube.com/watch?v=blocked', title: 'Blocked' });
    owner.send('queue_add', { type: 'youtube', url: 'https://youtube.com/watch?v=blocked2', title: 'Blocked2' });
    owner.send('signal', { to: g2Id, channel: 'screen', kind: 'offer', data: { sdp: 'fake' } });
    await g1.expectNone((m) => m.type === 'room_update' && m.payload.room.media.url.includes('blocked'), 150, 'owner bypassed lock');
    await g2.expectNone((m) => m.type === 'signal' && m.payload.channel === 'screen', 100, 'owner screen offer leaked');
    ok('strict single-presenter lock blocks even the owner while delegated');

    // g1 streams media & controls queue
    g1.send('set_media', { type: 'youtube', url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ', title: 'Allowed' });
    await owner.next((m) => m.type === 'room_update' && m.payload.room.media.title === 'Allowed', 'g1 set_media');
    g1.send('queue_add', { type: 'youtube', url: 'https://www.youtube.com/watch?v=next1', title: 'NextTrack' });
    await owner.next((m) => m.type === 'room_update' && m.payload.room.media.queue.length === 1, 'queue_add');
    g1.send('queue_next', {});
    await owner.next((m) => m.type === 'room_update' && m.payload.room.media.title === 'NextTrack', 'queue_next');
    owner.send('set_presenter', { peerId: ownerId });
    await owner.next((m) => m.type === 'room_update' && m.payload.room.presenterId === ownerId, 'owner reclaim');
    ok('presenter media/queue control + owner reclaim works');

    // Private DM isolation (g1 -> g2 must NOT reach owner)
    g1.send('dm', { to: g2Id, text: 'secret-dm-42' });
    const dmSender = await g1.next((m) => m.type === 'dm_message' && m.payload.text === 'secret-dm-42', 'dm sender echo');
    const dmRecv = await g2.next((m) => m.type === 'dm_message' && m.payload.text === 'secret-dm-42', 'dm recv');
    assert.equal(dmSender.payload.id, dmRecv.payload.id);
    await owner.expectNone((m) => m.type === 'dm_message', 150, 'DM leaked to owner');
    ok('1-to-1 private DM strictly isolated to sender & recipient');

    // Raise / lower hand + reaction whitelist
    g1.send('raise_hand', { raised: true });
    await owner.next((m) => m.type === 'peer_updated' && m.payload.peer.id === g1Id && m.payload.peer.handRaised === true, 'raise hand');
    g2.send('lower_hand', { peerId: g1Id }); // non-host cannot lower g1's hand
    await owner.expectNone((m) => m.type === 'peer_updated' && m.payload.peer.id === g1Id && m.payload.peer.handRaised === false, 120, 'non-host lowered hand');
    owner.send('lower_hand', { peerId: g1Id });
    await owner.next((m) => m.type === 'peer_updated' && m.payload.peer.id === g1Id && m.payload.peer.handRaised === false, 'host lowered hand');
    g1.send('reaction', { emoji: '<script>alert(1)</script>' });
    await owner.expectNone((m) => m.type === 'reaction', 120, 'disallowed reaction passed');
    g1.send('reaction', { emoji: '🔥' });
    await owner.next((m) => m.type === 'reaction' && m.payload.emoji === '🔥', 'allowed reaction');
    ok('raise/lower hand auth & reaction allowlist verified');

    console.log('\n[3/4] Uploads, Security Headers, Lock/Knock, Reclaim, Transfer & Kick');
    // Valid PNG upload
    const pngForm = new FormData();
    pngForm.append('file', new Blob([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], { type: 'image/png' }), 'pic.png');
    const upPngRes = await fetch(`${BASE}/api/upload`, {
      method: 'POST',
      headers: { 'X-Member-Token': ownerMemberToken },
      body: pngForm,
    });
    assert.equal(upPngRes.status, 200);
    const pngAtt = await upPngRes.json();
    const dlPng = await fetch(`${BASE}${pngAtt.url}`);
    assert.equal(dlPng.status, 200);
    assert.equal(dlPng.headers.get('x-content-type-options'), 'nosniff');
    assert.ok(dlPng.headers.get('content-disposition')?.startsWith('inline'));
    ok('PNG upload & inline download with nosniff');

    // HTML/SVG upload forced to attachment
    const htmlForm = new FormData();
    htmlForm.append('file', new Blob(['<script>alert(1)</script>'], { type: 'text/html' }), 'evil.html');
    const htmlAtt = await (
      await fetch(`${BASE}/api/upload`, { method: 'POST', headers: { 'X-Member-Token': ownerMemberToken }, body: htmlForm })
    ).json();
    const dlHtml = await fetch(`${BASE}${htmlAtt.url}`);
    assert.equal(dlHtml.headers.get('x-content-type-options'), 'nosniff');
    assert.ok(dlHtml.headers.get('content-disposition')?.startsWith('attachment'));
    ok('HTML upload forced to attachment + nosniff');

    // Oversize upload (>10 MB) rejected
    const bigForm = new FormData();
    bigForm.append('file', new Blob([new Uint8Array(10 * 1024 * 1024 + 1024)], { type: 'application/octet-stream' }), 'big.bin');
    const bigRes = await fetch(`${BASE}/api/upload`, {
      method: 'POST',
      headers: { 'X-Member-Token': ownerMemberToken },
      body: bigForm,
    });
    assert.equal(bigRes.status, 413);
    ok('upload > 10 MB rejected with 413');

    // Cross-room attachment isolation
    const r2Owner = track(await connectWs());
    r2Owner.send('create_room', { name: 'Other', roomName: 'Room2', options: { inviteMode: 'url_only' } });
    await r2Owner.next((m) => m.type === 'room_joined', 'r2 joined');
    r2Owner.send('chat', { text: 'steal', attachmentId: pngAtt.id });
    const stealMsg = await r2Owner.next((m) => m.type === 'chat_message' && m.payload.text === 'steal', 'r2 steal chat');
    assert.equal(stealMsg.payload.attachment, undefined);
    ok('cross-room attachmentId isolation enforced');

    // Lock room -> knock -> approve
    owner.send('set_options', { locked: true });
    await owner.next((m) => m.type === 'room_update' && m.payload.room.options.locked === true, 'locked');
    const knocker = track(await connectWs());
    knocker.send('join_room', { name: 'Knocker', inviteToken });
    await knocker.next((m) => m.type === 'knock_waiting', 'knock_waiting');
    const kMsg = await owner.next((m) => m.type === 'knock_request', 'owner sees knock');
    owner.send('approve_knock', { peerId: kMsg.payload.peer.id });
    await knocker.next((m) => m.type === 'room_joined', 'knocker admitted');
    ok('locked room knock-to-join & approval works');

    // Owner disconnects -> ownerAway:true -> rejoins locked room with ownerToken
    owner.close();
    await g1.next((m) => m.type === 'room_update' && m.payload.room.ownerAway === true && m.payload.room.hostId === '', 'ownerAway');
    const ownerBack = track(await connectWs());
    ownerBack.send('join_room', { name: 'Owner', inviteToken, ownerToken });
    const backJoin = await ownerBack.next((m) => m.type === 'room_joined', 'owner reclaimed');
    assert.equal(backJoin.payload.room.hostId, backJoin.payload.selfId);
    assert.equal(backJoin.payload.room.ownerAway, false);
    ok('owner disconnect reserves ownership & reclaims past lock');

    // Kick g1 invalidates memberToken
    ownerBack.send('kick_peer', { peerId: g1Id });
    await g1.next((m) => m.type === 'kicked', 'g1 kicked');
    const kickedRetry = track(await connectWs());
    kickedRetry.send('join_room', { name: 'Guest1', memberToken: g1MemberToken });
    await kickedRetry.next((m) => m.type === 'error', 'kicked token rejected');
    ok('kick invalidates memberToken (cannot auto-rejoin)');

    // Ownership transfer rotates ownerToken
    ownerBack.send('transfer_owner', { peerId: g2Id });
    const newTokMsg = await g2.next((m) => m.type === 'owner_token' && m.payload.ownerToken, 'new owner token');
    assert.notEqual(newTokMsg.payload.ownerToken, ownerToken);
    ok('transfer_owner rotates ownerToken');

    // Scheduled room + early start
    const schedOwner = track(await connectWs());
    const future = Date.now() + 60 * 60 * 1000;
    schedOwner.send('create_room', { name: 'Planner', roomName: 'Later', scheduledFor: future, options: { inviteMode: 'code_and_link' } });
    const sJoin = await schedOwner.next((m) => m.type === 'room_joined', 'sched joined');
    assert.ok(sJoin.payload.room.roomCode, 'code_and_link should return roomCode to owner');
    const sPrev = await (await fetch(`${BASE}/api/code/${sJoin.payload.room.roomCode}`)).json();
    assert.equal(sPrev.scheduledFor, future);
    schedOwner.send('start_room', {});
    await schedOwner.next((m) => m.type === 'room_started', 'room_started');
    ok('scheduled room + code_and_link + early start_room works');

    console.log('\n[4/4] Built-in Self-Signed HTTPS (-tls) Smoke Test');
    const tlsSrv = spawn(BIN, ['-addr', `127.0.0.1:${TLS_PORT}`, '-tls'], {
      cwd: ROOT,
      stdio: 'ignore',
    });
    try {
      process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0';
      const tr = await waitFor(`https://127.0.0.1:${TLS_PORT}/api/health`);
      const tJson = await tr.json();
      assert.equal(tJson.ok, true);
      ok('HTTPS (-tls) serves /api/health over TLS');
    } finally {
      tlsSrv.kill('SIGTERM');
    }

    console.log(`\nALL ${passed} E2E & INTEGRATION CHECKS PASSED!\n`);
  } finally {
    for (const c of conns) {
      try { c.close(); } catch {}
    }
    srv.kill('SIGTERM');
  }
}

runSuite().catch((err) => {
  console.error('\nFAIL:', err);
  process.exit(1);
});

import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { resolve } from 'node:path';

const ROOT = resolve(import.meta.dirname, '..');
const BIN = resolve(ROOT, 'server/syncorx-server');
const PORT = 18130;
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
          if (msgs.find(pred)) throw new Error(label);
          await new Promise((r) => setTimeout(r, waitMs));
          if (msgs.find(pred)) throw new Error(label);
        },
        close: () => ws.close(),
      });
    ws.onerror = reject;
  });
}

async function run() {
  const srv = spawn(BIN, ['-addr', `127.0.0.1:${PORT}`], { cwd: ROOT, stdio: 'ignore' });
  const conns = [];
  const track = (c) => {
    conns.push(c);
    return c;
  };

  try {
    await waitFor(`${BASE}/api/health`);
    console.log('\n[Room Password & Expiring / Limited Invite Links E2E]');

    // 1. Create password-protected room with code_and_link
    const owner = track(await connectWs());
    owner.send('create_room', {
      name: 'Host',
      roomName: 'Secret Watch',
      password: '  chaos-2026  ',
      options: { inviteMode: 'code_and_link' },
    });
    const oJoin = await owner.next((m) => m.type === 'room_joined', 'owner joined');
    const inviteToken = oJoin.payload.room.inviteToken;
    const roomCode = oJoin.payload.room.roomCode;
    const ownerToken = oJoin.payload.ownerToken;
    assert.equal(oJoin.payload.room.hasPassword, true);
    assert.ok(inviteToken && roomCode && ownerToken);
    ok('create_room sets hasPassword=true and exposes code & link to owner');

    // 2. Preview endpoints advertise hasPassword=true without leaking password/hash
    const invPrev = await (await fetch(`${BASE}/api/invite/${inviteToken}`)).json();
    const codePrev = await (await fetch(`${BASE}/api/code/${roomCode}`)).json();
    assert.equal(invPrev.hasPassword, true);
    assert.equal(codePrev.hasPassword, true);
    assert.equal(invPrev.password, undefined);
    assert.equal(invPrev.passwordHash, undefined);
    ok('/api/invite & /api/code return hasPassword=true safely');

    // 2b. POST /api/verify-password pre-preflight check
    assert.equal((await fetch(`${BASE}/api/verify-password`, { method: 'GET' })).status, 405);
    assert.equal(
      (await fetch(`${BASE}/api/verify-password`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ inviteToken: 'nonexistent', password: 'x' }),
      })).status,
      404
    );
    assert.equal(
      (await fetch(`${BASE}/api/verify-password`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ inviteToken, password: 'wrong' }),
      })).status,
      401
    );
    assert.equal(
      (await fetch(`${BASE}/api/verify-password`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ roomId: roomCode, password: 'chaos-2026' }),
      })).status,
      200
    );
    ok('POST /api/verify-password validates before preflight (405/404/401/200)');

    // 3. Join via invite link: blank password rejected, wrong password rejected
    const g1 = track(await connectWs());
    g1.send('join_room', { name: 'Guest1', inviteToken });
    await g1.next((m) => m.type === 'error' && m.payload.code === 'password_required', 'link no pw');
    g1.send('join_room', { name: 'Guest1', inviteToken, password: 'wrong' });
    await g1.next((m) => m.type === 'error' && m.payload.code === 'wrong_password', 'link wrong pw');
    ok('invite link blocks blank and wrong passwords');

    // 4. Join via 6-char room code: blank & wrong password rejected
    g1.send('join_room', { name: 'Guest1', roomId: roomCode });
    await g1.next((m) => m.type === 'error' && m.payload.code === 'password_required', 'code no pw');
    g1.send('join_room', { name: 'Guest1', roomId: roomCode, password: 'wrong' });
    await g1.next((m) => m.type === 'error' && m.payload.code === 'wrong_password', 'code wrong pw');
    ok('6-char room code blocks blank and wrong passwords');

    // 5. Correct password joins cleanly via invite link (trimmed) & via code
    g1.send('join_room', { name: 'Guest1', inviteToken, password: 'chaos-2026' });
    const g1Join = await g1.next((m) => m.type === 'room_joined', 'g1 admitted link');
    const g1MemberToken = g1Join.payload.memberToken;
    assert.equal(g1Join.payload.room.inviteToken, '');
    assert.equal(g1Join.payload.room.roomCode, undefined);
    ok('correct password joins via invite link (no secrets leaked)');

    const gCode = track(await connectWs());
    gCode.send('join_room', { name: 'CodeGuest', roomId: roomCode, password: 'chaos-2026' });
    await gCode.next((m) => m.type === 'room_joined', 'gCode admitted');
    ok('correct password joins via 6-char room code');

    // 6. Returning member (memberToken) bypasses password prompt
    g1.close();
    const g1Back = track(await connectWs());
    g1Back.send('join_room', { name: 'Guest1', memberToken: g1MemberToken });
    await g1Back.next((m) => m.type === 'room_joined', 'g1 bypassed pw via memberToken');
    ok('returning member (memberToken) bypasses password');

    // 7. Returning owner (ownerToken) bypasses password prompt & reclaims host
    owner.close();
    await g1Back.next((m) => m.type === 'room_update' && m.payload.room.ownerAway === true, 'ownerAway');
    const ownerBack = track(await connectWs());
    ownerBack.send('join_room', { name: 'Host', inviteToken, ownerToken });
    const oBack = await ownerBack.next((m) => m.type === 'room_joined', 'owner bypassed pw');
    assert.equal(oBack.payload.room.hostId, oBack.payload.selfId);
    ok('returning owner (ownerToken) bypasses password & reclaims host');

    // 8. Non-owner cannot create custom invite links
    g1Back.send('create_invite', { ttlMinutes: 5 });
    await g1Back.expectNone((m) => m.type === 'invite_created', 150, 'non-owner created invite');
    ok('non-owner create_invite blocked');

    // 9. Owner creates 5-min temporary link -> works with password
    ownerBack.send('create_invite', { ttlMinutes: 5 });
    const tmpInv = await ownerBack.next((m) => m.type === 'invite_created', '5m invite');
    assert.ok(tmpInv.payload.expiresAt > Date.now() + 4 * 60 * 1000);
    assert.equal(tmpInv.payload.maxUses, 0);
    const g5m = track(await connectWs());
    g5m.send('join_room', { name: 'TempUser', inviteToken: tmpInv.payload.inviteToken, password: 'chaos-2026' });
    await g5m.next((m) => m.type === 'room_joined', '5m user joined');
    ok('5-minute temporary invite link works (with password)');

    // 10. Owner creates Max-1-user link -> wrong pw does NOT burn slot; 1st right joins; 2nd rejected
    ownerBack.send('create_invite', { maxUses: 1 });
    const limInv = await ownerBack.next((m) => m.type === 'invite_created', '1-user invite');
    const limTok = limInv.payload.inviteToken;
    assert.equal(limInv.payload.maxUses, 1);

    const gLim = track(await connectWs());
    gLim.send('join_room', { name: 'One', inviteToken: limTok, password: 'wrong' });
    await gLim.next((m) => m.type === 'error' && m.payload.code === 'wrong_password', 'lim wrong pw');
    assert.equal((await fetch(`${BASE}/api/invite/${limTok}`)).status, 200, 'wrong pw burned slot!');

    gLim.send('join_room', { name: 'One', inviteToken: limTok, password: 'chaos-2026' });
    await gLim.next((m) => m.type === 'room_joined', '1st user admitted');
    assert.equal((await fetch(`${BASE}/api/invite/${limTok}`)).status, 404, 'exhausted link still active!');

    const gLim2 = track(await connectWs());
    gLim2.send('join_room', { name: 'Two', inviteToken: limTok, password: 'chaos-2026' });
    await gLim2.next((m) => m.type === 'error' && m.payload.code === 'room_not_found', '2nd user rejected');
    ok('max-1-user invite link enforced (wrong pw does not burn slot)');

    // 11. Password brute-force rate limit (10 attempts / min per IP)
    let gotRateLimit = false;
    for (let i = 0; i < 12; i++) {
      gLim2.send('join_room', { name: 'Brute', inviteToken, password: `guess-${i}` });
      const resp = await gLim2.next((m) => m.type === 'error', `pw attempt ${i}`);
      if (resp.payload.code === 'rate_limited') {
        gotRateLimit = true;
        break;
      }
    }
    assert.equal(gotRateLimit, true, 'expected rate_limited on password brute force');
    ok('room password brute-force rate limited (10/min)');

    console.log(`\nALL ${passed} PASSWORD & INVITE LINK E2E CHECKS PASSED!\n`);
  } finally {
    for (const c of conns) {
      try { c.close(); } catch {}
    }
    srv.kill('SIGTERM');
  }
}

run().catch((err) => {
  console.error('\nPASSWORD/INVITE E2E FAIL:', err);
  process.exit(1);
});

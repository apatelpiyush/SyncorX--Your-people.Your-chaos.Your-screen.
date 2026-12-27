import test from 'node:test';
import assert from 'node:assert/strict';
import {
  isShortRoomCode,
  extractInviteToken,
  isValidInviteToken,
  isValidJoinInput,
} from '../web/src/lib/invite.ts';

test('isShortRoomCode accepts valid 6-char codes and rejects incomplete/junk', () => {
  assert.equal(isShortRoomCode('WC2E7G'), true);
  assert.equal(isShortRoomCode('wc2e7g'), true);
  assert.equal(isShortRoomCode(' WC2-E7G '), true);
  assert.equal(isShortRoomCode('WC2'), false);
  assert.equal(isShortRoomCode('WC2E'), false);
  assert.equal(isShortRoomCode('WC2E7'), false);
  assert.equal(isShortRoomCode('WC2E7GG'), false);
  assert.equal(isShortRoomCode('https://example.com/?i=ABCDEF'), false);
});

test('extractInviteToken parses URLs and raw tokens safely', () => {
  assert.equal(extractInviteToken('https://syncorx.app/?i=AbCdEf0123456789_-XY'), 'AbCdEf0123456789_-XY');
  assert.equal(extractInviteToken('https://syncorx.app/'), '');
  assert.equal(extractInviteToken('AbCdEf0123456789_-XY'), 'AbCdEf0123456789_-XY');
  assert.equal(extractInviteToken('   '), '');
});

test('isValidJoinInput blocks incomplete codes and oversized garbage', () => {
  assert.equal(isValidJoinInput('WC2E7G'), true);
  assert.equal(isValidJoinInput('https://syncorx.app/?i=AbCdEf0123456789_-XY12'), true);
  assert.equal(isValidJoinInput('AbCdEf0123456789_-XY12'), true);

  assert.equal(isValidJoinInput(''), false);
  assert.equal(isValidJoinInput('WC2'), false);
  assert.equal(isValidJoinInput('WC2E7'), false);
  assert.equal(isValidJoinInput('WC2E7Gggf' + 'h'.repeat(80)), false);
  assert.equal(isValidJoinInput('https://evil.com/nope'), false);
  assert.equal(isValidInviteToken('short'), false);
  assert.equal(isValidInviteToken('has spaces inside token'), false);
});

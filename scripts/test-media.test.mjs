import test from 'node:test';
import assert from 'node:assert/strict';
import {
  parseMediaUrl,
  extractYouTubeId,
  extractVimeoId,
  computeExpectedTime,
  formatTime,
  parseChatSegments,
  isAudioFileName,
} from '../web/src/lib/media.ts';

test('parseMediaUrl handles YouTube variants and YT Music', () => {
  assert.deepEqual(parseMediaUrl('https://www.youtube.com/watch?v=dQw4w9WgXcQ'), {
    type: 'youtube',
    id: 'dQw4w9WgXcQ',
    url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ',
    title: 'YouTube (dQw4w9WgXcQ)',
  });
  assert.equal(extractYouTubeId('https://youtu.be/abc123XYZ'), 'abc123XYZ');
  assert.equal(extractYouTubeId('https://youtube.com/shorts/short99'), 'short99');
  assert.equal(extractYouTubeId('https://youtube.com/live/live77'), 'live77');
  assert.equal(extractYouTubeId('https://www.youtube.com/embed/emb42'), 'emb42');

  const ytm = parseMediaUrl('https://music.youtube.com/watch?v=song123&list=RD');
  assert.equal(ytm?.type, 'youtube');
  assert.equal(ytm?.id, 'song123');
  assert.equal(ytm?.title, 'YT Music (song123)');
});

test('parseMediaUrl handles Vimeo and direct video/audio', () => {
  assert.equal(extractVimeoId('https://vimeo.com/76979871'), '76979871');
  assert.equal(extractVimeoId('https://player.vimeo.com/video/76979871'), '76979871');

  const mp4 = parseMediaUrl('https://cdn.example.com/clips/demo%20video.mp4');
  assert.equal(mp4?.type, 'direct');
  assert.equal(mp4?.title, 'demo video.mp4');

  const mp3 = parseMediaUrl('https://cdn.example.com/music/track.mp3');
  assert.equal(mp3?.type, 'direct');
  assert.equal(mp3?.title, 'track.mp3');

  assert.equal(parseMediaUrl('https://cdn.example.com/song.flac')?.type, 'direct');
  assert.equal(parseMediaUrl('https://cdn.example.com/voice.opus')?.type, 'direct');
});

test('parseMediaUrl rejects invalid and dangerous schemes', () => {
  assert.equal(parseMediaUrl(''), null);
  assert.equal(parseMediaUrl('   '), null);
  assert.equal(parseMediaUrl('not a url at all'), null);
  assert.equal(parseMediaUrl('javascript:alert(1)'), null);
  assert.equal(parseMediaUrl('data:text/html,<script>alert(1)</script>'), null);
  assert.equal(parseMediaUrl('https://example.com/page.html'), null);
});

test('computeExpectedTime & formatTime', () => {
  assert.equal(formatTime(0), '0:00');
  assert.equal(formatTime(75), '1:15');
  assert.equal(formatTime(3661), '1:01:01');
  assert.equal(formatTime(-5), '0:00');

  const now = Date.now();
  assert.equal(
    computeExpectedTime(
      { type: 'youtube', url: '', title: '', isPlaying: false, timeAtAnchor: 25, serverTimestamp: now - 5000, playbackRate: 1, queue: [] },
      0
    ),
    25
  );
  const playing = computeExpectedTime(
    { type: 'youtube', url: '', title: '', isPlaying: true, timeAtAnchor: 10, serverTimestamp: now - 4000, playbackRate: 1.5, queue: [] },
    0
  );
  assert.ok(playing >= 15.8 && playing <= 17.5, `expected ~16s, got ${playing}`);
});

test('parseChatSegments extracts clickable timestamps', () => {
  const segs = parseChatSegments('Look at 1:23 and also 1:02:03 bro');
  assert.deepEqual(segs, [
    { text: 'Look at ' },
    { text: '1:23', seconds: 83 },
    { text: ' and also ' },
    { text: '1:02:03', seconds: 3723 },
    { text: ' bro' },
  ]);
  assert.deepEqual(parseChatSegments('no timestamps here'), [{ text: 'no timestamps here' }]);
});

test('isAudioFileName recognizes audio extensions', () => {
  assert.equal(isAudioFileName('song.MP3'), true);
  assert.equal(isAudioFileName('mix.flac'), true);
  assert.equal(isAudioFileName('clip.opus'), true);
  assert.equal(isAudioFileName('movie.mp4'), false);
  assert.equal(isAudioFileName('script.js'), false);
});

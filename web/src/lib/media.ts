import type { MediaState } from './types';

export interface ParsedMedia {
  type: 'youtube' | 'vimeo' | 'direct';
  url: string;
  id?: string;
  title: string;
}

/**
 * Parse a pasted or dragged link into a normalized embeddable/direct video source.
 */
export function parseMediaUrl(raw: string): ParsedMedia | null {
  const input = raw.trim();
  if (!input) return null;

  let parsed: URL;
  try {
    const candidate = /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(input) ? input : `https://${input}`;
    parsed = new URL(candidate);
  } catch {
    return null;
  }

  // Block dangerous schemes (javascript:, data:, vbscript:, file:, etc.) explicitly.
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    return null;
  }

  const host = parsed.hostname.replace(/^www\./, '').toLowerCase();

  // YouTube (watch, shorts, live, embed, youtu.be)
  if (host === 'youtu.be') {
    const id = parsed.pathname.split('/').filter(Boolean)[0];
    if (id) {
      return {
        type: 'youtube',
        id,
        url: `https://www.youtube.com/watch?v=${id}`,
        title: `YouTube (${id})`
      };
    }
  }
  if (
    host === 'youtube.com' ||
    host === 'm.youtube.com' ||
    host === 'music.youtube.com' ||
    host === 'youtube-nocookie.com'
  ) {
    const label = host === 'music.youtube.com' ? 'YT Music' : 'YouTube';
    const v = parsed.searchParams.get('v');
    if (v) {
      return {
        type: 'youtube',
        id: v,
        url: `https://www.youtube.com/watch?v=${v}`,
        title: `${label} (${v})`
      };
    }
    const parts = parsed.pathname.split('/').filter(Boolean);
    if (parts.length >= 2 && ['embed', 'shorts', 'live'].includes(parts[0])) {
      const id = parts[1];
      return {
        type: 'youtube',
        id,
        url: `https://www.youtube.com/watch?v=${id}`,
        title: `${label} (${id})`
      };
    }
  }

  // Vimeo
  if (host === 'vimeo.com' || host === 'player.vimeo.com') {
    const match = parsed.pathname.match(/\/(\d+)/);
    if (match?.[1]) {
      return {
        type: 'vimeo',
        id: match[1],
        url: `https://vimeo.com/${match[1]}`,
        title: `Vimeo (${match[1]})`
      };
    }
  }

  // Direct video or audio URL
  const pathLower = parsed.pathname.toLowerCase();
  if (
    pathLower.endsWith('.mp4') ||
    pathLower.endsWith('.webm') ||
    pathLower.endsWith('.ogg') ||
    pathLower.endsWith('.mov') ||
    pathLower.endsWith('.m4v') ||
    pathLower.endsWith('.mp3') ||
    pathLower.endsWith('.wav') ||
    pathLower.endsWith('.m4a') ||
    pathLower.endsWith('.aac') ||
    pathLower.endsWith('.opus') ||
    pathLower.endsWith('.flac')
  ) {
    const fileName = decodeURIComponent(parsed.pathname.split('/').pop() || 'Media');
    return {
      type: 'direct',
      url: parsed.toString(),
      title: fileName
    };
  }

  return null;
}

export function extractYouTubeId(url: string): string | null {
  const parsed = parseMediaUrl(url);
  return parsed?.type === 'youtube' ? (parsed.id ?? null) : null;
}

export function extractVimeoId(url: string): string | null {
  const parsed = parseMediaUrl(url);
  return parsed?.type === 'vimeo' ? (parsed.id ?? null) : null;
}

/**
 * Computes expected playback position right now given the room's anchor & server clock offset.
 */
export function computeExpectedTime(media: MediaState, serverOffsetMs: number): number {
  if (!media.isPlaying || !media.serverTimestamp) {
    return Math.max(0, media.timeAtAnchor);
  }
  const serverNow = Date.now() + serverOffsetMs;
  const elapsed = Math.max(0, (serverNow - media.serverTimestamp) / 1000);
  const rate = media.playbackRate > 0 ? media.playbackRate : 1;
  return Math.max(0, media.timeAtAnchor + elapsed * rate);
}

export function formatTime(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
  }
  return `${m}:${String(s).padStart(2, '0')}`;
}

export interface ChatSegment {
  text: string;
  seconds?: number;
}

const TIMESTAMP_RE = /\b(?:(\d{1,2}):)?([0-5]?\d):([0-5]\d)\b/g;

/**
 * Splits a chat message into plain text and clickable timestamp segments (e.g. 12:40).
 */
export function parseChatSegments(text: string): ChatSegment[] {
  const segments: ChatSegment[] = [];
  let lastIndex = 0;
  for (const match of text.matchAll(TIMESTAMP_RE)) {
    const idx = match.index ?? 0;
    if (idx > lastIndex) {
      segments.push({ text: text.slice(lastIndex, idx) });
    }
    const h = match[1] ? Number(match[1]) : 0;
    const m = Number(match[2]);
    const s = Number(match[3]);
    segments.push({
      text: match[0],
      seconds: h * 3600 + m * 60 + s
    });
    lastIndex = idx + match[0].length;
  }
  if (lastIndex < text.length) {
    segments.push({ text: text.slice(lastIndex) });
  }
  return segments.length ? segments : [{ text }];
}

export function isAudioFileName(name: string): boolean {
  return /\.(mp3|wav|m4a|aac|ogg|opus|flac|wma)$/i.test(name.trim());
}

export function parseTimestampFromDrop(dt: DataTransfer | null): { url?: string; file?: File } {
  if (!dt) return {};
  if (dt.files && dt.files.length > 0) {
    const file = dt.files[0];
    if (file.type.startsWith('video/') || file.type.startsWith('audio/') || isAudioFileName(file.name)) {
      return { file };
    }
  }
  const uri = dt.getData('text/uri-list') || dt.getData('text/plain');
  if (uri) {
    const firstLine = uri
      .split(/\r?\n/)
      .map((l) => l.trim())
      .find((l) => l && !l.startsWith('#'));
    if (firstLine) return { url: firstLine };
  }
  return {};
}

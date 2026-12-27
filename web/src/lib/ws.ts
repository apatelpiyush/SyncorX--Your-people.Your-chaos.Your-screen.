import type { Envelope } from './types';

type Handler = (payload: any) => void;

/**
 * Returns saved custom server URL, else build-time VITE_SERVER_URL (for standalone Tauri apps),
 * else empty string (same-origin on the web).
 */
export function getDefaultServerUrl(): string {
  try {
    const saved = localStorage.getItem('syncorx_server_url')?.trim();
    if (saved) return saved;
  } catch {
    // Ignore storage errors
  }
  const envUrl = (import.meta.env.VITE_SERVER_URL as string | undefined)?.trim();
  return envUrl ? envUrl.replace(/\/+$/, '') : '';
}

/**
 * Resolve the WebSocket endpoint from current page or a custom server URL (for Tauri/LAN).
 */
export function resolveWsUrl(customServer?: string): string {
  const base = (customServer ?? '').trim() || getDefaultServerUrl();
  if (base) {
    const cleaned = base.replace(/\/+$/, '');
    if (cleaned.startsWith('ws://') || cleaned.startsWith('wss://')) {
      return cleaned.endsWith('/ws') ? cleaned : `${cleaned}/ws`;
    }
    const wsProto = cleaned.startsWith('https://') ? 'wss://' : 'ws://';
    const stripped = cleaned.replace(/^https?:\/\//, '');
    return `${wsProto}${stripped}/ws`;
  }
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${location.host}/ws`;
}

export function resolveApiUrl(customServer: string, path: string): string {
  if (/^https?:\/\//i.test(path)) return path;
  const base = (customServer.trim() || getDefaultServerUrl()).replace(/\/+$/, '');
  if (!base) return path;
  if (base.startsWith('ws://')) return `http://${base.slice(5)}${path}`;
  if (base.startsWith('wss://')) return `https://${base.slice(6)}${path}`;
  return `${base}${path}`;
}

export class SyncClient {
  private ws: WebSocket | null = null;
  private handlers = new Map<string, Set<Handler>>();
  private pingTimer: number | null = null;
  public serverOffsetMs = 0;
  public rttMs = 0;

  on(type: string, handler: Handler): () => void {
    let set = this.handlers.get(type);
    if (!set) {
      set = new Set();
      this.handlers.set(type, set);
    }
    set.add(handler);
    return () => set?.delete(handler);
  }

  private emit(type: string, payload?: any) {
    const set = this.handlers.get(type);
    if (!set) return;
    for (const h of set) h(payload);
  }

  connect(url: string): Promise<void> {
    this.close();
    return new Promise((resolve, reject) => {
      const ws = new WebSocket(url);
      this.ws = ws;
      let settled = false;

      ws.onopen = () => {
        settled = true;
        this.sendPing();
        this.pingTimer = window.setInterval(() => this.sendPing(), 15000);
        this.emit('_open');
        resolve();
      };

      ws.onerror = () => {
        if (!settled) {
          settled = true;
          reject(new Error('Could not connect to SyncorX server. If idle, the free server may take 1–2 min to wake up — please retry.'));
        }
      };

      ws.onclose = () => {
        this.stopPing();
        if (this.ws === ws) {
          this.ws = null;
          this.emit('_close');
        }
      };

      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data) as Envelope;
          if (msg.type === 'pong' && msg.payload) {
            const now = Date.now();
            const rtt = Math.max(0, now - msg.payload.clientTime);
            const approxServerNow = msg.payload.serverTime + rtt / 2;
            this.rttMs = rtt;
            this.serverOffsetMs = approxServerNow - now;
          }
          this.emit(msg.type, msg.payload);
        } catch {
          // Ignore malformed frames
        }
      };
    });
  }

  private sendPing() {
    this.send('ping', { clientTime: Date.now() });
  }

  private stopPing() {
    if (this.pingTimer !== null) {
      window.clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }

  send(type: string, payload?: any) {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
    this.ws.send(JSON.stringify(payload !== undefined ? { type, payload } : { type }));
  }

  get connected(): boolean {
    return this.ws !== null && this.ws.readyState === WebSocket.OPEN;
  }

  close() {
    this.stopPing();
    if (this.ws) {
      const ws = this.ws;
      this.ws = null;
      ws.close();
    }
  }
}

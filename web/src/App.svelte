<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import {
    Copy,
    Check,
    Mic,
    MicOff,
    Video,
    VideoOff,
    Wifi,
    LogOut,
    Lock,
    Crown,
    Clock,
    Sun,
    Moon,
    CalendarClock,
    Play,
    Hand,
    CalendarPlus
  } from 'lucide-svelte';
  import Lobby from './components/Lobby.svelte';
  import Stage from './components/Stage.svelte';
  import SidePanel from './components/SidePanel.svelte';
  import { SyncClient, getDefaultServerUrl, resolveApiUrl, resolveWsUrl } from './lib/ws';
  import { RtcManager } from './lib/rtc';
  import { isAudioFileName, parseMediaUrl } from './lib/media';
  import type {
    ChatMessage,
    DirectMessage,
    KnockPeer,
    MediaState,
    PeerInfo,
    ReactionEvent,
    RoomOptions,
    RoomSnapshot,
    SignalMessage,
    SyncState
  } from './lib/types';

  type ViewMode = 'lobby' | 'preflight' | 'knocking' | 'room';

  let view = $state<ViewMode>('lobby');
  let pendingAction = $state<
    | { kind: 'create'; args: { name: string; roomName: string; password?: string; serverUrl: string; scheduledFor: number; options: RoomOptions } }
    | { kind: 'join'; args: { name: string; inviteToken: string; roomId: string; ownerToken: string; memberToken?: string; password?: string; serverUrl: string; lowData: boolean } }
    | null
  >(null);
  let preflightMicOn = $state(false);
  let preflightCamOn = $state(false);
  let busy = $state(false);
  let error = $state('');
  let initialInviteToken = $state('');
  let initialServerUrl = $state('');
  let knockRoomName = $state('');
  let knockOwnerName = $state('');

  let selfId = $state('');
  let memberToken = $state('');
  let room = $state<RoomSnapshot | null>(null);
  let messages = $state<ChatMessage[]>([]);
  let directMessages = $state<Record<string, DirectMessage[]>>({});
  let unreadDms = $state<Record<string, number>>({});
  let unreadGroup = $state(0);
  let handRaised = $state(false);
  let reactions = $state<ReactionEvent[]>([]);
  let speakingIds = $state<Record<string, boolean>>({});
  let remoteStreams = $state<Record<string, MediaStream>>({});
  let remoteScreenStream = $state<MediaStream | null>(null);
  let localScreenStream = $state<MediaStream | null>(null);
  let localVideoFileUrl = $state<string | null>(null);
  let localCamStream = $state<MediaStream | null>(null);

  let muted = $state(false);
  let camOff = $state(false);
  let lowData = $state(false);
  let voiceDucking = $state(true);
  let hideSyncBadgesLocal = $state(false);
  let cinemaMode = $state(false);
  let theme = $state<'dark' | 'light'>(
    localStorage.getItem('syncorx_theme') === 'light' ? 'light' : 'dark'
  );
  let copiedInvite = $state(false);
  let copiedCode = $state(false);
  let showShareModal = $state(false);
  let shareLinkMode = $state<'default' | '5m' | 'limit'>('default');
  let shareMaxUses = $state(2);
  let shareGenerating = $state(false);
  let generatedShareUrl = $state('');
  let generatedShareNote = $state('');
  let showExitConfirm = $state(false);

  $effect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem('syncorx_theme', theme);
  });

  function toggleTheme() {
    theme = theme === 'dark' ? 'light' : 'dark';
  }

  async function toggleCinema() {
    const next = !cinemaMode;
    cinemaMode = next;
    try {
      if (next && !document.fullscreenElement) {
        await document.documentElement.requestFullscreen();
      } else if (!next && document.fullscreenElement) {
        await document.exitFullscreen();
      }
    } catch {
      // Browser declined native fullscreen; CSS fullscreen layout still applies cleanly.
    }
  }
  let toast = $state('');
  let toastTimer: number | null = null;
  let nowTs = $state(Date.now());
  let rttMs = $state(0);
  let intentionalLeave = false;
  let reconnecting = false;
  let reconnectAttempt = 0;
  let reconnectTimer: number | null = null;
  let activeServerUrl = getDefaultServerUrl();
  let lastDisplayName = '';
  let lastInviteToken = '';

  $effect(() => {
    if (!room || room.scheduledFor <= nowTs) return;
    const t = window.setInterval(() => {
      nowTs = Date.now();
    }, 1000);
    return () => window.clearInterval(t);
  });

  function toIcsDate(ms: number): string {
    return new Date(ms).toISOString().replace(/[-:]/g, '').replace(/\.\d{3}Z$/, 'Z');
  }

  function escapeIcsText(s: string): string {
    return s.replace(/\\/g, '\\\\').replace(/\n/g, '\\n').replace(/,/g, '\\,').replace(/;/g, '\\;');
  }

  function getCalendarDetails() {
    if (!room) return null;
    const startMs = room.scheduledFor;
    const endMs = startMs + 60 * 60 * 1000;
    const title = `${room.name} (SyncorX)`;
    // Privacy rule: only include invite URL in calendar details for the room owner.
    let inviteUrl = '';
    if (isHost && room.inviteToken) {
      const u = new URL(location.href);
      u.searchParams.delete('room');
      u.searchParams.set('i', room.inviteToken);
      inviteUrl = u.toString();
    }
    const desc = inviteUrl
      ? `Hosted by ${room.ownerName} on SyncorX.\nJoin link: ${inviteUrl}`
      : `Hosted by ${room.ownerName} on SyncorX.`;
    return { startMs, endMs, title, desc, inviteUrl };
  }

  function downloadIcsReminder() {
    const info = getCalendarDetails();
    if (!info) return;
    const lines = [
      'BEGIN:VCALENDAR',
      'VERSION:2.0',
      'PRODID:-//SyncorX//Watch Party//EN',
      'BEGIN:VEVENT',
      `UID:${Date.now()}@syncorx`,
      `DTSTAMP:${toIcsDate(Date.now())}`,
      `DTSTART:${toIcsDate(info.startMs)}`,
      `DTEND:${toIcsDate(info.endMs)}`,
      `SUMMARY:${escapeIcsText(info.title)}`,
      `DESCRIPTION:${escapeIcsText(info.desc)}`,
      ...(info.inviteUrl ? [`URL:${info.inviteUrl}`] : []),
      'BEGIN:VALARM',
      'TRIGGER:-PT10M',
      'ACTION:DISPLAY',
      `DESCRIPTION:${escapeIcsText(`${info.title} starts in 10 minutes`)}`,
      'END:VALARM',
      'END:VEVENT',
      'END:VCALENDAR'
    ];
    const blob = new Blob([lines.join('\r\n')], { type: 'text/calendar;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${(room?.name || 'syncorx-room').toLowerCase().replace(/[^a-z0-9]+/g, '-')}.ics`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    showToast('Calendar reminder downloaded');
  }

  function openGoogleCalendar() {
    const info = getCalendarDetails();
    if (!info) return;
    const u = new URL('https://calendar.google.com/calendar/render');
    u.searchParams.set('action', 'TEMPLATE');
    u.searchParams.set('text', info.title);
    u.searchParams.set('dates', `${toIcsDate(info.startMs)}/${toIcsDate(info.endMs)}`);
    u.searchParams.set('details', info.desc);
    window.open(u.toString(), '_blank', 'noopener,noreferrer');
  }

  function formatCountdown(targetMs: number, currentMs: number): string {
    const diff = Math.max(0, Math.floor((targetMs - currentMs) / 1000));
    const d = Math.floor(diff / 86400);
    const h = Math.floor((diff % 86400) / 3600);
    const m = Math.floor((diff % 3600) / 60);
    const s = diff % 60;
    const pad = (n: number) => String(n).padStart(2, '0');
    return d > 0 ? `${d}d ${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(h)}:${pad(m)}:${pad(s)}`;
  }

  let stageRef = $state<{
    applySyncNow: (m?: MediaState, forcedPause?: boolean) => void;
    jumpToTimestamp: (seconds: number) => void;
    getCurrentTime: () => number;
  } | null>(null);

  let localFileVideoEl: HTMLVideoElement | null = null;
  let localAudioCtx: AudioContext | null = null;
  let localAudioSource: MediaElementAudioSourceNode | null = null;
  let localAudioDest: MediaStreamAudioDestinationNode | null = null;
  let canvasRafId: number | null = null;
  let lastMediaType = 'none';

  const ws = new SyncClient();
  const rtc = new RtcManager({
    sendSignal: (to, channel, kind, data) => {
      ws.send('signal', { to, channel, kind, data });
    },
    onRemoteCamStream: (peerId, stream) => {
      const next = { ...remoteStreams };
      if (stream) next[peerId] = stream;
      else delete next[peerId];
      remoteStreams = next;
    },
    onRemoteScreenStream: (stream) => {
      remoteScreenStream = stream;
    },
    onSpeakingChange: (peerId, speaking) => {
      speakingIds = { ...speakingIds, [peerId]: speaking };
    }
  });

  const isHost = $derived(room !== null && room.hostId !== '' && selfId === room.hostId);
  const isPresenter = $derived(room !== null && selfId === room.presenterId);
  const presenterName = $derived(
    room?.peers.find((p) => p.id === room?.presenterId)?.name ?? (room?.ownerName || 'Presenter')
  );
  const duckingActive = $derived(
    voiceDucking && Object.values(speakingIds).some(Boolean)
  );
  const visibleKnocks = $derived<KnockPeer[]>(room?.knocks ?? []);

  // L-shaped video tile grid: first 4 along bottom (left -> right), 5+ stack UP the right edge.
  const peerCount = $derived(room?.peers.length ?? 0);
  const bottomPeers = $derived<PeerInfo[]>(room ? room.peers.slice(0, 4) : []);
  const rightPeers = $derived<PeerInfo[]>(room && room.peers.length > 4 ? room.peers.slice(4) : []);
  const tileSizeClass = $derived(
    peerCount <= 2 ? 'size-lg' : peerCount <= 4 ? 'size-md' : 'size-compact'
  );

  function saveScheduledRoom(snap: RoomSnapshot, isOwner: boolean) {
    if (!snap.scheduledFor || snap.scheduledFor <= 0) return;
    const tok = snap.inviteToken || lastInviteToken;
    if (!tok) return;
    try {
      const raw = localStorage.getItem('syncorx_scheduled');
      const list: Array<{
        inviteToken: string;
        name: string;
        ownerName: string;
        scheduledFor: number;
        isOwner: boolean;
      }> = raw ? JSON.parse(raw) : [];
      const filtered = list.filter((it) => it.inviteToken !== tok && it.scheduledFor + 30 * 60 * 1000 > Date.now());
      filtered.unshift({
        inviteToken: tok,
        name: snap.name,
        ownerName: snap.ownerName,
        scheduledFor: snap.scheduledFor,
        isOwner
      });
      localStorage.setItem('syncorx_scheduled', JSON.stringify(filtered.slice(0, 12)));
    } catch {
      // Ignore storage errors
    }
  }

  function removeSavedSchedule(tok: string) {
    if (!tok) return;
    try {
      const raw = localStorage.getItem('syncorx_scheduled');
      if (!raw) return;
      const list = JSON.parse(raw).filter((it: any) => it.inviteToken !== tok);
      localStorage.setItem('syncorx_scheduled', JSON.stringify(list));
    } catch {
      // Ignore
    }
  }

  function saveOwnerToken(inviteToken: string, ownerToken: string) {
    if (!inviteToken) return;
    const key = `syncorx_owner_${inviteToken}`;
    if (ownerToken) {
      localStorage.setItem(key, ownerToken);
    } else {
      localStorage.removeItem(key);
    }
  }

  function showToast(text: string) {
    toast = text;
    if (toastTimer !== null) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => (toast = ''), 2800);
  }

  function bindWsHandlers() {
    ws.on(
      'room_joined',
      async (payload: {
        selfId: string;
        ownerToken?: string;
        memberToken?: string;
        room: RoomSnapshot;
        serverTime: number;
      }) => {
        selfId = payload.selfId;
        room = payload.room;
        if (payload.ownerToken) {
          saveOwnerToken(payload.room.inviteToken, payload.ownerToken);
        }
        if (payload.room.inviteToken) {
          lastInviteToken = payload.room.inviteToken;
        }
        if (payload.room.scheduledFor > 0) {
          saveScheduledRoom(payload.room, !!payload.ownerToken || payload.room.hostId === payload.selfId);
        }
        const selfPeer = payload.room.peers.find((p) => p.id === selfId);
        if (selfPeer?.name) lastDisplayName = selfPeer.name;

        // Save private per-tab memberToken so reloads & uploads always work.
        if (payload.memberToken) {
          memberToken = payload.memberToken;
          try {
            sessionStorage.setItem('syncorx_member', payload.memberToken);
          } catch {
            // Keep in memory if storage is blocked
          }
        }
        lowData = selfPeer?.lowData ?? payload.room.options.defaultLowData;
        // Preserve the user's preflight Video OFF choice (only force off if Low-Data is on).
        if (lowData) camOff = true;
        // Preserve existing chat/DM history on seamless mobile background reconnect.
        if (!reconnecting) {
          messages = [];
          directMessages = {};
          unreadDms = {};
          unreadGroup = 0;
          handRaised = false;
          reactions = [];
        } else {
          showToast('Reconnected');
        }
        reconnecting = false;
        reconnectAttempt = 0;
        if (reconnectTimer !== null) {
          window.clearTimeout(reconnectTimer);
          reconnectTimer = null;
        }
        intentionalLeave = false;
        view = 'room';
        busy = false;
        error = '';

        // Keep invite token in URL ONLY for the owner so non-owners cannot re-share it.
        const u = new URL(location.href);
        u.searchParams.delete('room');
        if (payload.room.inviteToken) {
          u.searchParams.set('i', payload.room.inviteToken);
        } else {
          u.searchParams.delete('i');
        }
        history.replaceState(null, '', u.toString());

        rtc.setSelfId(selfId);
        const mediaRes = await rtc.initLocalMedia(lowData, muted, camOff);
        localCamStream = rtc.getLocalCamStream();
        if (!mediaRes.hasVideo) camOff = true;
        if (!mediaRes.hasAudio) muted = true;
        ws.send('media_state', { muted, camOff, lowData });

        for (const p of payload.room.peers) {
          if (p.id !== selfId) {
            rtc.connectCamPeer(p.id);
          }
        }
        lastMediaType = payload.room.media.type;
      }
    );

    ws.on('owner_token', (payload: { inviteToken: string; ownerToken: string }) => {
      saveOwnerToken(payload.inviteToken, payload.ownerToken);
      const u = new URL(location.href);
      if (payload.ownerToken && payload.inviteToken) {
        u.searchParams.set('i', payload.inviteToken);
        showToast('You are now the room owner');
      } else {
        u.searchParams.delete('i');
        showToast('Room ownership transferred');
      }
      history.replaceState(null, '', u.toString());
    });

    ws.on('knock_waiting', (payload: { roomName: string; ownerName?: string }) => {
      knockRoomName = payload.roomName;
      knockOwnerName = payload.ownerName || 'Host';
      view = 'knocking';
      busy = false;
    });

    ws.on('knock_denied', (payload: { reason: string }) => {
      view = 'lobby';
      error = payload.reason || 'Join request declined.';
      busy = false;
      ws.close();
    });

    ws.on('knock_request', (payload: { peer: KnockPeer }) => {
      if (!room) return;
      const existing = room.knocks ?? [];
      if (!existing.some((k) => k.id === payload.peer.id)) {
        room = { ...room, knocks: [...existing, payload.peer] };
        showToast(`${payload.peer.name} is knocking to join`);
      }
    });

    ws.on('knock_resolved', (payload: { peerId: string }) => {
      if (!room?.knocks) return;
      room = { ...room, knocks: room.knocks.filter((k) => k.id !== payload.peerId) };
    });

    ws.on('room_update', (payload: { room: RoomSnapshot }) => {
      const prevType = lastMediaType;
      const next = payload.room;
      room = next;
      lastMediaType = next.media.type;

      if (prevType !== 'none' && next.media.type === 'none') {
        stopLocalBroadcastOnly();
        rtc.stopScreenReceive();
      } else if ((prevType === 'screen' || prevType === 'local') && next.presenterId !== selfId) {
        stopLocalBroadcastOnly();
      }
    });

    ws.on('peer_joined', (payload: { peer: PeerInfo }) => {
      if (!room) return;
      if (!room.peers.some((p) => p.id === payload.peer.id)) {
        room = { ...room, peers: [...room.peers, payload.peer] };
      }
      rtc.connectCamPeer(payload.peer.id);
      if (room.presenterId === selfId && localScreenStream) {
        rtc.sendScreenToPeer(payload.peer.id);
      }
    });

    ws.on('peer_left', (payload: { peerId: string }) => {
      rtc.removePeer(payload.peerId);
      const nextSpeaking = { ...speakingIds };
      delete nextSpeaking[payload.peerId];
      speakingIds = nextSpeaking;
    });

    ws.on('peer_updated', (payload: { peer: PeerInfo }) => {
      if (!room) return;
      const prev = room.peers.find((p) => p.id === payload.peer.id);
      room = {
        ...room,
        peers: room.peers.map((p) => (p.id === payload.peer.id ? payload.peer : p))
      };
      if (payload.peer.id === selfId) {
        handRaised = payload.peer.handRaised;
      }
      if (prev && !prev.handRaised && payload.peer.handRaised && payload.peer.id !== selfId) {
        showToast(`${payload.peer.name} raised their hand`);
      }
      if (prev && prev.camOff && !payload.peer.camOff && payload.peer.id !== selfId) {
        rtc.refreshRemoteCam(payload.peer.id);
      }
    });

    ws.on('playback_sync', (payload: { media: MediaState; forcedPause?: boolean }) => {
      if (!room) return;
      room = { ...room, media: payload.media };
      if (payload.forcedPause || room.options.autoSync) {
        stageRef?.applySyncNow(payload.media, !!payload.forcedPause);
      }
    });

    ws.on('sync_heartbeat', (payload: { media: MediaState }) => {
      if (!room) return;
      room = { ...room, media: payload.media };
    });

    ws.on('room_started', () => {
      if (!room) return;
      removeSavedSchedule(room.inviteToken || lastInviteToken);
      room = { ...room, scheduledFor: 0 };
      showToast('Room is now live!');
    });

    ws.on('chat_message', (msg: ChatMessage) => {
      const normalized = msg.attachment
        ? { ...msg, attachment: { ...msg.attachment, url: resolveApiUrl(activeServerUrl, msg.attachment.url) } }
        : msg;
      messages = [...messages.slice(-199), normalized];
      if (!msg.system && msg.senderId !== selfId) {
        unreadGroup += 1;
      }
    });

    ws.on('dm_message', (dm: DirectMessage) => {
      const normalized = dm.attachment
        ? { ...dm, attachment: { ...dm.attachment, url: resolveApiUrl(activeServerUrl, dm.attachment.url) } }
        : dm;
      const otherId = dm.senderId === selfId ? dm.toId : dm.senderId;
      const list = directMessages[otherId] ?? [];
      directMessages = {
        ...directMessages,
        [otherId]: [...list.slice(-199), normalized]
      };
      if (dm.senderId !== selfId) {
        unreadDms = { ...unreadDms, [otherId]: (unreadDms[otherId] ?? 0) + 1 };
        showToast(`Private message from ${dm.senderName}`);
      }
    });

    ws.on('reaction', (ev: ReactionEvent) => {
      reactions = [...reactions, ev];
      window.setTimeout(() => {
        reactions = reactions.filter((r) => r.id !== ev.id);
      }, 2500);
    });

    ws.on('mute_all', (payload: { byName: string }) => {
      if (!muted) {
        muted = true;
        rtc.setMuted(true);
        ws.send('media_state', { muted: true });
        showToast(`${payload.byName} muted everyone`);
      }
    });

    ws.on('signal', (msg: SignalMessage) => {
      rtc.handleSignal(msg);
    });

    ws.on('pong', () => {
      rttMs = ws.rttMs;
    });

    ws.on('kicked', (payload: { reason?: string }) => {
      intentionalLeave = true;
      memberToken = '';
      try {
        sessionStorage.removeItem('syncorx_member');
      } catch {
        // Ignore
      }
      cleanupSession();
      view = 'lobby';
      error = payload.reason || 'You were removed by the room owner.';
      const u = new URL(location.href);
      u.searchParams.delete('i');
      u.searchParams.delete('room');
      history.replaceState(null, '', u.toString());
    });

    ws.on('invite_created', async (payload: { inviteToken: string; expiresAt: number; maxUses: number }) => {
      shareGenerating = false;
      const u = new URL(location.href);
      u.searchParams.delete('room');
      u.searchParams.set('i', payload.inviteToken);
      const link = u.toString();
      generatedShareUrl = link;
      if (payload.expiresAt > 0 && payload.maxUses > 0) {
        generatedShareNote = `Expires in 5 min · max ${payload.maxUses} user${payload.maxUses === 1 ? '' : 's'}`;
      } else if (payload.expiresAt > 0) {
        generatedShareNote = 'Expires in 5 minutes';
      } else if (payload.maxUses > 0) {
        generatedShareNote = `Valid for ${payload.maxUses} user${payload.maxUses === 1 ? '' : 's'}`;
      } else {
        generatedShareNote = 'No expiry or user limit';
      }
      try {
        await navigator.clipboard.writeText(link);
        copiedInvite = true;
        showToast('Link copied');
        window.setTimeout(() => (copiedInvite = false), 1800);
      } catch {
        showToast('Link ready — tap Copy');
      }
    });

    ws.on('error', (payload: { code?: string; message?: string }) => {
      shareGenerating = false;
      if (payload.code === 'room_not_found') {
        sessionStorage.removeItem('syncorx_member');
      }
      if (payload.code === 'password_required' || payload.code === 'wrong_password') {
        if (lastInviteToken && !initialInviteToken) {
          initialInviteToken = lastInviteToken;
        }
        view = 'lobby';
      }
      error = payload.message || 'Something went wrong.';
      busy = false;
    });

    ws.on('_close', () => {
      if (view === 'room' && !intentionalLeave && memberToken) {
        scheduleReconnect();
      }
    });
  }

  function scheduleReconnect(immediate = false) {
    if (intentionalLeave || view !== 'room' || !memberToken || ws.connected) return;
    if (reconnectTimer !== null) {
      window.clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    if (!reconnecting) {
      reconnecting = true;
      showToast('Reconnecting...');
    }
    const delay = immediate ? 150 : Math.min(8000, 1000 * Math.pow(1.6, reconnectAttempt));
    reconnectAttempt += 1;
    reconnectTimer = window.setTimeout(async () => {
      reconnectTimer = null;
      if (intentionalLeave || view !== 'room' || !memberToken || ws.connected) return;
      try {
        await ws.connect(resolveWsUrl(activeServerUrl));
        const savedOwner = lastInviteToken ? localStorage.getItem(`syncorx_owner_${lastInviteToken}`) || '' : '';
        ws.send('join_room', {
          inviteToken: lastInviteToken,
          roomId: '',
          ownerToken: savedOwner,
          memberToken,
          name: lastDisplayName || localStorage.getItem('syncorx_name')?.trim() || 'Guest',
          lowData
        });
      } catch {
        scheduleReconnect(false);
      }
    }, delay);
  }

  onMount(() => {
    const params = new URLSearchParams(location.search);
    const inv = params.get('i');
    const srv = params.get('server') ?? '';
    if (srv) initialServerUrl = srv;
    bindWsHandlers();

    // Load dynamic STUN/TURN configuration from backend env vars (zero hardcoded secrets).
    fetch(resolveApiUrl(initialServerUrl || activeServerUrl, '/api/config'))
      .then((r) => (r.ok ? r.json() : null))
      .then((cfg) => {
        if (cfg?.iceServers) rtc.setIceServers(cfg.iceServers);
      })
      .catch(() => {});

    const onFsChange = () => {
      if (!document.fullscreenElement && cinemaMode) {
        cinemaMode = false;
      }
    };
    const onResume = () => {
      if (document.visibilityState === 'visible' && view === 'room' && !intentionalLeave && !ws.connected) {
        scheduleReconnect(true);
      }
    };
    document.addEventListener('fullscreenchange', onFsChange);
    document.addEventListener('visibilitychange', onResume);
    window.addEventListener('online', onResume);

    // Auto-rejoin silently on reload (e.g. mobile "Desktop site") via memberToken;
    // fresh invite links go through the Mic/Video preflight card first.
    const savedMemberToken = sessionStorage.getItem('syncorx_member') || '';
    if (savedMemberToken) {
      const savedName = localStorage.getItem('syncorx_name')?.trim() || 'Guest';
      const savedOwnerToken = inv ? localStorage.getItem(`syncorx_owner_${inv}`) || '' : '';
      pendingAction = {
        kind: 'join',
        args: {
          name: savedName,
          inviteToken: inv ?? '',
          roomId: '',
          ownerToken: savedOwnerToken,
          memberToken: savedMemberToken,
          serverUrl: srv,
          lowData: false
        }
      };
      preflightMicOn = false;
      preflightCamOn = false;
      confirmPreflightAndEnter();
    } else if (inv) {
      initialInviteToken = inv;
      const savedName = localStorage.getItem('syncorx_name')?.trim() || 'Guest';
      const savedOwnerToken = localStorage.getItem(`syncorx_owner_${inv}`) || '';
      if (savedOwnerToken) {
        handleJoin({
          name: savedName,
          inviteToken: inv,
          roomId: '',
          ownerToken: savedOwnerToken,
          serverUrl: srv,
          lowData: false
        });
      } else {
        // Check if this room requires a password before jumping straight into preflight.
        fetch(resolveApiUrl(srv || activeServerUrl, `/api/invite/${encodeURIComponent(inv)}`))
          .then((r) => (r.ok ? r.json() : null))
          .then((info) => {
            if (info?.hasPassword) {
              view = 'lobby';
              return;
            }
            handleJoin({
              name: savedName,
              inviteToken: inv,
              roomId: '',
              ownerToken: '',
              serverUrl: srv,
              lowData: false
            });
          })
          .catch(() => {
            handleJoin({
              name: savedName,
              inviteToken: inv,
              roomId: '',
              ownerToken: '',
              serverUrl: srv,
              lowData: false
            });
          });
      }
    }

    return () => {
      document.removeEventListener('fullscreenchange', onFsChange);
      document.removeEventListener('visibilitychange', onResume);
      window.removeEventListener('online', onResume);
    };
  });

  onDestroy(() => {
    cleanupSession();
  });

  function stopLocalBroadcastOnly() {
    if (canvasRafId !== null) {
      cancelAnimationFrame(canvasRafId);
      canvasRafId = null;
    }
    if (localAudioSource) {
      try {
        localAudioSource.disconnect();
      } catch {
        // Ignore
      }
      localAudioSource = null;
    }
    if (localAudioCtx) {
      localAudioCtx.close().catch(() => {});
      localAudioCtx = null;
    }
    localAudioDest = null;
    rtc.stopScreenBroadcast(true);
    localScreenStream = null;
    localFileVideoEl = null;
    if (localVideoFileUrl) {
      URL.revokeObjectURL(localVideoFileUrl);
      localVideoFileUrl = null;
    }
  }

  function cleanupSession() {
    stopLocalBroadcastOnly();
    rtc.destroy();
    ws.close();
    localCamStream = null;
    remoteStreams = {};
    remoteScreenStream = null;
    speakingIds = {};
    room = null;
    selfId = '';
  }

  function handleCreate(args: {
    name: string;
    roomName: string;
    password?: string;
    serverUrl: string;
    scheduledFor: number;
    options: RoomOptions;
  }) {
    // First ask user ONLY for Microphone & Camera (on/off) before entering.
    pendingAction = { kind: 'create', args };
    preflightMicOn = false;
    preflightCamOn = false;
    view = 'preflight';
    error = '';
  }

  function handleJoin(args: {
    name: string;
    inviteToken: string;
    roomId: string;
    ownerToken: string;
    memberToken?: string;
    password?: string;
    serverUrl: string;
    lowData: boolean;
  }) {
    // First ask user ONLY for Microphone & Camera (on/off) before entering.
    if (args.inviteToken) {
      initialInviteToken = args.inviteToken;
    } else if (args.roomId) {
      initialInviteToken = args.roomId;
    }
    pendingAction = { kind: 'join', args };
    preflightMicOn = false;
    preflightCamOn = !args.lowData && false;
    view = 'preflight';
    error = '';
  }

  async function confirmPreflightAndEnter() {
    if (!pendingAction) return;
    muted = !preflightMicOn;
    camOff = !preflightCamOn;
    const action = pendingAction;
    pendingAction = null;
    activeServerUrl = action.args.serverUrl;
    lastDisplayName = action.args.name;
    intentionalLeave = false;
    reconnecting = false;
    busy = true;
    error = '';
    view = 'lobby';

    if (action.kind === 'create') {
      try {
        await ws.connect(resolveWsUrl(action.args.serverUrl));
        ws.send('create_room', {
          name: action.args.name,
          roomName: action.args.roomName,
          password: action.args.password ?? '',
          scheduledFor: action.args.scheduledFor,
          options: action.args.options
        });
      } catch (err: any) {
        error = err?.message || 'Unable to connect to server.';
        busy = false;
      }
    } else {
      try {
        await ws.connect(resolveWsUrl(action.args.serverUrl));
        ws.send('join_room', {
          inviteToken: action.args.inviteToken,
          roomId: action.args.roomId,
          ownerToken: action.args.ownerToken,
          memberToken: action.args.memberToken ?? '',
          password: action.args.password ?? '',
          name: action.args.name,
          lowData: action.args.lowData
        });
      } catch (err: any) {
        error = err?.message || 'Unable to connect to server.';
        busy = false;
      }
    }
  }

  function requestLeave() {
    showExitConfirm = true;
  }

  function leaveRoom() {
    intentionalLeave = true;
    reconnecting = false;
    if (reconnectTimer !== null) {
      window.clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    showExitConfirm = false;
    showShareModal = false;
    initialInviteToken = '';
    memberToken = '';
    try {
      sessionStorage.removeItem('syncorx_member');
    } catch {
      // Ignore
    }
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => {});
    }
    cinemaMode = false;
    cleanupSession();
    view = 'lobby';
    const u = new URL(location.href);
    u.searchParams.delete('i');
    u.searchParams.delete('room');
    history.replaceState(null, '', u.toString());
  }

  async function toggleMute() {
    const wantMuted = !muted;
    if (!wantMuted) {
      const ok = await rtc.ensureAudioTrack(false);
      if (!ok) {
        muted = true;
        showToast(
          location.protocol === 'https:' || location.hostname === 'localhost'
            ? 'Could not access microphone — check permission'
            : 'Mic requires HTTPS on mobile browsers'
        );
        ws.send('media_state', { muted: true });
        return;
      }
    } else {
      rtc.setMuted(true);
    }
    muted = wantMuted;
    localCamStream = rtc.getLocalCamStream();
    ws.send('media_state', { muted });
  }

  async function toggleCam() {
    if (lowData) {
      showToast('Disable Low-Data mode to turn on camera');
      return;
    }
    const wantOff = !camOff;
    const ok = await rtc.setCamOff(wantOff);
    if (!wantOff && !ok) {
      camOff = true;
      showToast(
        location.protocol === 'https:' || location.hostname === 'localhost'
          ? 'Could not access camera — check permission'
          : 'Camera requires HTTPS on mobile browsers'
      );
      ws.send('media_state', { camOff: true });
      return;
    }
    camOff = wantOff;
    localCamStream = rtc.getLocalCamStream();
    ws.send('media_state', { camOff });
  }

  function toggleHand() {
    handRaised = !handRaised;
    ws.send('raise_hand', { raised: handRaised });
    showToast(handRaised ? 'Hand raised' : 'Hand lowered');
  }

  function markDmRead(peerId: string) {
    if (!unreadDms[peerId]) return;
    const next = { ...unreadDms };
    delete next[peerId];
    unreadDms = next;
  }

  async function handleUploadChatFile(file: File): Promise<{ id: string } | null> {
    const MAX_BYTES = 10 * 1024 * 1024;
    if (file.size > MAX_BYTES) {
      showToast('File too large (max 10 MB)');
      return null;
    }
    const token = memberToken || sessionStorage.getItem('syncorx_member') || '';
    if (!token) {
      showToast('Reconnect to upload files');
      return null;
    }
    const fd = new FormData();
    fd.append('file', file);
    try {
      const res = await fetch(resolveApiUrl(activeServerUrl, '/api/upload'), {
        method: 'POST',
        headers: { 'X-Member-Token': token },
        body: fd
      });
      const ct = res.headers.get('content-type') || '';
      if (!ct.includes('application/json')) {
        showToast('Restart syncorx-server to enable uploads');
        return null;
      }
      const data = await res.json();
      if (!res.ok) {
        showToast(data?.error || `Upload failed (${res.status})`);
        return null;
      }
      return data;
    } catch {
      showToast('Upload failed — check connection');
      return null;
    }
  }

  async function toggleLowData() {
    lowData = !lowData;
    if (lowData) camOff = true;
    await rtc.setLowData(lowData, camOff);
    ws.send('media_state', { lowData, camOff });
    showToast(lowData ? 'Audio-Only / Low-Data mode ON' : 'Low-Data mode OFF');
  }

  function handleInviteClick() {
    if (!room || !isHost || !room.inviteToken) return;
    generatedShareUrl = '';
    generatedShareNote = '';
    shareGenerating = false;
    showShareModal = true;
  }

  function generateAndCopyInvite() {
    if (!room || !isHost || !room.inviteToken) return;
    if (shareLinkMode === 'default') {
      copyInviteLink();
      return;
    }
    shareGenerating = true;
    const ttlMinutes = shareLinkMode === '5m' ? 5 : 0;
    const maxUses = shareLinkMode === 'limit' ? Math.max(1, Math.min(50, Math.floor(shareMaxUses) || 1)) : 0;
    ws.send('create_invite', { ttlMinutes, maxUses });
  }

  async function copyGeneratedUrl() {
    if (!generatedShareUrl) return;
    try {
      await navigator.clipboard.writeText(generatedShareUrl);
      copiedInvite = true;
      showToast('Link copied');
      window.setTimeout(() => (copiedInvite = false), 1800);
    } catch {
      showToast('Could not copy link');
    }
  }

  async function copyInviteLink() {
    if (!room || !isHost || !room.inviteToken) return;
    const u = new URL(location.href);
    u.searchParams.delete('room');
    u.searchParams.set('i', room.inviteToken);
    try {
      await navigator.clipboard.writeText(u.toString());
      copiedInvite = true;
      showToast('Link copied');
      window.setTimeout(() => (copiedInvite = false), 1800);
    } catch {
      showToast('Could not copy link');
    }
  }

  async function copyRoomCode() {
    if (!room || !isHost || !room.roomCode) return;
    try {
      await navigator.clipboard.writeText(room.roomCode);
      copiedCode = true;
      showToast('Code copied');
      window.setTimeout(() => (copiedCode = false), 1800);
    } catch {
      showToast(`Code: ${room.roomCode}`);
    }
  }

  function handleSetMediaUrl(rawUrl: string) {
    const parsed = parseMediaUrl(rawUrl);
    if (!parsed) return;
    stopLocalBroadcastOnly();
    ws.send('set_media', {
      type: parsed.type,
      url: parsed.url,
      title: parsed.title,
      startAt: 0
    });
  }

  async function handleStartScreenShare() {
    if (!room || !navigator.mediaDevices?.getDisplayMedia) {
      showToast('Screen sharing is not supported in this browser.');
      return;
    }
    try {
      const stream = await navigator.mediaDevices.getDisplayMedia({
        video: { frameRate: { ideal: 24, max: 30 } },
        audio: true
      });
      stopLocalBroadcastOnly();
      localScreenStream = stream;
      stream.getVideoTracks()[0]?.addEventListener('ended', () => {
        if (localScreenStream === stream) {
          handleStopStream();
        }
      });
      const targetPeers = room.peers.map((p) => p.id).filter((id) => id !== selfId);
      await rtc.startScreenBroadcast(stream, targetPeers);
      ws.send('set_media', {
        type: 'screen',
        url: '',
        title: 'Screen Share',
        startAt: 0
      });
    } catch {
      // User cancelled picker
    }
  }

  function handlePickLocalFile(file: File) {
    if (!room) return;
    stopLocalBroadcastOnly();
    localVideoFileUrl = URL.createObjectURL(file);
    ws.send('set_media', {
      type: 'local',
      url: '',
      title: file.name,
      startAt: 0
    });
  }

  function handleLocalVideoElement(el: HTMLVideoElement | null) {
    if (!el || el === localFileVideoEl) return;
    localFileVideoEl = el;
    el.muted = false;
    el.volume = 1.0;

    // Route local video element audio through Web Audio API so Android Chrome/Brave
    // send a REAL live Opus audio track over WebRTC (video.captureStream() drops audio on Android!).
    let webAudioTracks: MediaStreamTrack[] = [];
    const ensureWebAudio = () => {
      try {
        if (!localAudioCtx) {
          const Ctx = window.AudioContext || (window as any).webkitAudioContext;
          if (Ctx) {
            localAudioCtx = new Ctx();
            localAudioSource = localAudioCtx.createMediaElementSource(el);
            localAudioDest = localAudioCtx.createMediaStreamDestination();
            localAudioSource.connect(localAudioCtx.destination); // Keep local speaker output
            localAudioSource.connect(localAudioDest); // Send live PCM audio to WebRTC
          }
        }
        if (localAudioCtx?.state === 'suspended') {
          localAudioCtx.resume().catch(() => {});
        }
        if (localAudioDest) {
          webAudioTracks = localAudioDest.stream.getAudioTracks();
        }
      } catch {
        // Fallback to raw captureStream audio tracks if Web Audio fails
      }
    };

    let startedBroadcast = false;
    const captureAndBroadcast = async () => {
      if (!room || room.media.type !== 'local' || !isPresenter) return;
      const audioOnly = isAudioFileName(room.media.title);
      if (!audioOnly && (el.videoWidth === 0 || el.videoHeight === 0)) return;

      ensureWebAudio();
      if (startedBroadcast) return;
      startedBroadcast = true;

      try {
        // Use Web Audio tracks first (fixes Android silent media!), fallback to video.captureStream().
        let audioTracks: MediaStreamTrack[] = webAudioTracks;
        if (audioTracks.length === 0) {
          const capVideoFn = (el as any).captureStream || (el as any).mozCaptureStream;
          if (capVideoFn) {
            const raw: MediaStream = capVideoFn.call(el);
            audioTracks = raw.getAudioTracks();
          }
        }

        let outgoingStream: MediaStream;
        if (audioOnly) {
          // Audio-only music: skip canvas loop entirely for near-zero CPU/RAM.
          if (audioTracks.length === 0) {
            startedBroadcast = false;
            showToast('Could not capture audio track on this browser.');
            return;
          }
          outgoingStream = new MediaStream(audioTracks);
        } else {
          // Draw frames onto an offscreen canvas matching exact displayed orientation/aspect ratio.
          if (canvasRafId !== null) {
            cancelAnimationFrame(canvasRafId);
            canvasRafId = null;
          }
          const canvas = document.createElement('canvas');
          const maxDim = 1280;
          const scale = Math.min(1, maxDim / Math.max(el.videoWidth, el.videoHeight));
          canvas.width = Math.max(2, Math.round((el.videoWidth * scale) / 2) * 2);
          canvas.height = Math.max(2, Math.round((el.videoHeight * scale) / 2) * 2);
          const ctx = canvas.getContext('2d');

          if (ctx && typeof canvas.captureStream === 'function') {
            const drawFrame = () => {
              if (!localFileVideoEl || localFileVideoEl !== el) return;
              if (el.videoWidth > 0 && el.videoHeight > 0) {
                const s = Math.min(1, maxDim / Math.max(el.videoWidth, el.videoHeight));
                const w = Math.max(2, Math.round((el.videoWidth * s) / 2) * 2);
                const h = Math.max(2, Math.round((el.videoHeight * s) / 2) * 2);
                if (canvas.width !== w || canvas.height !== h) {
                  canvas.width = w;
                  canvas.height = h;
                }
                ctx.fillStyle = '#000';
                ctx.fillRect(0, 0, canvas.width, canvas.height);
                ctx.drawImage(el, 0, 0, canvas.width, canvas.height);
              }
              canvasRafId = requestAnimationFrame(drawFrame);
            };
            drawFrame();
            const cStream = canvas.captureStream(24);
            outgoingStream = new MediaStream([...cStream.getVideoTracks(), ...audioTracks]);
          } else {
            const capVideoFn = (el as any).captureStream || (el as any).mozCaptureStream;
            if (!capVideoFn) {
              showToast('Local media streaming is not supported on this browser.');
              return;
            }
            const raw: MediaStream = capVideoFn.call(el);
            outgoingStream = new MediaStream([...raw.getVideoTracks(), ...audioTracks]);
          }
        }

        localScreenStream = outgoingStream;
        const targetPeers = room.peers.map((p) => p.id).filter((id) => id !== selfId);
        await rtc.startScreenBroadcast(outgoingStream, targetPeers, true);
      } catch {
        startedBroadcast = false;
        showToast('Could not capture local media stream.');
      }
    };

    el.onplaying = captureAndBroadcast;
    el.onplay = () => {
      if (localAudioCtx?.state === 'suspended') {
        localAudioCtx.resume().catch(() => {});
      }
    };
    el.play().catch(() => {
      showToast('Tap play on the video to start audio & streaming');
    });
  }

  function handleStopStream() {
    stopLocalBroadcastOnly();
    ws.send('set_media', { type: 'none', url: '', title: '', startAt: 0 });
  }

  function attachStream(node: HTMLVideoElement, stream: MediaStream | null | undefined) {
    node.srcObject = stream ?? null;
    if (stream) node.play().catch(() => {});
    return {
      update(next: MediaStream | null | undefined) {
        if (node.srcObject !== (next ?? null)) {
          node.srcObject = next ?? null;
          if (next) node.play().catch(() => {});
        }
      }
    };
  }
</script>

{#snippet tileCard(p: PeerInfo)}
  {@const isSelf = p.id === selfId}
  {@const stream = isSelf ? localCamStream : remoteStreams[p.id]}
  {@const showVideo = !!stream && !p.camOff && !lowData && stream.getVideoTracks().some((t) => t.enabled)}
  <div class="tile" class:speaking={speakingIds[p.id]}>
    {#if stream}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video
        use:attachStream={stream}
        class="tile-video"
        class:hidden={!showVideo}
        autoplay
        playsinline
        muted={isSelf}
      ></video>
    {/if}

    {#if !showVideo}
      <div class="tile-avatar">
        <span>{p.name.slice(0, 2).toUpperCase()}</span>
      </div>
    {/if}

    <div class="tile-overlay">
      <span class="tile-name">
        {#if !isSelf && p.handRaised}<span class="tile-hand" title="Hand raised">✋</span>{/if}
        {#if room && p.id === room.presenterId}<Crown size={10} />{/if}
        {isSelf ? 'You' : p.name}
      </span>
      <div class="tile-controls">
        {#if isSelf}
          <button
            type="button"
            class="tile-hand-btn"
            class:raised={handRaised}
            onclick={toggleHand}
            title={handRaised ? 'Lower hand' : 'Raise hand'}
            aria-label={handRaised ? 'Lower hand' : 'Raise hand'}
          >
            <Hand size={11} />
          </button>
        {/if}
        {#if p.muted}<MicOff size={11} class="tile-mute" />{/if}
      </div>
    </div>
  </div>
{/snippet}

{#if view === 'lobby'}
  {#if busy}
    <div class="room-shell" aria-busy="true" aria-label="Loading SyncorX room">
      <div class="topbar skel-topbar">
        <div class="skel" style="width: 190px; height: 28px;"></div>
        <div class="tb-right">
          <div class="skel" style="width: 74px; height: 30px;"></div>
          <div class="skel" style="width: 34px; height: 30px;"></div>
          <div class="skel" style="width: 34px; height: 30px;"></div>
        </div>
      </div>
      <div class="room-main">
        <div class="stage-column size-lg">
          <div class="stage-top-row">
            <div class="skel" style="flex: 1; height: 100%;"></div>
          </div>
          <div class="peers-bottom-row">
            <div class="skel tile"></div>
            <div class="skel tile"></div>
          </div>
        </div>
        <div class="skel skel-side"></div>
      </div>
    </div>
  {:else}
    <Lobby
      {initialInviteToken}
      {initialServerUrl}
      {theme}
      {busy}
      {error}
      onToggleTheme={toggleTheme}
      onCreate={handleCreate}
      onJoin={handleJoin}
    />
  {/if}
{:else if view === 'preflight' && pendingAction}
  <div class="preflight-shell">
    <div class="preflight-card">
      <h2>Before you enter</h2>
      <p>Choose your microphone and camera state.</p>

      <div class="pf-toggles">
        <button
          type="button"
          class="pf-btn"
          class:on={preflightMicOn}
          onclick={() => (preflightMicOn = !preflightMicOn)}
        >
          {#if preflightMicOn}<Mic size={22} />{:else}<MicOff size={22} />{/if}
          <span>Mic {preflightMicOn ? 'ON' : 'OFF'}</span>
        </button>

        <button
          type="button"
          class="pf-btn"
          class:on={preflightCamOn}
          onclick={() => (preflightCamOn = !preflightCamOn)}
        >
          {#if preflightCamOn}<Video size={22} />{:else}<VideoOff size={22} />{/if}
          <span>Video {preflightCamOn ? 'ON' : 'OFF'}</span>
        </button>
      </div>

      <div class="pf-actions">
        <button
          class="btn"
          type="button"
          onclick={() => {
            pendingAction = null;
            view = 'lobby';
          }}
        >
          Back
        </button>
        <button class="btn btn-primary" type="button" onclick={confirmPreflightAndEnter}>
          Enter Room
        </button>
      </div>
    </div>
  </div>
{:else if view === 'knocking'}
  <div class="knock-wait">
    <div class="knock-card">
      <div class="knock-icon"><Clock size={28} /></div>
      <h2>Waiting for host approval</h2>
      <p><strong>{knockRoomName}</strong> (hosted by {knockOwnerName}) is locked. You'll enter once admitted.</p>
      <button class="btn" type="button" onclick={leaveRoom}>Cancel</button>
    </div>
  </div>
{:else if room}
  <div class="room-shell" class:cinema={cinemaMode}>
    {#if !cinemaMode}
      <header class="topbar">
      <div class="tb-left">
        <div class="tb-logo"><img src="/icon.svg" alt="SyncorX" width="30" height="30" /></div>
        <div class="tb-title">
          <span class="rname">{room.name}</span>
          <span class="rowner">Hosted by <strong>{room.ownerName}</strong></span>
        </div>
        {#if room.ownerAway}
          <span class="badge badge-warn">Owner away</span>
        {/if}
        {#if room.options.locked}
          <span class="badge badge-warn"><Lock size={10} /> Locked</span>
        {/if}
        <span class="badge" class:badge-ok={room.options.autoSync}>
          {room.options.autoSync ? 'Auto-Sync ON' : 'Free Mode'}
        </span>
        <span
          class="ping-dot"
          class:good={rttMs < 120}
          class:mid={rttMs >= 120 && rttMs < 300}
          class:bad={rttMs >= 300}
          title={rttMs > 0 ? `Ping: ${Math.round(rttMs)} ms` : 'Connected'}
          aria-label={rttMs > 0 ? `Ping ${Math.round(rttMs)} milliseconds` : 'Connected'}
        ></span>
      </div>

      <div class="tb-right">
        {#if isHost && room.inviteToken}
          <button class="btn btn-sm" type="button" onclick={handleInviteClick}>
            {#if copiedInvite && room.options.inviteMode !== 'code_and_link'}
              <Check size={13} /> Copied
            {:else}
              <Copy size={13} /> Invite
            {/if}
          </button>
        {/if}

        <button
          class="btn btn-sm"
          class:btn-active={lowData}
          type="button"
          onclick={toggleLowData}
          title="Audio-Only / Low-Data Mode"
        >
          <Wifi size={13} /> <span class="hide-xs">{lowData ? 'Low-Data ON' : 'Low-Data'}</span>
        </button>

        <button
          class="btn btn-icon"
          class:btn-danger={muted}
          type="button"
          onclick={toggleMute}
          title={muted ? 'Unmute' : 'Mute'}
        >
          {#if muted}<MicOff size={15} />{:else}<Mic size={15} />{/if}
        </button>

        <button
          class="btn btn-icon"
          class:btn-danger={camOff}
          type="button"
          onclick={toggleCam}
          title={camOff ? 'Turn camera on' : 'Turn camera off'}
        >
          {#if camOff}<VideoOff size={15} />{:else}<Video size={15} />{/if}
        </button>

        <button
          class="btn btn-icon"
          type="button"
          onclick={toggleTheme}
          title={theme === 'dark' ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
        >
          {#if theme === 'dark'}<Sun size={15} />{:else}<Moon size={15} />{/if}
        </button>

        <button class="btn btn-danger btn-icon" type="button" onclick={requestLeave} title="Leave room">
          <LogOut size={15} />
        </button>
      </div>
    </header>
    {/if}

    <main class="room-main">
      <!-- L-Shaped Stage + Dynamic Video Tiles Column -->
      <div class="stage-column {tileSizeClass}">
        {#if room.scheduledFor > nowTs}
          <div class="sched-banner">
            <div class="sched-icon"><CalendarClock size={30} /></div>
            <h2>{room.name} is scheduled</h2>
            <p class="sched-time">
              {new Date(room.scheduledFor).toLocaleString([], {
                weekday: 'short',
                month: 'short',
                day: 'numeric',
                hour: '2-digit',
                minute: '2-digit'
              })}
            </p>
            <div class="sched-clock">{formatCountdown(room.scheduledFor, nowTs)}</div>
            <p class="sched-sub">
              {#if isHost}
                Share the invite link now — the room opens automatically when the timer hits zero.
              {:else}
                Waiting for {room.ownerName} to start the watch party. You'll enter automatically.
              {/if}
            </p>
            <div class="sched-actions">
              <button class="btn" type="button" onclick={downloadIcsReminder} title="Download .ics file with 10-min reminder">
                <CalendarPlus size={14} /> Add to Calendar
              </button>
              <button class="btn" type="button" onclick={openGoogleCalendar} title="Open pre-filled event in Google Calendar">
                Google Calendar
              </button>
              {#if isHost && room.inviteToken}
                <button class="btn" type="button" onclick={handleInviteClick}>
                  {#if copiedInvite && room.options.inviteMode !== 'code_and_link'}
                    <Check size={14} /> Copied
                  {:else}
                    <Copy size={14} /> Copy Invite
                  {/if}
                </button>
                <button class="btn btn-primary" type="button" onclick={() => ws.send('start_room')}>
                  <Play size={14} /> Start Now
                </button>
              {/if}
            </div>
          </div>
        {:else}
          <div class="stage-top-row">
          <div class="stage-area">
            <Stage
              bind:this={stageRef}
              media={room.media}
              options={room.options}
              {isPresenter}
              {isHost}
              {presenterName}
              serverOffsetMs={ws.serverOffsetMs}
              {remoteScreenStream}
              {localScreenStream}
              {localVideoFileUrl}
              {duckingActive}
              {cinemaMode}
              {reactions}
              onSetMediaUrl={handleSetMediaUrl}
              onStartScreenShare={handleStartScreenShare}
              onPickLocalFile={handlePickLocalFile}
              onStopStream={handleStopStream}
              onPlayback={(action, time, rate) => ws.send('playback', { action, time, rate })}
              onQueueNext={() => ws.send('queue_next')}
              onSyncStatus={(state: SyncState, drift: number) => ws.send('sync_status', { state, drift })}
              onToggleCinema={toggleCinema}
              onLocalVideoElement={handleLocalVideoElement}
            />
          </div>

          <!-- Vertical leg of L-shape: grows bottom-right -> top-right corner -->
          {#if rightPeers.length > 0}
            <div class="peers-right-col">
              {#each rightPeers as p (p.id)}
                {@render tileCard(p)}
              {/each}
            </div>
          {/if}
        </div>

        <!-- Horizontal leg of L-shape: grows bottom-left -> bottom-right -->
        <div class="peers-bottom-row">
          {#each bottomPeers as p (p.id)}
            {@render tileCard(p)}
          {/each}
        </div>
        {/if}
      </div>

      {#if !cinemaMode}
        <SidePanel
          {selfId}
          hostId={room.hostId}
          presenterId={room.presenterId}
          peers={room.peers}
          knocks={visibleKnocks}
          options={room.options}
          queue={room.media.queue}
          {messages}
          {directMessages}
          {unreadDms}
          {unreadGroup}
          {speakingIds}
          {voiceDucking}
          {hideSyncBadgesLocal}
          onSendChat={(text, attachmentId) => ws.send('chat', { text, attachmentId })}
          onSendDM={(toPeerId, text, attachmentId) => ws.send('dm', { to: toPeerId, text, attachmentId })}
          onUploadFile={handleUploadChatFile}
          onMarkDmRead={markDmRead}
          onMarkGroupRead={() => (unreadGroup = 0)}
          onLowerHand={(peerId) => ws.send('lower_hand', { peerId })}
          onSendReaction={(emoji) => ws.send('reaction', { emoji })}
          onJumpTimestamp={(seconds) => stageRef?.jumpToTimestamp(seconds)}
          onQueueAdd={(url, title, type) => ws.send('queue_add', { url, title, type })}
          onQueueRemove={(id) => ws.send('queue_remove', { id })}
          onQueuePlayItem={(id) => ws.send('queue_play_item', { id })}
          onSetPresenter={(peerId) => ws.send('set_presenter', { peerId })}
          onTransferOwner={(peerId) => ws.send('transfer_owner', { peerId })}
          onKickPeer={(peerId) => ws.send('kick_peer', { peerId })}
          onApproveKnock={(peerId) => ws.send('approve_knock', { peerId })}
          onDenyKnock={(peerId) => ws.send('deny_knock', { peerId })}
          onSetOptions={(patch) => ws.send('set_options', patch)}
          onPauseAll={() => ws.send('pause_all', { time: stageRef?.getCurrentTime() ?? 0 })}
          onMuteAll={() => ws.send('mute_all')}
          onToggleVoiceDucking={() => (voiceDucking = !voiceDucking)}
          onToggleHideSyncBadges={() => (hideSyncBadgesLocal = !hideSyncBadgesLocal)}
        />
      {/if}
    </main>

    {#if showExitConfirm}
      <div class="modal-backdrop" role="dialog" aria-modal="true" aria-label="Confirm exit">
        <div class="modal-card">
          <h3>Leave this room?</h3>
          <p>
            {#if isHost}
              Are you sure you want to exit? Your ownership stays reserved if you return.
            {:else}
              Are you sure you want to exit this room?
            {/if}
          </p>
          <div class="modal-actions">
            <button class="btn" type="button" onclick={() => (showExitConfirm = false)}>Cancel</button>
            <button class="btn btn-danger" type="button" onclick={leaveRoom}>Continue</button>
          </div>
        </div>
      </div>
    {/if}

    {#if showShareModal && isHost}
      <div class="modal-backdrop" role="dialog" aria-modal="true" aria-label="Share room">
        <div class="modal-card share-modal">
          <h3>Share Room</h3>
          <p>Choose how long your invite link stays valid before copying.</p>

          {#if room.roomCode}
            <div class="share-code-box">
              <span class="share-code">{room.roomCode}</span>
              <button class="btn btn-sm" type="button" onclick={copyRoomCode}>
                {#if copiedCode}<Check size={13} /> Copied{:else}<Copy size={13} /> Copy Code{/if}
              </button>
            </div>
          {/if}

          <div class="share-opts">
            <button
              type="button"
              class="share-opt"
              class:on={shareLinkMode === 'default'}
              onclick={() => { shareLinkMode = 'default'; generatedShareUrl = ''; }}
            >
              Standard link
            </button>
            <button
              type="button"
              class="share-opt"
              class:on={shareLinkMode === '5m'}
              onclick={() => { shareLinkMode = '5m'; generatedShareUrl = ''; }}
            >
              5 min only
            </button>
            <button
              type="button"
              class="share-opt"
              class:on={shareLinkMode === 'limit'}
              onclick={() => { shareLinkMode = 'limit'; generatedShareUrl = ''; }}
            >
              Max N users
            </button>
          </div>

          {#if shareLinkMode === 'limit'}
            <label class="share-limit-row">
              <span>Allow up to</span>
              <input type="number" min="1" max="50" bind:value={shareMaxUses} />
              <span>user{shareMaxUses === 1 ? '' : 's'}</span>
            </label>
          {/if}

          {#if generatedShareUrl}
            <div class="share-result">
              <span class="share-note">{generatedShareNote}</span>
              <button class="btn btn-sm" type="button" onclick={copyGeneratedUrl}>
                {#if copiedInvite}<Check size={13} /> Copied{:else}<Copy size={13} /> Copy{/if}
              </button>
            </div>
          {/if}

          <div class="modal-actions">
            <button class="btn" type="button" onclick={() => (showShareModal = false)}>Close</button>
            <button class="btn btn-primary" type="button" disabled={shareGenerating} onclick={generateAndCopyInvite}>
              {#if shareGenerating}
                Creating...
              {:else if copiedInvite}
                <Check size={13} /> Link copied
              {:else}
                <Copy size={13} /> Copy Link
              {/if}
            </button>
          </div>
        </div>
      </div>
    {/if}

    {#if cinemaMode}
      <div class="cinema-fab">
        <button
          class="btn btn-icon"
          class:btn-danger={muted}
          type="button"
          onclick={toggleMute}
          title={muted ? 'Unmute' : 'Mute'}
          aria-label={muted ? 'Unmute microphone' : 'Mute microphone'}
        >
          {#if muted}<MicOff size={15} />{:else}<Mic size={15} />{/if}
        </button>
        <button
          class="btn btn-icon"
          class:btn-danger={camOff}
          type="button"
          onclick={toggleCam}
          title={camOff ? 'Turn camera on' : 'Turn camera off'}
          aria-label={camOff ? 'Turn camera on' : 'Turn camera off'}
        >
          {#if camOff}<VideoOff size={15} />{:else}<Video size={15} />{/if}
        </button>
      </div>
    {/if}

    {#if toast}
      <div class="toast">{toast}</div>
    {/if}
  </div>
{/if}

<style>
  .room-shell {
    width: 100%;
    max-width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg);
    padding: 8px;
    gap: 8px;
    overflow: hidden;
  }

  .topbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: max(7px, env(safe-area-inset-top)) max(12px, env(safe-area-inset-right)) 7px max(12px, env(safe-area-inset-left));
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border);
    border-radius: 2px;
    flex-shrink: 0;
  }

  .tb-left,
  .tb-right {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .tb-logo {
    width: 30px;
    height: 30px;
    border-radius: 6px;
    display: grid;
    place-items: center;
    overflow: hidden;
    flex-shrink: 0;
  }

  .tb-logo img {
    width: 100%;
    height: 100%;
    display: block;
  }

  .tb-title {
    display: flex;
    align-items: baseline;
    gap: 9px;
    min-width: 0;
  }

  .rname {
    font-weight: 700;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .rowner {
    font-size: 12px;
    color: var(--text-dim);
    white-space: nowrap;
  }

  .rowner strong {
    color: var(--text);
    font-weight: 600;
  }

  .ping-dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    flex-shrink: 0;
    background: var(--text-muted);
  }

  .ping-dot.good {
    background: var(--ok);
  }

  .ping-dot.mid {
    background: var(--warn);
  }

  .ping-dot.bad {
    background: var(--danger);
  }

  .room-main {
    flex: 1;
    display: flex;
    gap: 8px;
    min-height: 0;
  }

  .stage-column {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
    min-height: 0;
  }

  .stage-top-row {
    flex: 1;
    display: flex;
    gap: 8px;
    min-width: 0;
    min-height: 0;
  }

  .stage-area {
    flex: 1;
    min-width: 0;
    min-height: 0;
  }

  /* Horizontal leg: bottom-left -> bottom-right */
  .peers-bottom-row {
    display: flex;
    flex-direction: row;
    gap: 8px;
    flex-shrink: 0;
    overflow-x: auto;
  }

  /* Dynamic tile sizing: bigger when fewer members */
  .stage-column.size-lg .peers-bottom-row {
    height: 146px;
  }
  .stage-column.size-lg .tile {
    width: 248px;
    flex: 0 0 auto;
  }

  .stage-column.size-md .peers-bottom-row {
    height: 114px;
  }
  .stage-column.size-md .peers-bottom-row .tile {
    flex: 1 1 0;
    min-width: 150px;
    max-width: 240px;
  }

  .stage-column.size-compact .peers-bottom-row {
    height: 98px;
  }
  .stage-column.size-compact .peers-bottom-row .tile {
    flex: 1 1 0;
    min-width: 120px;
  }

  /* Vertical leg: stacks bottom-right UP toward top-right corner */
  .peers-right-col {
    display: flex;
    flex-direction: column-reverse;
    justify-content: flex-start;
    gap: 8px;
    width: 164px;
    flex-shrink: 0;
    overflow-y: auto;
    min-height: 0;
  }

  .peers-right-col .tile {
    width: 100%;
    height: 98px;
    flex: 0 0 auto;
  }

  .room-shell.cinema {
    padding: 4px;
    gap: 6px;
  }

  .tile {
    position: relative;
    height: 100%;
    border-radius: 2px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border-strong);
    overflow: hidden;
    display: grid;
    place-items: center;
  }

  .tile.speaking {
    border-color: var(--accent);
    box-shadow: inset 0 0 0 1.5px var(--accent);
  }

  .tile-video {
    width: 100%;
    height: 100%;
    object-fit: cover;
    object-position: center 25%;
  }

  .tile-video.hidden {
    display: none;
  }

  .tile-avatar {
    width: 44px;
    height: 44px;
    border-radius: 50%;
    background: var(--avatar-bg);
    display: grid;
    place-items: center;
    font-weight: 700;
    font-size: 14px;
    color: var(--avatar-text);
  }

  .size-compact .tile-avatar,
  .peers-right-col .tile-avatar {
    width: 34px;
    height: 34px;
    font-size: 12px;
  }

  .tile-overlay {
    position: absolute;
    left: 4px;
    right: 4px;
    bottom: 4px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 4px;
    padding: 2px 6px;
    border-radius: 1px;
    background: var(--tile-overlay-bg);
    color: var(--tile-overlay-text);
    font-size: 11px;
    font-weight: 500;
  }

  .tile-name {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  :global(.tile-mute) {
    color: #ff6b76;
    flex-shrink: 0;
  }

  .tile-controls {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }

  .tile-hand-btn {
    width: 18px;
    height: 18px;
    padding: 0;
    border-radius: 2px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--tile-overlay-text);
    background: transparent;
    border: 1px solid transparent;
  }

  .tile-hand-btn:hover {
    background: rgba(244, 237, 224, 0.16);
  }

  .tile-hand-btn.raised {
    background: var(--accent);
    color: var(--on-accent);
    border-color: var(--accent);
  }

  .preflight-shell {
    width: 100%;
    height: 100%;
    display: grid;
    place-items: center;
    padding: 20px;
    background-color: var(--bg);
    background-image:
      linear-gradient(to right, var(--grid-line) 1px, transparent 1px),
      linear-gradient(to bottom, var(--grid-line) 1px, transparent 1px);
    background-size: 40px 40px;
  }

  .preflight-card {
    width: 100%;
    max-width: 380px;
    text-align: center;
    padding: 26px 22px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    box-shadow: var(--card-shadow);
    border-radius: 2px;
  }

  .preflight-card h2 {
    margin: 0 0 6px;
    font-size: 20px;
    font-weight: 800;
  }

  .preflight-card p {
    margin: 0 0 20px;
    color: var(--text-dim);
    font-size: 13px;
  }

  .pf-toggles {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
    margin-bottom: 18px;
  }

  .pf-btn {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 20px 10px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border-strong);
    color: var(--text-dim);
    font-size: 13px;
    font-weight: 700;
    border-radius: 2px;
  }

  .pf-btn.on {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--text);
  }

  .pf-actions {
    display: grid;
    grid-template-columns: 1fr 1.4fr;
    gap: 8px;
  }

  .knock-wait {
    width: 100%;
    height: 100%;
    display: grid;
    place-items: center;
    padding: 20px;
  }

  .knock-card {
    max-width: 380px;
    text-align: center;
    padding: 28px;
    border-radius: 2px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    box-shadow: var(--shadow);
  }

  .knock-icon {
    width: 56px;
    height: 56px;
    margin: 0 auto 14px;
    border-radius: 3px;
    display: grid;
    place-items: center;
    background: var(--warn-soft);
    color: var(--warn);
  }

  .knock-card h2 {
    margin: 0 0 6px;
    font-size: 18px;
  }

  .knock-card p {
    margin: 0 0 18px;
    color: var(--text-dim);
    font-size: 13px;
  }

  .modal-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 5, 5, 0.72);
    display: grid;
    place-items: center;
    padding: 16px;
    z-index: 60;
  }

  .modal-card {
    width: 100%;
    max-width: 360px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    border-radius: 2px;
    padding: 20px;
    box-shadow: var(--card-shadow);
  }

  .modal-card h3 {
    margin: 0 0 6px;
    font-size: 17px;
    font-weight: 800;
  }

  .modal-card p {
    margin: 0 0 16px;
    font-size: 13px;
    color: var(--text-dim);
  }

  .share-code-box {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 10px 12px;
    margin-bottom: 16px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border-strong);
  }

  .share-code {
    font-size: 20px;
    font-weight: 900;
    letter-spacing: 0.16em;
    font-variant-numeric: tabular-nums;
    color: var(--accent);
  }

  .share-opts {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 6px;
    margin-bottom: 12px;
  }

  .share-opt {
    padding: 8px 6px;
    font-size: 12px;
    font-weight: 700;
    border: var(--border-width) solid var(--border);
    background: var(--bg-card);
    color: var(--text-dim);
    cursor: pointer;
  }

  .share-opt:hover {
    border-color: var(--border-strong);
    color: var(--text);
  }

  .share-opt.on {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--on-accent);
  }

  .share-limit-row {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
    color: var(--text-dim);
    margin-bottom: 12px;
  }

  .share-limit-row input {
    width: 72px;
    padding: 5px 8px;
    font-size: 13px;
    font-weight: 700;
    text-align: center;
    background: var(--bg-card);
    color: var(--text);
    border: var(--border-width) solid var(--border-strong);
  }

  .share-result {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 10px;
    margin-bottom: 14px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border-strong);
    font-size: 12px;
  }

  .share-note {
    color: var(--text-dim);
    font-weight: 600;
  }

  .modal-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }

  .cinema-fab {
    position: fixed;
    right: 12px;
    bottom: 12px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px;
    background: var(--tile-overlay-bg);
    border: var(--border-width) solid var(--border-strong);
    border-radius: 2px;
    box-shadow: var(--shadow);
    z-index: 45;
  }

  .toast {
    position: fixed;
    bottom: 18px;
    left: 50%;
    transform: translateX(-50%);
    padding: 7px 15px;
    border-radius: 2px;
    background: var(--toast-bg);
    color: var(--toast-text);
    border: var(--border-width) solid var(--border-strong);
    box-shadow: var(--shadow);
    font-size: 12.5px;
    font-weight: 600;
    z-index: 50;
  }

  .skel-topbar {
    min-height: 46px;
  }

  .skel-side {
    width: 310px;
    flex-shrink: 0;
    height: 100%;
  }

  .sched-banner {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    padding: 32px;
    gap: 10px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    box-shadow: var(--card-shadow);
  }

  .sched-icon {
    width: 58px;
    height: 58px;
    display: grid;
    place-items: center;
    background: var(--accent-soft);
    border: var(--border-width) solid var(--accent);
    color: var(--accent);
    margin-bottom: 4px;
  }

  .sched-banner h2 {
    margin: 0;
    font-size: 22px;
    font-weight: 800;
  }

  .sched-time {
    margin: 0;
    font-size: 13px;
    color: var(--text-dim);
    font-weight: 600;
  }

  .sched-clock {
    font-size: clamp(32px, 5vw, 52px);
    font-weight: 900;
    letter-spacing: 0.06em;
    font-variant-numeric: tabular-nums;
    color: var(--accent);
    margin: 4px 0;
  }

  .sched-sub {
    margin: 0 0 8px;
    max-width: 420px;
    font-size: 13px;
    color: var(--text-muted);
  }

  .sched-actions {
    display: flex;
    gap: 10px;
    flex-wrap: wrap;
    justify-content: center;
  }

  @media (max-width: 900px) {
    .skel-side {
      width: 100%;
      height: 220px;
    }
    .room-shell {
      overflow-y: auto;
      overflow-x: hidden;
    }
    .room-main {
      flex-direction: column;
      flex: none;
      width: 100%;
      max-width: 100%;
      min-width: 0;
      min-height: calc(100% - 58px);
    }
    .stage-column {
      flex: none;
      width: 100%;
      max-width: 100%;
      min-width: 0;
    }
    .stage-top-row {
      width: 100%;
      max-width: 100%;
      min-width: 0;
    }
    .stage-area {
      flex: none;
      width: 100%;
      max-width: 100%;
      min-width: 0;
      height: auto;
    }
    .peers-right-col {
      display: none;
    }
    .stage-column.size-lg .peers-bottom-row,
    .stage-column.size-md .peers-bottom-row,
    .stage-column.size-compact .peers-bottom-row {
      height: 112px;
      gap: 8px;
    }
    .stage-column.size-lg .tile,
    .stage-column.size-md .peers-bottom-row .tile,
    .stage-column.size-compact .peers-bottom-row .tile {
      flex: 0 0 auto;
      width: auto;
      height: 100%;
      aspect-ratio: 4 / 3;
      max-width: 185px;
      min-width: 120px;
    }
    .room-shell.cinema .room-main {
      flex: 1;
      min-height: 0;
    }
    .room-shell.cinema .stage-column {
      flex: 1;
      min-height: 0;
    }
    .room-shell.cinema .stage-area {
      flex: 1;
      height: auto;
      min-height: 0;
    }
  }

  @media (max-width: 640px) {
    .topbar {
      padding: max(6px, env(safe-area-inset-top)) max(8px, env(safe-area-inset-right)) 6px max(8px, env(safe-area-inset-left));
      gap: 6px;
    }
    .tb-left,
    .tb-right {
      gap: 5px;
    }
    .tb-left .badge {
      display: none;
    }
    .tb-right .btn-icon {
      width: 30px;
      height: 30px;
    }
    .hide-xs,
    .rowner {
      display: none;
    }
  }
</style>

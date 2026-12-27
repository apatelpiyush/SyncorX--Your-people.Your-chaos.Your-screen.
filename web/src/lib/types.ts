export type MediaType = 'none' | 'youtube' | 'vimeo' | 'direct' | 'screen' | 'local';
export type SyncState = 'synced' | 'behind' | 'ahead' | 'buffering' | 'live';

export interface RoomOptions {
  autoSync: boolean;
  allowSyncButton: boolean;
  showSyncStatus: boolean;
  defaultLowData: boolean;
  locked: boolean;
  inviteMode: 'url_only' | 'code_and_link';
}

export interface QueueItem {
  id: string;
  type: 'youtube' | 'vimeo' | 'direct';
  url: string;
  title: string;
  addedBy: string;
}

export interface MediaState {
  type: MediaType;
  url: string;
  title: string;
  isPlaying: boolean;
  timeAtAnchor: number;
  serverTimestamp: number;
  playbackRate: number;
  queue: QueueItem[];
}

export interface PeerInfo {
  id: string;
  name: string;
  isHost: boolean;
  muted: boolean;
  camOff: boolean;
  lowData: boolean;
  handRaised: boolean;
  handRaisedAt: number;
  syncState: SyncState;
  syncDrift: number;
  joinedAtMs: number;
}

export interface KnockPeer {
  id: string;
  name: string;
}

export interface RoomSnapshot {
  inviteToken: string;
  roomCode?: string;
  name: string;
  ownerName: string;
  ownerAway: boolean;
  hasPassword?: boolean;
  scheduledFor: number;
  hostId: string;
  presenterId: string;
  options: RoomOptions;
  media: MediaState;
  peers: PeerInfo[];
  knocks?: KnockPeer[];
}

export interface ChatAttachment {
  id: string;
  name: string;
  mimeType: string;
  size: number;
  url: string;
}

export interface ChatMessage {
  id: string;
  senderId: string;
  senderName: string;
  text: string;
  attachment?: ChatAttachment;
  system: boolean;
  ts: number;
}

export interface DirectMessage {
  id: string;
  senderId: string;
  senderName: string;
  toId: string;
  toName: string;
  text: string;
  attachment?: ChatAttachment;
  ts: number;
}

export interface ReactionEvent {
  id: string;
  senderId: string;
  senderName: string;
  emoji: string;
  ts: number;
}

export interface SignalMessage {
  from: string;
  channel: 'cam' | 'screen';
  kind: 'offer' | 'answer' | 'ice';
  data: RTCSessionDescriptionInit | RTCIceCandidateInit;
}

export interface Envelope<T = any> {
  type: string;
  payload?: T;
}

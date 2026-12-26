import type { SignalMessage } from './types';

const DEFAULT_ICE_SERVERS: RTCIceServer[] = [
  { urls: 'stun:stun.l.google.com:19302' },
  { urls: 'stun:stun1.l.google.com:19302' }
];

export interface RtcCallbacks {
  sendSignal: (to: string, channel: 'cam' | 'screen', kind: 'offer' | 'answer' | 'ice', data: any) => void;
  onRemoteCamStream: (peerId: string, stream: MediaStream | null) => void;
  onRemoteScreenStream: (stream: MediaStream | null) => void;
  onSpeakingChange: (peerId: string, speaking: boolean) => void;
}

interface VadEntry {
  source: MediaStreamAudioSourceNode;
  analyser: AnalyserNode;
  data: Uint8Array<ArrayBuffer>;
  speaking: boolean;
}

/**
 * Lightweight dual-channel WebRTC manager:
 * - "cam" channel: low-overhead 360p@20fps webcam + audio mesh between participants
 * - "screen" channel: one-way stream from the single active presenter (screen share or local video file)
 */
export class RtcManager {
  private selfId = '';
  private camPeers = new Map<string, RTCPeerConnection>();
  private screenOutPeers = new Map<string, RTCPeerConnection>();
  private screenInPeer: RTCPeerConnection | null = null;
  private localCamStream: MediaStream | null = null;
  private localScreenStream: MediaStream | null = null;
  private audioCtx: AudioContext | null = null;
  private vadMap = new Map<string, VadEntry>();
  private vadTimer: number | null = null;
  private remoteCamStreams = new Map<string, MediaStream>();
  private rtcConfig: RTCConfiguration = { iceServers: DEFAULT_ICE_SERVERS };
  public lowData = false;

  constructor(private cb: RtcCallbacks) {}

  setIceServers(servers: RTCIceServer[]) {
    if (Array.isArray(servers) && servers.length > 0) {
      this.rtcConfig = { iceServers: servers };
    }
  }

  setSelfId(id: string) {
    this.selfId = id;
  }

  async initLocalMedia(lowData: boolean, muted = false, camOff = false): Promise<{ hasAudio: boolean; hasVideo: boolean }> {
    this.lowData = lowData;
    this.stopLocalMedia();

    const wantAudio = !muted;
    const wantVideo = !lowData && !camOff;

    // Never request mic/camera hardware or trigger permission prompts until user turns them ON.
    if (!wantAudio && !wantVideo) {
      return { hasAudio: false, hasVideo: false };
    }
    if (!navigator.mediaDevices?.getUserMedia) {
      return { hasAudio: false, hasVideo: false };
    }

    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: wantAudio
          ? {
              echoCancellation: true,
              noiseSuppression: true,
              autoGainControl: true
            }
          : false,
        video: wantVideo
          ? {
              facingMode: 'user',
              width: { ideal: 480 },
              height: { ideal: 270 },
              frameRate: { ideal: 18 }
            }
          : false
      });
      this.localCamStream = stream;
      if (wantAudio) this.attachVad(this.selfId, stream);
      return {
        hasAudio: stream.getAudioTracks().length > 0,
        hasVideo: stream.getVideoTracks().length > 0
      };
    } catch {
      // If both were requested and video failed, try audio-only cleanly.
      if (wantAudio && wantVideo) {
        try {
          const audioOnly = await navigator.mediaDevices.getUserMedia({ audio: true, video: false });
          this.localCamStream = audioOnly;
          this.attachVad(this.selfId, audioOnly);
          return { hasAudio: true, hasVideo: false };
        } catch {
          return { hasAudio: false, hasVideo: false };
        }
      }
      return { hasAudio: false, hasVideo: false };
    }
  }

  getLocalCamStream(): MediaStream | null {
    return this.localCamStream;
  }

  hasAudioTrack(): boolean {
    return !!this.localCamStream && this.localCamStream.getAudioTracks().length > 0;
  }

  async ensureAudioTrack(muted: boolean): Promise<boolean> {
    if (this.hasAudioTrack()) {
      this.setMuted(muted);
      return true;
    }
    if (muted || !navigator.mediaDevices?.getUserMedia) return false;
    try {
      const aStream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
        video: false
      });
      const aTrack = aStream.getAudioTracks()[0];
      if (!aTrack) return false;
      aTrack.enabled = true;
      const videoTracks = this.localCamStream?.getVideoTracks() ?? [];
      this.localCamStream = new MediaStream([aTrack, ...videoTracks]);
      this.attachVad(this.selfId, this.localCamStream);
      for (const [peerId, pc] of this.camPeers) {
        const tr = pc.getTransceivers().find((t) => t.receiver.track?.kind === 'audio' || t.sender.track?.kind === 'audio');
        if (tr) {
          tr.direction = 'sendrecv';
          await tr.sender.replaceTrack(aTrack);
          if (pc.signalingState === 'stable') {
            const offer = await pc.createOffer();
            await pc.setLocalDescription(offer);
            this.cb.sendSignal(peerId, 'cam', 'offer', offer);
          }
        } else {
          pc.addTrack(aTrack, this.localCamStream);
          const offer = await pc.createOffer();
          await pc.setLocalDescription(offer);
          this.cb.sendSignal(peerId, 'cam', 'offer', offer);
        }
      }
      return true;
    } catch {
      return false;
    }
  }

  setMuted(muted: boolean) {
    if (muted) {
      // Truly stop & release microphone hardware so Android/desktop green mic indicator turns OFF immediately.
      if (this.localCamStream) {
        const videoTracks = this.localCamStream.getVideoTracks();
        for (const t of this.localCamStream.getAudioTracks()) {
          t.stop();
          this.localCamStream.removeTrack(t);
        }
        this.localCamStream = videoTracks.length > 0 ? new MediaStream(videoTracks) : null;
      }
      for (const pc of this.camPeers.values()) {
        for (const sender of pc.getSenders()) {
          if (sender.track?.kind === 'audio') {
            sender.replaceTrack(null).catch(() => {});
          }
        }
      }
      this.detachVad(this.selfId);
      this.cb.onSpeakingChange(this.selfId, false);
      return;
    }

    if (!this.localCamStream) return;
    for (const t of this.localCamStream.getAudioTracks()) {
      t.enabled = true;
    }
  }

  /**
   * Truly turns the hardware camera ON/OFF:
   * - OFF: calls track.stop() and replaces sender track with null so the camera LED turns off immediately.
   * - ON: requests a fresh video track (mobile-safe constraints) and returns true only if acquired.
   */
  async setCamOff(camOff: boolean): Promise<boolean> {
    if (camOff || this.lowData) {
      if (this.localCamStream) {
        const audioTracks = this.localCamStream.getAudioTracks();
        for (const t of this.localCamStream.getVideoTracks()) {
          t.stop();
          this.localCamStream.removeTrack(t);
        }
        // Recreate MediaStream reference so Svelte 5 reactivity updates immediately.
        this.localCamStream = audioTracks.length > 0 ? new MediaStream(audioTracks) : null;
      }
      for (const pc of this.camPeers.values()) {
        for (const sender of pc.getSenders()) {
          if (sender.track?.kind === 'video') {
            sender.replaceTrack(null).catch(() => {});
          }
        }
      }
      return true;
    }

    const existing = this.localCamStream?.getVideoTracks()[0];
    if (existing && existing.readyState === 'live') {
      existing.enabled = true;
      return true;
    }

    if (!navigator.mediaDevices?.getUserMedia) {
      return false;
    }

    let vStream: MediaStream | null = null;
    try {
      vStream = await navigator.mediaDevices.getUserMedia({
        video: {
          facingMode: 'user',
          width: { ideal: 480 },
          height: { ideal: 270 },
          frameRate: { ideal: 18 }
        }
      });
    } catch {
      // Fallback without resolution/framerate constraints for strict mobile WebViews
      try {
        vStream = await navigator.mediaDevices.getUserMedia({ video: true });
      } catch {
        return false;
      }
    }

    const vTrack = vStream.getVideoTracks()[0];
    if (!vTrack) return false;

    const audioTracks = this.localCamStream?.getAudioTracks() ?? [];
    // Always produce a NEW MediaStream object so Svelte re-renders the preview video tile.
    this.localCamStream = new MediaStream([...audioTracks, vTrack]);

    for (const [peerId, pc] of this.camPeers) {
      const videoTransceiver = pc.getTransceivers().find((tr) => tr.receiver.track?.kind === 'video' || tr.sender.track?.kind === 'video');
      if (videoTransceiver) {
        if (videoTransceiver.direction === 'recvonly') {
          videoTransceiver.direction = 'sendrecv';
          await videoTransceiver.sender.replaceTrack(vTrack);
          if (this.selfId < peerId || pc.signalingState === 'stable') {
            const offer = await pc.createOffer();
            await pc.setLocalDescription(offer);
            this.cb.sendSignal(peerId, 'cam', 'offer', offer);
          }
        } else {
          await videoTransceiver.sender.replaceTrack(vTrack);
        }
        this.capVideoSender(videoTransceiver.sender);
      } else {
        const sender = pc.addTrack(vTrack, this.localCamStream);
        this.capVideoSender(sender);
        const offer = await pc.createOffer();
        await pc.setLocalDescription(offer);
        this.cb.sendSignal(peerId, 'cam', 'offer', offer);
      }
    }
    return true;
  }

  async setLowData(lowData: boolean, camOff: boolean) {
    this.lowData = lowData;
    await this.setCamOff(camOff || lowData);
    // Pause decoding incoming remote webcam video tracks to save RAM/CPU/data.
    for (const stream of this.remoteCamStreams.values()) {
      for (const track of stream.getVideoTracks()) {
        track.enabled = !lowData;
      }
    }
  }

  /**
   * Ensure remote camera stream updates trigger fresh UI state (e.g. peer turns cam back on).
   */
  public refreshRemoteCam(peerId: string) {
    const stream = this.remoteCamStreams.get(peerId);
    if (stream) {
      this.cb.onRemoteCamStream(peerId, new MediaStream(stream.getTracks()));
    }
  }

  async connectCamPeer(peerId: string) {
    if (!this.selfId || peerId === this.selfId || this.camPeers.has(peerId)) return;
    const pc = this.createCamPC(peerId);
    // Deterministic initiator avoids SDP offer glare.
    if (this.selfId < peerId) {
      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);
      this.cb.sendSignal(peerId, 'cam', 'offer', offer);
    }
  }

  private createCamPC(peerId: string): RTCPeerConnection {
    const existing = this.camPeers.get(peerId);
    if (existing) return existing;

    const pc = new RTCPeerConnection(this.rtcConfig);
    this.camPeers.set(peerId, pc);

    if (this.localCamStream) {
      for (const track of this.localCamStream.getTracks()) {
        const sender = pc.addTrack(track, this.localCamStream);
        if (track.kind === 'video') {
          this.capVideoSender(sender);
        }
      }
    } else {
      // Still receive audio/video even if listen-only.
      pc.addTransceiver('audio', { direction: 'recvonly' });
      pc.addTransceiver('video', { direction: 'recvonly' });
    }

    pc.onicecandidate = (ev) => {
      if (ev.candidate) {
        this.cb.sendSignal(peerId, 'cam', 'ice', ev.candidate.toJSON());
      }
    };

    pc.ontrack = (ev) => {
      const stream = ev.streams[0] ?? new MediaStream([ev.track]);
      if (this.lowData) {
        for (const t of stream.getVideoTracks()) t.enabled = false;
      }
      this.remoteCamStreams.set(peerId, stream);
      this.cb.onRemoteCamStream(peerId, stream);
      if (ev.track.kind === 'audio') {
        this.attachVad(peerId, stream);
      }
    };

    pc.onconnectionstatechange = () => {
      if (pc.connectionState === 'failed' || pc.connectionState === 'closed') {
        this.removePeer(peerId);
      }
    };

    return pc;
  }

  private capVideoSender(sender: RTCRtpSender) {
    try {
      const params = sender.getParameters();
      if (!params.encodings || params.encodings.length === 0) {
        params.encodings = [{}];
      }
      params.encodings[0].maxBitrate = 300_000; // ~300 kbps per webcam tile
      params.encodings[0].maxFramerate = 20;
      sender.setParameters(params).catch(() => {});
    } catch {
      // Ignore on unsupported browsers
    }
  }

  // ---- Single-presenter outbound stream (screen share or local video file) ----
  async startScreenBroadcast(stream: MediaStream, peerIds: string[], stopOldTracks = true) {
    this.stopScreenBroadcast(stopOldTracks);
    this.localScreenStream = stream;
    for (const peerId of peerIds) {
      if (peerId === this.selfId) continue;
      await this.sendScreenToPeer(peerId);
    }
  }

  async sendScreenToPeer(peerId: string) {
    if (!this.localScreenStream || peerId === this.selfId) return;
    const old = this.screenOutPeers.get(peerId);
    if (old) {
      old.close();
      this.screenOutPeers.delete(peerId);
    }

    const pc = new RTCPeerConnection(this.rtcConfig);
    this.screenOutPeers.set(peerId, pc);

    for (const track of this.localScreenStream.getTracks()) {
      if (track.kind === 'video') {
        try {
          track.contentHint = 'motion';
        } catch {
          // Ignore on unsupported browsers
        }
      }
      const sender = pc.addTrack(track, this.localScreenStream);
      if (track.kind === 'video') {
        try {
          const params = sender.getParameters();
          if (!params.encodings || params.encodings.length === 0) params.encodings = [{}];
          params.encodings[0].maxBitrate = 3_500_000; // Crisp video up to 3.5 Mbps
          params.degradationPreference = 'maintain-resolution';
          sender.setParameters(params).catch(() => {});
        } catch {
          // Ignore
        }
      }
    }

    pc.onicecandidate = (ev) => {
      if (ev.candidate) {
        this.cb.sendSignal(peerId, 'screen', 'ice', ev.candidate.toJSON());
      }
    };

    const offer = await pc.createOffer();
    await pc.setLocalDescription(offer);
    this.cb.sendSignal(peerId, 'screen', 'offer', offer);
  }

  stopScreenBroadcast(stopTracks = true) {
    for (const pc of this.screenOutPeers.values()) {
      pc.close();
    }
    this.screenOutPeers.clear();
    if (this.localScreenStream) {
      if (stopTracks) {
        for (const t of this.localScreenStream.getTracks()) {
          t.stop();
        }
      }
      this.localScreenStream = null;
    }
  }

  stopScreenReceive() {
    if (this.screenInPeer) {
      this.screenInPeer.close();
      this.screenInPeer = null;
    }
    this.cb.onRemoteScreenStream(null);
  }

  async handleSignal(msg: SignalMessage) {
    if (msg.channel === 'screen') {
      await this.handleScreenSignal(msg);
      return;
    }

    const pc = this.createCamPC(msg.from);
    if (msg.kind === 'offer') {
      await pc.setRemoteDescription(msg.data as RTCSessionDescriptionInit);
      const answer = await pc.createAnswer();
      await pc.setLocalDescription(answer);
      this.cb.sendSignal(msg.from, 'cam', 'answer', answer);
    } else if (msg.kind === 'answer') {
      if (pc.signalingState === 'have-local-offer') {
        await pc.setRemoteDescription(msg.data as RTCSessionDescriptionInit);
      }
    } else if (msg.kind === 'ice') {
      await pc.addIceCandidate(msg.data as RTCIceCandidateInit).catch(() => {});
    }
  }

  private async handleScreenSignal(msg: SignalMessage) {
    if (msg.kind === 'offer') {
      this.stopScreenReceive();
      const pc = new RTCPeerConnection(this.rtcConfig);
      this.screenInPeer = pc;

      pc.onicecandidate = (ev) => {
        if (ev.candidate) {
          this.cb.sendSignal(msg.from, 'screen', 'ice', ev.candidate.toJSON());
        }
      };

      pc.ontrack = (ev) => {
        const stream = ev.streams[0] ?? new MediaStream([ev.track]);
        this.cb.onRemoteScreenStream(stream);
      };

      pc.onconnectionstatechange = () => {
        if (pc.connectionState === 'failed' || pc.connectionState === 'closed') {
          if (this.screenInPeer === pc) {
            this.screenInPeer = null;
            this.cb.onRemoteScreenStream(null);
          }
        }
      };

      await pc.setRemoteDescription(msg.data as RTCSessionDescriptionInit);
      const answer = await pc.createAnswer();
      await pc.setLocalDescription(answer);
      this.cb.sendSignal(msg.from, 'screen', 'answer', answer);
    } else if (msg.kind === 'answer') {
      const outPc = this.screenOutPeers.get(msg.from);
      if (outPc && outPc.signalingState === 'have-local-offer') {
        await outPc.setRemoteDescription(msg.data as RTCSessionDescriptionInit);
      }
    } else if (msg.kind === 'ice') {
      const outPc = this.screenOutPeers.get(msg.from);
      if (outPc) {
        await outPc.addIceCandidate(msg.data as RTCIceCandidateInit).catch(() => {});
      } else if (this.screenInPeer) {
        await this.screenInPeer.addIceCandidate(msg.data as RTCIceCandidateInit).catch(() => {});
      }
    }
  }

  // ---- Lightweight Voice Activity Detection (for speaking rings + voice ducking) ----
  private attachVad(peerId: string, stream: MediaStream) {
    if (!stream.getAudioTracks().length) return;
    try {
      this.detachVad(peerId);
      if (!this.audioCtx) {
        const Ctx = window.AudioContext || (window as any).webkitAudioContext;
        if (!Ctx) return;
        this.audioCtx = new Ctx();
      }
      if (this.audioCtx.state === 'suspended') {
        this.audioCtx.resume().catch(() => {});
      }
      const source = this.audioCtx.createMediaStreamSource(stream);
      const analyser = this.audioCtx.createAnalyser();
      analyser.fftSize = 256;
      analyser.smoothingTimeConstant = 0.6;
      source.connect(analyser);

      this.vadMap.set(peerId, {
        source,
        analyser,
        data: new Uint8Array(new ArrayBuffer(analyser.frequencyBinCount)),
        speaking: false
      });

      if (this.vadTimer === null) {
        this.vadTimer = window.setInterval(() => this.pollVad(), 140);
      }
    } catch {
      // Ignore if AudioContext blocked
    }
  }

  private pollVad() {
    for (const [peerId, entry] of this.vadMap) {
      entry.analyser.getByteFrequencyData(entry.data);
      let sum = 0;
      for (let i = 0; i < entry.data.length; i++) sum += entry.data[i];
      const avg = sum / entry.data.length;
      const isSpeaking = avg > 16;
      if (isSpeaking !== entry.speaking) {
        entry.speaking = isSpeaking;
        this.cb.onSpeakingChange(peerId, isSpeaking);
      }
    }
  }

  private detachVad(peerId: string) {
    const entry = this.vadMap.get(peerId);
    if (!entry) return;
    try {
      entry.source.disconnect();
    } catch {
      // Ignore
    }
    this.vadMap.delete(peerId);
    this.cb.onSpeakingChange(peerId, false);
  }

  removePeer(peerId: string) {
    const pc = this.camPeers.get(peerId);
    if (pc) {
      pc.close();
      this.camPeers.delete(peerId);
    }
    const out = this.screenOutPeers.get(peerId);
    if (out) {
      out.close();
      this.screenOutPeers.delete(peerId);
    }
    this.remoteCamStreams.delete(peerId);
    this.detachVad(peerId);
    this.cb.onRemoteCamStream(peerId, null);
  }

  stopLocalMedia() {
    if (this.localCamStream) {
      for (const t of this.localCamStream.getTracks()) t.stop();
      this.localCamStream = null;
    }
    this.detachVad(this.selfId);
  }

  destroy() {
    this.stopScreenBroadcast();
    this.stopScreenReceive();
    for (const id of [...this.camPeers.keys()]) this.removePeer(id);
    this.stopLocalMedia();
    if (this.vadTimer !== null) {
      window.clearInterval(this.vadTimer);
      this.vadTimer = null;
    }
    if (this.audioCtx) {
      this.audioCtx.close().catch(() => {});
      this.audioCtx = null;
    }
  }
}

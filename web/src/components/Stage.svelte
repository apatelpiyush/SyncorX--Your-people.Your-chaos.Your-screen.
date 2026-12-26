<script lang="ts">
  import {
    MonitorUp,
    FolderOpen,
    Link2,
    Square,
    RefreshCw,
    Maximize2,
    Minimize2,
    SkipForward,
    Crown,
    UploadCloud,
    Music
  } from 'lucide-svelte';
  import type { MediaState, ReactionEvent, RoomOptions, SyncState } from '../lib/types';
  import {
    computeExpectedTime,
    extractVimeoId,
    extractYouTubeId,
    isAudioFileName,
    parseMediaUrl,
    parseTimestampFromDrop
  } from '../lib/media';

  interface Props {
    media: MediaState;
    options: RoomOptions;
    isPresenter: boolean;
    isHost: boolean;
    presenterName: string;
    serverOffsetMs: number;
    remoteScreenStream: MediaStream | null;
    localScreenStream: MediaStream | null;
    localVideoFileUrl: string | null;
    duckingActive: boolean;
    cinemaMode: boolean;
    reactions: ReactionEvent[];
    onSetMediaUrl: (url: string, addToQueue?: boolean) => void;
    onStartScreenShare: () => void;
    onPickLocalFile: (file: File) => void;
    onStopStream: () => void;
    onPlayback: (action: 'play' | 'pause' | 'seek' | 'rate', time: number, rate?: number) => void;
    onQueueNext: () => void;
    onSyncStatus: (state: SyncState, drift: number) => void;
    onToggleCinema: () => void;
    onLocalVideoElement: (el: HTMLVideoElement | null) => void;
  }

  let {
    media,
    options,
    isPresenter,
    isHost,
    presenterName,
    serverOffsetMs,
    remoteScreenStream,
    localScreenStream,
    localVideoFileUrl,
    duckingActive,
    cinemaMode,
    reactions,
    onSetMediaUrl,
    onStartScreenShare,
    onPickLocalFile,
    onStopStream,
    onPlayback,
    onQueueNext,
    onSyncStatus,
    onToggleCinema,
    onLocalVideoElement
  }: Props = $props();

  let urlInput = $state('');
  let dragOver = $state(false);
  let urlError = $state('');
  let fileInputEl = $state<HTMLInputElement | null>(null);

  let ytHostEl = $state<HTMLDivElement | null>(null);
  let directVideoEl = $state<HTMLVideoElement | null>(null);
  let screenVideoEl = $state<HTMLVideoElement | null>(null);
  let localFileVideoEl = $state<HTMLVideoElement | null>(null);

  let ytPlayer: any = null;
  let loadedYtId = '';
  let ytReady = $state(false);
  let directReady = $state(false);
  let suppressUntil = 0;
  let localDrift = $state(0);
  let localBuffering = $state(false);
  let needsUnmuteTap = $state(false);

  // Lazy-load YouTube IFrame API only when first needed (saves ~150-300MB RAM when idle).
  let ytApiPromise: Promise<any> | null = null;
  function loadYouTubeApi(): Promise<any> {
    const w = window as any;
    if (w.YT?.Player) return Promise.resolve(w.YT);
    if (ytApiPromise) return ytApiPromise;
    ytApiPromise = new Promise((resolve) => {
      const prev = w.onYouTubeIframeAPIReady;
      w.onYouTubeIframeAPIReady = () => {
        if (prev) prev();
        resolve(w.YT);
      };
      const tag = document.createElement('script');
      tag.src = 'https://www.youtube.com/iframe_api';
      tag.async = true;
      document.head.appendChild(tag);
    });
    return ytApiPromise;
  }

  function destroyYtPlayer() {
    if (ytPlayer) {
      try {
        ytPlayer.destroy();
      } catch {
        // Ignore
      }
      ytPlayer = null;
      ytReady = false;
      loadedYtId = '';
    }
  }

  // Manage YouTube lifecycle when media changes.
  $effect(() => {
    const type = media.type;
    const url = media.url;
    const host = ytHostEl;

    if (type !== 'youtube' || !host) {
      destroyYtPlayer();
      return;
    }

    const vid = extractYouTubeId(url);
    if (!vid) return;
    if (vid === loadedYtId && ytPlayer) return;

    destroyYtPlayer();
    loadedYtId = vid;
    let cancelled = false;

    loadYouTubeApi().then((YT) => {
      if (cancelled || !ytHostEl || loadedYtId !== vid) return;
      const startSeconds = Math.floor(computeExpectedTime(media, serverOffsetMs));
      const container = document.createElement('div');
      container.style.width = '100%';
      container.style.height = '100%';
      ytHostEl.innerHTML = '';
      ytHostEl.appendChild(container);

      ytPlayer = new YT.Player(container, {
        videoId: vid,
        width: '100%',
        height: '100%',
        playerVars: {
          autoplay: media.isPlaying ? 1 : 0,
          start: startSeconds,
          rel: 0,
          modestbranding: 1,
          playsinline: 1
        },
        events: {
          onReady: () => {
            ytReady = true;
            if (media.isPlaying) {
              suppressUntil = Date.now() + 800;
              ytPlayer.seekTo(computeExpectedTime(media, serverOffsetMs), true);
              ytPlayer.playVideo();
            }
          },
          onStateChange: (ev: any) => {
            const state = ev.data;
            // 3 = BUFFERING, 1 = PLAYING, 2 = PAUSED, 0 = ENDED
            localBuffering = state === 3;
            if (state === 0 && isPresenter && media.queue.length > 0) {
              onQueueNext();
              return;
            }
            if (Date.now() < suppressUntil) return;
            if (!isPresenter) return;
            if (state === 1) {
              onPlayback('play', safeGetTime());
            } else if (state === 2) {
              onPlayback('pause', safeGetTime());
            }
          },
          onPlaybackRateChange: (ev: any) => {
            if (!isPresenter || Date.now() < suppressUntil) return;
            onPlayback('rate', safeGetTime(), ev.data);
          }
        }
      });
    });

    return () => {
      cancelled = true;
    };
  });

  // Bind screen share / remote stream to <video> element (handles mobile autoplay audio blocks cleanly).
  $effect(() => {
    const el = screenVideoEl;
    if (!el) return;
    if (media.type === 'screen') {
      const stream = isPresenter ? localScreenStream : remoteScreenStream;
      if (el.srcObject !== stream) {
        el.srcObject = stream;
        needsUnmuteTap = false;
        if (stream) {
          el.muted = isPresenter;
          el.play().catch(() => {
            if (!isPresenter) {
              el.muted = true;
              needsUnmuteTap = true;
              el.play().catch(() => {});
            }
          });
        }
      }
    } else if (media.type === 'local' && !isPresenter) {
      if (el.srcObject !== remoteScreenStream) {
        el.srcObject = remoteScreenStream;
        needsUnmuteTap = false;
        if (remoteScreenStream) {
          el.muted = false;
          el.volume = duckingActive ? 0.25 : 1.0;
          el.onloadedmetadata = () => {
            el.play().catch(() => {
              // Mobile browsers block unmuted autoplay — start muted & offer one-tap unmute.
              el.muted = true;
              needsUnmuteTap = true;
              el.play().catch(() => {});
            });
          };
          el.play().catch(() => {
            el.muted = true;
            needsUnmuteTap = true;
            el.play().catch(() => {});
          });
        }
      }
    }
  });

  function handleUnmuteTap() {
    if (!screenVideoEl) return;
    screenVideoEl.muted = false;
    screenVideoEl.volume = duckingActive ? 0.25 : 1.0;
    screenVideoEl.play().catch(() => {});
    needsUnmuteTap = false;
  }

  // Bind presenter's local video file element for captureStream().
  $effect(() => {
    const el = localFileVideoEl;
    if (media.type === 'local' && isPresenter && el) {
      onLocalVideoElement(el);
    } else {
      onLocalVideoElement(null);
    }
  });

  // Apply voice ducking smoothly whenever speakers start/stop.
  $effect(() => {
    const targetVol = duckingActive ? 0.25 : 1.0;
    if (directVideoEl) directVideoEl.volume = targetVol;
    if (screenVideoEl && !isPresenter) screenVideoEl.volume = targetVol;
    if (ytPlayer && ytReady && typeof ytPlayer.setVolume === 'function') {
      try {
        ytPlayer.setVolume(Math.round(targetVol * 100));
      } catch {
        // Ignore
      }
    }
  });

  // Sync loop: checks drift every 2s and reports sync status pill.
  $effect(() => {
    const timer = window.setInterval(() => {
      if (media.type === 'none') {
        localDrift = 0;
        return;
      }
      if (media.type === 'screen' || media.type === 'local') {
        localDrift = 0;
        onSyncStatus(localBuffering ? 'buffering' : 'live', 0);
        return;
      }
      if (media.type === 'vimeo') {
        onSyncStatus('live', 0);
        return;
      }

      if (localBuffering) {
        onSyncStatus('buffering', localDrift);
        return;
      }

      const expected = computeExpectedTime(media, serverOffsetMs);
      const current = safeGetTime();
      const drift = current - expected; // negative = behind, positive = ahead
      localDrift = drift;

      if (Math.abs(drift) < 2.0) {
        onSyncStatus('synced', Math.round(drift * 10) / 10);
      } else if (drift < 0) {
        onSyncStatus('behind', Math.round(Math.abs(drift) * 10) / 10);
      } else {
        onSyncStatus('ahead', Math.round(drift * 10) / 10);
      }

      // Only auto-seek if host enabled Auto-Sync and we are NOT actively dragging the scrubber.
      if (options.autoSync && !isPresenter && Math.abs(drift) > 2.2) {
        applySyncNow(media, false);
      }
    }, 2000);
    return () => window.clearInterval(timer);
  });

  function safeGetTime(): number {
    if (media.type === 'youtube' && ytPlayer && ytReady && typeof ytPlayer.getCurrentTime === 'function') {
      try {
        return ytPlayer.getCurrentTime() || 0;
      } catch {
        return 0;
      }
    }
    if (media.type === 'direct' && directVideoEl) {
      return directVideoEl.currentTime || 0;
    }
    if (media.type === 'local' && localFileVideoEl) {
      return localFileVideoEl.currentTime || 0;
    }
    return 0;
  }

  export function getCurrentTime(): number {
    return safeGetTime();
  }

  export function applySyncNow(targetMedia: MediaState = media, forcedPause = false) {
    const expected = computeExpectedTime(targetMedia, serverOffsetMs);
    suppressUntil = Date.now() + 900;

    if (targetMedia.type === 'youtube' && ytPlayer && ytReady) {
      try {
        const current = ytPlayer.getCurrentTime() || 0;
        if (Math.abs(current - expected) > 1.2 || forcedPause) {
          ytPlayer.seekTo(expected, true);
        }
        if (targetMedia.playbackRate && ytPlayer.getPlaybackRate?.() !== targetMedia.playbackRate) {
          ytPlayer.setPlaybackRate(targetMedia.playbackRate);
        }
        if (forcedPause || !targetMedia.isPlaying) {
          ytPlayer.pauseVideo();
        } else {
          ytPlayer.playVideo();
        }
      } catch {
        // Ignore
      }
    } else if (targetMedia.type === 'direct' && directVideoEl) {
      if (Math.abs(directVideoEl.currentTime - expected) > 1.2 || forcedPause) {
        directVideoEl.currentTime = expected;
      }
      if (targetMedia.playbackRate) directVideoEl.playbackRate = targetMedia.playbackRate;
      if (forcedPause || !targetMedia.isPlaying) {
        directVideoEl.pause();
      } else {
        directVideoEl.play().catch(() => {});
      }
    }
    localDrift = 0;
  }

  export function jumpToTimestamp(seconds: number) {
    if (isPresenter) {
      suppressUntil = Date.now() + 800;
      if (media.type === 'youtube' && ytPlayer && ytReady) {
        ytPlayer.seekTo(seconds, true);
      } else if (media.type === 'direct' && directVideoEl) {
        directVideoEl.currentTime = seconds;
      } else if (media.type === 'local' && localFileVideoEl) {
        localFileVideoEl.currentTime = seconds;
      }
      onPlayback('seek', seconds);
    } else if (!options.autoSync) {
      if (media.type === 'youtube' && ytPlayer && ytReady) {
        ytPlayer.seekTo(seconds, true);
      } else if (media.type === 'direct' && directVideoEl) {
        directVideoEl.currentTime = seconds;
      }
    }
  }

  function submitUrl(e: SubmitEvent) {
    e.preventDefault();
    urlError = '';
    const parsed = parseMediaUrl(urlInput);
    if (!parsed) {
      urlError = 'Paste a valid YouTube, YT Music, Vimeo, or direct video/audio link.';
      return;
    }
    onSetMediaUrl(parsed.url, false);
    urlInput = '';
  }

  function handleDrop(e: DragEvent) {
    e.preventDefault();
    dragOver = false;
    if (!isPresenter) return;
    const dropped = parseTimestampFromDrop(e.dataTransfer);
    if (dropped.file) {
      onPickLocalFile(dropped.file);
      return;
    }
    if (dropped.url) {
      const parsed = parseMediaUrl(dropped.url);
      if (parsed) {
        urlError = '';
        onSetMediaUrl(parsed.url, false);
      } else {
        urlError = 'Unsupported link dropped. Try YouTube, Vimeo, or .mp4/.webm.';
      }
    }
  }

  function handleFileChange(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (file) {
      onPickLocalFile(file);
    }
    input.value = '';
  }

  function onDirectEvent(action: 'play' | 'pause' | 'seek' | 'rate') {
    if (!isPresenter) return;
    if (Date.now() < suppressUntil || !directVideoEl) return;
    onPlayback(action, directVideoEl.currentTime, directVideoEl.playbackRate);
  }

  const canScreenShare = typeof navigator !== 'undefined' && !!navigator.mediaDevices?.getDisplayMedia;
  const isLocalAudio = $derived(media.type === 'local' && isAudioFileName(media.title));
  const isDirectAudio = $derived(media.type === 'direct' && isAudioFileName(media.title || media.url));
  const vimeoId = $derived(media.type === 'vimeo' ? extractVimeoId(media.url) : null);
  const showSyncButton = $derived(
    options.allowSyncButton &&
      !isPresenter &&
      (media.type === 'youtube' || media.type === 'direct') &&
      (!options.autoSync || Math.abs(localDrift) > 2.0)
  );
  const canControlStage = $derived(isPresenter);
</script>

<div
  class="stage-wrap"
  ondragover={(e) => {
    if (canControlStage) {
      e.preventDefault();
      dragOver = true;
    }
  }}
  ondragleave={() => (dragOver = false)}
  ondrop={handleDrop}
  role="region"
  aria-label="Stream Stage"
>
  <input
    bind:this={fileInputEl}
    type="file"
    accept="video/*,audio/*"
    hidden
    onchange={handleFileChange}
  />

  <!-- Top compact presenter bar (hidden in fullscreen so only video & user cards show) -->
  {#if !cinemaMode}
    <div class="stage-bar">
      {#if canControlStage}
        <form class="url-form" onsubmit={submitUrl}>
          <Link2 size={14} class="url-icon" />
          <input
            type="text"
            placeholder="Paste or drop YouTube, YT Music, Vimeo, or media link..."
            bind:value={urlInput}
            class="url-input"
          />
          <button class="btn btn-primary btn-sm" type="submit">Play</button>
        </form>

        <div class="stage-actions">
          {#if canScreenShare}
            <button class="btn btn-sm" type="button" onclick={onStartScreenShare} title="Share screen or tab">
              <MonitorUp size={14} /> <span class="hide-sm">Screen</span>
            </button>
          {/if}
          <button class="btn btn-sm" type="button" onclick={() => fileInputEl?.click()} title="Stream local video or music file">
            <FolderOpen size={14} /> <span class="hide-sm">File</span>
          </button>
          {#if media.queue.length > 0}
            <button class="btn btn-sm" type="button" onclick={onQueueNext} title="Play next in queue">
              <SkipForward size={14} />
            </button>
          {/if}
          {#if media.type !== 'none'}
            <button class="btn btn-danger btn-sm" type="button" onclick={onStopStream} title="Stop stream">
              <Square size={12} />
            </button>
          {/if}
        </div>
      {:else}
        <div class="viewer-status">
          <Crown size={14} />
          <span><strong>{presenterName}</strong> holds the stream lock</span>
          {#if media.title}
            <span class="sep">·</span>
            <span class="media-title">{media.title}</span>
          {/if}
        </div>
      {/if}

      <button
        class="btn btn-ghost btn-icon"
        type="button"
        onclick={onToggleCinema}
        title="Full Screen (stage + user cards only)"
      >
        <Maximize2 size={15} />
      </button>
    </div>
  {/if}

  {#if !cinemaMode && urlError}
    <div class="url-error">{urlError}</div>
  {/if}

  <!-- Main video viewport -->
  <div class="viewport">
    {#if media.type === 'none'}
      <div class="empty-stage">
        <div class="empty-icon">
          <UploadCloud size={34} />
        </div>
        {#if canControlStage}
          <h2>Drop a video link or local file</h2>
          <p>Paste a YouTube/Vimeo/direct link above, drag it right onto this stage, or share your screen.</p>
          <div class="empty-buttons">
            {#if canScreenShare}
              <button class="btn btn-primary" type="button" onclick={onStartScreenShare}>
                <MonitorUp size={15} /> Share Screen / Tab
              </button>
            {/if}
            <button class={canScreenShare ? 'btn' : 'btn btn-primary'} type="button" onclick={() => fileInputEl?.click()}>
              <FolderOpen size={15} /> Stream Local Media
            </button>
          </div>
        {:else}
          <h2>Waiting for {presenterName} to stream</h2>
          <p>Only one participant holds the stream lock at a time for smooth, lag-free playback.</p>
        {/if}
      </div>
    {:else if media.type === 'youtube'}
      <div class="player-fill" bind:this={ytHostEl}></div>
      {#if !ytReady}
        <div class="stage-skel skel" aria-label="Loading video player">
          <span class="stage-skel-label">Loading video player...</span>
        </div>
      {/if}
    {:else if media.type === 'vimeo' && vimeoId}
      <iframe
        title={media.title || 'Vimeo Player'}
        class="player-fill"
        src={`https://player.vimeo.com/video/${vimeoId}?autoplay=${media.isPlaying ? 1 : 0}`}
        allow="autoplay; fullscreen; picture-in-picture"
        allowfullscreen
      ></iframe>
    {:else if media.type === 'direct'}
      {#if isDirectAudio}
        <div class="audio-stage">
          <div class="audio-icon"><Music size={34} /></div>
          <div class="audio-label">SYNCED AUDIO</div>
          <h3 class="audio-title">{media.title}</h3>
        </div>
      {/if}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video
        bind:this={directVideoEl}
        class="player-fill"
        class:audio-ctrl={isDirectAudio}
        src={media.url}
        controls
        playsinline
        onloadstart={() => (directReady = false)}
        onloadeddata={() => (directReady = true)}
        onplay={() => onDirectEvent('play')}
        onpause={() => onDirectEvent('pause')}
        onseeked={() => onDirectEvent('seek')}
        onratechange={() => onDirectEvent('rate')}
        onwaiting={() => (localBuffering = true)}
        onplaying={() => {
          directReady = true;
          localBuffering = false;
        }}
        onended={() => {
          if (isPresenter && media.queue.length > 0) onQueueNext();
        }}
      ></video>
      {#if !directReady}
        <div class="stage-skel skel" aria-label="Loading video">
          <span class="stage-skel-label">Loading video...</span>
        </div>
      {/if}
    {:else if media.type === 'local' && isPresenter}
      {#if isLocalAudio}
        <div class="audio-stage">
          <div class="audio-icon"><Music size={34} /></div>
          <div class="audio-label">NOW STREAMING</div>
          <h3 class="audio-title">{media.title}</h3>
        </div>
      {/if}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video
        bind:this={localFileVideoEl}
        class="player-fill"
        class:audio-ctrl={isLocalAudio}
        src={localVideoFileUrl ?? ''}
        controls
        playsinline
        preload="auto"
      ></video>
    {:else if media.type === 'screen' || media.type === 'local'}
      {#if isLocalAudio}
        <div class="audio-stage">
          <div class="audio-icon"><Music size={34} /></div>
          <div class="audio-label">LISTENING TO {presenterName.toUpperCase()}</div>
          <h3 class="audio-title">{media.title}</h3>
        </div>
      {/if}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video
        bind:this={screenVideoEl}
        class="player-fill"
        class:audio-ctrl={isLocalAudio}
        autoplay
        playsinline
        muted={isPresenter}
        controls={!isPresenter}
      ></video>
      {#if !isPresenter && needsUnmuteTap && remoteScreenStream}
        <button class="btn btn-primary btn-sm unmute-float" type="button" onclick={handleUnmuteTap}>
          Tap for Audio
        </button>
      {/if}
      {#if !isPresenter && !remoteScreenStream}
        <div class="stage-skel skel" aria-label="Connecting to stream">
          <span class="stage-skel-label">Connecting to {presenterName}'s stream...</span>
        </div>
      {/if}
    {/if}

    {#if dragOver}
      <div class="drop-overlay">
        <UploadCloud size={40} />
        <span>Drop link or video file to stream</span>
      </div>
    {/if}

    {#if showSyncButton}
      <button class="sync-float btn btn-primary btn-sm" type="button" onclick={() => applySyncNow(media, false)}>
        <RefreshCw size={13} />
        Sync to Host
        {#if Math.abs(localDrift) >= 2}
          <span class="drift-num">({Math.abs(localDrift).toFixed(1)}s)</span>
        {/if}
      </button>
    {/if}

    {#if cinemaMode}
      <button
        class="exit-fs-btn btn btn-icon"
        type="button"
        onclick={onToggleCinema}
        title="Exit Full Screen (Esc)"
      >
        <Minimize2 size={15} />
      </button>
    {/if}

    {#if duckingActive && media.type !== 'none'}
      <div class="duck-pill">Voice Ducking</div>
    {/if}

    <!-- Lightweight CSS-only floating emoji reactions -->
    <div class="reactions-layer" aria-hidden="true">
      {#each reactions as r, i (r.id)}
        <span
          class="float-emoji"
          style={`right: ${18 + ((i * 23) % 90)}px;`}
        >
          {r.emoji}
        </span>
      {/each}
    </div>
  </div>
</div>

<style>
  .stage-wrap {
    position: relative;
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100%;
    min-width: 0;
    min-height: 0;
    background: var(--stage-bg);
    border: var(--border-width) solid var(--border);
    border-radius: var(--radius);
    overflow: hidden;
  }

  .stage-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 10px;
    background: var(--bg-elev);
    border-bottom: var(--border-width) solid var(--border);
    min-height: 50px;
    flex-shrink: 0;
  }

  .url-form {
    position: relative;
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 1;
    min-width: 0;
  }

  :global(.url-icon) {
    position: absolute;
    left: 10px;
    color: var(--text-muted);
    pointer-events: none;
  }

  .url-input {
    padding: 6px 10px 6px 30px !important;
    font-size: 12.5px !important;
    height: 32px;
  }

  .stage-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }

  .viewer-status {
    display: flex;
    align-items: center;
    gap: 7px;
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    color: var(--text-dim);
  }

  .viewer-status .sep {
    color: var(--text-muted);
  }

  .media-title {
    color: var(--text-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .url-error {
    padding: 5px 12px;
    background: var(--danger-soft);
    color: var(--danger-text);
    font-size: 12px;
    border-bottom: var(--border-width) solid var(--accent);
  }

  .viewport {
    position: relative;
    flex: 1;
    min-height: 0;
    width: 100%;
    background: var(--stage-bg);
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
  }

  .player-fill {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    max-width: 100%;
    max-height: 100%;
    border: 0;
    object-fit: contain !important;
    object-position: center center;
    background: #000;
  }

  .player-fill.audio-ctrl {
    top: auto;
    height: 54px;
    background: #141212;
    border-top: 1px solid rgba(244, 237, 224, 0.14);
  }

  .audio-stage {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 24px 20px 64px;
    text-align: center;
    width: 100%;
    max-width: 460px;
    color: #f4ede0;
  }

  .audio-icon {
    width: 68px;
    height: 68px;
    border-radius: 2px;
    display: grid;
    place-items: center;
    background: rgba(230, 57, 70, 0.2);
    border: 1.5px solid #e63946;
    color: #ff6b76;
    margin-bottom: 4px;
  }

  .audio-label {
    font-size: 10.5px;
    font-weight: 800;
    letter-spacing: 0.14em;
    color: #b5aa99;
  }

  .audio-title {
    margin: 0;
    font-size: 17px;
    font-weight: 700;
    word-break: break-word;
  }

  .empty-stage {
    text-align: center;
    padding: 20px 16px;
    width: 100%;
    max-width: 440px;
    box-sizing: border-box;
    color: #f4ede0;
  }

  .empty-icon {
    width: 56px;
    height: 56px;
    margin: 0 auto 12px;
    border-radius: 2px;
    display: grid;
    place-items: center;
    background: rgba(230, 57, 70, 0.2);
    color: #ff6b76;
    border: 1px solid rgba(230, 57, 70, 0.55);
  }

  .empty-stage h2 {
    margin: 0 0 6px;
    font-size: 16px;
    font-weight: 600;
    color: #f4ede0;
  }

  .empty-stage p {
    margin: 0 0 16px;
    color: #c2b8a8;
    font-size: 12.5px;
    line-height: 1.45;
  }

  .empty-buttons {
    display: flex;
    gap: 8px;
    justify-content: center;
    flex-wrap: wrap;
    width: 100%;
  }

  .drop-overlay {
    position: absolute;
    inset: 10px;
    border-radius: 2px;
    border: 2px dashed var(--accent);
    background: var(--drop-bg);
    color: var(--accent-text);
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    font-weight: 600;
    pointer-events: none;
  }

  .stage-skel {
    position: absolute;
    inset: 0;
    border: 0;
    border-radius: 0;
    display: grid;
    place-items: center;
    background: #141212;
  }

  .stage-skel-label {
    position: relative;
    z-index: 1;
    padding: 6px 14px;
    border: 1px solid rgba(244, 237, 224, 0.2);
    background: rgba(11, 10, 10, 0.85);
    color: #f4ede0;
    font-size: 12.5px;
    font-weight: 500;
  }

  .sync-float {
    position: absolute;
    left: 14px;
    bottom: 54px;
    box-shadow: var(--shadow);
  }

  .unmute-float {
    position: absolute;
    top: 12px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 20;
    box-shadow: var(--shadow);
  }

  .drift-num {
    opacity: 0.85;
    font-variant-numeric: tabular-nums;
  }

  .exit-fs-btn {
    position: absolute;
    top: 10px;
    right: 10px;
    z-index: 20;
    background: rgba(11, 10, 10, 0.72);
    border: 1px solid rgba(244, 237, 224, 0.28);
    color: #f4ede0;
    opacity: 0.72;
  }

  .exit-fs-btn:hover {
    opacity: 1;
    background: var(--accent);
    border-color: var(--accent);
    color: var(--on-accent);
  }

  .duck-pill {
    position: absolute;
    top: 12px;
    left: 12px;
    padding: 3px 9px;
    border-radius: 999px;
    font-size: 11px;
    font-weight: 700;
    background: var(--tile-overlay-bg);
    border: 1px solid var(--accent);
    color: #ff98a0;
    pointer-events: none;
  }

  .reactions-layer {
    position: absolute;
    inset: 0;
    pointer-events: none;
    overflow: hidden;
  }

  .float-emoji {
    position: absolute;
    bottom: 24px;
    font-size: 28px;
    animation: floatReaction 2.4s ease-out forwards;
  }

  @media (max-width: 720px) {
    .hide-sm {
      display: none;
    }
    .stage-bar {
      flex-wrap: wrap;
      gap: 6px;
      padding: 6px 8px;
      width: 100%;
      max-width: 100%;
      box-sizing: border-box;
      flex-shrink: 0;
      overflow: visible;
    }
    .url-form {
      flex: 1 1 100%;
      width: 100%;
      max-width: 100%;
      min-width: 0;
    }
    .url-input {
      flex: 1 1 0;
      min-width: 0;
      width: 0 !important;
    }
    .stage-actions {
      margin-right: auto;
      min-width: 0;
    }
    .viewport {
      height: 220px;
      min-height: 220px;
      flex: none;
      width: 100%;
      max-width: 100%;
    }
    :global(.room-shell.cinema) .viewport {
      height: auto;
      min-height: 0;
      flex: 1;
    }
    .empty-stage {
      padding: 16px 12px;
    }
    .empty-buttons :global(.btn) {
      flex: 1 1 140px;
      padding: 8px 10px;
      font-size: 12.5px;
    }
  }
</style>

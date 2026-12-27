<script lang="ts">
  import {
    Users,
    Lock,
    Wifi,
    Activity,
    RefreshCw,
    Sparkles,
    ShieldCheck,
    Sun,
    Moon,
    CalendarClock,
    ArrowRight,
    Play,
    Link2,
    HelpCircle,
    Coffee,
    Copy,
    Check,
    Eye,
    EyeOff,
    Settings,
    X
  } from 'lucide-svelte';
  import { onMount } from 'svelte';
  import GuideModal from './GuideModal.svelte';
  import type { RoomOptions } from '../lib/types';
  import { getDefaultServerUrl, resolveApiUrl } from '../lib/ws';
  import { isShortRoomCode, extractInviteToken, isValidInviteToken, isValidJoinInput } from '../lib/invite';

  interface Props {
    initialInviteToken?: string;
    initialServerUrl?: string;
    theme: 'dark' | 'light';
    busy?: boolean;
    error?: string;
    onToggleTheme: () => void;
    onCreate: (args: {
      name: string;
      roomName: string;
      password: string;
      serverUrl: string;
      scheduledFor: number;
      options: RoomOptions;
    }) => void;
    onJoin: (args: {
      name: string;
      inviteToken: string;
      roomId: string;
      ownerToken: string;
      password: string;
      serverUrl: string;
      lowData: boolean;
    }) => void;
  }

  let {
    initialInviteToken = '',
    initialServerUrl = '',
    theme,
    busy = false,
    error = '',
    onToggleTheme,
    onCreate,
    onJoin
  }: Props = $props();

  function defaultScheduleValue(): string {
    const d = new Date(Date.now() + 60 * 60 * 1000);
    d.setSeconds(0, 0);
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }

  let mode = $state<'create' | 'schedule' | 'join'>('create');
  let name = $state(localStorage.getItem('syncorx_name') || '');
  let roomName = $state('');
  let roomPassword = $state('');
  let joinPassword = $state('');
  let joinErr = $state('');
  let joinChecking = $state(false);
  let showRoomPassword = $state(false);
  let showJoinPassword = $state(false);
  let scheduleAt = $state(defaultScheduleValue());
  let scheduleErr = $state('');
  let inviteInput = $state('');
  let serverUrl = $state(getDefaultServerUrl());
  let showServerModal = $state(false);
  let serverDraft = $state('');
  let joinLowData = $state(false);
  let previewLoading = $state(false);
  let previewNotFound = $state(false);
  let previewTimer: number | null = null;
  let previewSeq = 0;
  let showGuide = $state(false);
  let showCoffee = $state(false);
  let upiCopied = $state(false);
  const UPI_ID = 'apatelpiyush-2@oksbi';
  const UPI_URI = 'upi://pay?pa=apatelpiyush-2@oksbi&pn=Piyush%20A%20Patel&tn=SyncorX%20Coffee&cu=INR';

  async function copyUpi() {
    try {
      await navigator.clipboard.writeText(UPI_ID);
      upiCopied = true;
      window.setTimeout(() => (upiCopied = false), 2000);
    } catch {
      // Fallback for restricted WebViews
      const ta = document.createElement('textarea');
      ta.value = UPI_ID;
      document.body.appendChild(ta);
      ta.select();
      try { document.execCommand('copy'); upiCopied = true; window.setTimeout(() => (upiCopied = false), 2000); } catch {}
      ta.remove();
    }
  }

  interface SavedSchedule {
    inviteToken: string;
    name: string;
    ownerName: string;
    scheduledFor: number;
    isOwner: boolean;
  }

  let upcomingSchedules = $state<SavedSchedule[]>([]);

  function loadUpcomingSchedules() {
    try {
      const raw = localStorage.getItem('syncorx_scheduled');
      const parsed: SavedSchedule[] = raw ? JSON.parse(raw) : [];
      const fresh = parsed
        .filter((it) => it && it.inviteToken && it.scheduledFor + 30 * 60 * 1000 > Date.now())
        .sort((a, b) => a.scheduledFor - b.scheduledFor);
      upcomingSchedules = fresh;
      localStorage.setItem('syncorx_scheduled', JSON.stringify(fresh));
    } catch {
      upcomingSchedules = [];
    }
  }

  function removeUpcoming(token: string) {
    upcomingSchedules = upcomingSchedules.filter((it) => it.inviteToken !== token);
    try {
      localStorage.setItem('syncorx_scheduled', JSON.stringify(upcomingSchedules));
    } catch {
      // Ignore
    }
  }

  function joinUpcoming(item: SavedSchedule) {
    const displayName = name.trim() || localStorage.getItem('syncorx_name')?.trim() || (item.isOwner ? item.ownerName : 'Guest');
    localStorage.setItem('syncorx_name', displayName);
    const ownerToken = localStorage.getItem(`syncorx_owner_${item.inviteToken}`) || '';
    onJoin({
      name: displayName,
      inviteToken: item.inviteToken,
      roomId: '',
      ownerToken,
      serverUrl: serverUrl.trim(),
      lowData: false
    });
  }

  onMount(() => {
    loadUpcomingSchedules();
  });
  let preview = $state<{
    name: string;
    ownerName: string;
    ownerAway: boolean;
    hasPassword?: boolean;
    scheduledFor: number;
    locked: boolean;
    members: number;
  } | null>(null);

  let options = $state<RoomOptions>({
    autoSync: true,
    allowSyncButton: true,
    showSyncStatus: true,
    defaultLowData: false,
    locked: false,
    inviteMode: 'url_only'
  });

  const parsedToken = $derived(extractInviteToken(inviteInput));
  const joinInputValid = $derived(isValidJoinInput(inviteInput));
  const hasSavedOwnerToken = $derived(
    !!parsedToken && isValidInviteToken(parsedToken) && !!localStorage.getItem(`syncorx_owner_${parsedToken}`)
  );

  $effect(() => {
    if (initialInviteToken && !inviteInput) {
      inviteInput = initialInviteToken;
      mode = 'join';
      fetchPreview(initialInviteToken, true);
    }
  });

  $effect(() => {
    if (initialServerUrl && !serverUrl) {
      serverUrl = initialServerUrl;
    }
  });

  function fetchPreview(raw: string, immediate = false) {
    if (previewTimer !== null) {
      window.clearTimeout(previewTimer);
      previewTimer = null;
    }
    const trimmed = raw.trim();
    const isCode = isShortRoomCode(trimmed);
    const token = isCode ? '' : extractInviteToken(trimmed);
    if (!isCode && !isValidInviteToken(token)) {
      previewSeq += 1;
      preview = null;
      previewLoading = false;
      previewNotFound = false;
      return;
    }

    const runLookup = async () => {
      const seq = ++previewSeq;
      previewLoading = true;
      previewNotFound = false;
      const endpoint = isCode
        ? `/api/code/${encodeURIComponent(trimmed.toUpperCase().replace(/[^A-Z0-9]/g, ''))}`
        : `/api/invite/${encodeURIComponent(token)}`;
      try {
        const res = await fetch(resolveApiUrl(serverUrl, endpoint));
        if (seq !== previewSeq) return;
        if (res.ok) {
          preview = await res.json();
          previewNotFound = false;
        } else {
          preview = null;
          previewNotFound = res.status === 404;
        }
      } catch {
        if (seq !== previewSeq) return;
        preview = null;
        previewNotFound = false;
      } finally {
        if (seq === previewSeq) previewLoading = false;
      }
    };

    if (immediate) {
      void runLookup();
    } else {
      previewTimer = window.setTimeout(() => {
        previewTimer = null;
        void runLookup();
      }, 280);
    }
  }

  function submitCreate(e: SubmitEvent) {
    e.preventDefault();
    scheduleErr = '';
    const displayName = name.trim() || 'Host';
    localStorage.setItem('syncorx_name', displayName);

    let scheduledFor = 0;
    if (mode === 'schedule') {
      const ts = new Date(scheduleAt).getTime();
      if (!Number.isFinite(ts) || ts <= Date.now() + 60_000) {
        scheduleErr = 'Pick a time at least 1 minute in the future.';
        return;
      }
      scheduledFor = ts;
    }

    onCreate({
      name: displayName,
      roomName: roomName.trim(),
      password: roomPassword,
      serverUrl: serverUrl.trim(),
      scheduledFor,
      options: { ...options }
    });
  }

  async function submitJoin(e: SubmitEvent) {
    e.preventDefault();
    joinErr = '';
    const displayName = name.trim() || 'Guest';
    localStorage.setItem('syncorx_name', displayName);
    const raw = inviteInput.trim();
    const isCode = isShortRoomCode(raw);
    const inviteToken = isCode ? '' : extractInviteToken(raw);
    const roomId = isCode ? raw.toUpperCase().replace(/[^A-Z0-9]/g, '') : '';
    const ownerToken = !isCode && inviteToken ? localStorage.getItem(`syncorx_owner_${inviteToken}`) || '' : '';

    // Verify invite/code and room password BEFORE switching to the Mic/Video preflight screen
    // so wrong passwords never wipe the entered room code or force re-picking mic/camera.
    if (!ownerToken) {
      joinChecking = true;
      try {
        const res = await fetch(resolveApiUrl(serverUrl, '/api/verify-password'), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ inviteToken, roomId, ownerToken, password: joinPassword })
        });
        if (!res.ok) {
          const body = await res.json().catch(() => null);
          joinErr = body?.error || 'Incorrect room password.';
          return;
        }
      } catch {
        joinErr = 'Unable to reach server. Because this runs on a free server, the first request may take 1–2 min to wake up — please retry.';
        return;
      } finally {
        joinChecking = false;
      }
    }

    onJoin({
      name: displayName,
      inviteToken,
      roomId,
      ownerToken,
      password: joinPassword,
      serverUrl: serverUrl.trim(),
      lowData: joinLowData
    });
  }
</script>

<div class="page">
  <!-- Minimalist top navigation bar -->
  <header class="nav">
    <div class="nav-brand">
      <div class="brand-mark"><img src="/icon.svg" alt="SyncorX" width="32" height="32" /></div>
      <span class="brand-word">SYNCORX</span>
      <span class="brand-divider">/</span>
      <span class="brand-sub">WATCH & CONFERENCE</span>
    </div>

    <div class="nav-right">
      <button
        type="button"
        class="btn btn-sm"
        onclick={() => (showGuide = true)}
        title="Guide & Help"
      >
        <HelpCircle size={14} /> <span>Guide</span>
      </button>
      <button
        type="button"
        class="btn btn-sm coffee-nav-btn"
        onclick={() => (showCoffee = true)}
        title="Buy me a coffee"
        aria-label="Buy me a coffee"
      >
        <Coffee size={14} /> <span class="hide-xs">Coffee</span>
      </button>
      <button
        type="button"
        class="btn btn-icon theme-btn"
        onclick={() => {
          serverDraft = serverUrl;
          showServerModal = true;
        }}
        title="Server Settings"
        aria-label="Server Settings"
      >
        <Settings size={15} />
      </button>
      <button
        type="button"
        class="btn btn-icon theme-btn"
        onclick={onToggleTheme}
        title={theme === 'dark' ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
      >
        {#if theme === 'dark'}<Sun size={15} />{:else}<Moon size={15} />{/if}
      </button>
    </div>
  </header>

  <main class="grid-shell">
    <!-- Left editorial hero showcase -->
    <section class="hero">
      <div class="eyebrow">
        <span class="live-dot"></span>
        <span>YOUR PEOPLE. YOUR CHAOS. YOUR SCREEN.</span>
      </div>

      <h1 class="headline">
        One stream.<br />
        Zero <span class="accent-underline">chaos.</span>
      </h1>

      <p class="lead">
        A fast, low-memory watch-party and video room where one authorized presenter runs the stage —
        paste a YouTube link, drop a file, or share your screen without melting anyone's laptop.
      </p>

      <!-- Pure CSS architectural stage wireframe (zero images / zero bloat) -->
      <div class="wireframe" aria-hidden="true">
        <div class="wf-bar">
          <span class="wf-dot red"></span>
          <span class="wf-pill"></span>
          <span class="wf-pill short"></span>
          <span class="wf-pill right"></span>
        </div>
        <div class="wf-body">
          <div class="wf-left">
            <div class="wf-top">
              <div class="wf-stage">
                <div class="wf-play"><Play size={14} /></div>
                <span class="wf-label">SYNCED STAGE</span>
              </div>
              <div class="wf-rcol">
                <div class="wf-tile"></div>
                <div class="wf-tile active"></div>
              </div>
            </div>
            <div class="wf-brow">
              <div class="wf-tile active"></div>
              <div class="wf-tile"></div>
              <div class="wf-tile"></div>
              <div class="wf-tile"></div>
            </div>
          </div>
          <div class="wf-chat">
            <div class="wf-msg"></div>
            <div class="wf-msg short"></div>
            <div class="wf-msg accent"></div>
            <div class="wf-msg"></div>
            <div class="wf-input"></div>
          </div>
        </div>
      </div>

      <div class="feature-index">
        <div class="feat">
          <span class="feat-num">01</span>
          <div>
            <strong>Single Stream Lock</strong>
            <span>Owner passes & reclaims control cleanly.</span>
          </div>
        </div>
        <div class="feat">
          <span class="feat-num">02</span>
          <div>
            <strong>Sync or Free Mode</strong>
            <span>Keep everyone aligned or let slow nets breathe.</span>
          </div>
        </div>
        <div class="feat">
          <span class="feat-num">03</span>
          <div>
            <strong>Schedule & Share</strong>
            <span>Create private links before movie night starts.</span>
          </div>
        </div>
      </div>
    </section>

    <!-- Right interactive room card -->
    <section class="panel-wrap">
      <div class="studio-card">
        <div class="mode-tabs">
          <button
            class="mtab"
            class:active={mode === 'create'}
            onclick={() => {
              mode = 'create';
              scheduleErr = '';
            }}
            type="button"
          >
            <Sparkles size={13} /> Create
          </button>
          <button
            class="mtab"
            class:active={mode === 'schedule'}
            onclick={() => {
              mode = 'schedule';
              scheduleErr = '';
            }}
            type="button"
          >
            <CalendarClock size={13} /> Schedule
          </button>
          <button
            class="mtab"
            class:active={mode === 'join'}
            onclick={() => {
              mode = 'join';
              scheduleErr = '';
            }}
            type="button"
          >
            <Users size={13} /> Join
          </button>
        </div>

        {#if error || scheduleErr || joinErr}
          <div class="error-box">{joinErr || scheduleErr || error}</div>
        {/if}

        {#if mode === 'create' || mode === 'schedule'}
          <form class="form" onsubmit={submitCreate}>
            <div class="field-grid">
              <label class="field">
                <span>Your Name</span>
                <input type="text" placeholder="e.g. Piyush" maxlength="28" bind:value={name} required />
              </label>

              <label class="field">
                <span>Room Name <small>(opt)</small></span>
                <input type="text" placeholder="Friday Chaos" maxlength="48" bind:value={roomName} />
              </label>
            </div>

            <label class="field">
              <span><Lock size={12} /> Room Password <small>(opt)</small></span>
              <div class="pw-wrap">
                <input
                  type={showRoomPassword ? 'text' : 'password'}
                  placeholder="Leave blank for no password"
                  maxlength="64"
                  autocomplete="new-password"
                  bind:value={roomPassword}
                />
                <button
                  type="button"
                  class="pw-toggle"
                  onclick={() => (showRoomPassword = !showRoomPassword)}
                  aria-label={showRoomPassword ? 'Hide password' : 'Show password'}
                  title={showRoomPassword ? 'Hide password' : 'Show password'}
                >
                  {#if showRoomPassword}<EyeOff size={14} />{:else}<Eye size={14} />{/if}
                </button>
              </div>
            </label>

            {#if mode === 'schedule'}
              <label class="field schedule-field">
                <span><CalendarClock size={12} /> Start Date & Time</span>
                <input type="datetime-local" class="dt-input" bind:value={scheduleAt} required />
              </label>
            {/if}

            {#if (preview?.hasPassword && !hasSavedOwnerToken) || (error && /password/i.test(error)) || (joinErr && /password/i.test(joinErr))}
              <label class="field">
                <span><Lock size={12} /> Room Password</span>
                <div class="pw-wrap">
                  <input
                    type={showJoinPassword ? 'text' : 'password'}
                    placeholder="Enter room password"
                    maxlength="64"
                    autocomplete="off"
                    bind:value={joinPassword}
                    oninput={() => (joinErr = '')}
                    required={Boolean(preview?.hasPassword && !hasSavedOwnerToken)}
                  />
                  <button
                    type="button"
                    class="pw-toggle"
                    onclick={() => (showJoinPassword = !showJoinPassword)}
                    aria-label={showJoinPassword ? 'Hide password' : 'Show password'}
                    title={showJoinPassword ? 'Hide password' : 'Show password'}
                  >
                    {#if showJoinPassword}<EyeOff size={14} />{:else}<Eye size={14} />{/if}
                  </button>
                </div>
              </label>
            {/if}

            <div class="cfg-box">
              <div class="cfg-head">Invite Mode</div>
              <div class="invite-mode-grid">
                <button
                  type="button"
                  class="cfg-chip"
                  class:on={options.inviteMode === 'url_only'}
                  onclick={() => (options.inviteMode = 'url_only')}
                >
                  <ShieldCheck size={12} />
                  <span>Privacy URL only</span>
                </button>
                <button
                  type="button"
                  class="cfg-chip"
                  class:on={options.inviteMode === 'code_and_link'}
                  onclick={() => (options.inviteMode = 'code_and_link')}
                >
                  <Link2 size={12} />
                  <span>Code + Link</span>
                </button>
              </div>
            </div>

            {#if (preview?.hasPassword && !hasSavedOwnerToken) || (error && /password/i.test(error)) || (joinErr && /password/i.test(joinErr))}
              <label class="field">
                <span><Lock size={12} /> Room Password</span>
                <div class="pw-wrap">
                  <input
                    type={showJoinPassword ? 'text' : 'password'}
                    placeholder="Enter room password"
                    maxlength="64"
                    autocomplete="off"
                    bind:value={joinPassword}
                    oninput={() => (joinErr = '')}
                    required={Boolean(preview?.hasPassword && !hasSavedOwnerToken)}
                  />
                  <button
                    type="button"
                    class="pw-toggle"
                    onclick={() => (showJoinPassword = !showJoinPassword)}
                    aria-label={showJoinPassword ? 'Hide password' : 'Show password'}
                    title={showJoinPassword ? 'Hide password' : 'Show password'}
                  >
                    {#if showJoinPassword}<EyeOff size={14} />{:else}<Eye size={14} />{/if}
                  </button>
                </div>
              </label>
            {/if}

            <div class="cfg-box">
              <div class="cfg-head">Host Defaults</div>
              <div class="cfg-grid">
                <button
                  type="button"
                  class="cfg-chip"
                  class:on={options.autoSync}
                  onclick={() => (options.autoSync = !options.autoSync)}
                >
                  <RefreshCw size={12} />
                  <span>Auto-Sync</span>
                </button>
                <button
                  type="button"
                  class="cfg-chip"
                  class:on={options.allowSyncButton}
                  onclick={() => (options.allowSyncButton = !options.allowSyncButton)}
                >
                  <ArrowRight size={12} />
                  <span>Sync Button</span>
                </button>
                <button
                  type="button"
                  class="cfg-chip"
                  class:on={options.showSyncStatus}
                  onclick={() => (options.showSyncStatus = !options.showSyncStatus)}
                >
                  <Activity size={12} />
                  <span>Status Pills</span>
                </button>
                <button
                  type="button"
                  class="cfg-chip"
                  class:on={options.defaultLowData}
                  onclick={() => (options.defaultLowData = !options.defaultLowData)}
                >
                  <Wifi size={12} />
                  <span>Low-Data</span>
                </button>
                <button
                  type="button"
                  class="cfg-chip wide"
                  class:on={options.locked}
                  onclick={() => (options.locked = !options.locked)}
                >
                  <Lock size={12} />
                  <span>Lock Room (Knock to Join)</span>
                </button>
              </div>
            </div>

            <button class="btn btn-primary submit-btn" type="submit" disabled={busy}>
              {#if busy}
                Connecting...
              {:else if mode === 'schedule'}
                <CalendarClock size={15} /> Schedule & Open Room
              {:else}
                <ArrowRight size={15} /> Create & Enter Room
              {/if}
            </button>
          </form>

          {#if mode === 'schedule' && upcomingSchedules.length > 0}
            <div class="upcoming-box">
              <div class="cfg-head">Upcoming Schedules ({upcomingSchedules.length})</div>
              <div class="upcoming-list">
                {#each upcomingSchedules as item (item.inviteToken)}
                  {@const isLive = item.scheduledFor <= Date.now()}
                  <div class="upcoming-row">
                    <div class="up-meta">
                      <div class="up-title">
                        <strong>{item.name}</strong>
                        {#if isLive}
                          <span class="badge badge-ok">Live</span>
                        {:else if item.isOwner}
                          <span class="badge badge-accent">Owner</span>
                        {/if}
                      </div>
                      <span class="up-sub">
                        {new Date(item.scheduledFor).toLocaleString([], {
                          month: 'short',
                          day: 'numeric',
                          hour: '2-digit',
                          minute: '2-digit'
                        })} · Hosted by {item.ownerName}
                      </span>
                    </div>
                    <div class="up-actions">
                      <button
                        type="button"
                        class="btn btn-primary btn-sm"
                        onclick={() => joinUpcoming(item)}
                      >
                        {isLive ? 'Join' : 'Open'}
                      </button>
                      <button
                        type="button"
                        class="btn btn-ghost btn-icon up-rm"
                        onclick={() => removeUpcoming(item.inviteToken)}
                        title="Remove from list"
                      >
                        <X size={13} />
                      </button>
                    </div>
                  </div>
                {/each}
              </div>
            </div>
          {/if}
        {:else}
          <form class="form" onsubmit={submitJoin}>
            <label class="field">
              <span>Your Name</span>
              <input type="text" placeholder="Your display name" maxlength="28" bind:value={name} required />
            </label>

            <label class="field">
              <span>Invite Link or Code</span>
              <input
                type="text"
                placeholder="Paste invite link or 6-char room code"
                maxlength="200"
                spellcheck="false"
                autocomplete="off"
                bind:value={inviteInput}
                oninput={() => {
                  joinErr = '';
                  fetchPreview(inviteInput);
                }}
                required
              />
            </label>

            {#if previewLoading}
              <div class="preview-pill" aria-busy="true">
                <div class="preview-meta" style="flex: 1;">
                  <div class="skel skel-line" style="width: 55%;"></div>
                  <div class="skel skel-line sm" style="width: 75%;"></div>
                </div>
                <div class="skel skel-pill"></div>
              </div>
            {:else if preview}
              <div class="preview-pill">
                <div class="preview-meta">
                  <strong>{preview.name}</strong>
                  <span class="preview-sub">
                    Hosted by {preview.ownerName}
                    {#if preview.scheduledFor > Date.now()}
                      · Starts {new Date(preview.scheduledFor).toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })}
                    {:else}
                      · {preview.members} inside
                    {/if}
                  </span>
                </div>
                <div class="preview-badges">
                  {#if hasSavedOwnerToken}
                    <span class="badge badge-accent"><ShieldCheck size={11} /> Owner</span>
                  {/if}
                  {#if preview.hasPassword && !hasSavedOwnerToken}
                    <span class="badge badge-warn"><Lock size={11} /> Password</span>
                  {/if}
                  {#if preview.scheduledFor > Date.now()}
                    <span class="badge badge-warn"><CalendarClock size={11} /> Scheduled</span>
                  {:else if preview.locked && !hasSavedOwnerToken}
                    <span class="badge badge-warn"><Lock size={11} /> Locked</span>
                  {:else}
                    <span class="badge badge-ok">Live</span>
                  {/if}
                </div>
              </div>
            {:else if previewNotFound && joinInputValid}
              <div class="preview-pill not-found">No matching room found (or link expired).</div>
            {/if}

            {#if (preview?.hasPassword && !hasSavedOwnerToken) || (error && /password/i.test(error)) || (joinErr && /password/i.test(joinErr))}
              <label class="field">
                <span><Lock size={12} /> Room Password</span>
                <div class="pw-wrap">
                  <input
                    type={showJoinPassword ? 'text' : 'password'}
                    placeholder="Enter room password"
                    maxlength="64"
                    autocomplete="off"
                    bind:value={joinPassword}
                    oninput={() => (joinErr = '')}
                    required={Boolean(preview?.hasPassword && !hasSavedOwnerToken)}
                  />
                  <button
                    type="button"
                    class="pw-toggle"
                    onclick={() => (showJoinPassword = !showJoinPassword)}
                    aria-label={showJoinPassword ? 'Hide password' : 'Show password'}
                    title={showJoinPassword ? 'Hide password' : 'Show password'}
                  >
                    {#if showJoinPassword}<EyeOff size={14} />{:else}<Eye size={14} />{/if}
                  </button>
                </div>
              </label>
            {/if}

            <div class="cfg-box">
              <button
                type="button"
                class="cfg-chip wide"
                class:on={joinLowData}
                onclick={() => (joinLowData = !joinLowData)}
              >
                <Wifi size={12} />
                <span>Join in Audio-Only / Low-Data Mode</span>
              </button>
            </div>

            <button class="btn btn-primary submit-btn" type="submit" disabled={busy || joinChecking || !joinInputValid || previewNotFound}>
              {joinChecking
                ? 'Checking...'
                : busy
                  ? 'Joining...'
                  : hasSavedOwnerToken
                    ? 'Enter again'
                    : preview?.locked
                      ? 'Knock to Join'
                      : 'Join Room'}
            </button>
          </form>
        {/if}

        <p class="wakeup-note">
          Hosted on a free server — first visit or connection may take <strong>1–2 min</strong> to wake up after being idle.
        </p>
      </div>
    </section>
  </main>

  {#if showGuide}
    <GuideModal onClose={() => (showGuide = false)} />
  {/if}

  {#if showCoffee}
    <div
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Buy Me a Coffee"
      onclick={(e) => {
        if (e.target === e.currentTarget) showCoffee = false;
      }}
    >
      <div class="modal-card coffee-modal">
        <div class="server-modal-head">
          <h3 class="coffee-title"><Coffee size={16} /> <span>Buy Me a Coffee</span></h3>
          <button type="button" class="btn btn-ghost btn-icon" onclick={() => (showCoffee = false)} aria-label="Close">
            <X size={16} />
          </button>
        </div>
        <p class="server-modal-sub">
          SyncorX is free to use and runs on a free-tier server. If it helped out, feel free to support with a cup of coffee! ❤️
        </p>

        <div class="coffee-qr-wrap">
          <img src="/upi_qr.png" alt="UPI QR code for apatelpiyush-2@oksbi" class="coffee-qr" />
        </div>

        <div class="upi-row">
          <code class="upi-id">{UPI_ID}</code>
          <button type="button" class="btn btn-sm" onclick={copyUpi}>
            {#if upiCopied}<Check size={13} /> <span>Copied</span>{:else}<Copy size={13} /> <span>Copy</span>{/if}
          </button>
        </div>

        <a class="btn btn-primary coffee-pay-btn" href={UPI_URI}>
          Pay via UPI App
        </a>

        <div class="coffee-footer">
          <span>Made with love by <strong>Piyush A Patel</strong></span>
          <div class="coffee-links">
            <a href="https://github.com/apatelpiyush" target="_blank" rel="noopener noreferrer">GitHub</a>
            <span>·</span>
            <a href="mailto:apatelpiyush@gmail.com">Email</a>
          </div>
        </div>
      </div>
    </div>
  {/if}

  {#if showServerModal}
    <div
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Server Settings"
      onclick={(e) => {
        if (e.target === e.currentTarget) showServerModal = false;
      }}
    >
      <div class="modal-card server-modal">
        <div class="server-modal-head">
          <h3>Server Settings</h3>
          <button type="button" class="btn btn-ghost btn-icon" onclick={() => (showServerModal = false)} aria-label="Close">
            <X size={16} />
          </button>
        </div>
        <p class="server-modal-sub">
          Leave blank to use this site's server. For standalone PC/Android apps, enter your SyncorX HTTPS URL (e.g. <code>https://syncorx.onrender.com</code>).
        </p>
        <label class="field">
          <span>Server URL</span>
          <input
            type="url"
            placeholder="https://syncorx.example.com"
            spellcheck="false"
            autocomplete="off"
            bind:value={serverDraft}
          />
        </label>
        <div style="display:flex; justify-content:flex-end; gap:8px; margin-top:14px;">
          <button
            type="button"
            class="btn"
            onclick={() => {
              serverDraft = '';
              serverUrl = '';
              try { localStorage.removeItem('syncorx_server_url'); } catch {}
              showServerModal = false;
            }}
          >
            Reset
          </button>
          <button
            type="button"
            class="btn btn-primary"
            onclick={() => {
              const clean = serverDraft.trim().replace(/\/+$/, '');
              serverUrl = clean;
              try {
                if (clean) localStorage.setItem('syncorx_server_url', clean);
                else localStorage.removeItem('syncorx_server_url');
              } catch {}
              showServerModal = false;
              if (inviteInput) fetchPreview(inviteInput, true);
            }}
          >
            Save
          </button>
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .page {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow-y: auto;
    background-color: var(--bg);
    background-image:
      linear-gradient(to right, var(--grid-line) 1px, transparent 1px),
      linear-gradient(to bottom, var(--grid-line) 1px, transparent 1px);
    background-size: 40px 40px;
  }

  .nav {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: max(16px, env(safe-area-inset-top)) max(32px, env(safe-area-inset-right)) 16px max(32px, env(safe-area-inset-left));
    border-bottom: var(--border-width) solid var(--border);
    background: var(--bg-elev);
    flex-shrink: 0;
  }

  .nav-brand {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .brand-mark {
    width: 32px;
    height: 32px;
    display: grid;
    place-items: center;
    border-radius: 6px;
    overflow: hidden;
    flex-shrink: 0;
  }

  .brand-mark img {
    width: 100%;
    height: 100%;
    display: block;
  }

  .brand-word {
    font-weight: 800;
    font-size: 15px;
    letter-spacing: 0.12em;
  }

  .brand-divider {
    color: var(--text-muted);
    font-weight: 300;
  }

  .brand-sub {
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.1em;
    color: var(--text-muted);
  }

  .nav-right {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .spec-tag {
    font-size: 10.5px;
    font-weight: 700;
    letter-spacing: 0.08em;
    padding: 4px 8px;
    border: var(--border-width) solid var(--border);
    background: var(--bg-card);
    color: var(--text-dim);
    border-radius: 2px;
  }

  .grid-shell {
    flex: 1;
    width: 100%;
    max-width: 1180px;
    margin: 0 auto;
    padding: 36px 32px;
    display: grid;
    grid-template-columns: 1.15fr 0.85fr;
    gap: 44px;
    align-items: center;
  }

  .hero {
    display: flex;
    flex-direction: column;
    gap: 18px;
    min-width: 0;
  }

  .eyebrow {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    width: fit-content;
    font-size: 11px;
    font-weight: 700;
    letter-spacing: 0.12em;
    color: var(--text-dim);
    padding: 5px 10px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border);
    border-radius: 2px;
  }

  .live-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-soft);
  }

  .headline {
    margin: 0;
    font-size: clamp(38px, 5vw, 60px);
    line-height: 0.98;
    font-weight: 900;
    letter-spacing: -0.04em;
    color: var(--text);
  }

  .accent-underline {
    color: var(--accent);
    text-decoration: underline;
    text-decoration-thickness: 4px;
    text-underline-offset: 6px;
  }

  .lead {
    margin: 0;
    max-width: 500px;
    font-size: 14.5px;
    line-height: 1.55;
    color: var(--text-dim);
  }

  /* Pure CSS wireframe preview of SyncorX's L-shaped room */
  .wireframe {
    margin-top: 4px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    border-radius: 2px;
    box-shadow: var(--card-shadow);
    overflow: hidden;
    max-width: 520px;
  }

  .wf-bar {
    height: 22px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    border-bottom: var(--border-width) solid var(--border);
    background: var(--bg-card);
  }

  .wf-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--accent);
  }

  .wf-pill {
    height: 6px;
    width: 54px;
    background: var(--border-strong);
    opacity: 0.55;
  }

  .wf-pill.short {
    width: 34px;
  }

  .wf-pill.right {
    margin-left: auto;
    width: 28px;
    background: var(--accent);
    opacity: 0.9;
  }

  .wf-body {
    display: grid;
    grid-template-columns: 1fr 112px;
    gap: 6px;
    padding: 6px;
    height: 158px;
  }

  .wf-left {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-height: 0;
  }

  .wf-top {
    flex: 1;
    display: grid;
    grid-template-columns: 1fr 48px;
    gap: 6px;
    min-height: 0;
  }

  .wf-stage {
    position: relative;
    background: var(--stage-bg);
    border: var(--border-width) solid var(--border);
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 6px;
  }

  .wf-play {
    width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    background: var(--accent);
    color: var(--on-accent);
  }

  .wf-label {
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.12em;
    color: rgba(244, 237, 224, 0.72);
  }

  .wf-rcol {
    display: flex;
    flex-direction: column-reverse;
    gap: 5px;
  }

  .wf-rcol .wf-tile {
    height: 36px;
  }

  .wf-brow {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 5px;
    height: 34px;
  }

  .wf-tile {
    background: var(--bg-card);
    border: var(--border-width) solid var(--border);
  }

  .wf-tile.active {
    border-color: var(--accent);
    background: var(--accent-soft);
  }

  .wf-chat {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 6px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border);
  }

  .wf-msg {
    height: 14px;
    background: var(--bg-subtle);
    border: 1px solid var(--border);
  }

  .wf-msg.short {
    width: 72%;
  }

  .wf-msg.accent {
    background: var(--accent-soft);
    border-color: var(--accent);
  }

  .wf-input {
    margin-top: auto;
    height: 18px;
    border: var(--border-width) solid var(--border-strong);
    background: var(--bg-input);
  }

  .feature-index {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 12px;
    padding-top: 8px;
    border-top: var(--border-width) solid var(--border);
    max-width: 560px;
  }

  .feat {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .feat-num {
    font-size: 11px;
    font-weight: 800;
    color: var(--accent);
    letter-spacing: 0.08em;
  }

  .feat strong {
    display: block;
    font-size: 12.5px;
  }

  .feat span {
    display: block;
    font-size: 11.5px;
    color: var(--text-muted);
    line-height: 1.35;
  }

  /* Right Action Card */
  .panel-wrap {
    width: 100%;
    display: flex;
    justify-content: flex-end;
  }

  .studio-card {
    width: 100%;
    max-width: 440px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    border-radius: 2px;
    padding: 20px;
    box-shadow: var(--card-shadow);
  }

  .mode-tabs {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 4px;
    padding: 3px;
    background: var(--bg);
    border: var(--border-width) solid var(--border);
    border-radius: 2px;
    margin-bottom: 16px;
  }

  .mtab {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    padding: 8px 6px;
    font-size: 12.5px;
    font-weight: 700;
    color: var(--text-dim);
    border-radius: 1px;
  }

  .mtab.active {
    background: var(--accent);
    color: var(--on-accent);
  }

  .form {
    display: flex;
    flex-direction: column;
    gap: 13px;
  }

  .field-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 5px;
    font-size: 12px;
    font-weight: 600;
    color: var(--text-dim);
  }

  .field span {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }

  .field small {
    color: var(--text-muted);
    font-weight: 400;
  }

  .pw-wrap {
    position: relative;
    display: flex;
    align-items: center;
  }

  .pw-wrap input {
    padding-right: 38px;
  }

  .pw-toggle {
    position: absolute;
    right: 6px;
    width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    background: transparent;
    border: none;
    color: var(--text-muted);
    border-radius: var(--radius-sm);
  }

  .pw-toggle:hover {
    color: var(--text);
    background: var(--bg-hover);
  }

  .dt-input {
    width: 100%;
    padding: 9px 10px;
    border-radius: 2px;
    border: var(--border-width) solid var(--border);
    background: var(--bg-input);
    color: var(--text);
    font-family: inherit;
    color-scheme: dark;
  }

  :global(:root[data-theme='light']) .dt-input {
    color-scheme: light;
  }

  .dt-input:focus {
    outline: none;
    border-color: var(--accent);
  }

  .cfg-box {
    background: var(--bg-subtle);
    border: var(--border-width) solid var(--border);
    padding: 10px;
    border-radius: 2px;
  }

  .cfg-head {
    font-size: 10.5px;
    font-weight: 800;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: var(--text-muted);
    margin-bottom: 8px;
  }

  .cfg-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px;
  }

  .upcoming-box {
    margin-top: 14px;
    padding-top: 12px;
    border-top: var(--border-width) solid var(--border);
  }

  .upcoming-list {
    display: flex;
    flex-direction: column;
    gap: 7px;
    max-height: 190px;
    overflow-y: auto;
  }

  .upcoming-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 10px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border);
    border-radius: 2px;
  }

  .up-meta {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }

  .up-title {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 12.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .up-sub {
    font-size: 11px;
    color: var(--text-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .up-actions {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }

  .up-rm {
    width: 26px;
    height: 26px;
  }

  .invite-mode-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px;
  }

  .cfg-chip {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 8px 10px;
    font-size: 12px;
    font-weight: 600;
    border: var(--border-width) solid var(--border);
    background: var(--bg-card);
    color: var(--text-dim);
    border-radius: 2px;
    justify-content: flex-start;
  }

  .cfg-chip.wide {
    grid-column: 1 / -1;
    width: 100%;
  }

  .cfg-chip.on {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--text);
  }

  .preview-pill {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 9px 12px;
    border-radius: 2px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border-strong);
    font-size: 12.5px;
  }

  .preview-pill.not-found {
    color: var(--text-muted);
    font-size: 12px;
    justify-content: flex-start;
  }

  .preview-meta {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }

  .preview-sub {
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .preview-badges {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
  }

  .skel-line {
    height: 12px;
  }

  .skel-line.sm {
    height: 9px;
    margin-top: 4px;
  }

  .skel-pill {
    width: 48px;
    height: 18px;
    border-radius: 999px;
  }

  .error-box {
    padding: 9px 12px;
    border-radius: 2px;
    background: var(--danger-soft);
    border: var(--border-width) solid var(--accent);
    color: var(--danger-text);
    font-size: 12.5px;
    margin-bottom: 12px;
  }

  .submit-btn {
    width: 100%;
    padding: 12px;
    font-size: 13.5px;
    font-weight: 700;
    letter-spacing: 0.02em;
  }

  .server-footer {
    margin-top: 14px;
    padding-top: 12px;
    border-top: var(--border-width) solid var(--border);
    text-align: center;
  }

  .server-toggle {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 11.5px;
    color: var(--text-muted);
    padding: 4px 8px;
  }

  .server-toggle:hover {
    color: var(--text-dim);
  }

  .modal-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 5, 5, 0.72);
    backdrop-filter: blur(4px);
    display: grid;
    place-items: center;
    padding: 16px;
    z-index: 60;
  }

  .modal-card {
    width: 100%;
    max-width: 420px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    box-shadow: var(--card-shadow);
    border-radius: 2px;
    padding: 20px;
  }

  .server-modal-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-bottom: 8px;
  }

  .server-modal-head h3 {
    margin: 0;
    font-size: 17px;
    font-weight: 800;
  }

  .server-modal-sub {
    margin: 0 0 14px;
    font-size: 12.5px;
    line-height: 1.5;
    color: var(--text-dim);
  }

  .server-modal-sub code {
    font-size: 11.5px;
    color: var(--text);
  }

  .wakeup-note {
    margin: 12px 0 0;
    padding-top: 10px;
    border-top: var(--border-width) solid var(--border);
    font-size: 11px;
    line-height: 1.45;
    color: var(--text-muted);
    text-align: center;
  }

  .wakeup-note strong {
    color: var(--text-dim);
  }

  .coffee-nav-btn {
    border-color: color-mix(in srgb, var(--accent) 45%, var(--border));
  }

  .coffee-modal {
    max-width: 360px;
    text-align: center;
  }

  .coffee-title {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    color: var(--accent-text);
  }

  .coffee-qr-wrap {
    display: inline-flex;
    padding: 10px;
    background: #fff;
    border-radius: 6px;
    margin: 2px auto 14px;
    border: var(--border-width) solid var(--border-strong);
  }

  .coffee-qr {
    width: 176px;
    height: 176px;
    display: block;
    object-fit: contain;
  }

  .upi-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 10px;
    background: var(--bg);
    border: var(--border-width) solid var(--border-strong);
    border-radius: 2px;
    margin-bottom: 10px;
  }

  .upi-id {
    font-size: 12.5px;
    font-weight: 700;
    color: var(--text);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .coffee-pay-btn {
    width: 100%;
    justify-content: center;
    text-decoration: none;
  }

  .coffee-footer {
    margin-top: 14px;
    padding-top: 12px;
    border-top: var(--border-width) solid var(--border);
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .coffee-links {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
  }

  .coffee-links a {
    color: var(--text-dim);
    text-decoration: none;
  }

  .coffee-links a:hover {
    color: var(--accent-text);
    text-decoration: underline;
  }

  @media (max-width: 960px) {
    .grid-shell {
      grid-template-columns: 1fr;
      padding: 24px 18px;
      gap: 28px;
    }
    .panel-wrap {
      justify-content: center;
    }
    .wireframe,
    .feature-index {
      display: none;
    }
    .nav {
      padding: max(12px, env(safe-area-inset-top)) max(18px, env(safe-area-inset-right)) 12px max(18px, env(safe-area-inset-left));
    }
  }

  @media (max-width: 520px) {
    .field-grid {
      grid-template-columns: 1fr;
    }
    .hide-xs,
    .brand-divider,
    .brand-sub {
      display: none;
    }
  }
</style>

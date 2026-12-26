<script lang="ts">
  import {
    MessageSquare,
    ListVideo,
    Users,
    SlidersHorizontal,
    Send,
    Plus,
    Trash2,
    Play,
    Crown,
    MicOff,
    VideoOff,
    Wifi,
    Lock,
    Pause,
    VolumeX,
    ShieldCheck,
    Check,
    X,
    Hand,
    Search,
    ArrowLeft,
    Paperclip,
    FileText,
    Download,
    UserX
  } from 'lucide-svelte';
  import type { ChatMessage, DirectMessage, KnockPeer, PeerInfo, QueueItem, RoomOptions } from '../lib/types';
  import { formatTime, parseChatSegments, parseMediaUrl } from '../lib/media';

  interface Props {
    selfId: string;
    hostId: string;
    presenterId: string;
    peers: PeerInfo[];
    knocks: KnockPeer[];
    options: RoomOptions;
    queue: QueueItem[];
    messages: ChatMessage[];
    directMessages: Record<string, DirectMessage[]>;
    unreadDms: Record<string, number>;
    unreadGroup: number;
    speakingIds: Record<string, boolean>;
    voiceDucking: boolean;
    hideSyncBadgesLocal: boolean;
    onSendChat: (text: string, attachmentId?: string) => void;
    onSendDM: (toPeerId: string, text: string, attachmentId?: string) => void;
    onUploadFile: (file: File) => Promise<{ id: string } | null>;
    onMarkDmRead: (peerId: string) => void;
    onMarkGroupRead: () => void;
    onLowerHand: (peerId: string) => void;
    onSendReaction: (emoji: string) => void;
    onJumpTimestamp: (seconds: number) => void;
    onQueueAdd: (url: string, title: string, type: 'youtube' | 'vimeo' | 'direct') => void;
    onQueueRemove: (id: string) => void;
    onQueuePlayItem: (id: string) => void;
    onSetPresenter: (peerId: string) => void;
    onTransferOwner: (peerId: string) => void;
    onKickPeer: (peerId: string) => void;
    onApproveKnock: (peerId: string) => void;
    onDenyKnock: (peerId: string) => void;
    onSetOptions: (patch: Partial<RoomOptions>) => void;
    onPauseAll: () => void;
    onMuteAll: () => void;
    onToggleVoiceDucking: () => void;
    onToggleHideSyncBadges: () => void;
  }

  let {
    selfId,
    hostId,
    presenterId,
    peers,
    knocks,
    options,
    queue,
    messages,
    directMessages,
    unreadDms,
    unreadGroup,
    speakingIds,
    voiceDucking,
    hideSyncBadgesLocal,
    onSendChat,
    onSendDM,
    onUploadFile,
    onMarkDmRead,
    onMarkGroupRead,
    onLowerHand,
    onSendReaction,
    onJumpTimestamp,
    onQueueAdd,
    onQueueRemove,
    onQueuePlayItem,
    onSetPresenter,
    onTransferOwner,
    onKickPeer,
    onApproveKnock,
    onDenyKnock,
    onSetOptions,
    onPauseAll,
    onMuteAll,
    onToggleVoiceDucking,
    onToggleHideSyncBadges
  }: Props = $props();

  const REACTIONS = ['🔥', '😂', '❤️', '😮', '👏', '🎉'];

  let tab = $state<'chat' | 'queue' | 'people' | 'controls'>('chat');
  let chatInput = $state('');
  let uploading = $state(false);
  let attachInputEl = $state<HTMLInputElement | null>(null);
  let queueInput = $state('');
  let queueError = $state('');
  let peopleSearch = $state('');
  let activeDmPeerId = $state<string | null>(null);
  let confirmTransferId = $state('');
  let chatScrollEl = $state<HTMLDivElement | null>(null);

  const isHost = $derived(selfId === hostId);
  const canManageQueue = $derived(selfId === presenterId);
  const showBadges = $derived(options.showSyncStatus && !hideSyncBadgesLocal);
  const raisedHandsCount = $derived(peers.filter((p) => p.handRaised).length);
  const totalUnreadDms = $derived(Object.values(unreadDms).reduce((a, b) => a + b, 0));
  const hasAnyUnreadChat = $derived(unreadGroup > 0 || totalUnreadDms > 0);
  const activeDmPeer = $derived(activeDmPeerId ? peers.find((p) => p.id === activeDmPeerId) ?? null : null);
  const currentDmMessages = $derived(activeDmPeerId ? directMessages[activeDmPeerId] ?? [] : []);
  const filteredPeers = $derived(
    peopleSearch.trim()
      ? peers.filter((p) => p.name.toLowerCase().includes(peopleSearch.trim().toLowerCase()))
      : peers
  );

  function openDm(peerId: string) {
    activeDmPeerId = peerId;
    tab = 'chat';
    onMarkDmRead(peerId);
  }

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function isImageMime(mime: string): boolean {
    return ['image/png', 'image/jpeg', 'image/webp', 'image/gif'].includes(mime);
  }

  async function handleAttachChange(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    uploading = true;
    try {
      const uploaded = await onUploadFile(file);
      if (uploaded) {
        if (activeDmPeerId) {
          onSendDM(activeDmPeerId, chatInput.trim(), uploaded.id);
        } else {
          onSendChat(chatInput.trim(), uploaded.id);
        }
        chatInput = '';
      }
    } finally {
      uploading = false;
    }
  }

  $effect(() => {
    // Clear unread dots automatically when viewing the matching thread.
    if (tab === 'chat') {
      if (activeDmPeerId && (unreadDms[activeDmPeerId] ?? 0) > 0) {
        onMarkDmRead(activeDmPeerId);
      } else if (!activeDmPeerId && unreadGroup > 0) {
        onMarkGroupRead();
      }
    }
  });

  $effect(() => {
    const _len = activeDmPeerId ? currentDmMessages.length : messages.length;
    if (tab === 'chat' && chatScrollEl) {
      queueMicrotask(() => {
        if (chatScrollEl) chatScrollEl.scrollTop = chatScrollEl.scrollHeight;
      });
    }
  });

  function submitChat(e: SubmitEvent) {
    e.preventDefault();
    if (!chatInput.trim()) return;
    if (activeDmPeerId) {
      onSendDM(activeDmPeerId, chatInput);
    } else {
      onSendChat(chatInput);
    }
    chatInput = '';
  }

  function submitQueue(e: SubmitEvent) {
    e.preventDefault();
    queueError = '';
    const parsed = parseMediaUrl(queueInput);
    if (!parsed) {
      queueError = 'Enter a valid YouTube, Vimeo, or .mp4/.webm URL.';
      return;
    }
    onQueueAdd(parsed.url, parsed.title, parsed.type);
    queueInput = '';
  }

  function syncBadgeLabel(p: PeerInfo): { text: string; cls: string } {
    if (p.syncState === 'buffering') return { text: 'Buffering', cls: 'badge-warn' };
    if (p.syncState === 'behind') return { text: `${p.syncDrift.toFixed(1)}s behind`, cls: 'badge-warn' };
    if (p.syncState === 'ahead') return { text: `${p.syncDrift.toFixed(1)}s ahead`, cls: 'badge-accent' };
    if (p.syncState === 'synced') return { text: 'Synced', cls: 'badge-ok' };
    return { text: 'Live', cls: 'badge-ok' };
  }
</script>

<aside class="side-panel">
  <div class="panel-tabs">
    <button class="ptab" class:active={tab === 'chat'} onclick={() => (tab = 'chat')} type="button" title="Chat">
      <span class="tab-ico-wrap">
        <MessageSquare size={14} />
        {#if hasAnyUnreadChat && !(tab === 'chat' && !activeDmPeerId && totalUnreadDms === 0)}
          <span class="tab-dot"></span>
        {/if}
      </span>
      <span>Chat</span>
    </button>
    <button class="ptab" class:active={tab === 'queue'} onclick={() => (tab = 'queue')} type="button" title="Watch Queue">
      <ListVideo size={14} />
      {#if queue.length > 0}<span class="count">{queue.length}</span>{/if}
    </button>
    <button class="ptab" class:active={tab === 'people'} onclick={() => (tab = 'people')} type="button" title="People">
      <span class="tab-ico-wrap">
        <Users size={14} />
        {#if totalUnreadDms > 0}
          <span class="tab-dot"></span>
        {/if}
      </span>
      <span class="count" class:alert={knocks.length > 0 || raisedHandsCount > 0}>
        {peers.length}{#if knocks.length}+{knocks.length}{/if}{#if raisedHandsCount > 0} · ✋{raisedHandsCount}{/if}
      </span>
    </button>
    <button class="ptab" class:active={tab === 'controls'} onclick={() => (tab = 'controls')} type="button" title="Controls">
      <SlidersHorizontal size={14} />
    </button>
  </div>

  {#if tab === 'chat'}
    {#if activeDmPeer}
      <div class="dm-bar">
        <button type="button" class="btn btn-ghost btn-sm dm-back" onclick={() => (activeDmPeerId = null)}>
          <ArrowLeft size={13} /> Room
          {#if unreadGroup > 0}<span class="inline-dot"></span>{/if}
        </button>
        <span class="dm-title">Private · <strong>{activeDmPeer.name}</strong></span>
      </div>
    {:else if activeDmPeerId}
      <div class="dm-bar">
        <button type="button" class="btn btn-ghost btn-sm dm-back" onclick={() => (activeDmPeerId = null)}>
          <ArrowLeft size={13} /> Room
        </button>
        <span class="dm-title">User left the room</span>
      </div>
    {/if}

    <div class="chat-body" bind:this={chatScrollEl}>
      {#if activeDmPeerId}
        {#if currentDmMessages.length === 0}
          <div class="empty-note">Private chat — only you and {activeDmPeer?.name ?? 'this user'} can see these messages.</div>
        {/if}
        {#each currentDmMessages as dm (dm.id)}
          <div class="chat-msg" class:self={dm.senderId === selfId}>
            <div class="msg-head">
              <span class="msg-author">{dm.senderId === selfId ? 'You' : dm.senderName}</span>
              <span class="msg-time">{new Date(dm.ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span>
            </div>
            <div class="msg-text">
              {#each parseChatSegments(dm.text) as seg}
                {#if seg.seconds !== undefined}
                  <button
                    type="button"
                    class="ts-link"
                    onclick={() => onJumpTimestamp(seg.seconds!)}
                    title={`Jump to ${formatTime(seg.seconds)}`}
                  >
                    {seg.text}
                  </button>
                {:else}
                  {seg.text}
                {/if}
              {/each}
            </div>
            {#if dm.attachment}
              <div class="att-card">
                {#if isImageMime(dm.attachment.mimeType)}
                  <a href={dm.attachment.url} target="_blank" rel="noopener noreferrer" class="att-img-link">
                    <img src={dm.attachment.url} alt={dm.attachment.name} class="att-img" loading="lazy" />
                  </a>
                {/if}
                <a href={dm.attachment.url} download={dm.attachment.name} class="att-row">
                  <FileText size={13} />
                  <span class="att-name">{dm.attachment.name}</span>
                  <span class="att-size">{formatBytes(dm.attachment.size)}</span>
                  <Download size={12} />
                </a>
              </div>
            {/if}
          </div>
        {/each}
      {:else}
        {#if messages.length === 0}
          <div class="empty-note">Say hi or drop a timestamp like <code>12:40</code> to jump there.</div>
        {/if}
        {#each messages as m (m.id)}
          {#if m.system}
            <div class="sys-msg">{m.text}</div>
          {:else}
            <div class="chat-msg" class:self={m.senderId === selfId}>
              <div class="msg-head">
                <span class="msg-author">{m.senderId === selfId ? 'You' : m.senderName}</span>
                <span class="msg-time">{new Date(m.ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span>
              </div>
              <div class="msg-text">
                {#each parseChatSegments(m.text) as seg}
                  {#if seg.seconds !== undefined}
                    <button
                      type="button"
                      class="ts-link"
                      onclick={() => onJumpTimestamp(seg.seconds!)}
                      title={`Jump to ${formatTime(seg.seconds)}`}
                    >
                      {seg.text}
                    </button>
                  {:else}
                    {seg.text}
                  {/if}
                {/each}
              </div>
              {#if m.attachment}
                <div class="att-card">
                  {#if isImageMime(m.attachment.mimeType)}
                    <a href={m.attachment.url} target="_blank" rel="noopener noreferrer" class="att-img-link">
                      <img src={m.attachment.url} alt={m.attachment.name} class="att-img" loading="lazy" />
                    </a>
                  {/if}
                  <a href={m.attachment.url} download={m.attachment.name} class="att-row">
                    <FileText size={13} />
                    <span class="att-name">{m.attachment.name}</span>
                    <span class="att-size">{formatBytes(m.attachment.size)}</span>
                    <Download size={12} />
                  </a>
                </div>
              {/if}
            </div>
          {/if}
        {/each}
      {/if}
    </div>

    {#if !activeDmPeerId}
      <div class="reaction-strip">
        {#each REACTIONS as emoji}
          <button class="react-btn" type="button" onclick={() => onSendReaction(emoji)} title={`Send ${emoji}`}>
            {emoji}
          </button>
        {/each}
      </div>
    {/if}

    <form class="chat-form" onsubmit={submitChat}>
      <input
        bind:this={attachInputEl}
        type="file"
        hidden
        onchange={handleAttachChange}
      />
      <button
        class="btn btn-icon"
        type="button"
        disabled={uploading || (!!activeDmPeerId && !activeDmPeer)}
        onclick={() => attachInputEl?.click()}
        title="Attach file (max 10 MB)"
      >
        <Paperclip size={14} />
      </button>
      <input
        type="text"
        placeholder={uploading ? 'Uploading...' : activeDmPeer ? `Message ${activeDmPeer.name} privately...` : 'Message room...'}
        maxlength="500"
        bind:value={chatInput}
        disabled={uploading}
      />
      <button class="btn btn-primary btn-icon" type="submit" disabled={uploading || !chatInput.trim() || (!!activeDmPeerId && !activeDmPeer)} title="Send">
        <Send size={14} />
      </button>
    </form>
  {:else if tab === 'queue'}
    <div class="panel-scroll">
      {#if canManageQueue}
        <form class="queue-form" onsubmit={submitQueue}>
          <input type="text" placeholder="Add YouTube / Vimeo / .mp4 URL" bind:value={queueInput} />
          <button class="btn btn-primary btn-icon" type="submit" title="Add to queue">
            <Plus size={15} />
          </button>
        </form>
        {#if queueError}<div class="mini-err">{queueError}</div>{/if}
      {:else}
        <div class="hint-box">Only the presenter or host can edit the watch queue.</div>
      {/if}

      {#if queue.length === 0}
        <div class="empty-note">Queue is empty. Add links to play back-to-back automatically.</div>
      {:else}
        <div class="queue-list">
          {#each queue as item, idx (item.id)}
            <div class="queue-item">
              <span class="q-idx">{idx + 1}</span>
              <div class="q-meta">
                <div class="q-title">{item.title}</div>
                <div class="q-sub">{item.type} · added by {item.addedBy}</div>
              </div>
              {#if canManageQueue}
                <div class="q-btns">
                  <button class="btn btn-ghost btn-icon btn-xs" type="button" onclick={() => onQueuePlayItem(item.id)} title="Play now">
                    <Play size={13} />
                  </button>
                  <button class="btn btn-ghost btn-icon btn-xs" type="button" onclick={() => onQueueRemove(item.id)} title="Remove">
                    <Trash2 size={13} />
                  </button>
                </div>
              {/if}
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {:else if tab === 'people'}
    <div class="panel-scroll">
      {#if isHost && knocks.length > 0}
        <div class="knock-box">
          <div class="section-label">Knocking ({knocks.length})</div>
          {#each knocks as k (k.id)}
            <div class="knock-row">
              <span>{k.name}</span>
              <div class="knock-btns">
                <button class="btn btn-primary btn-sm" type="button" onclick={() => onApproveKnock(k.id)} title="Approve">
                  <Check size={13} />
                </button>
                <button class="btn btn-danger btn-sm" type="button" onclick={() => onDenyKnock(k.id)} title="Deny">
                  <X size={13} />
                </button>
              </div>
            </div>
          {/each}
        </div>
      {/if}

      <div class="search-box">
        <Search size={13} class="search-ico" />
        <input
          type="search"
          placeholder="Search people..."
          bind:value={peopleSearch}
          class="search-input"
        />
      </div>

      <div class="people-list">
        {#each filteredPeers as p (p.id)}
          {@const badge = syncBadgeLabel(p)}
          {@const dmUnread = unreadDms[p.id] ?? 0}
          <div class="person-row" class:speaking={speakingIds[p.id]}>
            <div class="p-info">
              <div class="p-name">
                <span>{p.name}{p.id === selfId ? ' (you)' : ''}</span>
                {#if p.id === hostId}
                  <span class="badge badge-accent">Host</span>
                {/if}
                {#if p.id === presenterId}
                  <span class="badge badge-ok" title="Holds stream lock"><Crown size={10} /> Stream</span>
                {/if}
                {#if p.handRaised}
                  <span class="badge badge-warn" title="Hand raised"><Hand size={10} /> Raised</span>
                {/if}
              </div>
              <div class="p-flags">
                {#if showBadges}
                  <span class={`badge ${badge.cls}`}>{badge.text}</span>
                {/if}
                {#if p.muted}<span class="flag-icon" title="Muted"><MicOff size={11} /></span>{/if}
                {#if p.camOff}<span class="flag-icon" title="Camera off"><VideoOff size={11} /></span>{/if}
                {#if p.lowData}<span class="flag-icon" title="Low-data mode"><Wifi size={11} /></span>{/if}
              </div>
            </div>

            <div class="p-actions">
              {#if p.id !== selfId}
                <button
                  class="btn btn-ghost btn-icon btn-xs dm-btn"
                  type="button"
                  onclick={() => openDm(p.id)}
                  title={`Private chat with ${p.name}`}
                >
                  <MessageSquare size={13} />
                  {#if dmUnread > 0}<span class="dm-dot">{dmUnread}</span>{/if}
                </button>
              {/if}
              {#if isHost && p.handRaised}
                <button
                  class="btn btn-sm"
                  type="button"
                  onclick={() => onLowerHand(p.id)}
                  title="Lower hand"
                >
                  Lower
                </button>
              {/if}
              {#if isHost}
                {#if p.id !== presenterId}
                  <button
                    class="btn btn-sm"
                    type="button"
                    onclick={() => onSetPresenter(p.id)}
                    title={p.id === selfId ? 'Take stream lock back' : 'Give stream lock to this user'}
                  >
                    <Crown size={12} /> {p.id === selfId ? 'Reclaim' : 'Stream'}
                  </button>
                {/if}
                {#if p.id !== selfId}
                  {#if confirmTransferId === p.id}
                    <button
                      class="btn btn-danger btn-sm"
                      type="button"
                      onclick={() => {
                        onTransferOwner(p.id);
                        confirmTransferId = '';
                      }}
                      title="Confirm ownership transfer"
                    >
                      Confirm
                    </button>
                    <button
                      class="btn btn-ghost btn-icon btn-xs"
                      type="button"
                      onclick={() => (confirmTransferId = '')}
                      title="Cancel"
                    >
                      <X size={12} />
                    </button>
                  {:else}
                    <button
                      class="btn btn-ghost btn-icon btn-xs"
                      type="button"
                      onclick={() => (confirmTransferId = p.id)}
                      title="Transfer room ownership"
                    >
                      <ShieldCheck size={13} />
                    </button>
                    <button
                      class="btn btn-ghost btn-icon btn-xs kick-btn"
                      type="button"
                      onclick={() => onKickPeer(p.id)}
                      title="Remove user from room"
                    >
                      <UserX size={13} />
                    </button>
                  {/if}
                {/if}
              {/if}
            </div>
          </div>
        {/each}
        {#if filteredPeers.length === 0}
          <div class="empty-note">No participant matches "{peopleSearch}".</div>
        {/if}
      </div>
    </div>
  {:else}
    <div class="panel-scroll">
      <div class="section-label">Your Preferences</div>
      <div class="toggle-row">
        <div class="toggle-meta">
          <span class="toggle-title">Voice Ducking</span>
          <span class="toggle-desc">Lower video volume automatically when someone speaks</span>
        </div>
        <button type="button" class="switch" class:on={voiceDucking} onclick={onToggleVoiceDucking} aria-label="Toggle voice ducking"></button>
      </div>

      <div class="toggle-row">
        <div class="toggle-meta">
          <span class="toggle-title">Show Sync Badges</span>
          <span class="toggle-desc">Hide per-user status pills locally for a cleaner view</span>
        </div>
        <button type="button" class="switch" class:on={!hideSyncBadgesLocal} onclick={onToggleHideSyncBadges} aria-label="Toggle local sync badges"></button>
      </div>

      <div class="divider"></div>
      <div class="section-label">Host Controls</div>

      {#if isHost}
        <div class="host-btn-grid">
          <button class="btn btn-sm" type="button" onclick={onPauseAll}>
            <Pause size={13} /> Pause All
          </button>
          <button class="btn btn-sm" type="button" onclick={onMuteAll}>
            <VolumeX size={13} /> Mute All
          </button>
        </div>

        <div class="toggle-row">
          <div class="toggle-meta">
            <span class="toggle-title">Auto-Sync Playback</span>
            <span class="toggle-desc">Turn off for weak connections (free mode)</span>
          </div>
          <button
            type="button"
            class="switch"
            class:on={options.autoSync}
            onclick={() => onSetOptions({ autoSync: !options.autoSync })}
            aria-label="Toggle auto sync"
          ></button>
        </div>

        <div class="toggle-row">
          <div class="toggle-meta">
            <span class="toggle-title">Sync-to-Host Button</span>
            <span class="toggle-desc">Allow one-click resync button</span>
          </div>
          <button
            type="button"
            class="switch"
            class:on={options.allowSyncButton}
            onclick={() => onSetOptions({ allowSyncButton: !options.allowSyncButton })}
            aria-label="Toggle sync button"
          ></button>
        </div>

        <div class="toggle-row">
          <div class="toggle-meta">
            <span class="toggle-title">Room Sync Badges</span>
            <span class="toggle-desc">Share Synced / Behind / Buffering status</span>
          </div>
          <button
            type="button"
            class="switch"
            class:on={options.showSyncStatus}
            onclick={() => onSetOptions({ showSyncStatus: !options.showSyncStatus })}
            aria-label="Toggle room sync badges"
          ></button>
        </div>

        <div class="toggle-row">
          <div class="toggle-meta">
            <span class="toggle-title"><Lock size={12} /> Lock Room</span>
            <span class="toggle-desc">New joiners must knock for approval</span>
          </div>
          <button
            type="button"
            class="switch"
            class:on={options.locked}
            onclick={() => onSetOptions({ locked: !options.locked })}
            aria-label="Toggle room lock"
          ></button>
        </div>
      {:else}
        <div class="hint-box">Only the room host can change global sync, lock, or mute controls.</div>
      {/if}
    </div>
  {/if}
</aside>

<style>
  .side-panel {
    display: flex;
    flex-direction: column;
    width: 310px;
    flex-shrink: 0;
    height: 100%;
    min-height: 0;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border);
    border-radius: var(--radius);
    overflow: hidden;
  }

  .panel-tabs {
    display: grid;
    grid-template-columns: 1.2fr 1fr 1.1fr 0.8fr;
    gap: 4px;
    padding: 6px;
    border-bottom: var(--border-width) solid var(--border);
    background: var(--bg-subtle);
  }

  .ptab {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    padding: 7px 6px;
    font-size: 12px;
    font-weight: 500;
    color: var(--text-dim);
    border-radius: 2px;
  }

  .ptab.active {
    background: var(--bg-card);
    color: var(--text);
    border-color: var(--border-strong);
  }

  .tab-ico-wrap {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .tab-dot {
    position: absolute;
    top: -3px;
    right: -4px;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--accent);
    box-shadow: 0 0 0 1.5px var(--bg-elev);
  }

  .inline-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--accent);
    display: inline-block;
  }

  .count {
    font-size: 10.5px;
    font-weight: 700;
    padding: 1px 5px;
    border-radius: 999px;
    background: var(--bg-hover);
    color: var(--text);
  }

  .count.alert {
    background: var(--warn-soft);
    color: var(--warn);
  }

  .chat-body {
    flex: 1;
    overflow-y: auto;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .sys-msg {
    align-self: center;
    font-size: 11px;
    color: var(--text-muted);
    background: var(--bg-subtle);
    padding: 3px 9px;
    border-radius: 999px;
    text-align: center;
  }

  .chat-msg {
    padding: 7px 10px;
    border-radius: 2px;
    background: var(--bg-card);
    border: var(--border-width) solid var(--border);
  }

  .chat-msg.self {
    background: var(--self-msg-bg);
    border-color: var(--self-msg-border);
  }

  .msg-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 2px;
    font-size: 11px;
  }

  .msg-author {
    font-weight: 600;
    color: var(--text-dim);
  }

  .msg-time {
    color: var(--text-muted);
  }

  .msg-text {
    font-size: 13px;
    word-break: break-word;
  }

  .ts-link {
    display: inline;
    padding: 0 4px;
    border-radius: 2px;
    color: var(--accent-text);
    background: var(--accent-soft);
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }

  .ts-link:hover {
    background: var(--accent);
    color: var(--on-accent);
  }

  .reaction-strip {
    display: flex;
    justify-content: space-between;
    padding: 5px 8px;
    border-top: var(--border-width) solid var(--border);
    background: var(--bg-subtle);
  }

  .react-btn {
    padding: 3px 7px;
    font-size: 16px;
    border-radius: 6px;
  }

  .react-btn:hover {
    background: var(--bg-hover);
  }

  .chat-form {
    display: flex;
    gap: 6px;
    padding: 8px;
    border-top: 1px solid var(--border);
  }

  .chat-form input {
    padding: 7px 10px;
    font-size: 13px;
  }

  .panel-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .queue-form {
    display: flex;
    gap: 6px;
  }

  .queue-form input {
    padding: 7px 10px;
    font-size: 12.5px;
  }

  .mini-err {
    font-size: 11.5px;
    color: var(--danger-text);
  }

  .queue-list,
  .people-list {
    display: flex;
    flex-direction: column;
    gap: 7px;
  }

  .queue-item {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px;
    border-radius: 2px;
    background: var(--bg-card);
    border: 1px solid var(--border);
  }

  .q-idx {
    font-size: 11px;
    font-weight: 700;
    color: var(--text-muted);
    width: 16px;
    text-align: center;
  }

  .q-meta {
    flex: 1;
    min-width: 0;
  }

  .q-title {
    font-size: 12.5px;
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .q-sub {
    font-size: 11px;
    color: var(--text-muted);
  }

  .q-btns {
    display: flex;
    gap: 2px;
  }

  .btn-xs {
    width: 26px;
    height: 26px;
  }

  .kick-btn:hover {
    color: var(--danger-text) !important;
    background: var(--danger-soft) !important;
  }

  .person-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 10px;
    border-radius: 2px;
    background: var(--bg-card);
    border: 1px solid var(--border);
  }

  .p-actions {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }

  .dm-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    background: var(--accent-soft);
    border-bottom: var(--border-width) solid var(--accent);
    font-size: 12px;
  }

  .dm-back {
    padding: 3px 7px;
  }

  .dm-title {
    color: var(--text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .search-box {
    position: relative;
    display: flex;
    align-items: center;
  }

  :global(.search-ico) {
    position: absolute;
    left: 10px;
    color: var(--text-muted);
    pointer-events: none;
  }

  .search-input {
    padding: 7px 10px 7px 30px !important;
    font-size: 12.5px !important;
  }

  .dm-btn {
    position: relative;
  }

  .dm-dot {
    position: absolute;
    top: -3px;
    right: -3px;
    min-width: 14px;
    height: 14px;
    padding: 0 3px;
    border-radius: 999px;
    background: var(--accent);
    color: var(--on-accent);
    font-size: 9.5px;
    font-weight: 800;
    display: grid;
    place-items: center;
  }

  .att-card {
    margin-top: 6px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .att-img-link {
    display: block;
    overflow: hidden;
    border: var(--border-width) solid var(--border);
    border-radius: 2px;
  }

  .att-img {
    display: block;
    width: 100%;
    max-height: 180px;
    object-fit: cover;
    background: #000;
  }

  .att-row {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 8px;
    border-radius: 2px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border);
    color: var(--text);
    text-decoration: none;
    font-size: 12px;
  }

  .att-row:hover {
    border-color: var(--accent);
  }

  .att-name {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-weight: 500;
  }

  .att-size {
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .person-row.speaking {
    border-color: var(--accent);
    box-shadow: inset 0 0 0 1px var(--accent);
  }

  .p-info {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }

  .p-name {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-wrap: wrap;
    font-size: 13px;
    font-weight: 500;
  }

  .p-flags {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-wrap: wrap;
  }

  .flag-icon {
    display: inline-flex;
    color: var(--text-muted);
  }

  .knock-box {
    padding: 10px;
    border-radius: 2px;
    background: var(--warn-soft);
    border: 1px solid rgba(245, 158, 11, 0.35);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .knock-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 13px;
    font-weight: 500;
  }

  .knock-btns {
    display: flex;
    gap: 4px;
  }

  .section-label {
    font-size: 11px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-muted);
  }

  .divider {
    height: 1px;
    background: var(--border);
    margin: 4px 0;
  }

  .host-btn-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }

  .empty-note,
  .hint-box {
    padding: 12px;
    border-radius: 2px;
    background: var(--bg-subtle);
    border: var(--border-width) solid var(--border);
    font-size: 12px;
    color: var(--text-muted);
    text-align: center;
  }

  .toggle-title {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }

  @media (max-width: 900px) {
    .side-panel {
      width: 100%;
      flex: 1;
      min-height: 250px;
      height: auto;
    }
  }
</style>

<script lang="ts">
  import { Search, ArrowLeft, X } from 'lucide-svelte';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  type Category =
    | 'All'
    | 'Getting Started'
    | 'Streaming'
    | 'Audio & Video'
    | 'Chat & DMs'
    | 'Host Controls'
    | 'Privacy & Install';

  interface GuideItem {
    title: string;
    category: Exclude<Category, 'All'>;
    where: string;
    summary: string;
    steps: string[];
  }

  const CATEGORIES: Category[] = [
    'All',
    'Getting Started',
    'Streaming',
    'Audio & Video',
    'Chat & DMs',
    'Host Controls',
    'Privacy & Install'
  ];

  const ITEMS: GuideItem[] = [
    {
      title: 'Create a Room',
      category: 'Getting Started',
      where: 'Home → Create tab',
      summary: 'Start a live watch-party and video room immediately with custom host defaults.',
      steps: [
        'On the home page, stay on the Create tab.',
        'Enter your name and an optional room name.',
        'Pick Invite Mode (Privacy URL only or Code + Link) and toggle Host Defaults.',
        'Click Create & Enter Room, choose Mic/Video ON or OFF, then click Enter Room.'
      ]
    },
    {
      title: 'Schedule a Room',
      category: 'Getting Started',
      where: 'Home → Schedule tab',
      summary: 'Create a private invite link ahead of time with a live countdown stage and calendar reminders.',
      steps: [
        'Open the Schedule tab on the home page.',
        'Enter your name, optional room name, and choose a future date & time.',
        'Click Schedule & Open Room.',
        'Click Copy Invite to share early — guests wait on the countdown screen until start time (or click Start Now).',
        'Use Add to Calendar (.ics with a 10-min reminder) or Google Calendar to save it on your device. Only the owner’s calendar entry includes the invite link.'
      ]
    },
    {
      title: 'Add Scheduled Room to Calendar',
      category: 'Getting Started',
      where: 'Scheduled Room Countdown Screen',
      summary: 'Save a scheduled room to any device calendar with a built-in 10-minute reminder alarm — zero API keys needed.',
      steps: [
        'On the scheduled room countdown screen, click Add to Calendar to download an .ics file (works on Android, iPhone, Windows, macOS, Linux, Apple Calendar & Outlook).',
        'Or click Google Calendar to open a pre-filled event in one tap.',
        'Privacy: only the room owner’s calendar event includes the invite link; guests only see the room name, host name, and start time.'
      ]
    },
    {
      title: 'Join a Room',
      category: 'Getting Started',
      where: 'Invite Link or Home → Join tab',
      summary: 'Enter an existing room via an invite link or 6-character room code.',
      steps: [
        'If someone sent you a link, open it directly — pick Mic/Video ON or OFF, then tap Enter Room.',
        'Or open the Join tab on the home page, paste the link (or 6-char code if enabled), and submit.',
        'If the room is locked, wait on the Knocking screen until the host approves you.'
      ]
    },
    {
      title: 'Single-Presenter Stream Lock',
      category: 'Streaming',
      where: 'Side Panel → People tab',
      summary: 'Only one person can stream or control the main stage at a time — even the owner cannot override while delegated.',
      steps: [
        'By default, the room owner starts with the Stream Lock (crown badge).',
        'To hand it off: Host opens People tab → clicks Stream next to a participant.',
        'To take it back: Host opens People tab → clicks Reclaim next to their own name.'
      ]
    },
    {
      title: 'Paste or Drag-and-Drop Media Links',
      category: 'Streaming',
      where: 'Top of Video Stage',
      summary: 'Play YouTube, YouTube Music, Vimeo, or direct video/audio links (.mp4, .webm, .mp3, .wav, .m4a, .ogg) in sync.',
      steps: [
        'Hold the Stream Lock (crown icon).',
        'Paste a link into the URL bar and click Play — OR drag and drop the link straight onto the stage.',
        'Direct audio links show a lightweight Now Playing card with full sync and voice ducking.'
      ]
    },
    {
      title: 'Screen / Tab Share',
      category: 'Streaming',
      where: 'Stage Bar → Screen button',
      summary: 'Broadcast your desktop, window, or browser tab live over WebRTC.',
      steps: [
        'Make sure you hold the Stream Lock.',
        'Click Screen on the stage bar (or Share Screen / Tab on the empty stage).',
        'Select the tab/window (check "Share audio" if sharing a tab with sound).',
        'Click the red Stop square button on the stage bar to stop sharing.'
      ]
    },
    {
      title: 'Local Video & Music Streaming',
      category: 'Streaming',
      where: 'Stage Bar → File button',
      summary: 'Stream a local video or music file (.mp3, .wav, .m4a, .ogg, .flac, .mp4, .webm) directly from your device.',
      steps: [
        'Hold the Stream Lock.',
        'Click File (or drag a video/music file onto the stage) and select your file.',
        'Music files show a Now Playing card and stream audio-only with near-zero CPU/RAM.',
        'Press play if your browser pauses autoplay. For videos, use .mp4 with AAC audio for best sound compatibility.'
      ]
    },
    {
      title: 'Watch Queue',
      category: 'Streaming',
      where: 'Side Panel → Queue tab',
      summary: 'Line up multiple video links to play back-to-back automatically.',
      steps: [
        'Open the Queue tab (list icon) in the right side panel.',
        'If you hold the Stream Lock, paste a YouTube/Vimeo/direct link and click +.',
        'Click the Play icon on any item to jump to it, or click Skip Forward on the stage bar.'
      ]
    },
    {
      title: 'Auto-Sync vs Free Mode',
      category: 'Streaming',
      where: 'Home Defaults / Controls tab',
      summary: 'Keep everyone timed together or let users with slow internet buffer independently.',
      steps: [
        'Toggle Auto-Sync before creating the room (or live in Side Panel → Controls).',
        'Auto-Sync ON corrects drift over ~2 seconds automatically.',
        'Auto-Sync OFF (Free Mode) stops forcing seeks so weak connections play smoothly.'
      ]
    },
    {
      title: 'Sync-to-Host Button',
      category: 'Streaming',
      where: 'Bottom-left of Video Stage',
      summary: 'One-click jump back to the presenter’s exact timestamp.',
      steps: [
        'Host keeps Sync Button enabled in Host Defaults or Controls tab.',
        'When Free Mode is on (or if you drift > 2s behind), click the floating Sync to Host button on the video.'
      ]
    },
    {
      title: 'Status Pills (Sync Badges)',
      category: 'Streaming',
      where: 'Side Panel → People tab',
      summary: 'Tiny badges showing whether each user is Live, Synced, Buffering, or X seconds behind/ahead.',
      steps: [
        'Host enables Status Pills before launch or in Controls → Room Sync Badges.',
        'Open the People tab to see each user’s status badge under their name.',
        'Any user can hide badges locally in Controls → Show Sync Badges.'
      ]
    },
    {
      title: 'Audio-Only / Low-Data Mode',
      category: 'Audio & Video',
      where: 'Top Bar → Low-Data (Wi-Fi icon)',
      summary: 'Turns off webcam video sending and receiving to save RAM, CPU, battery, and mobile data.',
      steps: [
        'Host can set Default Low-Data before creating a room, or guests can toggle it on the Join tab.',
        'Inside a room, click the Low-Data (Wi-Fi icon) button in the top bar anytime to toggle it live.'
      ]
    },
    {
      title: 'Voice Ducking',
      category: 'Audio & Video',
      where: 'Side Panel → Controls tab',
      summary: 'Automatically lowers the video volume while someone talks, then restores it when quiet.',
      steps: [
        'Open Side Panel → Controls (sliders icon).',
        'Toggle Voice Ducking ON or OFF (personal preference — does not affect others).'
      ]
    },
    {
      title: 'Raise Hand',
      category: 'Audio & Video',
      where: 'Your Video Card (near mic icon)',
      summary: 'Signal the host or group without interrupting the audio.',
      steps: [
        'Click the small Hand button inside the bottom bar of your own video card (right beside the mic icon).',
        'Everyone sees a ✋ indicator on your card and in the People tab.',
        'Click it again to lower — or the host can click Lower next to your name in the People tab.'
      ]
    },
    {
      title: 'Full Screen / Cinema Mode',
      category: 'Audio & Video',
      where: 'Stage Bar → Expand icon (↗↙)',
      summary: 'Hides the top bar, URL bar, and chat panel so only the shared video and normal-sized user cards show.',
      steps: [
        'Click the Expand icon on the right side of the stage bar.',
        'Press Esc or click the floating Minimize button in the top-right corner of the video to exit.'
      ]
    },
    {
      title: 'Group Chat & Clickable Timestamps',
      category: 'Chat & DMs',
      where: 'Side Panel → Chat tab',
      summary: 'Real-time text chat with clickable mm:ss timestamps that jump the player.',
      steps: [
        'Open the Chat tab and type a message.',
        'Include a timestamp like 12:40 or 1:05:22 — it becomes clickable to jump (for the presenter or in Free Mode).',
        'A red dot appears on the Chat tab icon whenever a new unread message arrives.'
      ]
    },
    {
      title: 'Private 1-to-1 Chat (DM) & Search',
      category: 'Chat & DMs',
      where: 'Side Panel → People tab',
      summary: 'Send private messages inside the call visible strictly to you and the chosen user.',
      steps: [
        'Open the People tab in the right side panel.',
        'Use the Search people... box at the top to filter members by name.',
        'Click the small chat icon next to any user to open a private thread (Private · Name).',
        'Click ← Room to return to group chat. Red dots alert you on the Chat tab, People tab, and ← Room button.'
      ]
    },
    {
      title: 'Chat & DM File Uploads (10 MB Max)',
      category: 'Chat & DMs',
      where: 'Chat Input → Paperclip icon',
      summary: 'Share images, PDFs, or files up to 10 MB without stalling the call or overloading RAM.',
      steps: [
        'Inside either Group Chat or a Private DM, click the Paperclip button next to the message input.',
        'Choose a file up to 10 MB. Images show inline previews; other files show a download card.',
        'Files auto-delete after 2 hours or when the room expires.'
      ]
    },
    {
      title: 'Lock Room (Knock to Join)',
      category: 'Host Controls',
      where: 'Home Defaults / Controls tab',
      summary: 'Require host approval before newcomers can enter the room.',
      steps: [
        'Enable Lock Room before creating or live in Side Panel → Controls.',
        'When someone knocks, open the People tab and click the check (approve) or X (deny) button.',
        'Returning owners automatically bypass the lock.'
      ]
    },
    {
      title: 'Persistent Ownership & Transfer',
      category: 'Host Controls',
      where: 'Side Panel → People tab (Shield icon)',
      summary: 'Ownership stays reserved if the owner drops accidentally, and transfers only when chosen.',
      steps: [
        'If the owner leaves by mistake, nobody else becomes host — the room shows "Owner away".',
        'Reopening the room lets the owner click Enter again and automatically reclaim ownership.',
        'To transfer permanently: Host clicks the Shield icon next to a user in People tab → Confirm.'
      ]
    },
    {
      title: 'Kick / Remove User',
      category: 'Host Controls',
      where: 'Side Panel → People tab (Remove icon)',
      summary: 'Remove a participant immediately — their session token is invalidated so refreshing cannot bring them back.',
      steps: [
        'Open Side Panel → People tab (owner only).',
        'Click the small Remove User icon next to the participant you want to remove.',
        'To block them permanently from re-entering via a forwarded link, enable Lock Room (Knock to Join) or generate a limited/5-min invite link.'
      ]
    },
    {
      title: '5-Min & Max-N-User Invite Links',
      category: 'Privacy & Install',
      where: 'Room Top Bar → Invite button',
      summary: 'Create temporary or limited-use links so forwarded invites expire automatically.',
      steps: [
        'As the room owner, click Invite in the room top bar.',
        'Choose Standard link, 5 min only, or Max N users (1–50).',
        'Click Copy Link — wrong passwords or denied knocks never consume a user slot.',
        'Guests never receive your invite link or room code inside the room.'
      ]
    },
    {
      title: 'Live Connection Dot & Server Settings',
      category: 'Privacy & Install',
      where: 'Room Top Bar Dot / Home Gear Icon',
      summary: 'Check real-time latency inside a call, or point standalone PC/Android apps to your server URL.',
      steps: [
        'Inside a room, the small dot in the top bar shows WebSocket ping: Green (<120 ms), Yellow (120–300 ms), Red (300+ ms).',
        'On standalone Desktop or Android apps, click the Settings gear icon in the home top bar to enter or reset your SyncorX HTTPS server URL.'
      ]
    },
    {
      title: 'Invite Mode (Privacy URL vs Code + Link)',
      category: 'Privacy & Install',
      where: 'Home → Create/Schedule → Invite Mode',
      summary: 'Choose whether rooms use an opaque link only or also provide a 6-character code.',
      steps: [
        'Privacy URL only (default): hides room code completely and rejects code-based joins.',
        'Code + Link: lets the owner click Invite inside the room to view/copy both the 6-char code and link.',
        'Only the current room owner can see the Invite button and share the link.'
      ]
    },
    {
      title: 'Auto-Expiry (30 Minutes)',
      category: 'Privacy & Install',
      where: 'Automatic (Server)',
      summary: 'Empty rooms automatically delete themselves along with all codes, links, and uploads.',
      steps: [
        'If a normal room has zero users for 30 minutes, it is purged completely.',
        'Scheduled rooms wait until their start time; if nobody joins within 30 minutes after start, they expire too.',
        'Expired links and codes immediately stop working.'
      ]
    },
    {
      title: 'Install / Download App (PWA)',
      category: 'Privacy & Install',
      where: 'Home Top Bar → Download button',
      summary: 'Install SyncorX as a standalone lightweight app on PC or phone.',
      steps: [
        'Click Download on the home page (or the browser address bar Install icon over HTTPS).',
        'On iPhone/iPad: tap Share → Add to Home Screen.',
        'On Android LAN testing, run the server with -tls and open the https:// address.'
      ]
    }
  ];

  let query = $state('');
  let category = $state<Category>('All');

  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return ITEMS.filter((item) => {
      if (category !== 'All' && item.category !== category) return false;
      if (!q) return true;
      return (
        item.title.toLowerCase().includes(q) ||
        item.category.toLowerCase().includes(q) ||
        item.where.toLowerCase().includes(q) ||
        item.summary.toLowerCase().includes(q) ||
        item.steps.some((s) => s.toLowerCase().includes(q))
      );
    });
  });

  function onKeyDown(e: KeyboardEvent) {
    if (e.key === 'Escape') onClose();
  }
</script>

<svelte:window onkeydown={onKeyDown} />

<div class="guide-overlay" role="dialog" aria-modal="true" aria-label="SyncorX Guide and Help">
  <div class="guide-shell">
    <header class="guide-head">
      <div class="gh-left">
        <button class="btn btn-sm" type="button" onclick={onClose}>
          <ArrowLeft size={14} /> Back
        </button>
        <div>
          <h2>SyncorX Guide</h2>
          <p class="gh-sub">Every button, feature, and how to get to it ({filtered.length} of {ITEMS.length})</p>
        </div>
      </div>

      <button class="btn btn-icon" type="button" onclick={onClose} title="Close guide (Esc)">
        <X size={16} />
      </button>
    </header>

    <div class="guide-controls">
      <div class="guide-search">
        <Search size={15} class="g-search-ico" />
        <input
          type="search"
          placeholder="Search any button or feature (e.g. hand, upload, lock, schedule, DM, sync)..."
          bind:value={query}
          class="g-search-input"
        />
      </div>

      <div class="cat-strip">
        {#each CATEGORIES as cat}
          <button
            type="button"
            class="cat-btn"
            class:active={category === cat}
            onclick={() => (category = cat)}
          >
            {cat}
          </button>
        {/each}
      </div>
    </div>

    <div class="guide-body">
      {#if filtered.length === 0}
        <div class="guide-empty">
          No guide entry matches "<strong>{query}</strong>". Try searching <code>stream</code>, <code>upload</code>, <code>hand</code>, or <code>invite</code>.
        </div>
      {:else}
        <div class="guide-grid">
          {#each filtered as item (item.title)}
            <article class="g-card">
              <div class="g-card-top">
                <span class="badge badge-accent">{item.category}</span>
                <span class="g-where">{item.where}</span>
              </div>
              <h3>{item.title}</h3>
              <p class="g-summary">{item.summary}</p>
              <ol class="g-steps">
                {#each item.steps as step}
                  <li>{step}</li>
                {/each}
              </ol>
            </article>
          {/each}
        </div>
      {/if}
    </div>
  </div>
</div>

<style>
  .guide-overlay {
    position: fixed;
    inset: 0;
    z-index: 80;
    background: var(--bg);
    background-image:
      linear-gradient(to right, var(--grid-line) 1px, transparent 1px),
      linear-gradient(to bottom, var(--grid-line) 1px, transparent 1px);
    background-size: 40px 40px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .guide-shell {
    width: 100%;
    max-width: 1180px;
    height: 100%;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    min-height: 0;
  }

  .guide-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 16px 24px;
    border-bottom: var(--border-width) solid var(--border);
    background: var(--bg-elev);
    flex-shrink: 0;
  }

  .gh-left {
    display: flex;
    align-items: center;
    gap: 14px;
    min-width: 0;
  }

  h2 {
    margin: 0;
    font-size: 19px;
    font-weight: 800;
    letter-spacing: -0.02em;
  }

  .gh-sub {
    margin: 1px 0 0;
    font-size: 12px;
    color: var(--text-muted);
  }

  .guide-controls {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 24px;
    border-bottom: var(--border-width) solid var(--border);
    background: var(--bg-elev);
    flex-shrink: 0;
  }

  .guide-search {
    position: relative;
    display: flex;
    align-items: center;
  }

  :global(.g-search-ico) {
    position: absolute;
    left: 12px;
    color: var(--text-muted);
    pointer-events: none;
  }

  .g-search-input {
    padding: 10px 12px 10px 36px !important;
    font-size: 13.5px !important;
  }

  .cat-strip {
    display: flex;
    gap: 6px;
    overflow-x: auto;
    padding-bottom: 2px;
  }

  .cat-btn {
    padding: 5px 11px;
    font-size: 12px;
    font-weight: 600;
    border: var(--border-width) solid var(--border);
    background: var(--bg-card);
    color: var(--text-dim);
    border-radius: 2px;
    white-space: nowrap;
  }

  .cat-btn.active {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--on-accent);
  }

  .guide-body {
    flex: 1;
    overflow-y: auto;
    padding: 20px 24px 32px;
  }

  .guide-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
    gap: 14px;
  }

  .g-card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 16px;
    background: var(--bg-elev);
    border: var(--border-width) solid var(--border-strong);
    border-radius: 2px;
    box-shadow: var(--card-shadow);
  }

  .g-card-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
  }

  .g-where {
    font-size: 11px;
    font-weight: 600;
    color: var(--text-muted);
  }

  .g-card h3 {
    margin: 0;
    font-size: 15.5px;
    font-weight: 800;
  }

  .g-summary {
    margin: 0;
    font-size: 12.5px;
    color: var(--text-dim);
  }

  .g-steps {
    margin: 4px 0 0;
    padding-left: 18px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    font-size: 12.5px;
    color: var(--text);
    line-height: 1.4;
  }

  .guide-empty {
    padding: 36px 20px;
    text-align: center;
    border: var(--border-width) solid var(--border);
    background: var(--bg-elev);
    color: var(--text-muted);
    font-size: 13.5px;
  }

  @media (max-width: 640px) {
    .guide-head,
    .guide-controls,
    .guide-body {
      padding-left: 14px;
      padding-right: 14px;
    }
    .guide-grid {
      grid-template-columns: 1fr;
    }
  }
</style>

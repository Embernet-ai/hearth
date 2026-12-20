<script lang="ts">
  // The meeting itself: the browser joins the company's own LiveKit server with the short token Hearth signed, and the call runs
  // between the two. Hearth carries no media. `seed` is for tests and screenshots only: tiles to draw with no server behind them.
  import { onDestroy, onMount } from 'svelte';
  import { Room, RoomEvent, Track, type Participant, type TrackPublication } from 'livekit-client';

  type Tile = { id: string; name: string; me: boolean; camOn: boolean; micOn: boolean; speaking: boolean; screen: boolean; el?: HTMLElement };
  let { url, token, name, host = false, recording = false, title = '', dialIn = '', pin = '', meetingId = '', seed = null }:
    { url: string; token: string; name: string; host?: boolean; recording?: boolean; title?: string; dialIn?: string; pin?: string; meetingId?: string; seed?: Tile[] | null } = $props();

  let room: Room | null = null;
  // The recording state is held here so the button and the badge change the moment the server says yes, whatever the page does with its own data.
  // svelte-ignore state_referenced_locally
  let rec = $state(recording);
  $effect(() => { rec = recording; });
  async function record(ev: SubmitEvent, verb: 'record' | 'record-stop') {
    ev.preventDefault();
    ev.stopPropagation();
    try {
      const res = await fetch('/meetings/' + meetingId + '/' + verb, { method: 'POST', headers: { Accept: 'application/json' }, credentials: 'same-origin' });
      if (!res.ok && res.status !== 303) {
        const why = res.headers.get('X-Hearth-Reason');
        alert(why || 'The recording did not change.');
        return;
      }
      rec = verb === 'record';
    } catch (e) {
      alert(String((e as Error)?.message ?? e));
    }
  }
  // svelte-ignore state_referenced_locally
  let phase = $state<'joining' | 'live' | 'left' | 'failed'>(seed ? 'live' : 'joining');
  let err = $state('');
  let mic = $state(true);
  let cam = $state(true);
  let sharing = $state(false);
  let side = $state(false);
  // svelte-ignore state_referenced_locally
  let tiles = $state<Tile[]>(seed ?? []);
  const els = new Map<string, HTMLElement>();
  const audio = new Map<string, HTMLElement>();

  const initials = (n: string) => n.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => w[0]?.toUpperCase()).join('') || '?';
  const tint = (n: string) => { let h = 0; for (const c of n) h = (h * 31 + c.charCodeAt(0)) % 360; return `background:hsl(${h} 45% 32%)`; };

  function video(pub: TrackPublication | undefined): HTMLElement | undefined {
    if (!pub?.track || pub.isMuted) return undefined;
    const sid = pub.trackSid;
    let el = els.get(sid);
    if (!el) { el = pub.track.attach(); els.set(sid, el); }
    return el;
  }
  function rebuild() {
    if (!room) return;
    const list: Participant[] = [room.localParticipant, ...room.remoteParticipants.values()];
    const out: Tile[] = [];
    for (const p of list) {
      const me = p === room.localParticipant;
      const camPub = p.getTrackPublication(Track.Source.Camera);
      const scrPub = p.getTrackPublication(Track.Source.ScreenShare);
      const scr = video(scrPub);
      if (scr) out.push({ id: p.identity + ':screen', name: (p.name || p.identity) + ' (screen)', me, camOn: true, micOn: true, speaking: false, screen: true, el: scr });
      const v = video(camPub);
      out.push({ id: p.identity, name: p.name || p.identity, me, camOn: !!v, micOn: p.isMicrophoneEnabled, speaking: p.isSpeaking, screen: false, el: v });
      if (!me) {
        const a = p.getTrackPublication(Track.Source.Microphone);
        if (a?.track && !audio.has(a.trackSid)) { const ae = a.track.attach(); audio.set(a.trackSid, ae); document.body.appendChild(ae); }
      }
    }
    tiles = out;
  }
  // a tile shows its camera by holding the element LiveKit made for the track
  function hold(node: HTMLElement, el?: HTMLElement) {
    const put = (e?: HTMLElement) => { node.replaceChildren(); if (e) node.appendChild(e); };
    put(el);
    return { update: put };
  }

  onMount(async () => {
    if (seed) return;
    try {
      room = new Room({ adaptiveStream: true, dynacast: true });
      for (const ev of [RoomEvent.TrackSubscribed, RoomEvent.TrackUnsubscribed, RoomEvent.LocalTrackPublished, RoomEvent.LocalTrackUnpublished, RoomEvent.TrackMuted, RoomEvent.TrackUnmuted,
        RoomEvent.ParticipantConnected, RoomEvent.ParticipantDisconnected, RoomEvent.ActiveSpeakersChanged]) room.on(ev as any, rebuild);
      room.on(RoomEvent.Disconnected, () => { phase = 'left'; });
      await room.connect(url, token);
      phase = 'live';
      try { await room.localParticipant.setMicrophoneEnabled(true); } catch { mic = false; }
      try { await room.localParticipant.setCameraEnabled(true); } catch { cam = false; }
      rebuild();
    } catch (e: any) {
      phase = 'failed';
      err = e?.message || 'could not join';
    }
  });
  onDestroy(() => { room?.disconnect(); audio.forEach((a) => a.remove()); });

  async function toggleMic() { mic = !mic; await room?.localParticipant.setMicrophoneEnabled(mic); rebuild(); }
  async function toggleCam() { cam = !cam; await room?.localParticipant.setCameraEnabled(cam); rebuild(); }
  async function toggleShare() { try { sharing = !sharing; await room?.localParticipant.setScreenShareEnabled(sharing); } catch { sharing = false; } rebuild(); }
  function leave() { room?.disconnect(); phase = 'left'; }
  const cols = $derived(tiles.length <= 1 ? 1 : tiles.length <= 4 ? 2 : tiles.length <= 9 ? 3 : 4);
</script>

{#snippet ico(d: string)}<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html d}</svg>{/snippet}

<div class="meeting" data-meeting-room>
  {#if phase === 'failed'}
    <p class="muted" role="alert">Could not join the meeting: {err}</p>
  {:else if phase === 'left'}
    <p class="muted">You left the meeting. <a href="/chat/meetings">Back to meetings</a></p>
  {:else}
    <div class="mr-room" class:withside={side}>
      <div class="mr-stage" style={'--cols:' + cols} data-stage>
        {#each tiles as t (t.id)}
          <div class="mr-tile" class:speaking={t.speaking} data-tile={t.id}>
            {#if t.camOn}<div class="mr-vid" use:hold={t.el}></div>{:else}<div class="mr-avatar" style={tint(t.name)} aria-hidden="true">{initials(t.name)}</div>{/if}
            <span class="mr-cap">{#if !t.micOn && !t.screen}<span class="mr-mutedmic" title="Muted">{@render ico('<path d="M1 1l22 22"/><path d="M9 9v3a3 3 0 0 0 5.1 2.1M15 9.3V5a3 3 0 0 0-5.9-.8"/><path d="M17 16.9A7 7 0 0 1 5 12v-1M19 11v1a7 7 0 0 1-.1 1.2M12 19v3"/>')}</span>{/if}{t.name}{#if t.me}&nbsp;(you){/if}</span>
          </div>
        {:else}
          <p class="muted mr-waiting">{phase === 'joining' ? 'Joining…' : 'Nobody here yet.'}</p>
        {/each}
      </div>
      {#if side}
        <aside class="mr-people" aria-label="Participants">
          <h3>In the meeting <span class="muted">{tiles.filter((t) => !t.screen).length}</span></h3>
          <ul>
            {#each tiles.filter((t) => !t.screen) as t (t.id)}
              <li><span class="av" style={tint(t.name)} aria-hidden="true">{initials(t.name)}</span><span class="nm">{t.name}{#if t.me}&nbsp;(you){/if}</span>
                <span class="state muted">{#if !t.micOn}{@render ico('<path d="M1 1l22 22"/><path d="M9 9v3a3 3 0 0 0 5.1 2.1M15 9.3V5a3 3 0 0 0-5.9-.8"/>')}{/if}</span></li>
            {/each}
          </ul>
        </aside>
      {/if}
      <div class="mr-bar" role="toolbar" aria-label="Meeting controls">
        <button type="button" class="mr-cb" class:off={!mic} aria-pressed={mic} title={mic ? 'Mute' : 'Unmute'} aria-label={mic ? 'Mute' : 'Unmute'} onclick={toggleMic}>
          {#if mic}{@render ico('<rect x="9" y="2" width="6" height="12" rx="3"/><path d="M19 11a7 7 0 0 1-14 0M12 18v4"/>')}{:else}{@render ico('<path d="M1 1l22 22"/><path d="M9 9v3a3 3 0 0 0 5.1 2.1M15 9.3V5a3 3 0 0 0-5.9-.8"/><path d="M17 16.9A7 7 0 0 1 5 12v-1M12 19v3"/>')}{/if}</button>
        <button type="button" class="mr-cb" class:off={!cam} aria-pressed={cam} title={cam ? 'Turn camera off' : 'Turn camera on'} aria-label={cam ? 'Turn camera off' : 'Turn camera on'} onclick={toggleCam}>
          {#if cam}{@render ico('<rect x="2" y="6" width="14" height="12" rx="2"/><path d="M22 8l-6 4 6 4z"/>')}{:else}{@render ico('<path d="M1 1l22 22"/><path d="M16 16v1a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2m5 0h3a2 2 0 0 1 2 2v3l6-4v10"/>')}{/if}</button>
        <button type="button" class="mr-cb" class:on={sharing} aria-pressed={sharing} title={sharing ? 'Stop sharing' : 'Share your screen'} aria-label={sharing ? 'Stop sharing' : 'Share your screen'} onclick={toggleShare}>
          {@render ico('<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>')}</button>
        <button type="button" class="mr-cb" class:on={side} aria-pressed={side} title="Participants" aria-label="Participants" onclick={() => (side = !side)}>
          {@render ico('<circle cx="9" cy="8" r="3.5"/><path d="M2 21a7 7 0 0 1 14 0M17 4.5a3.5 3.5 0 0 1 0 7M22 21a7 7 0 0 0-4-6.3"/>')}</button>
        {#if dialIn}
          <button type="button" class="mr-cb" popovertarget="mr-info" title="Join by phone" aria-label="Join by phone">{@render ico('<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>')}</button>
          <div id="mr-info" popover="auto" class="mr-info"><strong>Join by phone</strong><p>Call {dialIn}{#if pin} and enter <b>{pin}</b>{/if}.</p></div>
        {/if}
        {#if host}
          {#if rec}
            <form method="post" action={'/meetings/' + meetingId + '/record-stop'} onsubmit={(e) => record(e, 'record-stop')}><button type="submit" class="mr-cb rec" title="Recording. Stop recording" aria-label="Stop recording"><span class="mr-recdot"></span></button></form>
          {:else}
            <form method="post" action={'/meetings/' + meetingId + '/record'} onsubmit={(e) => record(e, 'record')}><button type="submit" class="mr-cb" title="Record the meeting" aria-label="Record the meeting"><span class="mr-recdot idle"></span></button></form>
          {/if}
        {/if}
        <button type="button" class="mr-cb leave" title="Leave" aria-label="Leave the meeting" onclick={leave}>
          {@render ico('<path d="M10 17l-5-5 5-5M5 12h11"/><path d="M15 4h4a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-4"/>')}</button>
        {#if host}
          <form method="post" action={'/meetings/' + meetingId + '/end'} data-confirm="End the meeting for everybody?"><button type="submit" class="mr-cb endall" title="End for everybody">End</button></form>
        {/if}
      </div>
      {#if rec}<span class="mr-recbadge" data-recording><span class="mr-recdot"></span>Recording</span>{/if}
    </div>
  {/if}
</div>

<style>
  .mr-room { position: relative; display: grid; grid-template-columns: 1fr; gap: 0.75rem; min-height: 60vh; padding-bottom: 5rem; }
  .mr-room.withside { grid-template-columns: 1fr 15rem; }
  .mr-stage { display: grid; grid-template-columns: repeat(var(--cols, 2), minmax(0, 1fr)); gap: 0.6rem; align-content: start; }
  .mr-tile { position: relative; aspect-ratio: 16 / 9; background: #0b0d0f; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; display: grid; place-items: center; }
  .mr-tile.speaking { border-color: var(--ok); box-shadow: 0 0 0 2px color-mix(in srgb, var(--ok) 45%, transparent); }
  .mr-tile :global(video) { width: 100%; height: 100%; object-fit: cover; }
  .mr-vid { position: absolute; inset: 0; }
  .mr-avatar { width: clamp(3rem, 22%, 6rem); aspect-ratio: 1; border-radius: 50%; display: grid; place-items: center; font-weight: 600; font-size: 1.5rem; color: #fff; }
  .mr-cap { position: absolute; left: 0.5rem; bottom: 0.5rem; display: inline-flex; align-items: center; gap: 0.3rem; max-width: calc(100% - 1rem); padding: 0.15rem 0.5rem; border-radius: 6px; background: rgb(0 0 0 / 0.55); color: #fff; font-size: 0.8rem; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .mr-mutedmic { display: inline-flex; color: var(--err); }
  .mr-mutedmic :global(svg) { width: 14px; height: 14px; }
  .mr-waiting { grid-column: 1 / -1; text-align: center; padding: 4rem 0; }
  .mr-people { background: var(--panel); border: 1px solid var(--line); border-radius: 10px; padding: 0.75rem; align-self: start; }
  .mr-people h3 { margin: 0 0 0.5rem; font-size: 0.9rem; }
  .mr-people ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.4rem; }
  .mr-people li { display: flex; align-items: center; gap: 0.5rem; }
  .mr-people .av { width: 1.7rem; height: 1.7rem; border-radius: 50%; display: grid; place-items: center; font-size: 0.7rem; color: #fff; flex: none; }
  .mr-people .nm { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 0.88rem; }
  .state :global(svg) { width: 14px; height: 14px; color: var(--err); }
  .mr-bar { position: absolute; left: 50%; bottom: 0; transform: translateX(-50%); display: flex; align-items: center; gap: 0.5rem; padding: 0.5rem 0.75rem; background: var(--panel); border: 1px solid var(--line-strong); border-radius: 999px; box-shadow: 0 6px 24px rgb(0 0 0 / 0.45); max-width: 100%; flex-wrap: wrap; justify-content: center; }
  .mr-bar form { display: contents; }
  .mr-cb { width: 2.6rem; height: 2.6rem; border-radius: 50%; padding: 0; display: inline-grid; place-items: center; background: var(--hover); border: 1px solid var(--line-strong); color: var(--fg); cursor: pointer; }
  .mr-cb:hover { background: var(--line-strong); }
  .mr-cb.off { background: #3a1e1e; border-color: #6b2b2b; color: var(--err); }
  .mr-cb.on { background: var(--accent-dim); border-color: var(--accent); color: #fff; }
  .mr-cb.leave { background: #b91c1c; border-color: #ef4444; color: #fff; }
  .mr-cb.leave:hover { background: #dc2626; }
  .mr-cb.endall { width: auto; border-radius: 999px; padding: 0 0.9rem; font-size: 0.85rem; }
  .mr-recdot { width: 0.8rem; height: 0.8rem; border-radius: 50%; background: #ef4444; display: inline-block; animation: pulse 1.4s ease-in-out infinite; }
  .mr-recdot.idle { background: transparent; border: 2px solid #ef4444; animation: none; box-sizing: border-box; }
  .mr-cb.rec { border-color: #ef4444; }
  .mr-recbadge { position: absolute; top: 0.5rem; right: 0.5rem; display: inline-flex; align-items: center; gap: 0.4rem; padding: 0.15rem 0.6rem; border-radius: 999px; background: rgb(0 0 0 / 0.6); color: #fff; font-size: 0.8rem; }
  .mr-recbadge .mr-recdot { width: 0.55rem; height: 0.55rem; }
  .mr-info { margin: auto; padding: 0.9rem 1.1rem; background: var(--panel); color: var(--fg); border: 1px solid var(--line-strong); border-radius: 10px; }
  .mr-info p { margin: 0.3rem 0 0; }
  @keyframes pulse { 50% { opacity: 0.4; } }
  @media (max-width: 700px) { .mr-room.withside { grid-template-columns: 1fr; } .mr-stage { --cols: 1 !important; } .mr-cb { width: 2.4rem; height: 2.4rem; } }
</style>

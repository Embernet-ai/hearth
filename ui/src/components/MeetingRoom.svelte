<script lang="ts">
  // The meeting itself: the browser joins the company's own LiveKit server with the short token Hearth signed, and the call runs
  // between the two. Hearth carries no media. `seed` is for tests and screenshots only: tiles to draw with no server behind them.
  import { onDestroy, onMount } from 'svelte';
  import { Room, RoomEvent, Track, type Participant, type TrackPublication } from 'livekit-client';

  type Tile = { id: string; name: string; real?: string; me: boolean; camOn: boolean; micOn: boolean; speaking: boolean; screen: boolean; hand?: boolean; el?: HTMLElement };
  type Poll = { id: string; q: string; opts: string[]; by: string; open: boolean };
  // A person who goes by a nickname carries their own name in the token; the tile shows it on hover.
  const realOf = (p: any): string | undefined => { try { const r = JSON.parse(p.metadata || '{}').realName; return typeof r === 'string' && r !== p.name ? r : undefined; } catch { return undefined; } };
  let { url, token, name, host = false, recording = false, title = '', dialIn = '', pin = '', meetingId = '', captions = false, audioOnly = false, seed = null }:
    { url: string; token: string; name: string; host?: boolean; recording?: boolean; title?: string; dialIn?: string; pin?: string; meetingId?: string; captions?: boolean; audioOnly?: boolean; seed?: Tile[] | null } = $props();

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
  // svelte-ignore state_referenced_locally
  let cam = $state(!audioOnly);
  let sharing = $state(false);
  // the side panel: who is here, the poll, or the breakout rooms
  let panel = $state<'' | 'people' | 'poll' | 'rooms'>('');
  const side = $derived(panel !== '');
  const TOPIC = 'hearth';
  let hands = $state<string[]>([]);
  let myHand = $state(false);
  let poll = $state<Poll | null>(null);
  let votes = $state<Record<string, number>>({});
  let myVote = $state(-1);
  let draftQ = $state('');
  let draftOpts = $state(['', '']);
  // breakout rooms: where I am (0 is the main room), what the host sent me to, and how many rooms the host is making
  let inRoom = $state(0);
  let sentTo = $state(0);
  let roomCount = $state(2);
  let roomsOpen = $state(false);
  let note = $state('');
  // captions: who has them on, what was said, and whether my own words are being written
  let capOn = $state(false);
  let capUsers = $state<string[]>([]);
  let capLines = $state<{ id: number; who: string; text: string }[]>([]);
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
      out.push({ id: p.identity, name: p.name || p.identity, real: realOf(p), me, camOn: !!v, micOn: p.isMicrophoneEnabled, speaking: p.isSpeaking, screen: false, hand: hands.includes(p.identity), el: v });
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

  // ---- the room, and what people say to each other in it (hands, polls, breakout rooms, captions) over the room's own data channel ----
  const enc = new TextEncoder();
  const dec = new TextDecoder();
  function say(msg: object, to?: string[]) {
    if (!room || room.state !== 'connected') return;
    room.localParticipant.publishData(enc.encode(JSON.stringify(msg)), { reliable: true, topic: TOPIC, ...(to ? { destinationIdentities: to } : {}) }).catch(() => {});
  }
  const flash = (t: string) => { note = t; setTimeout(() => { if (note === t) note = ''; }, 6000); };
  function hear(payload: Uint8Array, from?: Participant) {
    let m: any;
    try { m = JSON.parse(dec.decode(payload)); } catch { return; }
    const who = from?.identity ?? '';
    switch (m?.t) {
      case 'hand': hands = m.up ? [...new Set([...hands, who])] : hands.filter((h) => h !== who); rebuild(); break;
      case 'poll': if (m.poll && typeof m.poll.q === 'string' && Array.isArray(m.poll.opts)) { poll = { id: String(m.poll.id), q: m.poll.q.slice(0, 300), opts: m.poll.opts.slice(0, 8).map((o: any) => String(o).slice(0, 120)), by: who, open: true }; votes = {}; myVote = -1; panel = 'poll'; } break;
      case 'vote': if (poll && m.id === poll.id && poll.open && Number.isInteger(m.i) && m.i >= 0 && m.i < poll.opts.length && who) votes = { ...votes, [who]: m.i }; break;
      case 'pollend': if (poll && m.id === poll.id) poll = { ...poll, open: false }; break;
      case 'pollstate': if (m.poll && !poll) { poll = { id: String(m.poll.id), q: String(m.poll.q), opts: (m.poll.opts || []).map(String), by: who, open: !!m.poll.open }; votes = m.votes || {}; } break;
      case 'bo': if (m.assign && room && m.assign[room.localParticipant.identity]) { sentTo = m.assign[room.localParticipant.identity]; panel = 'rooms'; flash('The host sent you to room ' + sentTo + '.'); } break;
      case 'capon': capUsers = m.on ? [...new Set([...capUsers, who])] : capUsers.filter((c) => c !== who); startWriting(); break;
      case 'cap': if (typeof m.text === 'string' && m.text.trim()) pushCap(from?.name || who, m.text.trim().slice(0, 400)); break;
    }
  }
  let capSeq = 0;
  function pushCap(who: string, text: string) {
    const id = ++capSeq;
    capLines = [...capLines.slice(-2), { id, who, text }];
    setTimeout(() => { capLines = capLines.filter((c) => c.id !== id); }, 9000);
  }
  async function connectTo(u: string, tok: string) {
    if (room) { room.removeAllListeners(); room.disconnect(); }
    room = new Room({ adaptiveStream: true, dynacast: true });
    const r = room;
    for (const ev of [RoomEvent.TrackSubscribed, RoomEvent.LocalTrackPublished, RoomEvent.TrackMuted, RoomEvent.TrackUnmuted,
      RoomEvent.ParticipantDisconnected, RoomEvent.ActiveSpeakersChanged]) r.on(ev as any, rebuild);
    // LiveKit announces a track going away before it drops it from the participant, so a rebuild at that moment still sees it and the
    // other side kept a frozen share tile after the sharer stopped. Look again once the participant has let it go.
    for (const ev of [RoomEvent.TrackUnsubscribed, RoomEvent.TrackUnpublished, RoomEvent.LocalTrackUnpublished]) r.on(ev as any, () => { rebuild(); setTimeout(rebuild, 0); setTimeout(rebuild, 250); });
    r.on(RoomEvent.ParticipantConnected, (p: Participant) => {
      rebuild();
      // somebody new learns what is going on: my hand, the poll (from the one who made it), captions I want
      if (myHand) say({ t: 'hand', up: true }, [p.identity]);
      if (poll && poll.by === r.localParticipant.identity) say({ t: 'pollstate', poll: { ...poll }, votes }, [p.identity]);
      if (capOn) say({ t: 'capon', on: true }, [p.identity]);
    });
    r.on(RoomEvent.ParticipantDisconnected, (p: Participant) => { hands = hands.filter((h) => h !== p.identity); capUsers = capUsers.filter((c) => c !== p.identity); });
    r.on(RoomEvent.DataReceived, (payload: Uint8Array, p?: Participant, _k?: any, topic?: string) => { if (topic === TOPIC) hear(payload, p); });
    r.on(RoomEvent.Disconnected, () => {
      if (room !== r) return;
      // thrown out of a breakout room because the host closed the rooms: back to the main room
      if (inRoom > 0 && phase === 'live') { inRoom = 0; sentTo = 0; flash('The breakout rooms were closed.'); connectTo(url, token).catch(() => { phase = 'left'; }); return; }
      phase = 'left';
    });
    hands = []; capUsers = [];
    await r.connect(u, tok);
    phase = 'live';
    try { await r.localParticipant.setMicrophoneEnabled(mic); } catch { mic = false; }
    try { await r.localParticipant.setCameraEnabled(cam); } catch { cam = false; }
    rebuild();
    if (capOn) say({ t: 'capon', on: true });
  }
  onMount(async () => {
    if (seed) return;
    try {
      await connectTo(url, token);
    } catch (e: any) {
      phase = 'failed';
      err = e?.message || 'could not join';
    }
  });
  onDestroy(() => { stopWriting(); room?.removeAllListeners(); room?.disconnect(); audio.forEach((a) => a.remove()); });

  function toggleHand() { myHand = !myHand; say({ t: 'hand', up: myHand }); const me = room?.localParticipant.identity ?? ''; hands = myHand ? [...new Set([...hands, me])] : hands.filter((h) => h !== me); rebuild(); }

  // polls: the host asks, everybody answers, the tally is the same on every screen because every vote goes to everybody
  function startPoll() {
    const opts = draftOpts.map((o) => o.trim()).filter(Boolean).slice(0, 8);
    if (!draftQ.trim() || opts.length < 2) { flash('Write a question and at least two answers.'); return; }
    const id = Math.random().toString(36).slice(2, 10);
    const me = room?.localParticipant.identity ?? '';
    poll = { id, q: draftQ.trim().slice(0, 300), opts, by: me, open: true };
    votes = {}; myVote = -1;
    say({ t: 'poll', poll: { id, q: poll.q, opts } });
    draftQ = ''; draftOpts = ['', ''];
  }
  function vote(i: number) {
    if (!poll || !poll.open) return;
    myVote = i;
    votes = { ...votes, [room?.localParticipant.identity ?? 'me']: i };
    say({ t: 'vote', id: poll.id, i });
  }
  function endPoll() { if (poll) { say({ t: 'pollend', id: poll.id }); poll = { ...poll, open: false }; } }
  const tally = $derived(poll ? poll.opts.map((_, i) => Object.values(votes).filter((v) => v === i).length) : []);
  const voted = $derived(Object.keys(votes).length);

  // breakout rooms: the host makes rooms and shares the people among them; each person joins theirs with a token Hearth signs for that room
  async function goRoom(n: number) {
    try {
      const res = await fetch('/meetings/' + meetingId + '/breakout/' + n, { method: 'POST', headers: { Accept: 'application/json' }, credentials: 'same-origin' });
      if (!res.ok) { flash('That room is not open.'); return; }
      const j = await res.json();
      inRoom = n;
      await connectTo(j.url, j.token);
    } catch (e: any) { flash('Could not join room ' + n + '.'); inRoom = 0; try { await connectTo(url, token); } catch { phase = 'failed'; } }
  }
  async function backToMain() { inRoom = 0; sentTo = 0; try { await connectTo(url, token); } catch { phase = 'failed'; err = 'could not rejoin the main room'; } }
  function makeRooms() {
    if (!room) return;
    const n = Math.max(2, Math.min(20, Math.floor(roomCount) || 2));
    const people = [...room.remoteParticipants.values()].map((p) => p.identity);
    const assign: Record<string, number> = {};
    people.forEach((id, i) => { assign[id] = (i % n) + 1; });
    roomsOpen = true;
    say({ t: 'bo', assign });
    flash('Sent ' + people.length + ' people to ' + n + ' rooms.');
  }
  async function closeRooms() {
    roomsOpen = false;
    try { await fetch('/meetings/' + meetingId + '/breakouts/close', { method: 'POST', headers: { Accept: 'application/json' }, credentials: 'same-origin' }); } catch { /* the rooms close with the meeting at the latest */ }
    flash('Breakout rooms closed.');
  }

  // captions: the browser records a few seconds of my own voice while I am speaking and Hearth turns it into words with the company's own model,
  // so nothing goes to anyone else. The words go to everybody who has captions on.
  let recorder: MediaRecorder | null = null;
  let writing = false;
  let spoke = false;
  let writeTimer: any = null;
  function stopWriting() { writing = false; clearTimeout(writeTimer); try { recorder?.stop(); } catch { /* none */ } recorder = null; }
  async function startWriting() {
    const wanted = capUsers.length > 0 || capOn;
    if (!wanted) { stopWriting(); return; }
    if (writing || !captions || !room) return;
    writing = true;
    const loop = async () => {
      if (!writing || !room) return;
      const pub = room.localParticipant.getTrackPublication(Track.Source.Microphone);
      const mt = pub?.track?.mediaStreamTrack;
      if (!mt || !mic) { writeTimer = setTimeout(loop, 1500); return; }
      spoke = false;
      const rec = new MediaRecorder(new MediaStream([mt]), { mimeType: MediaRecorder.isTypeSupported('audio/webm;codecs=opus') ? 'audio/webm;codecs=opus' : undefined });
      recorder = rec;
      const parts: Blob[] = [];
      rec.ondataavailable = (e) => { if (e.data.size) parts.push(e.data); };
      rec.onstop = async () => {
        if (!spoke || !parts.length) return;
        try {
          const res = await fetch('/meetings/' + meetingId + '/transcribe', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'audio/webm' }, body: new Blob(parts, { type: 'audio/webm' }) });
          if (!res.ok) { if (res.status === 503) { flash('No transcription model is connected, so there are no captions.'); capOn = false; stopWriting(); } return; }
          const j = await res.json();
          const text = String(j.text || '').trim();
          if (text) { pushCap(name, text); say({ t: 'cap', text }); }
        } catch { /* a missed piece is a gap in the captions, nothing more */ }
      };
      rec.start();
      const watch = setInterval(() => { if (room?.localParticipant.isSpeaking) spoke = true; }, 300);
      writeTimer = setTimeout(() => { clearInterval(watch); try { rec.stop(); } catch { /* none */ } if (writing) loop(); }, 5000);
    };
    loop();
  }
  function toggleCaps() {
    if (!captions) { flash('No transcription model is connected, so there are no captions. An admin sets one in the chart.'); return; }
    capOn = !capOn;
    say({ t: 'capon', on: capOn });
    if (capOn) startWriting(); else if (capUsers.length === 0) stopWriting();
  }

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
            <span class="mr-cap" title={t.real}>{#if t.hand}<span title="Hand raised">&#9995;</span>{/if}{#if !t.micOn && !t.screen}<span class="mr-mutedmic" title="Muted">{@render ico('<path d="M1 1l22 22"/><path d="M9 9v3a3 3 0 0 0 5.1 2.1M15 9.3V5a3 3 0 0 0-5.9-.8"/><path d="M17 16.9A7 7 0 0 1 5 12v-1M19 11v1a7 7 0 0 1-.1 1.2M12 19v3"/>')}</span>{/if}{t.name}{#if t.me}&nbsp;(you){/if}</span>
          </div>
        {:else}
          <p class="muted mr-waiting">{phase === 'joining' ? 'Joining…' : 'Nobody here yet.'}</p>
        {/each}
      </div>
      {#if note}<p class="mr-note" role="status" data-note>{note}</p>{/if}
      {#if inRoom > 0}<p class="mr-inroom" data-in-room>You are in breakout room {inRoom}. <button type="button" class="mr-link" onclick={backToMain}>Back to the main room</button></p>
      {:else if sentTo > 0}<p class="mr-inroom" data-sent-to>The host sent you to room {sentTo}. <button type="button" class="mr-link" onclick={() => goRoom(sentTo)}>Join room {sentTo}</button></p>{/if}
      {#if capLines.length}
        <div class="mr-caps" aria-live="polite" data-captions>
          {#each capLines as c (c.id)}<p><b>{c.who}</b> {c.text}</p>{/each}
        </div>
      {/if}
      {#if side}
        <aside class="mr-people" aria-label={panel === 'poll' ? 'Poll' : panel === 'rooms' ? 'Breakout rooms' : 'Participants'}>
          {#if panel === 'people'}
            <h3>In the meeting <span class="muted">{tiles.filter((t) => !t.screen).length}</span></h3>
            <ul>
              {#each tiles.filter((t) => !t.screen).sort((x, y) => Number(!!y.hand) - Number(!!x.hand)) as t (t.id)}
                <li><span class="av" style={tint(t.name)} aria-hidden="true">{initials(t.name)}</span><span class="nm" title={t.real}>{t.name}{#if t.me}&nbsp;(you){/if}</span>
                  {#if t.hand}<span class="mr-handmark" title="Hand raised" aria-label="Hand raised">&#9995;</span>{/if}
                  <span class="state muted">{#if !t.micOn}{@render ico('<path d="M1 1l22 22"/><path d="M9 9v3a3 3 0 0 0 5.1 2.1M15 9.3V5a3 3 0 0 0-5.9-.8"/>')}{/if}</span></li>
              {/each}
            </ul>
          {:else if panel === 'poll'}
            <h3>Poll</h3>
            {#if poll}
              <p class="mr-q" data-poll-question>{poll.q}</p>
              <ul class="mr-opts">
                {#each poll.opts as o, i}
                  <li>
                    <button type="button" class="mr-opt" class:mine={myVote === i} disabled={!poll.open} onclick={() => vote(i)} data-poll-option={i}>{o}</button>
                    <span class="mr-bar2"><span style={'width:' + (voted ? Math.round((tally[i] / voted) * 100) : 0) + '%'}></span></span>
                    <span class="muted small" data-poll-count={i}>{tally[i]} {tally[i] === 1 ? 'vote' : 'votes'}</span>
                  </li>
                {/each}
              </ul>
              <p class="muted small">{voted} {voted === 1 ? 'answer' : 'answers'}{poll.open ? '' : ', closed'}</p>
              {#if host && poll.open}<button type="button" class="small" onclick={endPoll} data-poll-end>End the poll</button>{/if}
            {:else if !host}<p class="muted">No poll yet.</p>{/if}
            {#if host && (!poll || !poll.open)}
              <label class="mr-f">Question<input type="text" bind:value={draftQ} maxlength="300" data-poll-q></label>
              {#each draftOpts as _o, i}<label class="mr-f">Answer {i + 1}<input type="text" bind:value={draftOpts[i]} maxlength="120" data-poll-a={i}></label>{/each}
              <div class="row">{#if draftOpts.length < 8}<button type="button" class="ghost small" onclick={() => (draftOpts = [...draftOpts, ''])}>Add an answer</button>{/if}<button type="button" class="small" onclick={startPoll} data-poll-start>Ask everybody</button></div>
            {/if}
          {:else}
            <h3>Breakout rooms</h3>
            {#if host}
              <label class="mr-f">How many rooms<input type="number" min="2" max="20" bind:value={roomCount} data-room-count></label>
              <div class="row"><button type="button" class="small" onclick={makeRooms} data-rooms-make>Share people out</button>{#if roomsOpen}<button type="button" class="ghost small" onclick={closeRooms} data-rooms-close>Close the rooms</button>{/if}</div>
              {#if roomsOpen}<p class="muted small">Visit a room:</p><div class="row">{#each Array.from({ length: Math.max(2, Math.min(20, Math.floor(roomCount) || 2)) }, (_, k) => k + 1) as k}<button type="button" class="ghost small" onclick={() => goRoom(k)} data-room-visit={k}>Room {k}</button>{/each}</div>{/if}
            {:else}
              <p class="muted">{inRoom > 0 ? 'You are in room ' + inRoom + '.' : sentTo > 0 ? 'The host sent you to room ' + sentTo + '.' : 'The host will send you to a room when they make them.'}</p>
            {/if}
          {/if}
        </aside>
      {/if}
      <div class="mr-bar" role="toolbar" aria-label="Meeting controls">
        <button type="button" class="mr-cb" class:off={!mic} aria-pressed={mic} title={mic ? 'Mute' : 'Unmute'} aria-label={mic ? 'Mute' : 'Unmute'} onclick={toggleMic}>
          {#if mic}{@render ico('<rect x="9" y="2" width="6" height="12" rx="3"/><path d="M19 11a7 7 0 0 1-14 0M12 18v4"/>')}{:else}{@render ico('<path d="M1 1l22 22"/><path d="M9 9v3a3 3 0 0 0 5.1 2.1M15 9.3V5a3 3 0 0 0-5.9-.8"/><path d="M17 16.9A7 7 0 0 1 5 12v-1M12 19v3"/>')}{/if}</button>
        <button type="button" class="mr-cb" class:off={!cam} aria-pressed={cam} title={cam ? 'Turn camera off' : 'Turn camera on'} aria-label={cam ? 'Turn camera off' : 'Turn camera on'} onclick={toggleCam}>
          {#if cam}{@render ico('<rect x="2" y="6" width="14" height="12" rx="2"/><path d="M22 8l-6 4 6 4z"/>')}{:else}{@render ico('<path d="M1 1l22 22"/><path d="M16 16v1a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2m5 0h3a2 2 0 0 1 2 2v3l6-4v10"/>')}{/if}</button>
        <button type="button" class="mr-cb" class:on={sharing} aria-pressed={sharing} title={sharing ? 'Stop sharing' : 'Share your screen'} aria-label={sharing ? 'Stop sharing' : 'Share your screen'} onclick={toggleShare}>
          {@render ico('<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>')}</button>
        <button type="button" class="mr-cb" class:on={panel === 'people'} aria-pressed={panel === 'people'} title="Participants" aria-label="Participants" onclick={() => (panel = panel === 'people' ? '' : 'people')}>
          {@render ico('<circle cx="9" cy="8" r="3.5"/><path d="M2 21a7 7 0 0 1 14 0M17 4.5a3.5 3.5 0 0 1 0 7M22 21a7 7 0 0 0-4-6.3"/>')}</button>
        <button type="button" class="mr-cb" class:on={myHand} aria-pressed={myHand} title={myHand ? 'Lower your hand' : 'Raise your hand'} aria-label={myHand ? 'Lower your hand' : 'Raise your hand'} onclick={toggleHand} data-hand>
          {@render ico('<path d="M8 13V5a1.5 1.5 0 0 1 3 0v6M11 11V3.5a1.5 1.5 0 0 1 3 0V11M14 11V5.5a1.5 1.5 0 0 1 3 0V13M17 9a1.5 1.5 0 0 1 3 0v5a8 8 0 0 1-8 8h-1a7 7 0 0 1-5.6-2.8L3 15a1.6 1.6 0 0 1 2.4-2L8 15.5"/>')}</button>
        <button type="button" class="mr-cb" class:on={panel === 'poll'} aria-pressed={panel === 'poll'} title="Poll" aria-label="Poll" onclick={() => (panel = panel === 'poll' ? '' : 'poll')} data-poll-toggle>
          {@render ico('<path d="M4 20V10M10 20V4M16 20v-7M22 20H2"/>')}</button>
        <button type="button" class="mr-cb" class:on={panel === 'rooms'} aria-pressed={panel === 'rooms'} title="Breakout rooms" aria-label="Breakout rooms" onclick={() => (panel = panel === 'rooms' ? '' : 'rooms')} data-rooms-toggle>
          {@render ico('<rect x="3" y="3" width="8" height="8" rx="1"/><rect x="13" y="3" width="8" height="8" rx="1"/><rect x="3" y="13" width="8" height="8" rx="1"/><rect x="13" y="13" width="8" height="8" rx="1"/>')}</button>
        <button type="button" class="mr-cb" class:on={capOn} aria-pressed={capOn} title={capOn ? 'Turn captions off' : 'Turn captions on'} aria-label={capOn ? 'Turn captions off' : 'Turn captions on'} onclick={toggleCaps} data-captions-toggle>
          {@render ico('<rect x="2" y="5" width="20" height="14" rx="2"/><path d="M7 11h3M7 15h5M14 11h3M15 15h2"/>')}</button>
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
  .mr-note, .mr-inroom { position: absolute; top: 0.5rem; left: 50%; transform: translateX(-50%); margin: 0; padding: 0.3rem 0.9rem; border-radius: 999px; background: var(--panel); border: 1px solid var(--line-strong); font-size: 0.85rem; z-index: 2; }
  .mr-inroom { top: 2.6rem; }
  .mr-link { background: none; border: 0; padding: 0; color: var(--accent); text-decoration: underline; cursor: pointer; font: inherit; }
  .mr-caps { position: absolute; left: 50%; bottom: 4.6rem; transform: translateX(-50%); width: min(44rem, 92%); display: grid; gap: 0.2rem; z-index: 2; pointer-events: none; }
  .mr-caps p { margin: 0; padding: 0.3rem 0.7rem; border-radius: 8px; background: rgb(0 0 0 / 0.75); color: #fff; font-size: 1rem; }
  .mr-handmark { font-size: 1rem; }
  .mr-q { margin: 0 0 0.5rem; font-weight: 600; }
  .mr-opts { list-style: none; margin: 0 0 0.4rem; padding: 0; display: grid; gap: 0.5rem; }
  .mr-opt { width: 100%; text-align: left; }
  .mr-opt.mine { border-color: var(--accent); background: var(--accent-dim); color: #fff; }
  .mr-bar2 { display: block; height: 6px; border-radius: 3px; background: var(--hover); margin-top: 0.25rem; overflow: hidden; }
  .mr-bar2 span { display: block; height: 100%; background: var(--accent); }
  .mr-f { display: grid; gap: 0.2rem; margin: 0.4rem 0; font-size: 0.85rem; }
  @keyframes pulse { 50% { opacity: 0.4; } }
  @media (max-width: 700px) { .mr-room.withside { grid-template-columns: 1fr; } .mr-stage { --cols: 1 !important; } .mr-cb { width: 2.4rem; height: 2.4rem; } }
</style>

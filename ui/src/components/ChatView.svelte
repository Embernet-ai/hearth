<script lang="ts">
  // The channel: a rail of channels with unread counts, the conversation with threads, reactions, media, GIFs and link previews, and
  // a composer. It talks to /chat/api/*, which sits on the same channels service the page always used.
  import { onMount, onDestroy, tick } from 'svelte';

  let { dot }: { dot: any } = $props();
  const ch = $derived(dot?.Channel ?? {});
  const chId: string = $derived(String(ch?.ID ?? ''));
  const archived = $derived(!!ch?.ArchivedAt);
  const isDM = $derived(ch?.Kind === 'dm');
  const title = $derived(isDM ? (ch?.Peers ?? []).join(', ') || 'Direct message' : ch?.Name);
  const canPost = $derived(!!ch?.Member && !archived);

  let msgs: any[] = $state([]);
  let more = $state(false);
  let loading = $state(true);
  let err = $state('');
  let railList: any[] = $state([]);
  const channelsOnly = $derived(railList.filter((c) => c.kind !== 'dm'));
  const dms = $derived(railList.filter((c) => c.kind === 'dm'));
  let thread: any = $state(null);
  let replies: any[] = $state([]);
  let editing: string | null = $state(null);
  let editText = $state('');
  let draft = $state('');
  let pending: any[] = $state([]);
  let uploading = $state(0);
  let gif: any = $state(null);
  let showGifs = $state(false);
  let gifQ = $state('');
  let gifs: any[] = $state([]);
  let gifsOn = $state(true);
  let people: any[] = $state([]);
  let mention: any[] = $state([]);
  let query = $state('');
  let hits: any[] | null = $state(null);
  let lightbox: any = $state(null);
  let recording = $state(false);
  let recMs = $state(0);
  let recWave: number[] = $state([]);
  let undo: string | null = $state(null);
  let settings: any = $state({ maxImageMb: 25, maxVideoMb: 500, maxVoiceSecs: 600, gifRating: 'r', gifEnabled: true, admin: false });
  let showSettings = $state(false);
  let panel = $state(false);
  let scroller: HTMLElement | undefined = $state();
  let fileInput: HTMLInputElement | undefined = $state();
  let ta: HTMLTextAreaElement | undefined = $state();
  let nearBottom = true;
  let fresh = $state(0);
  let dragging = $state(false);
  let newDM = $state(false);
  let dmQ = $state('');
  let dmPick: any[] = $state([]);
  const dmMatches = $derived(people.filter((p) => !dmPick.some((x) => x.id === p.id) && (p.name + ' ' + p.handle).toLowerCase().includes(dmQ.toLowerCase())).slice(0, 8));
  async function startDM() { if (!dmPick.length) return; try { const d = await j('/chat/dm', { method: 'POST', body: JSON.stringify({ people: dmPick.map((p) => p.id) }) }); location.assign('/channels/' + d.id); } catch (e: any) { err = e.message; } }
  let sel: string | null = $state(null);

  const QUICK = ['👍', '❤️', '😂', '🎉', '👀', '🙏', '🔥', '✅'];

  async function j(url: string, init?: RequestInit) {
    const res = await fetch(url, { credentials: 'same-origin', ...init, headers: { Accept: 'application/json', ...(init?.body && typeof init.body === 'string' ? { 'Content-Type': 'application/json' } : {}) } });
    let body: any = {};
    try { body = await res.json(); } catch { /* no body */ }
    if (!res.ok) throw new Error(body.error || `That did not work (${res.status}).`);
    return body;
  }

  async function loadLatest(keepScroll = false) {
    try {
      const d = await j(`/chat/api/channels/${chId}/messages?limit=50`);
      const mine = new Set(msgs.map((m) => m.id));
      const added = d.messages.filter((m: any) => !mine.has(m.id)).length;
      msgs = msgs.length > 50 ? [...msgs.filter((m) => m.createdAt < d.messages[0]?.createdAt), ...d.messages] : d.messages;
      if (!keepScroll) more = d.more;
      if (nearBottom) { await tick(); toBottom(); } else if (added) { fresh += added; }
    } catch (e: any) { err = e.message; } finally { loading = false; }
  }
  async function older() {
    if (!msgs.length) return;
    const top = scroller?.scrollHeight ?? 0;
    const d = await j(`/chat/api/channels/${chId}/messages?limit=50&before=${encodeURIComponent(msgs[0].createdAt)}`);
    msgs = [...d.messages, ...msgs];
    more = d.more;
    await tick();
    if (scroller) scroller.scrollTop = scroller.scrollHeight - top;
  }
  function toBottom() { if (scroller) scroller.scrollTop = scroller.scrollHeight; fresh = 0; }
  function onScroll() {
    if (!scroller) return;
    nearBottom = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 120;
    if (nearBottom) fresh = 0;
  }
  async function loadRail() { try { railList = (await j('/chat/api/channels')).channels; } catch { /* the rail keeps what it had */ } }
  const onRefresh = () => { loadLatest(true); loadRail(); if (thread) openThread(thread, true); };

  onMount(async () => {
    window.addEventListener('hearth:refresh', onRefresh);
    if (window.innerWidth >= 1200) panel = true;
    railList = (dot?.Channels ?? []).map((c: any) => ({ id: c.ID, name: c.Name, topic: c.Topic, private: c.Visibility === 'private', member: c.Member, unread: c.Unread, kind: c.Kind, peers: c.Peers ?? [] }));
    try { settings = await j('/chat/api/settings'); gifsOn = settings.gifEnabled; } catch { /* defaults */ }
    try { people = (await j('/chat/api/people')).people; } catch { /* no picker */ }
    await loadLatest();
  });
  onDestroy(() => { if (typeof window !== 'undefined') window.removeEventListener('hearth:refresh', onRefresh); });

  // ---- text
  const esc = (s: string) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c] as string));
  function html(body: string): string {
    if (body === 'GIF' || body === '​') return '';
    let t = esc(body);
    t = t.replace(/(https?:\/\/[^\s<]+[^\s<.,;:!?)'"])/g, '<a href="$1" target="_blank" rel="noopener noreferrer">$1</a>');
    t = t.replace(/(^|\s)@([A-Za-z0-9][A-Za-z0-9._-]*)/g, '$1<span class="mention">@$2</span>');
    t = t.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>').replace(/`([^`\n]+)`/g, '<code>$1</code>');
    return t;
  }
  const clock = (iso: string) => new Date(iso).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  function dayLabel(iso: string) {
    const d = new Date(iso), n = new Date();
    const same = (a: Date, b: Date) => a.toDateString() === b.toDateString();
    const y = new Date(n); y.setDate(n.getDate() - 1);
    return same(d, n) ? 'Today' : same(d, y) ? 'Yesterday' : d.toLocaleDateString([], { weekday: 'long', month: 'long', day: 'numeric', year: d.getFullYear() === n.getFullYear() ? undefined : 'numeric' });
  }
  const rows = $derived.by(() => {
    const out: any[] = []; let last = '', prev: any = null;
    for (const m of msgs) {
      const d = new Date(m.createdAt).toDateString();
      if (d !== last) { out.push({ day: dayLabel(m.createdAt), key: 'd' + d }); last = d; prev = null; }
      const joined = prev && prev.authorId === m.authorId && new Date(m.createdAt).getTime() - new Date(prev.createdAt).getTime() < 5 * 60000;
      out.push({ m, joined, key: m.id }); prev = m;
    }
    return out;
  });
  const initials = (n: string) => (n || '?').split(/\s+/).map((x) => x[0]).slice(0, 2).join('').toUpperCase();

  // ---- posting
  async function send(parent = '') {
    const text = parent ? replyDraft : draft;
    const atts = parent ? [] : pending;
    if (!text.trim() && !atts.length && !(gif && !parent)) return;
    try {
      await j(`/chat/api/channels/${chId}/messages`, { method: 'POST', body: JSON.stringify({ body: text, parent, attachments: atts.map((a) => ({ id: a.id, kind: a.kind, durationMs: a.durationMs, waveform: a.waveform })), gif: parent ? null : gif }) });
      if (parent) { replyDraft = ''; await openThread(thread, true); } else { draft = ''; pending = []; gif = null; showGifs = false; nearBottom = true; }
      await loadLatest(true); loadRail();
      if (ta) { ta.style.height = ''; ta.focus(); }
    } catch (e: any) { err = e.message; }
  }
  function key(e: KeyboardEvent, parent = '') {
    if (mention.length && (e.key === 'Tab' || e.key === 'Enter')) { e.preventDefault(); pick(mention[0]); return; }
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); send(parent); }
    if (e.key === 'Escape') { mention = []; showGifs = false; }
  }
  function typing(e: Event) {
    const t = e.target as HTMLTextAreaElement;
    t.style.height = 'auto'; t.style.height = Math.min(t.scrollHeight, 200) + 'px';
    const before = t.value.slice(0, t.selectionStart);
    const m = /(?:^|\s)@([A-Za-z0-9._-]*)$/.exec(before);
    mention = m ? people.filter((p) => (p.handle + ' ' + p.name).toLowerCase().includes(m[1].toLowerCase())).slice(0, 6) : [];
  }
  function pick(p: any) {
    if (!ta) return;
    const pos = ta.selectionStart, before = ta.value.slice(0, pos).replace(/@([A-Za-z0-9._-]*)$/, '@' + p.handle + ' ');
    draft = before + ta.value.slice(pos); mention = []; ta.focus();
  }

  // ---- media
  async function upload(file: File, extra: any = {}) {
    uploading++;
    try {
      const fd = new FormData(); fd.append('file', file, file.name);
      const d = await j('/chat/api/media', { method: 'POST', body: fd });
      pending = [...pending, { ...d, ...extra, local: file.type.startsWith('image/') || file.type.startsWith('video/') ? URL.createObjectURL(file) : '' }];
    } catch (e: any) { err = e.message; } finally { uploading--; }
  }
  function files(list: FileList | File[] | null) { for (const f of Array.from(list ?? [])) upload(f); }
  function paste(e: ClipboardEvent) {
    const f = Array.from(e.clipboardData?.files ?? []);
    if (f.length) { e.preventDefault(); files(f); }
  }
  function drop(e: DragEvent) { e.preventDefault(); dragging = false; files(e.dataTransfer?.files ?? null); }

  let rec: MediaRecorder | null = null, chunks: Blob[] = [], timer: any, ctx: AudioContext | null = null, raf = 0, startAt = 0, bars: number[] = [];
  async function record() {
    if (recording) { rec?.stop(); return; }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      const mime = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/webm'].find((m) => (window as any).MediaRecorder?.isTypeSupported?.(m)) ?? '';
      rec = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined);
      chunks = []; bars = []; recWave = [];
      ctx = new AudioContext(); const an = ctx.createAnalyser(); an.fftSize = 256; ctx.createMediaStreamSource(stream).connect(an);
      const buf = new Uint8Array(an.fftSize); let tick2 = 0;
      const sample = () => { an.getByteTimeDomainData(buf); let peak = 0; for (const v of buf) peak = Math.max(peak, Math.abs(v - 128)); if (++tick2 % 6 === 0) { bars.push(Math.min(100, Math.round(peak / 1.28))); recWave = bars.slice(-48); } raf = requestAnimationFrame(sample); };
      sample();
      rec.ondataavailable = (e) => chunks.push(e.data);
      rec.onstop = async () => {
        cancelAnimationFrame(raf); clearInterval(timer); stream.getTracks().forEach((t) => t.stop()); ctx?.close();
        recording = false;
        const dur = Date.now() - startAt;
        const type = rec?.mimeType || 'audio/webm';
        const blob = new Blob(chunks, { type });
        const ext = type.includes('mp4') ? 'm4a' : 'webm';
        const small = Array.from({ length: 40 }, (_, i) => bars[Math.floor((i / 40) * bars.length)] ?? 0);
        await upload(new File([blob], `voice-message.${ext}`, { type }), { kind: 'voice', durationMs: dur, waveform: small });
      };
      startAt = Date.now(); recMs = 0; recording = true; rec.start();
      timer = setInterval(() => { recMs = Date.now() - startAt; if (recMs / 1000 >= settings.maxVoiceSecs) rec?.stop(); }, 200);
    } catch { err = 'Hearth could not use the microphone. Allow it for this site and try again.'; }
  }
  const mmss = (ms: number) => `${Math.floor(ms / 60000)}:${String(Math.floor(ms / 1000) % 60).padStart(2, '0')}`;

  // ---- gifs
  let gifTimer: any;
  async function loadGifs() {
    try { const d = await j('/chat/api/gifs' + (gifQ.trim() ? '?q=' + encodeURIComponent(gifQ.trim()) : '')); gifs = d.gifs; gifsOn = d.enabled; } catch (e: any) { err = e.message; }
  }
  function openGifs() { showGifs = !showGifs; if (showGifs) loadGifs(); }
  function gifInput() { clearTimeout(gifTimer); gifTimer = setTimeout(loadGifs, 300); }
  function chooseGif(g: any) { gif = { type: 'gif', url: g.url, preview: g.preview, title: g.title, width: g.width, height: g.height, shown: g.previewUrl }; showGifs = false; if (canPost && !draft.trim()) send(); }

  // ---- messages
  async function react(m: any, emoji: string) { try { await j(`/chat/api/messages/${m.id}/reactions`, { method: 'POST', body: JSON.stringify({ emoji }) }); await loadLatest(true); if (thread) openThread(thread, true); } catch (e: any) { err = e.message; } }
  let replyDraft = $state('');
  async function openThread(m: any, quiet = false) { thread = m; if (!quiet) { replyDraft = ''; panel = true; } try { replies = (await j(`/chat/api/messages/${m.id}/replies`)).messages; } catch (e: any) { err = e.message; } }
  function startEdit(m: any) { editing = m.id; editText = m.body; }
  async function saveEdit(m: any) { try { await j(`/chat/api/messages/${m.id}/edit?channel=${chId}`, { method: 'POST', body: JSON.stringify({ body: editText }) }); editing = null; await loadLatest(true); } catch (e: any) { err = e.message; } }
  async function remove(m: any) { try { await j(`/chat/api/messages/${m.id}/delete?channel=${chId}`, { method: 'POST' }); undo = m.id; setTimeout(() => { if (undo === m.id) undo = null; }, 8000); await loadLatest(true); } catch (e: any) { err = e.message; } }
  async function restore() { if (!undo) return; try { await j(`/chat/api/messages/${undo}/restore?channel=${chId}`, { method: 'POST' }); undo = null; await loadLatest(true); } catch (e: any) { err = e.message; } }

  let sTimer: any;
  function searching() { clearTimeout(sTimer); sTimer = setTimeout(async () => { if (!query.trim()) { hits = null; return; } try { hits = (await j('/chat/api/search?q=' + encodeURIComponent(query.trim()))).hits; } catch (e: any) { err = e.message; } }, 250); }
  async function saveSettings() { try { await j('/chat/api/settings', { method: 'POST', body: JSON.stringify(settings) }); showSettings = false; } catch (e: any) { err = e.message; } }

  // ---- voice playback
  let playing: string | null = $state(null);
  let audioEls: Record<string, HTMLAudioElement> = {};
  function play(a: any) {
    const el = audioEls[a.id]; if (!el) return;
    if (playing && playing !== a.id) audioEls[playing]?.pause();
    if (el.paused) { el.play(); playing = a.id; } else { el.pause(); playing = null; }
  }
</script>

<svelte:window onkeydown={(e) => { if (e.key === 'Escape') lightbox = null; }} />

<div class="chat" class:dragging ondragover={(e) => { e.preventDefault(); dragging = canPost; }} ondragleave={() => (dragging = false)} ondrop={drop} role="presentation">
  <aside class="chat-rail" aria-label="Channels">
    <div class="chat-search"><input type="search" placeholder="Search messages and files" bind:value={query} oninput={searching} aria-label="Search messages" /></div>
    {#if hits}
      <div class="chat-hits">
        {#each hits as h}
          <a class="chat-hit" href={'/channels/' + h.channel}>
            <span class="muted small">#{h.channelName}{#if h.archived} · archived{/if} · {h.author} · {new Date(h.at).toLocaleDateString()}</span>
            <span>{@html html(h.excerpt.replace(/<\/?b>/g, ''))}</span>
          </a>
        {:else}<p class="muted small pad">Nothing found. Archived channels are searched too.</p>{/each}
      </div>
    {:else}
      <nav class="chat-channels">
        <p class="railhead">Channels</p>
        {#each channelsOnly as c}
          <a href={'/channels/' + c.id} class:on={c.id === chId} class:unread={c.unread > 0}>
            <span class="hash">{c.private ? '\u2022' : '#'}</span><span class="nm">{c.name}</span>
            {#if c.unread}<span class="badge">{c.unread > 99 ? '99+' : c.unread}</span>{/if}
          </a>
        {/each}
        <p class="railhead">Direct messages <button type="button" class="ghost small newdm" onclick={() => (newDM = !newDM)} aria-label="New message" aria-expanded={newDM}>+</button></p>
        {#if newDM}
          <div class="dmnew">
            <div class="pend">{#each dmPick as p}<span class="pchip">{p.name}<button type="button" aria-label={'Remove ' + p.name} onclick={() => (dmPick = dmPick.filter((x) => x.id !== p.id))}>×</button></span>{/each}</div>
            <input type="search" placeholder={dmPick.length ? 'Add someone (up to 7)' : 'Who do you want to message?'} bind:value={dmQ} aria-label="Find a person" />
            <ul class="dmlist">{#each dmMatches as p}<li><button type="button" onclick={() => { if (dmPick.length < 7) { dmPick = [...dmPick, p]; dmQ = ''; } }}>{p.name} <span class="muted small">@{p.handle}</span></button></li>{/each}</ul>
            <button type="button" class="primary small" disabled={!dmPick.length} onclick={startDM}>Start</button>
          </div>
        {/if}
        {#each dms as c}
          <a href={'/channels/' + c.id} class:on={c.id === chId} class:unread={c.unread > 0}>
            <span class="hash">@</span><span class="nm">{c.peers.join(', ') || 'Direct message'}</span>
            {#if c.unread}<span class="badge">{c.unread > 99 ? '99+' : c.unread}</span>{/if}
          </a>
        {/each}
        
        <a class="all" href="/channels?archived=1">Archived</a>
      </nav>
    {/if}
  </aside>

  <section class="chat-main">
    <header class="chat-head">
      <div class="chat-title">
        <a class="back" href="/channels" aria-label="All channels">‹</a>
        <div><h1>{isDM ? '@ ' : ch.Visibility === 'private' ? '' : '#'}{title}</h1>{#if ch.Topic}<p class="muted small">{ch.Topic}</p>{/if}</div>
        {#if archived}<span class="tag">archived</span>{/if}
      </div>
      <div class="chat-tools">
        <button type="button" class="ghost small" onclick={() => (panel = !panel)} aria-expanded={panel}>People {ch.Members ?? ''}</button>
        <details class="toolmore">
          <summary class="ghost small" aria-label="More channel actions">More</summary>
          <div class="pop">
            {#if settings.admin}<button type="button" class="ghost small" onclick={() => (showSettings = !showSettings)}>Chat settings</button>{/if}
            {#if ch.Member && !isDM}
              <form method="post" action={'/channels/' + chId + '/leave'} class="inline" data-confirm={'Leave ' + ch.Name + '? You lose access to everything attached to it.'}><button class="ghost small" type="submit">Leave</button></form>
              <form method="post" action={'/channels/' + chId + (archived ? '/unarchive' : '/archive')} class="inline"><button class="ghost small" type="submit">{archived ? 'Restore channel' : 'Archive channel'}</button></form>
            {:else if !archived}
              <form method="post" action={'/channels/' + chId + '/join'} class="inline"><button class="primary small" type="submit">Join</button></form>
            {/if}
          </div>
        </details>
      </div>
    </header>

    {#if showSettings}
      <div class="chat-settings card">
        <label><input type="checkbox" bind:checked={settings.gifEnabled} /> GIF picker on</label>
        <label>GIF content filter
          <select bind:value={settings.gifRating}><option value="g">G (strictest)</option><option value="pg">PG</option><option value="pg-13">PG-13</option><option value="r">R (the provider's widest)</option></select></label>
        <label>Photo and file limit (MB) <input type="number" min="1" bind:value={settings.maxImageMb} /></label>
        <label>Video limit (MB) <input type="number" min="1" bind:value={settings.maxVideoMb} /></label>
        <label>Voice message limit (seconds) <input type="number" min="5" bind:value={settings.maxVoiceSecs} /></label>
        <button type="button" class="primary small" onclick={saveSettings}>Save</button>
      </div>
    {/if}

    {#if err}<p class="err chat-err" role="alert">{err} <button type="button" class="ghost small" onclick={() => (err = '')}>Dismiss</button></p>{/if}

    <div class="chat-scroll" bind:this={scroller} onscroll={onScroll} data-live>
      {#if more}<button type="button" class="chat-older" onclick={older}>Load earlier messages</button>{/if}
      {#if loading}<p class="muted pad">Loading the conversation…</p>
      {:else if !msgs.length}<p class="muted pad">Nothing said here yet.</p>{/if}
      {#each rows as r (r.key)}
        {#if r.day}
          <div class="chat-day"><span>{r.day}</span></div>
        {:else}
          {@const m = r.m}
          <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
          <article class="msg" class:joined={r.joined} class:sel={sel === m.id} data-message={m.id} onclick={() => (sel = sel === m.id ? null : m.id)}>
            {#if !r.joined}<div class="av" aria-hidden="true">{initials(m.author)}</div>{:else}<div class="av gap"></div>{/if}
            <div class="msg-body">
              {#if !r.joined}<div class="msg-meta"><strong>{m.author}</strong><time datetime={m.createdAt} title={new Date(m.createdAt).toLocaleString()}>{clock(m.createdAt)}</time>{#if m.editedAt}<span class="muted small">edited</span>{/if}</div>{/if}
              {#if editing === m.id}
                <textarea class="edit" bind:value={editText} rows="3"></textarea>
                <div class="row"><button type="button" class="primary small" onclick={() => saveEdit(m)}>Save</button><button type="button" class="ghost small" onclick={() => (editing = null)}>Cancel</button></div>
              {:else}
                {#if html(m.body)}<p class="text">{@html html(m.body)}</p>{/if}
              {/if}
              {#each m.attachments as a (a.id)}
                {#if a.kind === 'image'}
                  <button type="button" class="media img" onclick={() => (lightbox = a)}><img src={a.url} alt={a.name} loading="lazy" /></button>
                {:else if a.kind === 'video'}
                  <video class="media vid" controls preload="metadata" src={a.url}><track kind="captions" /></video>
                {:else if a.kind === 'voice'}
                  <div class="voice">
                    <button type="button" class="play" onclick={() => play(a)} aria-label={playing === a.id ? 'Pause' : 'Play voice message'}>{playing === a.id ? '❚❚' : '▶'}</button>
                    <div class="wave" aria-hidden="true">{#each a.waveform?.length ? a.waveform : Array(40).fill(20) as v}<i style={`height:${Math.max(8, v)}%`}></i>{/each}</div>
                    <span class="muted small">{mmss(a.durationMs ?? 0)}</span>
                    <audio bind:this={audioEls[a.id]} src={a.url} preload="none" onended={() => (playing = null)}></audio>
                  </div>
                {:else}
                  <a class="filechip" href={a.url} download={a.name}>{a.name} <span class="muted small">{(a.size / 1048576).toFixed(1)} MB</span></a>
                {/if}
              {/each}
              {#each m.embeds as e}
                {#if e.type === 'gif'}
                  <img class="media gif" src={e.url} alt={e.title || 'GIF'} width={e.width || undefined} height={e.height || undefined} loading="lazy" />
                {:else}
                  <a class="preview" href={e.url} target="_blank" rel="noopener noreferrer">
                    <span class="pt">{e.title}</span>{#if e.description}<span class="pd">{e.description}</span>{/if}<span class="pu muted small">{new URL(e.url).hostname}</span>
                  </a>
                {/if}
              {/each}
              {#if m.reactions.length || canPost}
                <div class="reacts">
                  {#each m.reactions as rx}<button type="button" class="rx" class:mine={rx.mine} title={rx.people.join(', ')} onclick={() => react(m, rx.emoji)}>{rx.emoji} {rx.count}</button>{/each}
                </div>
              {/if}
              {#if m.replies}<button type="button" class="threadlink" onclick={() => openThread(m)}>{m.replies} {m.replies === 1 ? 'reply' : 'replies'}</button>{/if}
            </div>
            <div class="actions" role="toolbar" aria-label="Message actions">
              {#each QUICK.slice(0, 3) as e}<button type="button" onclick={() => react(m, e)} aria-label={'React ' + e}>{e}</button>{/each}
              <details class="more"><summary aria-label="More reactions">☺</summary><div class="pop">{#each QUICK as e}<button type="button" onclick={() => react(m, e)}>{e}</button>{/each}</div></details>
              {#if canPost}<button type="button" onclick={() => openThread(m)}>Reply</button>{/if}
              {#if m.mine}<button type="button" onclick={() => startEdit(m)}>Edit</button>{/if}
              {#if m.mine || ch.Member}<button type="button" onclick={() => remove(m)}>Delete</button>{/if}
            </div>
          </article>
        {/if}
      {/each}
      {#if fresh}<button type="button" class="newpill" onclick={toBottom}>{fresh} new {fresh === 1 ? 'message' : 'messages'} ↓</button>{/if}
    </div>
    {#if undo}<p class="chat-undo">Message removed. It is archived, not gone. <button type="button" class="ghost small" onclick={restore}>Undo</button></p>{/if}

    {#if canPost}
      <form class="composer" onsubmit={(e) => { e.preventDefault(); send(); }}>
        {#if pending.length || gif || uploading}
          <div class="pend">
            {#each pending as a}
              <span class="pchip">{#if a.kind === 'image' && a.local}<img src={a.local} alt="" />{:else if a.kind === 'voice'}Voice message {mmss(a.durationMs ?? 0)}{:else}{a.name}{/if}
                <button type="button" aria-label="Remove" onclick={() => (pending = pending.filter((p) => p.id !== a.id))}>×</button></span>
            {/each}
            {#if gif}<span class="pchip"><img src={gif.shown} alt="GIF" /><button type="button" aria-label="Remove GIF" onclick={() => (gif = null)}>×</button></span>{/if}
            {#if uploading}<span class="pchip muted">Uploading…</span>{/if}
          </div>
        {/if}
        {#if recording}
          <div class="recbar"><span class="dotrec"></span> Recording {mmss(recMs)}<div class="wave live">{#each recWave as v}<i style={`height:${Math.max(8, v)}%`}></i>{/each}</div><button type="button" class="primary small" onclick={record}>Stop</button></div>
        {/if}
        {#if mention.length}
          <ul class="mentions-pop" role="listbox">{#each mention as p}<li><button type="button" onclick={() => pick(p)}>@{p.handle} <span class="muted small">{p.name}</span></button></li>{/each}</ul>
        {/if}
        <div class="cbox">
          <textarea bind:this={ta} bind:value={draft} rows="1" placeholder={'Message ' + (isDM ? title : '#' + ch.Name)} aria-label="Message" oninput={typing} onkeydown={(e) => key(e)} onpaste={paste}></textarea>
          <div class="ctools">
            <input type="file" bind:this={fileInput} multiple accept="image/*,video/*,audio/*,.pdf,.zip,.csv,.xlsx,.docx" hidden onchange={() => { files(fileInput?.files ?? null); if (fileInput) fileInput.value = ''; }} />
            <button type="button" class="ic" onclick={() => fileInput?.click()} aria-label="Attach photos, video or files" title="Attach"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 11.5l-8.6 8.6a5 5 0 01-7-7l8.6-8.6a3.4 3.4 0 014.8 4.8l-8.6 8.6a1.7 1.7 0 01-2.4-2.4l7.9-7.9"/></svg></button>
            <button type="button" class="ic" onclick={record} aria-label={recording ? 'Stop recording' : 'Record a voice message'} title="Voice message"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="3" width="6" height="12" rx="3"/><path d="M5 11a7 7 0 0014 0M12 18v3"/></svg></button>
            {#if gifsOn}<button type="button" class="ic gifb" onclick={openGifs} aria-label="Pick a GIF" title="GIF">GIF</button>{/if}
            <span class="grow"></span>
            <button type="submit" class="primary" disabled={uploading > 0 || (!draft.trim() && !pending.length && !gif)}>Send</button>
          </div>
        </div>
        {#if showGifs}
          <div class="gifpick">
            <input type="search" placeholder="Search GIFs" bind:value={gifQ} oninput={gifInput} aria-label="Search GIFs" />
            <div class="gifgrid">{#each gifs as g}<button type="button" onclick={() => chooseGif(g)}><img src={g.previewUrl} alt={g.title} loading="lazy" /></button>{:else}<p class="muted small pad">{gifsOn ? 'No GIFs found.' : 'GIFs are off for this workspace.'}</p>{/each}</div>
          </div>
        {/if}
      </form>
    {:else if archived}
      <p class="muted pad">This channel is archived. It is read only, and search still finds what was said here.</p>
    {:else}
      <p class="muted pad">Join the channel to post in it.</p>
    {/if}
  </section>

  <aside class="chat-side" hidden={!panel} aria-label={thread ? 'Thread' : 'People'}>
      <button type="button" class="ghost small close" onclick={() => { panel = false; thread = null; }} aria-label="Close panel">×</button>
      {#if thread}
        <h3>Thread</h3>
        <div class="tmsg"><strong>{thread.author}</strong> <span class="muted small">{clock(thread.createdAt)}</span><p>{@html html(thread.body)}</p></div>
        {#each replies as r}<div class="tmsg"><strong>{r.author}</strong> <span class="muted small">{clock(r.createdAt)}</span><p>{@html html(r.body)}</p></div>{/each}
        {#if canPost}<textarea bind:value={replyDraft} rows="2" placeholder="Reply" onkeydown={(e) => key(e, thread.id)}></textarea><button type="button" class="primary small" onclick={() => send(thread.id)}>Reply</button>{/if}
        <button type="button" class="ghost small" onclick={() => (thread = null)}>Back to people</button>
      {:else}
        <h3>People</h3>
        <ul class="plain">{#each dot?.ChannelMembers ?? [] as p}<li>{p.Name}{#if p.Role === 'admin'} <span class="tag">admin</span>{/if}</li>{/each}</ul>
        {#if ch.Member && !archived && !isDM}
          <form method="post" action={'/channels/' + chId + '/invite'} class="stack"><label for="principal">Add somebody</label>
            <select id="principal" name="principal">{#each dot?.People ?? [] as p}<option value={p.ID}>{p.Name}</option>{/each}</select><button type="submit" class="ghost small">Add</button></form>
        {/if}
        <h3>What this grants</h3>
        {#if dot?.AttachedDocs?.length}<ul class="plain">{#each dot.AttachedDocs as d}<li><a href={'/documents/' + d.ID}>{d.Title || 'Untitled'}</a> <span class="tag">{d.Kind}</span></li>{/each}</ul>
        {:else}<p class="muted small">Nothing attached yet. Attach a document from its own page and everybody in here can see it.</p>{/if}
      {/if}
  </aside>
</div>

{#if lightbox}
  <div class="lightbox" role="dialog" aria-label={lightbox.name} tabindex="-1" onclick={() => (lightbox = null)} onkeydown={(e) => e.key === 'Escape' && (lightbox = null)}>
    <img src={lightbox.url} alt={lightbox.name} />
    <a href={lightbox.url} download={lightbox.name} onclick={(e) => e.stopPropagation()}>Download</a>
    <button type="button" aria-label="Close" onclick={() => (lightbox = null)}>×</button>
  </div>
{/if}

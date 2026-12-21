<script lang="ts">
  // @ts-nocheck
  // Notes, the way Keep has them: a grid or a list of your notes and checklists, colors, pins, labels, photos and recordings, reminders that can repeat,
  // notes shared with people who then read or edit them, a drag order, the archive and the trash. Nothing is deleted: the archive and the trash keep every
  // note until you bring it back. The page draws what /notes/api returns, and search from the top bar finds notes too.
  import { onMount } from 'svelte';
  import { stamp, toLocalInput, fromLocalInput } from '../../lib/companytime';
  let { pg }: { pg: any; onEnv?: any } = $props();

  const COLORS = ['', 'red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'gray'];
  type Note = { id: string; kind: 'text' | 'list'; title: string; body: string; color: string; pinned: boolean; labels: string[]; files: { id: string; name: string; type: string }[]; archived_at: string | null; deleted_at: string | null; reminder_at: string | null; repeat: string; position: number | null; updated_at: string; role: string; owner_name: string; sharing: number };
  const keepSide = (d: boolean) => { try { const v = localStorage.getItem('nt.side'); return v === null ? d : v === '1'; } catch { return d; } };
  const keepMode = () => { try { return localStorage.getItem('nt.mode') === 'list' ? 'list' : 'grid'; } catch { return 'grid'; } };
  let notes = $state<Note[]>(pg?.NotesSeed ?? []);
  let labels = $state<string[]>(pg?.LabelsSeed ?? []);
  let counts = $state<{ name: string; count: number }[]>((pg?.LabelsSeed ?? []).map((l: string) => ({ name: l, count: 1 })));
  let q = $state('');
  let label = $state('');
  let view = $state<'notes' | 'reminders' | 'archive' | 'trash'>('notes');
  let mode = $state<'grid' | 'list'>(keepMode());
  let sideOpen = $state(keepSide(true));
  let err = $state('');
  let open = $state<Note | null>(null);
  let items = $state<{ done: boolean; text: string }[]>([]);
  let draft = $state({ kind: 'text', title: '', body: '', color: '', labels: '', reminder: '', repeat: '' });
  let draftItems = $state<{ done: boolean; text: string }[]>([{ done: false, text: '' }]);
  let drafting = $state(false);
  let recording = $state(false);
  let rec: MediaRecorder | null = null;
  let share = $state<any>(null);
  let shareWho = $state('');
  let shareLevel = $state('view');
  let editLabels = $state(false);
  let dragId = $state('');
  // the width the notes have, so the wall can be as many columns as fit and no fewer than the notes there are
  let wide = $state(1000);
  const cost = (n: Note) => 2 + (n.title ? 1 : 0) + (n.kind === 'list' ? parse(n.body).length : Math.ceil(n.body.length / 40)) + n.files.length * 6 + (n.labels.length ? 1 : 0);
  // notes go into the shortest column in turn, so the wall fills its whole width with the order kept going across
  function columns(list: Note[]): Note[][] {
    const n = Math.max(1, Math.min(list.length, Math.floor(wide / 250), 8));
    const cols: Note[][] = Array.from({ length: n }, () => []);
    const h = new Array(n).fill(0);
    for (const note of list) { const i = h.indexOf(Math.min(...h)); cols[i].push(note); h[i] += cost(note); }
    return cols;
  }
  const me = pg?.Identity?.PrincipalID;

  async function api(url: string, body?: any, form?: FormData) {
    const res = await fetch(url, { method: body || form ? 'POST' : 'GET', credentials: 'same-origin', headers: form ? { Accept: 'application/json' } : { Accept: 'application/json', 'Content-Type': 'application/json' }, body: form ?? (body ? JSON.stringify(body) : undefined) });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'That did not work.'; throw new Error(err); }
    err = '';
    return j;
  }
  async function load() {
    const p = new URLSearchParams();
    if (q.trim()) p.set('q', q.trim());
    if (label) p.set('label', label);
    p.set('view', view);
    const j = await api('/notes/api?' + p);
    notes = j.notes; labels = j.labels; counts = j.label_counts ?? [];
  }
  onMount(async () => {
    await load();
    const id = new URLSearchParams(location.search).get('note');
    if (id) { try { const n = (await api('/notes/api?view=notes')).notes.find((x: Note) => x.id === id); if (n) edit(n); } catch {} }
  });
  let timer: any;
  function typed() { clearTimeout(timer); timer = setTimeout(load, 250); }
  const go = (v: typeof view, l = '') => { view = v; label = l; load(); };
  const setMode = (m: 'grid' | 'list') => { mode = m; try { localStorage.setItem('nt.mode', m); } catch {} };
  const flipSide = () => { sideOpen = !sideOpen; try { localStorage.setItem('nt.side', sideOpen ? '1' : '0'); } catch {} };

  // a checklist keeps its items one to a line: "[ ] text" or "[x] text"
  const parse = (body: string) => body.split('\n').filter((l) => l.trim()).map((l) => ({ done: /^\[x\]/i.test(l), text: l.replace(/^\[( |x)\]\s?/i, '') }));
  const join = (its: { done: boolean; text: string }[]) => its.filter((i) => i.text.trim()).map((i) => (i.done ? '[x] ' : '[ ] ') + i.text.trim()).join('\n');
  const itemsOf = (n: Note) => parse(n.body);
  const split = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean);

  function newDraft() { draft = { kind: 'text', title: '', body: '', color: '', labels: '', reminder: '', repeat: '' }; draftItems = [{ done: false, text: '' }]; }
  async function addNote() {
    const body = draft.kind === 'list' ? join(draftItems) : draft.body;
    if (!draft.title.trim() && !body.trim()) { drafting = false; return; }
    await api('/notes/api', { kind: draft.kind, title: draft.title, body, color: draft.color, labels: split(draft.labels), reminder: draft.reminder ? fromLocalInput(draft.reminder) : '', repeat: draft.repeat });
    newDraft(); drafting = false;
    await load();
  }
  const act = async (n: Note, what: string, extra: any = {}) => { const u = await api('/notes/api/' + n.id, { do: what, ...extra }); if (open?.id === n.id) open = u?.id ? u : open; await load(); return u; };
  function edit(n: Note) { open = structuredClone($state.snapshot(n)); items = n.kind === 'list' ? parse(n.body) : []; }
  async function saveOpen() {
    if (!open) return;
    const body = open.kind === 'list' ? join(items) : open.body;
    await api('/notes/api/' + open.id, { do: 'save', kind: open.kind, title: open.title, body, color: open.color, labels: open.labels });
    open = null; share = null;
    await load();
  }
  function toggleKind(o: any, its: any[], setIts: (x: any[]) => void) {
    if (o.kind === 'text') { o.kind = 'list'; setIts(parse(o.body).length ? parse(o.body) : [{ done: false, text: '' }]); }
    else { o.kind = 'text'; o.body = its.filter((i) => i.text.trim()).map((i) => i.text).join('\n'); }
  }
  async function tick(n: Note, i: number) {
    if (n.role === 'view') return;
    const lines = n.body.split('\n').filter((l) => l.trim());
    const l = lines[i];
    lines[i] = /^\[x\]/i.test(l) ? l.replace(/^\[x\]/i, '[ ]') : /^\[ \]/.test(l) ? l.replace(/^\[ \]/, '[x]') : '[x] ' + l;
    await api('/notes/api/' + n.id, { do: 'save', kind: n.kind, title: n.title, body: lines.join('\n'), color: n.color, labels: n.labels });
    await load();
  }
  async function attach(n: Note, f: File | Blob, name: string) {
    const form = new FormData();
    form.append('file', f, name);
    const u = await api('/notes/api/' + n.id + '/file', null, form);
    if (open?.id === n.id) open = u;
    await load();
  }
  async function pick(n: Note, ev: Event) {
    const f = (ev.target as HTMLInputElement).files?.[0];
    if (f) await attach(n, f, f.name);
    (ev.target as HTMLInputElement).value = '';
  }
  async function record(n: Note) {
    if (recording && rec) { rec.stop(); return; }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      rec = new MediaRecorder(stream);
      const parts: Blob[] = [];
      rec.ondataavailable = (e) => parts.push(e.data);
      rec.onstop = async () => { recording = false; stream.getTracks().forEach((t) => t.stop()); await attach(n, new Blob(parts, { type: 'audio/webm' }), 'recording.webm'); };
      rec.start();
      recording = true;
    } catch { err = 'The microphone could not be used.'; }
  }
  const fileURL = (n: Note, f: any) => '/notes/api/' + n.id + '/file/' + f.id;
  async function setReminder(n: Note, local: string, repeat: string) { await act(n, 'reminder', { reminder: local ? fromLocalInput(local) : '', repeat }); }
  async function openShare(n: Note) { share = { note: n, ...(await api('/notes/api/' + n.id + '/collaborators')) }; shareWho = ''; shareLevel = 'view'; }
  async function setShare(person: string, level: string) { const j = await api('/notes/api/' + share.note.id, { do: level ? 'share' : 'unshare', person, level }); share = { ...share, collaborators: j.collaborators }; await load(); }
  async function labelOp(op: string, from: string, to = '') { await api('/notes/api/labels', { do: op, from, to }); if (label === from) label = op === 'rename' ? to : ''; await load(); }

  // dragging a note puts it before the one it is dropped on
  const pos = (n: Note) => n.position ?? new Date(n.updated_at).getTime() / 1000;
  async function drop(target: Note) {
    const m = notes.find((x) => x.id === dragId);
    dragId = '';
    if (!m || m.id === target.id || m.role !== 'owner' || m.pinned !== target.pinned) return;
    const grp = notes.filter((x) => x.pinned === target.pinned && x.id !== m.id);
    const i = grp.findIndex((x) => x.id === target.id);
    const prev = grp[i - 1];
    await act(m, 'move', { position: prev ? (pos(prev) + pos(target)) / 2 : pos(target) + 1000 });
  }
  const pinned = $derived(notes.filter((n) => n.pinned));
  const others = $derived(notes.filter((n) => !n.pinned));
  const title = $derived(view === 'reminders' ? 'Reminders' : view === 'archive' ? 'Archive' : view === 'trash' ? 'Trash' : label ? label : 'Notes');
</script>

{#snippet checklist(arr)}
  <ul class="nt-ed">
    {#each arr.filter((i) => !i.done) as it}<li><input type="checkbox" checked={false} onchange={() => (it.done = true)} aria-label="Done"><input type="text" bind:value={it.text} placeholder="List item" aria-label="List item" onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); arr.splice(arr.indexOf(it) + 1, 0, { done: false, text: '' }); } }}><button type="button" class="ghost small" aria-label="Remove item" onclick={() => arr.splice(arr.indexOf(it), 1)}>x</button></li>{/each}
    <li><button type="button" class="ghost small" onclick={() => arr.push({ done: false, text: '' })}>Add item</button></li>
    {#if arr.some((i) => i.done)}<li class="muted small">Completed items</li>{#each arr.filter((i) => i.done) as it}<li class="done"><input type="checkbox" checked onchange={() => (it.done = false)} aria-label="Not done"><input type="text" bind:value={it.text} aria-label="List item"><button type="button" class="ghost small" aria-label="Remove item" onclick={() => arr.splice(arr.indexOf(it), 1)}>x</button></li>{/each}{/if}
  </ul>
{/snippet}

{#snippet wall(list, pin)}
  {#if mode === 'list'}
    <div class="nt-grid list" data-notes-pinned={pin ? '' : undefined}>{#each list as n (n.id)}{@render card(n)}{/each}</div>
  {:else}
    <div class="nt-cols" data-notes-pinned={pin ? '' : undefined}>{#each columns(list) as col}<div class="nt-col">{#each col as n (n.id)}{@render card(n)}{/each}</div>{/each}</div>
  {/if}
{/snippet}

{#snippet card(n)}
  <article class={'nt-card nt-' + n.color} class:drag={dragId === n.id} data-note={n.id} draggable={n.role === 'owner' && view === 'notes'} ondragstart={() => (dragId = n.id)} ondragover={(e) => { if (dragId) e.preventDefault(); }} ondrop={(e) => { e.preventDefault(); drop(n); }} ondragend={() => (dragId = '')}>
    <button type="button" class="nt-open" onclick={() => edit(n)} aria-label={'Open ' + (n.title || 'note')}>
      {#if n.title}<h2>{n.title}</h2>{/if}
    </button>
    {#each n.files.filter((f) => f.type.startsWith('image/')) as f}<img src={fileURL(n, f)} alt={f.name} loading="lazy">{/each}
    {#each n.files.filter((f) => f.type.startsWith('audio/')) as f}<audio controls src={fileURL(n, f)}></audio>{/each}
    {#if n.kind === 'list'}
      <ul class="nt-items">{#each itemsOf(n).filter((i) => !i.done) as it}<li><label><input type="checkbox" checked={false} disabled={n.role === 'view' || view === 'trash'} onchange={() => tick(n, itemsOf(n).indexOf(it))}> {it.text}</label></li>{/each}
        {#each itemsOf(n).filter((i) => i.done) as it}<li class="done"><label><input type="checkbox" checked disabled={n.role === 'view' || view === 'trash'} onchange={() => tick(n, itemsOf(n).indexOf(it))}> {it.text}</label></li>{/each}</ul>
    {:else}<p class="nt-body">{n.body}</p>{/if}
    {#if n.labels.length || n.reminder_at || n.role !== 'owner' || n.sharing}<p class="nt-ls">{#each n.labels as l}<span class="chip small">{l}</span>{/each}
      {#if n.reminder_at}<span class="chip small" title="Reminder">{stamp(n.reminder_at)}{n.repeat ? ' (' + n.repeat + ')' : ''}</span>{/if}
      {#if n.role !== 'owner'}<span class="chip small">{n.owner_name}, {n.role === 'edit' ? 'you edit' : 'you read'}</span>{:else if n.sharing}<span class="chip small">Shared with {n.sharing}</span>{/if}</p>{/if}
    <div class="row nt-act">
      {#if view === 'archive'}<button type="button" class="ghost small" onclick={() => act(n, 'restore')}>Restore</button>
      {:else if view === 'trash'}<button type="button" class="ghost small" onclick={() => act(n, 'untrash')}>Restore</button>
      {:else if n.role === 'owner'}
        <button type="button" class="ghost small" aria-pressed={n.pinned} onclick={() => act(n, n.pinned ? 'unpin' : 'pin')}>{n.pinned ? 'Unpin' : 'Pin'}</button>
        <button type="button" class="ghost small" onclick={() => openShare(n)}>Share</button>
        <button type="button" class="ghost small" onclick={() => act(n, 'copy')}>Copy</button>
        <button type="button" class="ghost small" onclick={() => act(n, 'archive')}>Archive</button>
        <button type="button" class="ghost small" onclick={() => act(n, 'trash')}>Trash</button>
      {/if}
    </div>
  </article>
{/snippet}

<section class={'notes ' + (sideOpen ? '' : 'noside')} data-notes>
  <div class="row spread nt-head">
    <div class="row"><button type="button" class="ghost small" aria-label={sideOpen ? 'Fold the side panel' : 'Open the side panel'} aria-expanded={sideOpen} onclick={flipSide} data-notes-fold>{sideOpen ? '\u2039' : '\u203a'}</button><h1>{title}</h1></div>
    <div class="row">
      <input type="search" placeholder="Search your notes" aria-label="Search your notes" bind:value={q} oninput={typed} data-notes-search>
      <span class="nt-mode" role="group" aria-label="Layout"><button type="button" class="ghost small" aria-pressed={mode === 'grid'} onclick={() => setMode('grid')} data-notes-grid>Grid</button><button type="button" class="ghost small" aria-pressed={mode === 'list'} onclick={() => setMode('list')} data-notes-list>List</button></span>
      <button type="button" class="ghost small" aria-pressed={view === 'archive'} onclick={() => go(view === 'archive' ? 'notes' : 'archive')} data-notes-archive>{view === 'archive' ? 'Back to notes' : 'Archive'}</button>
    </div>
  </div>
  {#if err}<p class="muted" role="alert">{err}</p>{/if}
  <div class="nt-layout">
    <nav class="nt-side" hidden={!sideOpen} aria-label="Notes sections">
      <button type="button" class="nt-nav" class:on={view === 'notes' && !label} onclick={() => go('notes')}>Notes</button>
      <button type="button" class="nt-nav" class:on={view === 'reminders'} onclick={() => go('reminders')} data-notes-reminders>Reminders</button>
      <div class="row spread nt-lh"><span class="muted small">Labels</span><button type="button" class="ghost small" onclick={() => (editLabels = !editLabels)} aria-pressed={editLabels}>Edit</button></div>
      {#each counts as l}
        {#if editLabels}<div class="row nt-lab"><input type="text" value={l.name} maxlength="40" aria-label={'Rename ' + l.name} onchange={(e) => labelOp('rename', l.name, e.currentTarget.value)}><button type="button" class="ghost small" onclick={() => confirm('Take the label ' + l.name + ' off its notes? The notes stay.') && labelOp('delete', l.name)}>Remove</button></div>
        {:else}<button type="button" class="nt-nav" class:on={view === 'notes' && label === l.name} onclick={() => go('notes', l.name)}>{l.name} <span class="muted small">{l.count}</span></button>{/if}
      {:else}<p class="muted small">Labels you add to notes show here.</p>{/each}
      <button type="button" class="nt-nav" class:on={view === 'archive'} onclick={() => go('archive')}>Archive</button>
      <button type="button" class="nt-nav" class:on={view === 'trash'} onclick={() => go('trash')} data-notes-trash>Trash</button>
    </nav>
    <div class="nt-main" bind:clientWidth={wide}>
      {#if view === 'notes'}
        <div class={'nt-new nt-' + draft.color} data-note-new>
          {#if !drafting}
            <div class="row"><button type="button" class="nt-take" onclick={() => (drafting = true)}>Take a note...</button><button type="button" class="ghost small" onclick={() => { draft.kind = 'list'; drafting = true; }}>New list</button></div>
          {:else}
            <input type="text" placeholder="Title" aria-label="Title" bind:value={draft.title} maxlength="200">
            {#if draft.kind === 'list'}{@render checklist(draftItems)}
            {:else}<textarea rows="4" placeholder="Take a note..." aria-label="Note" bind:value={draft.body}></textarea>{/if}
            <input type="text" placeholder="Labels, separated by commas" aria-label="Labels" list="nt-labels" bind:value={draft.labels}>
            <div class="row nt-tools wrap">
              <label class="small"><input type="checkbox" checked={draft.kind === 'list'} onchange={() => toggleKind(draft, draftItems, (x) => (draftItems = x))}> Checklist</label>
              <span class="nt-sw">{#each COLORS as c}<button type="button" class={'nt-dot nt-' + c} class:on={draft.color === c} aria-label={c ? 'Color ' + c : 'No color'} onclick={() => (draft.color = c)}></button>{/each}</span>
              <label class="small">Remind me <input type="datetime-local" bind:value={draft.reminder}></label>
              {#if draft.reminder}<select bind:value={draft.repeat} aria-label="Repeat"><option value="">Does not repeat</option><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option></select>{/if}
              <button type="button" onclick={addNote} data-note-add>Add</button>
              <button type="button" class="ghost" onclick={() => { drafting = false; newDraft(); }}>Close</button>
            </div>
          {/if}
        </div>
        <datalist id="nt-labels">{#each labels as l}<option value={l}></option>{/each}</datalist>
      {/if}

      {#if pinned.length}<h2 class="nt-sec">Pinned</h2>{@render wall(pinned, true)}{/if}
      {#if pinned.length && others.length}<h2 class="nt-sec">Others</h2>{/if}
      {#if others.length}{@render wall(others, false)}
      {:else if !pinned.length}<p class="muted">{view === 'archive' ? 'Nothing is archived.' : view === 'trash' ? 'The trash is empty. Notes you trash wait here until you bring them back.' : view === 'reminders' ? 'No reminders. Set one on a note.' : q || label ? 'No note matches.' : 'Notes you write show up here.'}</p>{/if}
    </div>
  </div>
</section>

{#if open}
  <dialog class="nt-dialog" open aria-label="Edit note" data-note-edit>
    <div class={'nt-edit nt-' + open.color}>
      {#if open.role === 'view'}<p class="muted small">{open.owner_name} shared this with you to read.</p>{:else if open.role === 'edit'}<p class="muted small">{open.owner_name} shared this with you to edit.</p>{/if}
      <input type="text" placeholder="Title" aria-label="Title" bind:value={open.title} maxlength="200" readonly={open.role === 'view'}>
      {#if open.kind === 'list'}{@render checklist(items)}
      {:else}<textarea rows="8" aria-label="Note" bind:value={open.body} readonly={open.role === 'view'}></textarea>{/if}
      {#if open.role === 'owner'}<input type="text" aria-label="Labels" placeholder="Labels, separated by commas" list="nt-labels" value={open.labels.join(', ')} onchange={(e) => (open.labels = split(e.currentTarget.value))}>{/if}
      {#each open.files as f}
        <div class="row">{#if f.type.startsWith('image/')}<img src={fileURL(open, f)} alt={f.name}>{:else}<audio controls src={fileURL(open, f)}></audio>{/if}
          {#if open.role !== 'view'}<button type="button" class="ghost small" onclick={() => act(open, 'remove-file', { file: f.id })}>Remove</button>{/if}</div>
      {/each}
      {#if open.role === 'owner'}
        <div class="row wrap small"><label>Remind me <input type="datetime-local" value={open.reminder_at ? toLocalInput(open.reminder_at) : ''} onchange={(e) => setReminder(open, e.currentTarget.value, open.repeat)} data-note-reminder></label>
          <select value={open.repeat} aria-label="Repeat" onchange={(e) => setReminder(open, open.reminder_at ? toLocalInput(open.reminder_at) : '', e.currentTarget.value)}><option value="">Does not repeat</option><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option></select>
          {#if open.reminder_at}<button type="button" class="ghost small" onclick={() => setReminder(open, '', '')}>Clear reminder</button>{/if}</div>
      {/if}
      <div class="row nt-tools wrap">
        {#if open.role === 'owner'}<span class="nt-sw">{#each COLORS as c}<button type="button" class={'nt-dot nt-' + c} class:on={open.color === c} aria-label={c ? 'Color ' + c : 'No color'} onclick={() => (open.color = c)}></button>{/each}</span>
          <label class="small"><input type="checkbox" checked={open.kind === 'list'} onchange={() => toggleKind(open, items, (x) => (items = x))}> Checklist</label>{/if}
        {#if open.role !== 'view'}<label class="ghost small chip">Photo<input type="file" accept="image/*" hidden onchange={(e) => pick(open, e)}></label>
          <button type="button" class="ghost small" aria-pressed={recording} onclick={() => record(open)}>{recording ? 'Stop recording' : 'Record'}</button>
          <button type="button" onclick={saveOpen} data-note-save>Save</button>{/if}
        {#if open.role === 'owner'}<button type="button" class="ghost small" onclick={() => openShare(open)}>Share</button>{/if}
        <button type="button" class="ghost" onclick={() => { open = null; share = null; }}>Close</button>
      </div>
    </div>
  </dialog>
{/if}

{#if share}
  <dialog class="nt-dialog nt-share" open aria-label="Share note" data-note-share>
    <div class="nt-edit">
      <b>Share {share.note.title || 'this note'}</b>
      <ul class="nt-people">{#each share.collaborators as c}<li><span>{c.name}</span><span class="row"><select value={c.level} aria-label={'Level of ' + c.name} onchange={(e) => setShare(c.id, e.currentTarget.value)}><option value="view">Can read</option><option value="edit">Can edit</option></select><button type="button" class="ghost small" onclick={() => setShare(c.id, '')}>Remove</button></span></li>{:else}<li class="muted small">Not shared with anybody.</li>{/each}</ul>
      <div class="row wrap"><select bind:value={shareWho} aria-label="Person"><option value="">Choose a person</option>{#each share.people as p}<option value={p.id}>{p.name}</option>{/each}</select>
        <select bind:value={shareLevel} aria-label="Level"><option value="view">Can read</option><option value="edit">Can edit</option></select>
        <button type="button" class="small" disabled={!shareWho} onclick={() => { setShare(shareWho, shareLevel); shareWho = ''; }}>Add</button></div>
      <p class="muted small">People you share a note with read it, or edit its words and attachments. The color, labels, pin, reminder, archive and trash stay yours.</p>
      <div class="row"><button type="button" class="ghost" onclick={() => (share = null)}>Done</button></div>
    </div>
  </dialog>
{/if}

<style>
  .nt-layout { display: grid; grid-template-columns: 13rem minmax(0, 1fr); gap: 1rem; align-items: start; }
  .noside .nt-layout { grid-template-columns: minmax(0, 1fr); }
  .nt-side { display: grid; gap: 0.1rem; position: sticky; top: 0.5rem; }
  .nt-side[hidden] { display: none; }
  .nt-nav { text-align: left; background: none; border: 0; color: inherit; padding: 0.4rem 0.7rem; border-radius: 999px; cursor: pointer; }
  .nt-nav.on { background: var(--panel); outline: 1px solid var(--accent); }
  .nt-lh { padding: 0.4rem 0.7rem 0; } .nt-lab { gap: 0.2rem; padding: 0 0.4rem; }
  .nt-mode { display: inline-flex; gap: 0.1rem; } .nt-mode [aria-pressed='true'] { border-color: var(--accent); }
  .nt-new { max-width: 44rem; margin: 0.4rem auto 1rem; padding: 0.6rem; border: 1px solid var(--line); border-radius: 10px; background: var(--panel); display: grid; gap: 0.4rem; }
  .nt-take { flex: 1; text-align: left; background: none; border: 0; color: var(--muted, #8a9099); padding: 0.4rem; cursor: text; }
  .nt-new input[type='text'], .nt-new textarea, .nt-edit input[type='text'], .nt-edit textarea { width: 100%; background: transparent; border: 0; outline: 0; color: inherit; font: inherit; }
  .nt-ed { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.2rem; } .nt-ed li { display: flex; gap: 0.4rem; align-items: center; } .nt-ed li.done input[type='text'] { text-decoration: line-through; opacity: 0.6; }
  .nt-sec { font-size: 0.75rem; letter-spacing: 0.06em; text-transform: uppercase; color: var(--muted); margin: 0.8rem 0 0.3rem; }
  .nt-cols { display: flex; gap: 0.75rem; align-items: flex-start; }
  .nt-col { flex: 1 1 0; min-width: 0; display: grid; gap: 0.75rem; }
  .nt-grid.list { display: grid; gap: 0.5rem; max-width: 52rem; margin: 0 auto; }
  .nt-card { margin: 0; padding: 0.6rem 0.7rem; border: 1px solid var(--line); border-radius: 10px; background: var(--panel); }
  .nt-grid.list .nt-card { margin: 0; }
  .nt-card.drag { opacity: 0.4; }
  .nt-card h2 { margin: 0 0 0.3rem; font-size: 1rem; }
  .nt-open { display: block; width: 100%; min-height: 0; text-align: left; background: none !important; border: 0 !important; padding: 0 !important; box-shadow: none; color: inherit; cursor: pointer; }
  .nt-body { white-space: pre-wrap; margin: 0.2rem 0; overflow-wrap: anywhere; }
  .nt-items { list-style: none; margin: 0.2rem 0; padding: 0; }
  .nt-items .done label { text-decoration: line-through; }
  .nt-card img { max-width: 100%; border-radius: 6px; display: block; margin: 0.3rem 0; }
  .nt-card audio { width: 100%; }
  .nt-ls { display: flex; flex-wrap: wrap; gap: 0.25rem; margin: 0.3rem 0; }
  .nt-act { flex-wrap: wrap; }
  .nt-sw { display: inline-flex; gap: 0.2rem; }
  .nt-dot { width: 1.1rem; height: 1.1rem; border-radius: 50%; border: 1px solid var(--line-strong, #555); padding: 0; cursor: pointer; }
  .nt-dot.on { outline: 2px solid var(--accent, #3b6fd4); }
  .nt-dialog { position: fixed; inset: 0; margin: auto; width: min(36rem, 94vw); max-height: 90vh; overflow: auto; padding: 0; border: 1px solid var(--line-strong); border-radius: 12px; background: var(--panel); color: var(--fg); z-index: 40; box-shadow: 0 10px 40px rgb(0 0 0 / 0.5); }
  .nt-share { z-index: 50; }
  .nt-edit { display: grid; gap: 0.5rem; padding: 0.8rem; }
  .nt-edit img { max-width: 8rem; border-radius: 6px; }
  .nt-people { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.3rem; } .nt-people li { display: flex; justify-content: space-between; gap: 0.4rem; flex-wrap: wrap; }
  /* each note color: a background and the text and button colors that pass WCAG AA on it (4.5 to 1 and better), in the dark and the light theme */
  .nt-red { --nb: #5c2b29; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-orange { --nb: #614a19; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-yellow { --nb: #635d19; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-green { --nb: #345920; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-teal { --nb: #16504b; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-blue { --nb: #2d555e; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-purple { --nb: #42275e; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-pink { --nb: #5b2245; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  .nt-gray { --nb: #3c3f43; --nf: #f6f6f7; --nbtn: rgb(255 255 255 / 0.12); --nbd: rgb(255 255 255 / 0.4); }
  :global(:root[data-theme='day']) .nt-red { --nb: #f8d4d1; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-orange { --nb: #fde3c1; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-yellow { --nb: #fcf1b3; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-green { --nb: #d6efc4; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-teal { --nb: #bfeee7; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-blue { --nb: #cfe8f5; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-purple { --nb: #e6d5f5; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-pink { --nb: #f9d3e8; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :global(:root[data-theme='day']) .nt-gray { --nb: #e3e5e8; --nf: #1b1d20; --nbtn: rgb(0 0 0 / 0.1); --nbd: rgb(0 0 0 / 0.35); }
  :is(.nt-red, .nt-orange, .nt-yellow, .nt-green, .nt-teal, .nt-blue, .nt-purple, .nt-pink, .nt-gray) { background: var(--nb) !important; color: var(--nf); }
  :is(.nt-red, .nt-orange, .nt-yellow, .nt-green, .nt-teal, .nt-blue, .nt-purple, .nt-pink, .nt-gray) :is(h2, p, label, .chip, .muted, input, textarea, li, span) { color: var(--nf); }
  :is(.nt-red, .nt-orange, .nt-yellow, .nt-green, .nt-teal, .nt-blue, .nt-purple, .nt-pink, .nt-gray) button:not(.nt-dot):not(.nt-open) { background: var(--nbtn); color: var(--nf); border: 1px solid var(--nbd); }
  :is(.nt-red, .nt-orange, .nt-yellow, .nt-green, .nt-teal, .nt-blue, .nt-purple, .nt-pink, .nt-gray) .nt-open { background: transparent !important; border: 0 !important; }
  :is(.nt-red, .nt-orange, .nt-yellow, .nt-green, .nt-teal, .nt-blue, .nt-purple, .nt-pink, .nt-gray) .chip { border-color: var(--nbd); }
  :is(.nt-red, .nt-orange, .nt-yellow, .nt-green, .nt-teal, .nt-blue, .nt-purple, .nt-pink, .nt-gray) :is(input, textarea)::placeholder { color: var(--nf); opacity: 0.75; }
  :is(.nt-red, .nt-orange, .nt-yellow, .nt-green, .nt-teal, .nt-blue, .nt-purple, .nt-pink, .nt-gray) .done { opacity: 0.82; }
  @media (max-width: 800px) { .nt-layout { grid-template-columns: 1fr; } .nt-side { position: static; grid-auto-flow: column; overflow-x: auto; } }
</style>

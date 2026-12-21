<script lang="ts">
  // @ts-nocheck
  // Quick notes: your own notes and checklists, the way Keep has them. Colors, pins, labels, a photo or a recording, search, and an archive that keeps
  // everything. The page draws what /notes/api returns; only you ever see your notes.
  import { onMount } from 'svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();

  const COLORS = ['', 'red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'gray'];
  type Note = { id: string; kind: 'text' | 'list'; title: string; body: string; color: string; pinned: boolean; labels: string[]; files: { id: string; name: string; type: string }[]; archived_at: string | null };
  let notes = $state<Note[]>([]);
  let labels = $state<string[]>([]);
  let q = $state('');
  let label = $state('');
  let archive = $state(false);
  let err = $state('');
  let open = $state<Note | null>(null);
  // the note being written at the top
  let draft = $state({ kind: 'text', title: '', body: '', color: '', labels: '' });
  let drafting = $state(false);
  let recording = $state(false);
  let rec: MediaRecorder | null = null;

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
    if (archive) p.set('archived', '1');
    const j = await api('/notes/api?' + p);
    notes = j.notes; labels = j.labels;
  }
  onMount(load);
  let timer: any;
  function typed() { clearTimeout(timer); timer = setTimeout(load, 250); }

  const split = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean);
  async function addNote() {
    if (!draft.title.trim() && !draft.body.trim()) { drafting = false; return; }
    await api('/notes/api', { kind: draft.kind, title: draft.title, body: draft.body, color: draft.color, labels: split(draft.labels) });
    draft = { kind: 'text', title: '', body: '', color: '', labels: '' };
    drafting = false;
    await load();
  }
  const act = async (n: Note, what: string, extra: any = {}) => { const u = await api('/notes/api/' + n.id, { do: what, ...extra }); if (open?.id === n.id) open = u; await load(); };
  async function saveOpen() {
    if (!open) return;
    await api('/notes/api/' + open.id, { do: 'save', kind: open.kind, title: open.title, body: open.body, color: open.color, labels: open.labels });
    open = null;
    await load();
  }
  // a checklist keeps its items one to a line: "[ ] text" or "[x] text"
  const items = (n: Note) => n.body.split('\n').filter((l) => l.trim()).map((l) => ({ done: /^\[x\]/i.test(l), text: l.replace(/^\[( |x)\]\s?/i, '') }));
  async function tick(n: Note, i: number) {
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
</script>

<section class="notes" data-notes>
  <div class="row spread"><h1>Notes</h1>
    <div class="row">
      <input type="search" placeholder="Search your notes" aria-label="Search your notes" bind:value={q} oninput={typed} data-notes-search>
      <button type="button" class="ghost small" aria-pressed={archive} onclick={() => { archive = !archive; load(); }} data-notes-archive>{archive ? 'Back to notes' : 'Archive'}</button>
    </div>
  </div>
  {#if err}<p class="muted" role="alert">{err}</p>{/if}

  {#if !archive}
    <div class="nt-new nt-{draft.color}" data-note-new>
      {#if !drafting}
        <button type="button" class="nt-take" onclick={() => (drafting = true)}>Take a note...</button>
      {:else}
        <input type="text" placeholder="Title" aria-label="Title" bind:value={draft.title} maxlength="200">
        <textarea rows="4" placeholder={draft.kind === 'list' ? 'One item to a line' : 'Take a note...'} aria-label="Note" bind:value={draft.body}></textarea>
        <input type="text" placeholder="Labels, separated by commas" aria-label="Labels" bind:value={draft.labels}>
        <div class="row nt-tools">
          <label class="small"><input type="checkbox" checked={draft.kind === 'list'} onchange={(e) => { draft.kind = e.currentTarget.checked ? 'list' : 'text'; if (draft.kind === 'list') draft.body = draft.body.split('\n').filter((l) => l.trim()).map((l) => (/^\[( |x)\]/i.test(l) ? l : '[ ] ' + l)).join('\n'); }}> Checklist</label>
          <span class="nt-sw">{#each COLORS as c}<button type="button" class="nt-dot nt-{c}" class:on={draft.color === c} aria-label={c ? 'Color ' + c : 'No color'} onclick={() => (draft.color = c)}></button>{/each}</span>
          <button type="button" onclick={addNote} data-note-add>Add</button>
          <button type="button" class="ghost" onclick={() => (drafting = false)}>Close</button>
        </div>
      {/if}
    </div>
  {/if}

  {#if labels.length}
    <div class="row nt-labels">
      <button type="button" class="chip" class:on={!label} onclick={() => { label = ''; load(); }}>All</button>
      {#each labels as l}<button type="button" class="chip" class:on={label === l} onclick={() => { label = l; load(); }}>{l}</button>{/each}
    </div>
  {/if}

  <div class="nt-grid">
    {#each notes as n (n.id)}
      <article class="nt-card nt-{n.color}" data-note={n.id}>
        <button type="button" class="nt-open" onclick={() => (open = structuredClone($state.snapshot(n)))} aria-label={'Open ' + (n.title || 'note')}>
          {#if n.title}<h2>{n.title}</h2>{/if}
        </button>
        {#each n.files.filter((f) => f.type.startsWith('image/')) as f}<img src={fileURL(n, f)} alt={f.name} loading="lazy">{/each}
        {#each n.files.filter((f) => f.type.startsWith('audio/')) as f}<audio controls src={fileURL(n, f)}></audio>{/each}
        {#if n.kind === 'list'}
          <ul class="nt-items">{#each items(n) as it, i}<li class:done={it.done}><label><input type="checkbox" checked={it.done} onchange={() => tick(n, i)}> {it.text}</label></li>{/each}</ul>
        {:else}<p class="nt-body">{n.body}</p>{/if}
        {#if n.labels.length}<p class="nt-ls">{#each n.labels as l}<span class="chip small">{l}</span>{/each}</p>{/if}
        <div class="row nt-act">
          {#if archive}<button type="button" class="ghost small" onclick={() => act(n, 'restore')}>Restore</button>
          {:else}
            <button type="button" class="ghost small" aria-pressed={n.pinned} onclick={() => act(n, n.pinned ? 'unpin' : 'pin')}>{n.pinned ? 'Unpin' : 'Pin'}</button>
            <button type="button" class="ghost small" onclick={() => act(n, 'archive')}>Archive</button>
          {/if}
        </div>
      </article>
    {:else}
      <p class="muted">{archive ? 'Nothing is archived.' : q || label ? 'No note matches.' : 'Notes you write show up here.'}</p>
    {/each}
  </div>
</section>

{#if open}
  <dialog class="nt-dialog" open aria-label="Edit note" data-note-edit>
    <div class="nt-edit nt-{open.color}">
      <input type="text" placeholder="Title" aria-label="Title" bind:value={open.title} maxlength="200">
      <textarea rows="8" aria-label="Note" bind:value={open.body}></textarea>
      <input type="text" aria-label="Labels" placeholder="Labels, separated by commas" value={open.labels.join(', ')} onchange={(e) => (open.labels = split(e.currentTarget.value))}>
      {#each open.files as f}
        <div class="row">{#if f.type.startsWith('image/')}<img src={fileURL(open, f)} alt={f.name}>{:else}<audio controls src={fileURL(open, f)}></audio>{/if}
          <button type="button" class="ghost small" onclick={() => act(open, 'remove-file', { file: f.id })}>Remove</button></div>
      {/each}
      <div class="row nt-tools">
        <span class="nt-sw">{#each COLORS as c}<button type="button" class="nt-dot nt-{c}" class:on={open.color === c} aria-label={c ? 'Color ' + c : 'No color'} onclick={() => (open.color = c)}></button>{/each}</span>
        <label class="ghost small chip">Photo<input type="file" accept="image/*" hidden onchange={(e) => pick(open, e)}></label>
        <button type="button" class="ghost small" aria-pressed={recording} onclick={() => record(open)}>{recording ? 'Stop recording' : 'Record'}</button>
        <button type="button" onclick={saveOpen} data-note-save>Save</button>
        <button type="button" class="ghost" onclick={() => (open = null)}>Close</button>
      </div>
    </div>
  </dialog>
{/if}

<style>
  .nt-new { max-width: 36rem; margin: 0.75rem auto; padding: 0.6rem; border: 1px solid var(--line); border-radius: 10px; background: var(--panel); display: grid; gap: 0.4rem; }
  .nt-take { text-align: left; background: none; border: 0; color: var(--muted, #8a9099); padding: 0.4rem; cursor: text; }
  .nt-new input[type='text'], .nt-new textarea, .nt-edit input[type='text'], .nt-edit textarea { width: 100%; background: transparent; border: 0; outline: 0; color: inherit; font: inherit; }
  .nt-grid { columns: 16rem; column-gap: 0.75rem; margin-top: 0.75rem; }
  .nt-card { break-inside: avoid; margin: 0 0 0.75rem; padding: 0.6rem 0.7rem; border: 1px solid var(--line); border-radius: 10px; background: var(--panel); }
  .nt-card h2 { margin: 0 0 0.3rem; font-size: 1rem; }
  .nt-open { display: block; width: 100%; text-align: left; background: none; border: 0; padding: 0; color: inherit; cursor: pointer; }
  .nt-body { white-space: pre-wrap; margin: 0.2rem 0; overflow-wrap: anywhere; }
  .nt-items { list-style: none; margin: 0.2rem 0; padding: 0; }
  .nt-items .done label { text-decoration: line-through; opacity: 0.6; }
  .nt-card img { max-width: 100%; border-radius: 6px; display: block; margin: 0.3rem 0; }
  .nt-card audio { width: 100%; }
  .nt-ls { display: flex; flex-wrap: wrap; gap: 0.25rem; margin: 0.3rem 0; }
  .nt-act { opacity: 0.35; transition: opacity 0.15s; }
  .nt-card:hover .nt-act, .nt-card:focus-within .nt-act { opacity: 1; }
  .nt-labels { margin: 0.5rem 0; flex-wrap: wrap; gap: 0.3rem; }
  .nt-sw { display: inline-flex; gap: 0.2rem; }
  .nt-dot { width: 1.1rem; height: 1.1rem; border-radius: 50%; border: 1px solid var(--line-strong, #555); padding: 0; cursor: pointer; }
  .nt-dot.on { outline: 2px solid var(--accent, #3b6fd4); }
  .nt-dialog { position: fixed; inset: 0; margin: auto; width: min(36rem, 94vw); max-height: 90vh; overflow: auto; padding: 0; border: 1px solid var(--line-strong); border-radius: 12px; background: var(--panel); color: var(--fg); z-index: 40; box-shadow: 0 10px 40px rgb(0 0 0 / 0.5); }
  .nt-edit { display: grid; gap: 0.5rem; padding: 0.8rem; }
  .nt-edit img { max-width: 8rem; border-radius: 6px; }
  .nt-red { background: #5c2b29 !important; } .nt-orange { background: #614a19 !important; } .nt-yellow { background: #635d19 !important; } .nt-green { background: #345920 !important; }
  .nt-teal { background: #16504b !important; } .nt-blue { background: #2d555e !important; } .nt-purple { background: #42275e !important; } .nt-pink { background: #5b2245 !important; } .nt-gray { background: #3c3f43 !important; }
</style>

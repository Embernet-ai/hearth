<script lang="ts">
  // The Notes button in the top bar, right of the search field and before the bell: a notepad that opens a short list of your own notes
  // (pinned first, then the newest), a New note action, and a link to the whole Notes page. Only you ever see your notes.
  import { layer } from '../lib/kbd';
  import { anchored } from '../lib/anchored';

  type Note = { id: string; kind: 'text' | 'list'; title: string; body: string; color: string; pinned: boolean };
  const SHOWN = 6;

  let open = $state(false);
  let notes = $state<Note[]>([]);
  let loaded = $state(false);
  let err = $state('');
  let writing = $state(false);
  let title = $state('');
  let busy = $state(false);
  let root = $state<HTMLElement | null>(null);
  let field = $state<HTMLInputElement | null>(null);

  async function load() {
    try {
      const r = await fetch('/notes/api', { credentials: 'same-origin', headers: { Accept: 'application/json' } });
      const j = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(j.error || 'The notes could not be reached.');
      notes = j.notes ?? [];
      err = '';
    } catch (e) {
      err = (e as Error).message;
    }
    loaded = true;
  }

  const close = () => { open = false; writing = false; title = ''; };
  function toggle() {
    open = !open;
    if (open) void load();
    else close();
  }

  // Escape (through the shared layer stack) and a click anywhere outside close it.
  $effect(() => {
    if (!open) return;
    const off = layer(close);
    const away = (e: MouseEvent) => { if (root && !root.contains(e.target as Node)) close(); };
    document.addEventListener('mousedown', away);
    return () => { off(); document.removeEventListener('mousedown', away); };
  });

  async function add(e: SubmitEvent) {
    e.preventDefault();
    const t = title.trim();
    if (!t || busy) return;
    busy = true;
    try {
      const r = await fetch('/notes/api', { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify({ kind: 'text', title: t, body: '', color: '', labels: [] }) });
      const j = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(j.error || 'That did not work.');
      title = ''; writing = false; err = '';
      await load();
    } catch (x) {
      err = (x as Error).message;
    }
    busy = false;
  }

  const label = (n: Note) => n.title.trim() || n.body.split('\n').find((l) => l.trim())?.replace(/^\[( |x)\]\s?/i, '') || 'Untitled note';
  const shown = $derived([...notes].sort((a, b) => Number(b.pinned) - Number(a.pinned)).slice(0, SHOWN));
</script>

<div class="notesmenu" bind:this={root}>
  <button type="button" class="ib ghost notesbtn" aria-haspopup="true" aria-expanded={open} aria-controls="notesdrop" aria-label="Notes" data-tip="Notes" onclick={toggle}>
    <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 3h10a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"/><path d="M9 3v3M15 3v3M9 11h6M9 15h4"/></svg>
    <svg class="caret" viewBox="0 0 10 10" width="8" height="8" aria-hidden="true"><path d="M1 3l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>
  </button>
  {#if open}
    <div class="notesdrop" id="notesdrop" role="menu" aria-label="Notes" use:anchored={{ prefer: 'below', align: 'end', key: writing }}>
      {#if writing}
        <form class="nd-new" onsubmit={add}>
          <!-- svelte-ignore a11y_autofocus -->
          <input type="text" bind:this={field} bind:value={title} placeholder="Title of the note" aria-label="Title of the new note" maxlength="200" autofocus>
          <button type="submit" disabled={busy || !title.trim()}>Save</button>
        </form>
      {:else}
        <button type="button" class="nd-act" role="menuitem" data-note-new onclick={() => { writing = true; }}>New note</button>
      {/if}
      {#if err}<p class="nd-empty" role="alert">{err}</p>{/if}
      <ul class="nd-list" data-notes-recent>
        {#each shown as n (n.id)}
          <li><a role="menuitem" href="/notes" class={'nd-row' + (n.color ? ' c-' + n.color : '')}><span class="nd-t">{label(n)}</span>{#if n.pinned}<span class="nd-pin" aria-label="Pinned">Pinned</span>{/if}</a></li>
        {:else}
          {#if loaded && !err}<li class="nd-empty">No notes yet.</li>{/if}
        {/each}
      </ul>
      <a class="nd-all" role="menuitem" href="/notes" data-notes-all>All notes</a>
    </div>
  {/if}
</div>

<style>
  .notesmenu { position: relative; flex: none; }
  .notesbtn { width: auto !important; min-width: 2.25rem; padding: 0 0.35rem !important; gap: 0.2rem; display: inline-flex !important; align-items: center; justify-content: center; }
  .caret { opacity: 0.7; }
  .notesdrop { position: absolute; right: 0; top: calc(100% + 0.4rem); z-index: 30; width: min(20rem, calc(100vw - 1.5rem)); background: var(--panel); border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 30px rgb(0 0 0 / 0.25); padding: 0.4rem; display: grid; gap: 0.25rem; }
  .nd-act, .nd-all { display: block; width: 100%; text-align: left; padding: 0.5rem 0.65rem; border-radius: 6px; border: 0; background: transparent; color: var(--fg); font: inherit; font-weight: 600; text-decoration: none; cursor: pointer; }
  .nd-act:hover, .nd-all:hover, .nd-row:hover { background: var(--hover); }
  .nd-all { border-top: 1px solid var(--line); border-radius: 0 0 6px 6px; color: var(--accent); }
  .nd-list { list-style: none; margin: 0; padding: 0; display: grid; max-height: 18rem; overflow-y: auto; }
  .nd-row { display: flex; justify-content: space-between; gap: 0.5rem; padding: 0.45rem 0.65rem; border-radius: 6px; color: var(--fg); text-decoration: none; }
  .nd-t { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
  .nd-pin { font-size: var(--en-fs-xs); color: var(--muted); flex: none; }
  .nd-empty { padding: 0.5rem 0.65rem; color: var(--muted); margin: 0; }
  .nd-new { display: flex; gap: 0.4rem; padding: 0.25rem; }
  .nd-new input { flex: 1; min-width: 0; }
</style>

<script lang="ts">
  // A chat message becomes a calendar event. The box opens with the first line as the title, the message and a link back to it as the notes, an
  // hour starting at the next full hour, and the people in the message's thread already chosen as guests. Everything can be changed before
  // it is saved; the guests get the same invitation an event made on the calendar sends, and answer it there.
  import Dialog from '../vendor/ember-ui/svelte/Dialog.svelte';
  let { id, onclose, onmade }: { id: string | null; onclose: () => void; onmade: (r: { url: string; invited: number }) => void } = $props();

  type P = { id: string; name: string };
  let open = $state(false);
  let ready = $state(false);
  let busy = $state(false);
  let err = $state('');
  let title = $state('');
  let notes = $state('');
  let place = $state('');
  let starts = $state('');
  let ends = $state('');
  let allDay = $state(false);
  let thread = $state<P[]>([]);
  let people = $state<P[]>([]);
  let chosen = $state<Record<string, boolean>>({});
  let extra = $state('');

  $effect(() => {
    if (id) { open = true; load(id); } else open = false;
  });
  $effect(() => { if (!open && id) onclose(); });

  async function load(mid: string) {
    ready = false; err = ''; extra = ''; allDay = false; place = '';
    try {
      const r = await fetch('/chat/api/messages/' + mid + '/event', { credentials: 'same-origin', headers: { Accept: 'application/json' } });
      const j = await r.json();
      if (!r.ok) { err = j.error ?? 'Could not read the message'; return; }
      title = j.title; notes = j.notes; starts = j.starts; ends = j.ends; thread = j.thread ?? []; people = j.people ?? [];
      chosen = Object.fromEntries((j.thread ?? []).map((p: P) => [p.id, true]));
      ready = true;
    } catch { err = 'Could not reach the server.'; }
  }
  const guests = $derived(Object.keys(chosen).filter((k) => chosen[k]));
  const shown = $derived([...thread, ...people.filter((p) => chosen[p.id] && !thread.some((t) => t.id === p.id))]);
  const addable = $derived(people.filter((p) => !chosen[p.id]));
  function addExtra() { if (extra) { chosen[extra] = true; extra = ''; } }
  // The end follows the start when the start moves, so the length of the event is kept.
  let lastStart = '';
  function moved() {
    if (!lastStart || allDay || !starts) { lastStart = starts; return; }
    const a = new Date(lastStart).getTime(), b = new Date(ends).getTime(), n = new Date(starts).getTime();
    if (!Number.isNaN(a) && !Number.isNaN(b) && !Number.isNaN(n) && b >= a) {
      const e = new Date(n + (b - a));
      ends = `${e.getFullYear()}-${String(e.getMonth() + 1).padStart(2, '0')}-${String(e.getDate()).padStart(2, '0')}T${String(e.getHours()).padStart(2, '0')}:${String(e.getMinutes()).padStart(2, '0')}`;
    }
    lastStart = starts;
  }
  const dayOf = (v: string) => v.slice(0, 10);
  async function save(e: Event) {
    e.preventDefault();
    if (!id || busy) return;
    busy = true; err = '';
    try {
      const r = await fetch('/chat/api/messages/' + id + '/event', {
        method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ title, notes, place, starts: allDay ? dayOf(starts) : starts, ends: allDay ? dayOf(ends) : ends, allDay, guests }),
      });
      const j = await r.json().catch(() => ({}));
      if (!r.ok) { err = (j.error ?? 'The event was not saved') + '.'; return; }
      open = false;
      onmade(j);
    } catch { err = 'Could not reach the server.'; }
    finally { busy = false; }
  }
</script>

<Dialog bind:open title="Make a calendar event">
  {#if !ready}
    <p class="muted small">{err || 'Reading the message\u2026'}</p>
  {:else}
    <form class="evform" onsubmit={save} data-chat-event>
      <label>Title<input bind:value={title} required maxlength="200" aria-label="Title"></label>
      <div class="evwhen">
        <label>From<input type={allDay ? 'date' : 'datetime-local'} bind:value={starts} onchange={moved} required aria-label="From"></label>
        <label>To<input type={allDay ? 'date' : 'datetime-local'} bind:value={ends} aria-label="To"></label>
      </div>
      <label class="check"><input type="checkbox" bind:checked={allDay}> All day</label>
      <label>Where<input bind:value={place} maxlength="200" aria-label="Where"></label>
      <fieldset class="evguests">
        <legend>Invite</legend>
        {#if shown.length}
          {#each shown as p (p.id)}<label class="check"><input type="checkbox" bind:checked={chosen[p.id]}> {p.name}</label>{/each}
        {:else}<p class="muted small">Nobody else is in this thread.</p>{/if}
        {#if addable.length}
          <div class="evadd"><select bind:value={extra} aria-label="Add someone"><option value="">Add someone&hellip;</option>{#each addable as p (p.id)}<option value={p.id}>{p.name}</option>{/each}</select><button type="button" class="ghost" disabled={!extra} onclick={addExtra}>Add</button></div>
        {/if}
      </fieldset>
      <label>Notes<textarea bind:value={notes} rows="4" aria-label="Notes"></textarea></label>
      {#if err}<p class="evrr" role="alert">{err}</p>{/if}
      <div class="evact"><button type="button" class="ghost" onclick={() => (open = false)}>Cancel</button><button type="submit" class="primary" disabled={busy || !title.trim()}>{guests.length ? `Add to calendar and invite ${guests.length}` : 'Add to calendar'}</button></div>
    </form>
  {/if}
</Dialog>

<style>
  .evform { display: flex; flex-direction: column; gap: 10px; width: 100%; box-sizing: border-box; }
  .evform label { display: flex; flex-direction: column; gap: 4px; font-size: 13px; color: var(--muted); }
  .evform label.check { flex-direction: row; align-items: center; gap: 8px; color: var(--fg); font-size: 14px; }
  .evform input:not([type='checkbox']), .evform select, .evform textarea { font: inherit; font-weight: 400; font-size: 14px; color: var(--fg); background: var(--bg); border: 1px solid var(--line-strong, var(--line)); border-radius: 8px; padding: 8px 10px; min-height: 36px; box-sizing: border-box; width: 100%; }
  .evwhen { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
  .evguests { border: 1px solid var(--line); border-radius: 8px; padding: 8px 12px 10px; margin: 0; display: flex; flex-direction: column; gap: 6px; }
  .evguests legend { font-size: 13px; color: var(--muted); padding: 0 4px; }
  .evadd { display: flex; gap: 8px; }
  .evrr { color: var(--danger, #D92D20); margin: 0; font-size: 14px; }
  .evact { display: flex; justify-content: flex-end; gap: 8px; }
  @media (max-width: 600px) { .evwhen { grid-template-columns: 1fr; } }
</style>

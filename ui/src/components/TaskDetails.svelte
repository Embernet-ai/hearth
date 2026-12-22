<script lang="ts">
  // The task page's Details control: type, planned start, time estimate, tags and lists, set with the same bulk change the lists use (one task), so
  // the audit, the history and the undo are the same. Milestone is a type.
  let { id }: { id: string } = $props();
  let meta = $state<any>(null);
  $effect(() => { refresh(); });
  let opts = $state<any>(null);
  let note = $state<{ text: string; batch: string } | null>(null);
  let tag = $state('');
  let day = $state('');
  let hours = $state('');
  const label = (s: string) => s.replace(/^./, (c) => c.toUpperCase());
  const est = (n: number) => (n % 60 === 0 ? `${n / 60}h` : n < 60 ? `${n}m` : `${Math.floor(n / 60)}h ${n % 60}m`);
  async function load() {
    if (!opts) { const r = await fetch('/app/tasks/bulk/options', { credentials: 'same-origin' }); if (r.ok) opts = await r.json(); }
  }
  async function apply(op: Record<string, unknown>) {
    const r = await fetch('/app/tasks/bulk', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: [id], op }) });
    const j = await r.json();
    note = r.ok ? { text: j.applied ? 'Saved' : (j.skipped?.[0]?.reason ?? 'Nothing changed'), batch: j.batch ?? '' } : { text: j.error ?? 'Could not save', batch: '' };
    await refresh();
  }
  async function undo() {
    if (!note?.batch) return;
    await fetch('/app/tasks/bulk/undo', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ batch: note.batch }) });
    note = { text: 'Undone', batch: '' };
    await refresh();
  }
  async function refresh() {
    const r = await fetch('/app/tasks/meta?id=' + encodeURIComponent(id), { credentials: 'same-origin' });
    if (r.ok) meta = await r.json();
  }
</script>

<span class="taskmeta row small">
  {#if meta?.type && meta.type !== 'task'}<span class="tag">{label(meta.type)}</span>{/if}
  {#if meta?.start_on}<span class="muted">Starts {meta.start_on}</span>{/if}
  {#if meta?.estimate_minutes}<span class="muted">Estimate {est(meta.estimate_minutes)}</span>{/if}
  {#each meta?.tags ?? [] as t}<span class="tag">{t.name}</span>{/each}
  <button type="button" class="chip" popovertarget="pop-taskdetails" onclick={load}>Details</button>
</span>
<div id="pop-taskdetails" popover class="popover assignpop">
  <h3>Details</h3>
  <div class="stack">
    <label>Type
      <select value={meta?.type ?? 'task'} onchange={(e) => apply({ type: (e.currentTarget as HTMLSelectElement).value })}>
        {#each opts?.types ?? ['task', 'milestone', 'bug', 'feature', 'request'] as t}<option value={t}>{label(t)}</option>{/each}
      </select>
    </label>
    <div class="row"><label>Start date <input type="date" bind:value={day}></label>
      <button type="button" class="ghost small" disabled={!day} onclick={() => apply({ start_on: day })}>Set</button>
      <button type="button" class="ghost small" onclick={() => apply({ start_on: '' })}>Clear</button></div>
    <div class="row"><label>Estimate (hours) <input type="number" min="0" step="0.25" bind:value={hours}></label>
      <button type="button" class="ghost small" disabled={hours === ''} onclick={() => apply({ estimate_minutes: Math.round(Number(hours) * 60) })}>Set</button>
      <button type="button" class="ghost small" onclick={() => apply({ estimate_minutes: 0 })}>Clear</button></div>
    <div class="row"><label>Tag <input list="task-tags" bind:value={tag}></label>
      <datalist id="task-tags">{#each opts?.tags ?? [] as t}<option value={t.name}></option>{/each}</datalist>
      <button type="button" class="ghost small" disabled={!tag.trim()} onclick={() => apply({ tags_add: [tag.trim()] })}>Add</button>
      <button type="button" class="ghost small" disabled={!tag.trim()} onclick={() => apply({ tags_remove: [tag.trim()] })}>Remove</button></div>
    <div><p class="muted small">Also shows in</p>
      {#each opts?.spaces ?? [] as s}
        <label class="check"><input type="checkbox" checked={(meta?.lists ?? []).includes(s.id)} onchange={(e) => apply((e.currentTarget as HTMLInputElement).checked ? { lists_add: [s.id] } : { lists_remove: [s.id] })}> {s.name}</label>
      {/each}</div>
    {#if note}<p class="small" role="status">{note.text} {#if note.batch}<button type="button" class="ghost small" onclick={undo}>Undo</button>{/if}</p>{/if}
  </div>
</div>

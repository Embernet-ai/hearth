<script lang="ts">
  // The bulk bar of a task list: what ClickUp calls its Bulk Action Toolbar. It shows while tasks are selected and offers status, priority,
  // assignees (add and remove), due date, move to a space, subtask of, dependency, custom fields, watchers, duplicate and archive. Every change
  // is the server's own per-task check, so a task you may not edit is skipped and the line below says how many and why. One Undo per change.
  let { ids, targets = [], onclear }: { ids: string[]; targets?: { id: string; title: string }[]; onclear: () => void } = $props();

  type Opt = { statuses: string[]; priorities: { value: number; label: string }[]; people: { id: string; name: string }[]; spaces: { id: string; name: string }[]; fields: { id: string; label: string; type: string; options: string[] }[]; types?: string[]; tags?: { id: string; name: string }[] };
  let opts = $state<Opt | null>(null);
  let menu = $state('');
  let busy = $state(false);
  let note = $state<{ text: string; skipped: { id: string; title?: string; field?: string; reason: string }[]; batch: string } | null>(null);
  let pickIds = $state<string[]>([]);
  let mode = $state<'add' | 'remove'>('add');
  let day = $state('');
  let fieldId = $state('');
  let fieldVal = $state('');
  let target = $state('');
  let startDay = $state('');
  let tagName = $state('');
  let hours = $state('');
  let copy = $state({ subtasks: false, comments: false, attachments: false });
  const chosen = $derived(targets.filter((t) => ids.includes(t.id)));
  const label = (s: string) => s.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase());

  async function load() {
    if (opts) return;
    try {
      const r = await fetch('/app/tasks/bulk/options', { credentials: 'same-origin' });
      if (r.ok) opts = await r.json();
    } catch {}
  }
  function open(m: string) {
    load();
    menu = menu === m ? '' : m;
    pickIds = [];
  }
  async function run(op: Record<string, unknown>) {
    if (busy || !ids.length) return;
    busy = true;
    menu = '';
    try {
      const r = await fetch('/app/tasks/bulk', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids, op }) });
      const j = await r.json();
      if (!r.ok) { note = { text: j.error ?? 'Could not change them', skipped: [], batch: '' }; return; }
      const n = ids.length, sk = (j.skipped ?? []).length;
      note = { text: `Changed ${j.applied} of ${n}${sk ? `, skipped ${new Set(j.skipped.map((s: any) => s.id)).size}` : ''}`, skipped: j.skipped ?? [], batch: j.batch ?? '' };
    } catch {
      note = { text: 'Could not reach the server', skipped: [], batch: '' };
    } finally { busy = false; }
  }
  async function undo() {
    if (!note?.batch || busy) return;
    busy = true;
    try {
      const r = await fetch('/app/tasks/bulk/undo', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ batch: note.batch }) });
      const j = await r.json();
      note = { text: r.ok ? `Undone for ${j.applied} task${j.applied === 1 ? '' : 's'}` : (j.error ?? 'Could not undo'), skipped: r.ok ? (j.skipped ?? []) : [], batch: '' };
    } finally { busy = false; }
  }
  const toggle = (id: string) => { pickIds = pickIds.includes(id) ? pickIds.filter((x) => x !== id) : [...pickIds, id]; };
  const peopleOp = () => run(mode === 'add' ? { assignees_add: pickIds } : { assignees_remove: pickIds });
  const watchOp = () => run(mode === 'add' ? { watchers_add: pickIds } : { watchers_remove: pickIds });
  const field = $derived(opts?.fields.find((f) => f.id === fieldId));
  const others = $derived(targets.filter((t) => !ids.includes(t.id)));
</script>

{#if ids.length || note}
  <div class="bulkbar" role="toolbar" aria-label="Actions for the selected tasks">
    {#if ids.length}
      <span class="bulkcount">{ids.length} selected</span>
      <button type="button" class="chip tb" onclick={() => open('status')} aria-expanded={menu === 'status'}>Status</button>
      <button type="button" class="chip tb" onclick={() => open('who')} aria-expanded={menu === 'who'}>Assignees</button>
      <button type="button" class="chip tb" onclick={() => open('due')} aria-expanded={menu === 'due'}>Due date</button>
      <button type="button" class="chip tb" onclick={() => open('prio')} aria-expanded={menu === 'prio'}>Priority</button>
      <button type="button" class="chip tb" onclick={() => open('move')} aria-expanded={menu === 'move'}>Move</button>
      <button type="button" class="chip tb" onclick={() => open('more')} aria-expanded={menu === 'more'}>More</button>
      <button type="button" class="chip tb" onclick={() => open('tags')} aria-expanded={menu === 'tags'}>Tags</button>
      <button type="button" class="chip tb" onclick={() => open('type')} aria-expanded={menu === 'type'}>Type</button>
      <button type="button" class="chip tb" onclick={() => open('dup')} aria-expanded={menu === 'dup'}>Duplicate</button>
      <button type="button" class="chip tb danger" disabled={busy} onclick={() => run({ archive: true })}>Archive</button>
      <button type="button" class="ghost small bulkx" onclick={onclear} aria-label="Clear the selection" title="Clear the selection (Esc)">&times;</button>
    {/if}
    {#if menu}
      <div class="bulkmenu">
        {#if menu === 'status'}
          {#each opts?.statuses ?? [] as s}<button type="button" class="ghost" onclick={() => run({ status: s })}>{label(s)}</button>{/each}
        {:else if menu === 'prio'}
          {#each opts?.priorities ?? [] as p}<button type="button" class="ghost" onclick={() => run({ priority: p.value })}>{p.label}</button>{/each}
        {:else if menu === 'due'}
          <input type="date" bind:value={day} aria-label="Due date">
          <button type="button" disabled={!day} onclick={() => run({ due: day })}>Set due date</button>
          <button type="button" class="ghost" onclick={() => run({ due: '' })}>Clear due date</button>
        {:else if menu === 'who' || menu === 'watch'}
          <div class="row"><label class="check"><input type="radio" bind:group={mode} value="add"> Add</label><label class="check"><input type="radio" bind:group={mode} value="remove"> Remove</label></div>
          <div class="bulkpeople">{#each opts?.people ?? [] as p}<label class="check"><input type="checkbox" checked={pickIds.includes(p.id)} onchange={() => toggle(p.id)}> {p.name}</label>{/each}</div>
          <button type="button" disabled={!pickIds.length} onclick={menu === 'who' ? peopleOp : watchOp}>{menu === 'who' ? 'Apply to assignees' : 'Apply to watchers'}</button>
        {:else if menu === 'move'}
          <p class="muted small">Move to a space</p>
          {#each opts?.spaces ?? [] as s}<button type="button" class="ghost" onclick={() => run({ space: s.id })}>{s.name}</button>{/each}
          <button type="button" class="ghost" onclick={() => run({ space: '' })}>No space</button>
          <p class="muted small">Make a subtask of</p>
          <select bind:value={target} aria-label="Parent task"><option value="">Choose a task</option>{#each others as t}<option value={t.id}>{t.title}</option>{/each}</select>
          <button type="button" disabled={!target} onclick={() => run({ parent: target })}>Convert to subtask</button>
          <button type="button" class="ghost" onclick={() => run({ parent: '' })}>Make top-level tasks</button>
        {:else if menu === 'tags'}
          <input list="bulk-tags" bind:value={tagName} placeholder="Tag name" aria-label="Tag name">
          <datalist id="bulk-tags">{#each opts?.tags ?? [] as t}<option value={t.name}></option>{/each}</datalist>
          <button type="button" disabled={!tagName.trim()} onclick={() => run({ tags_add: [tagName.trim()] })}>Add tag</button>
          <button type="button" class="ghost" disabled={!tagName.trim()} onclick={() => run({ tags_remove: [tagName.trim()] })}>Remove tag</button>
        {:else if menu === 'type'}
          {#each opts?.types ?? [] as t}<button type="button" class="ghost" onclick={() => run({ type: t })}>{label(t)}</button>{/each}
        {:else if menu === 'dup'}
          <label class="check"><input type="checkbox" bind:checked={copy.subtasks}> Subtasks</label>
          <label class="check"><input type="checkbox" bind:checked={copy.comments}> Comments</label>
          <label class="check"><input type="checkbox" bind:checked={copy.attachments}> Attachments</label>
          <button type="button" onclick={() => run({ duplicate: true, copy })}>Duplicate</button>
        {:else if menu === 'start'}
          <input type="date" bind:value={startDay} aria-label="Start date">
          <button type="button" disabled={!startDay} onclick={() => run({ start_on: startDay })}>Set start date</button>
          <button type="button" class="ghost" onclick={() => run({ start_on: '' })}>Clear start date</button>
        {:else if menu === 'est'}
          <input type="number" min="0" step="0.25" bind:value={hours} placeholder="Hours" aria-label="Time estimate in hours">
          <button type="button" disabled={hours === ''} onclick={() => run({ estimate_minutes: Math.round(Number(hours) * 60) })}>Set estimate</button>
          <button type="button" class="ghost" onclick={() => run({ estimate_minutes: 0 })}>Clear estimate</button>
        {:else if menu === 'lists'}
          <p class="muted small">Also show in a list</p>
          {#each opts?.spaces ?? [] as s}
            <button type="button" class="ghost" onclick={() => run({ lists_add: [s.id] })}>Add to {s.name}</button>
            <button type="button" class="ghost" onclick={() => run({ lists_remove: [s.id] })}>Remove from {s.name}</button>
          {/each}
        {:else if menu === 'merge'}
          <p class="muted small">Keep this task; fold the other selected tasks into it</p>
          <select bind:value={target} aria-label="Task to keep"><option value="">Choose the task to keep</option>{#each chosen as t}<option value={t.id}>{t.title}</option>{/each}</select>
          <button type="button" disabled={!target || ids.length < 2} onclick={() => run({ merge_into: target })}>Merge tasks</button>
        {:else if menu === 'more'}
          <button type="button" class="ghost" onclick={() => open('start')}>Start date</button>
          <button type="button" class="ghost" onclick={() => open('est')}>Time estimate</button>
          <button type="button" class="ghost" onclick={() => open('lists')}>Add to lists</button>
          <button type="button" class="ghost" onclick={() => open('merge')}>Merge tasks</button>
          <button type="button" class="ghost" onclick={() => open('watch')}>Watchers</button>
          <p class="muted small">Blocked by</p>
          <select bind:value={target} aria-label="Blocking task"><option value="">Choose a task</option>{#each others as t}<option value={t.id}>{t.title}</option>{/each}</select>
          <button type="button" disabled={!target} onclick={() => run({ blocked_by: target })}>Set dependency</button>
          {#if opts?.fields.length}
            <p class="muted small">Custom field</p>
            <select bind:value={fieldId} aria-label="Custom field"><option value="">Choose a field</option>{#each opts.fields as f}<option value={f.id}>{f.label}</option>{/each}</select>
            {#if field}
              {#if field.options?.length}
                <select bind:value={fieldVal} aria-label="Value">{#each field.options as o}<option value={o}>{o}</option>{/each}</select>
              {:else}<input bind:value={fieldVal} aria-label="Value">{/if}
              <button type="button" onclick={() => run({ properties: { [field.id]: fieldVal } })}>Set field</button>
              <button type="button" class="ghost" onclick={() => run({ properties: { [field.id]: '' } })}>Clear field</button>
            {/if}
          {/if}
        {/if}
      </div>
    {/if}
    {#if note}
      <div class="bulknote" role="status">
        <span>{note.text}</span>
        {#if note.batch}<button type="button" class="ghost small" onclick={undo} disabled={busy}>Undo</button>{/if}
        <button type="button" class="ghost small" onclick={() => (note = null)} aria-label="Dismiss">&times;</button>
        {#if note.skipped.length}
          <ul class="muted small">{#each note.skipped.slice(0, 5) as s}<li>{s.title || 'A task'}{s.field ? ` (${s.field})` : ''}: {s.reason}</li>{/each}{#if note.skipped.length > 5}<li>and {note.skipped.length - 5} more</li>{/if}</ul>
        {/if}
      </div>
    {/if}
  </div>
{/if}

<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  import Embedded from '../../components/Embedded.svelte';
  import Loader from '../../components/Loader.svelte';
  import Directory from '../../components/Directory.svelte';
  import DeptFilter from '../../components/DeptFilter.svelte';
  import DeptTiles from '../../components/DeptTiles.svelte';
  import BulkBar from '../../components/BulkBar.svelte';
  import ContextMenu from '../../components/ContextMenu.svelte';
  import { ctxTrigger } from '../../lib/ctxmenu';
  // The quick view of a task, and the new panel: each is another page of the interface drawn inside a popover when its button is
  // pressed. n makes a second press on the same task fetch again.
  let peek = $state(null);
  let neu = $state(null);
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);

  // One width per column, so every status group lines up under the single header above the list.
  const WIDTHS: Record<string, string> = { status: '8.5rem', priority: '6rem', assignee: '9rem', owner: '9rem', due: '6.5rem', updated: '6rem', created: '6rem', opened: '6rem', started: '6.5rem', completed: '6.5rem', kind: '6rem' };
  const colw = (c: any) => (c?.Property ? '8rem' : WIDTHS[c?.Column] ?? '');
  // The list is already grouped, so a column that only repeats the group (status when grouped by status, kind on a one-kind list) is left out of the rows.
  const cols = $derived((dot?.Columns ?? []).map((c: any, i: number) => ({ c, i })).filter(({ c }: any) => !(c?.Column === 'status' && dot?.GroupBy === 'status') && !(c?.Column === 'kind' && dot?.Kind)));
  const statuses = $derived(dot?.Statuses ?? []);
  const taskKind = $derived(F.hasTaskFields(dot?.Kind));
  const groups = $derived((dot?.GroupedTable ?? []).filter((g: any) => (g?.Rows ?? []).length));
  const anyRows = $derived(groups.length > 0);
  const firstId = $derived(groups[0]?.Rows?.[0]?.Doc?.ID ?? '');
  const titleOf = (row: any) => (row?.Cells ?? []).find((c: any) => c?.Link)?.Text ?? 'this item';

  function openPeek(id: string) {
    peek = { url: '/documents/' + id + '?peek=1', n: Date.now() };
    document.getElementById('taskpanel')?.showPopover?.();
  }
  // A click on the row (not on a link, button or field in it) opens the quick view, like Asana's side pane.
  function rowClick(ev: MouseEvent, id: string) {
    const t = ev.target as HTMLElement;
    if (t.closest('a, button, input, select, textarea, summary, label')) return;
    openPeek(id);
  }
  // Up and down move between rows, Space opens the quick view, Enter opens the task, x marks it done.
  function listKeys(ev: KeyboardEvent) {
    const t = ev.target as HTMLElement;
    if (t.closest('input, select, textarea, [contenteditable]')) return;
    const row = t.closest('tr[data-doc]') as HTMLElement | null;
    const rows = [...document.querySelectorAll<HTMLElement>('#doclist tr[data-doc]:not([hidden])')].filter((r) => r.offsetParent !== null);
    if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp' || ev.key === 'j' || ev.key === 'k') {
      if (!rows.length || ev.ctrlKey || ev.metaKey || ev.altKey) return;
      const at = row ? rows.indexOf(row) : -1;
      const next = ev.key === 'ArrowDown' || ev.key === 'j' ? Math.min(rows.length - 1, at + 1) : Math.max(0, at - 1);
      ev.preventDefault();
      rows[next]?.focus();
      return;
    }
    if (!row || t.closest('a, button, summary')) return;
    const id = row.getAttribute('data-doc') ?? '';
    if (ev.key === ' ') { ev.preventDefault(); openPeek(id); }
    else if (ev.key === 'Enter') { ev.preventDefault(); location.href = '/documents/' + id; }
    else if (ev.key === 'x') { ev.preventDefault(); row.querySelector<HTMLButtonElement>('button.donebox')?.click(); }
  }
  // Selecting many tasks: the box on each row (or card), shift-click for a range, the box on a group or the header for all of them, Esc to
  // clear. The bulk bar acts on whatever is selected; the server checks every task for the person asking.
  let sel = $state<Record<string, boolean>>({});
  let anchor = '';
  // The select fields a filter can pick from, once each: an import can leave the same field twice, and each is one line of chips.
  const propFields = (defs: any): any[] => {
    const seen = new Set<string>();
    return (defs ?? []).filter((d: any) => {
      if (d?.DataType !== 'select' || !(d?.Options ?? []).length) return false;
      const k = d.Label + '|' + d.Options.join(',');
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    });
  };
  const picked = $derived(Object.keys(sel).filter((k) => sel[k]));
  const visibleIds = (scope?: Element | null) => [...(scope ?? document).querySelectorAll<HTMLInputElement>('#doclist input.selbox[data-sel]')].filter((b) => !b.closest('[hidden]')).map((b) => b.dataset.sel as string);
  function pick(ev: MouseEvent, id: string) {
    const on = (ev.currentTarget as HTMLInputElement).checked;
    if (ev.shiftKey && anchor && anchor !== id) {
      const all = visibleIds();
      const a = all.indexOf(anchor), b = all.indexOf(id);
      if (a >= 0 && b >= 0) for (const x of all.slice(Math.min(a, b), Math.max(a, b) + 1)) sel[x] = on;
    } else sel[id] = on;
    anchor = id;
  }
  function pickGroup(ev: MouseEvent) {
    const box = ev.currentTarget as HTMLInputElement;
    const grp = box.closest('details');
    for (const x of visibleIds(grp)) sel[x] = box.checked;
  }
  function pickAll(ev: MouseEvent) {
    const on = (ev.currentTarget as HTMLInputElement).checked;
    for (const x of visibleIds()) sel[x] = on;
  }
  const clearSel = () => { sel = {}; anchor = ''; };
  function selKeys(ev: KeyboardEvent) {
    const t = ev.target as HTMLElement;
    if (ev.key === 'Escape' && picked.length && !document.querySelector(':popover-open')) { clearSel(); return; }
    if ((ev.key === 'a' || ev.key === 'A') && (ev.ctrlKey || ev.metaKey) && !t.closest('input, select, textarea, [contenteditable]') && t.closest('#doclist')) {
      ev.preventDefault();
      for (const x of visibleIds()) sel[x] = true;
    }
  }
  const targets = $derived([...(dot?.GroupedTable ?? []).flatMap((g: any) => g?.Rows ?? []).map((r: any) => ({ id: r?.Doc?.ID, title: titleOf(r) })), ...(dot?.Groups ?? []).flatMap((g: any) => g?.Rows ?? []).map((r: any) => ({ id: r?.ID, title: r?.Title || 'Untitled' }))].filter((t: any) => t.id));
  // The round box before a task's title marks it done, or opens it again. The row dims at once; the server is told after, and a refusal puts it back.
  let over = $state<Record<string, string>>({});
  const statusOf = (row: any) => over[row?.Doc?.ID] ?? row?.Doc?.Task?.Status;
  // The eyeball: open a task to everyone in its department, or close it again. Saved on the server, which decides who may.
  let eye = $state<Record<string, boolean>>({});
  const eyeOf = (row: any) => eye[row?.Doc?.ID] ?? !!row?.Eye?.On;
  async function flipEye(id: string, now: boolean) {
    const to = !now;
    try {
      const r = await fetch('/documents/' + id + '/eyeball', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ on: to ? '1' : '0' }).toString() });
      if (!r.ok) throw new Error(String(r.status));
      // The button says what the server saved, so it changes once the save is answered. A new object makes the page redraw it at once.
      eye = { ...eye, [id]: to };
    } catch {
      eye = Object.fromEntries(Object.entries(eye).filter(([k]) => k !== id));
    }
  }
  async function toggleDone(ev: MouseEvent, id: string, status: string) {
    const to = status === 'done' ? 'todo' : 'done';
    over[id] = to;
    try {
      const r = await fetch('/documents/' + id + '/status', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ status: to }).toString() });
      if (!r.ok) throw new Error(String(r.status));
    } catch {
      delete over[id];
    }
    setTimeout(() => delete over[id], 4000);
  }

  // The right-click menu of a task (a long press on a phone): assign, due date, move, duplicate, open in its department. It asks the server
  // what this person may do with this task, and every change is the bulk change on this one task, so a task you may not edit is refused
  // with the reason. A task list is the Tasks page, a department's page, and any list of tasks.
  type TaskInfo = { assignees: string[]; due: string; space: string; spaceName: string; edit: boolean; assign: boolean; me: string; people: { id: string; name: string }[]; spaces: { id: string; name: string }[] };
  let tmenu = $state<{ x: number; y: number; id: string; title: string } | null>(null);
  let tinfo = $state<TaskInfo | null>(null);
  let tnote = $state('');
  let tnoteTimer: any;
  let tbusy = $state(false);
  let who = $state('');
  let day = $state('');
  const say = (t: string) => { tnote = t; clearTimeout(tnoteTimer); tnoteTimer = setTimeout(() => (tnote = ''), 6000); };
  async function openTaskMenu(pt: { x: number; y: number }, id: string, title: string) {
    tmenu = { x: pt.x, y: pt.y, id, title }; tinfo = null; who = ''; day = '';
    try {
      const r = await fetch('/app/tasks/' + id + '/menu', { credentials: 'same-origin' });
      if (tmenu?.id !== id) return;
      if (r.ok) tinfo = await r.json();
      else { tmenu = null; say('You can no longer open that task.'); }
    } catch { if (tmenu?.id === id) { tmenu = null; say('Could not reach the server.'); } }
  }
  const closeTaskMenu = () => { tmenu = null; };
  const taskItems = $derived([
    { id: 'open', label: 'Open task' },
    { id: 'assign', label: 'Assign to', more: true, disabled: !tinfo?.assign, sep: true, hint: tinfo && !tinfo.assign ? 'Only its creator, a department manager or an admin' : undefined },
    { id: 'due', label: 'Due date', more: true, disabled: !tinfo?.edit },
    { id: 'move', label: 'Move to a department', more: true, disabled: !tinfo?.edit },
    { id: 'dup', label: 'Duplicate', disabled: !tinfo?.edit },
    ...(tinfo?.space ? [{ id: 'dept', label: 'Open in its department', hint: tinfo.spaceName || undefined, sep: true }] : []),
  ]);
  async function bulkOne(op: Record<string, unknown>, done: string) {
    const c = tmenu; if (!c || tbusy) return;
    tbusy = true;
    try {
      const r = await fetch('/app/tasks/bulk', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: [c.id], op }) });
      const j = await r.json();
      if (!r.ok) say(j.error ?? 'Could not change it.');
      else if (!j.applied) say((j.skipped?.[0]?.reason ?? 'You cannot change this task') + '.');
      else { say(done); return true; }
    } catch { say('Could not reach the server.'); }
    finally { tbusy = false; }
    return false;
  }
  async function pickTask(id: string) {
    const c = tmenu; if (!c) return;
    if (id === 'open') { location.href = '/documents/' + c.id; return; }
    if (id === 'dept' && tinfo?.space) { location.href = S(dot?.Base || '/tasks') + '?space=' + tinfo.space; return; }
    if (id === 'dup') { closeTaskMenu(); await bulkOne({ duplicate: true, copy: { subtasks: true, comments: false, attachments: false } }, 'Duplicated ' + c.title); }
  }
  async function toggleWho(pid: string) {
    if (!tinfo) return;
    const on = tinfo.assignees.includes(pid);
    const ok = await bulkOne(on ? { assignees_remove: [pid] } : { assignees_add: [pid] }, on ? 'Unassigned' : 'Assigned');
    if (ok) tinfo.assignees = on ? tinfo.assignees.filter((x) => x !== pid) : [...tinfo.assignees, pid];
  }
  async function setDue(v: string) { const ok = await bulkOne({ due: v }, v ? 'Due ' + v : 'Due date cleared'); if (ok) closeTaskMenu(); }
  async function moveTo(sid: string) { const ok = await bulkOne({ space: sid }, 'Moved'); if (ok) closeTaskMenu(); }
  const ymd = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  const inDays = (n: number) => { const d = new Date(); d.setDate(d.getDate() + n); return ymd(d); };
  const nextMonday = () => { const d = new Date(); d.setDate(d.getDate() + ((8 - d.getDay()) % 7 || 7)); return ymd(d); };
  const shownPeople = $derived((tinfo?.people ?? []).filter((p) => p.name.toLowerCase().includes(who.trim().toLowerCase())));
</script>
<svelte:window onkeydown={selKeys} />
{#snippet controls(dot)}
  
  <form  id="viewform"  method="get"  action={S(dot?.Base)}  hidden>
    {#each F.rng(dot?.Query?.Filters) as [k1, d1]}{@const v_f = d1}<input  type="hidden"  name="f"  value={S(F.filterValue(v_f))}>{/each}
    {#if F.t(F.ne(dot?.ViewKind, "table"))}<input  type="hidden"  name="view"  value={S(dot?.ViewKind)}>{/if}
    {#if F.t(dot?.Query?.Closed)}<input  type="hidden"  name="closed"  value="1">{/if}
    {#if dot?.Query?.Everyone}<input  type="hidden"  name="who"  value="all">{/if}
    {#if dot?.Query?.TaskAssignee}<input  type="hidden"  name="tasksof"  value={S(dot?.Query?.TaskAssignee)}>{/if}
    {#if dot?.Query?.Kind && !['/tasks', '/work-orders', '/assets'].includes(S(dot?.Base))}<input  type="hidden"  name="kind"  value={S(dot?.Query?.Kind)}>{/if}
    {#if dot?.Query?.SpaceID != null}<input  type="hidden"  name="space"  value={S(dot?.Query?.SpaceID)}>{#if !dot?.Query?.Direct}<input  type="hidden"  name="inside"  value="1">{/if}{/if}
  </form>

  <div  class="toolbar row listbar">
    <button  type="button"  class="chip tb"  popovertarget="pop-filter"><svg  viewBox="0 0 16 16"  width="14"  height="14"  aria-hidden="true"  fill="none"  stroke="currentColor"  stroke-width="1.4"  stroke-linecap="round"  stroke-linejoin="round"><path d="M2 3h12l-4.5 5.5V13l-3-1.5V8.5z"/></svg>Filter</button>
    <div  id="pop-filter"  popover class="popover"  style="max-height:70vh;overflow-y:auto">
      {#if F.len(dot?.SavedViews)}
        <p  class="muted small">Views</p>
        <nav  class="filters"  data-dept-views>
          {#each F.rng(dot?.SavedViews) as [kv, dv]}
            <span  class="viewchip">
              <a  class={"chip " + S((F.t(F.and(dot?.SavedView, F.eq(dot?.SavedView?.ID, dv?.ID))) ? ("on") : ""))}  href={(S(dv?.Path))}>{dv?.Name}{#if F.t(dv?.Shared) && dv?.OwnerID !== dot?.Me}<span  class="muted"> &middot; shared</span>{/if}</a>
              {#if dv?.OwnerID === dot?.Me}
                <form  class="inline"  method="post"  action={("/views/" + S(dv?.ID) + "/delete")}>
                  <button  type="submit"  class="ghost small"  aria-label={("Remove the view " + S(dv?.Name))}  title="Remove this view">&times;</button>
                </form>
              {/if}
            </span>
          {/each}
        </nav>
      {/if}
      <p  class="muted small">Status</p>
      <nav  class="filters">
        <a  class={"chip " + S((F.t(F.not(F.hasFilter(dot?.Query, F.col("status")))) ? ("on") : ""))}             href={(S(dot?.Base) + S(F.clearStatus(dot?.Query, dot?.ViewKind)))}>All</a>
        {#each F.rng(dot?.Statuses) as [k2, d2]}{@const v_s = d2}
          <a  class={"chip " + S((F.t(F.m(dot?.Query, "Has", F.col("status"), v_s)) ? ("on") : ""))}               href={(S(dot?.Base) + S(F.withStatus(dot?.Query, dot?.ViewKind, v_s)))}>{F.statusLabel(v_s)}</a>
        {/each}
      </nav>
      {#if propFields(dot?.PropDefs).length}
        <details  class="propfilters">
          <summary  class="muted small">Custom fields ({propFields(dot?.PropDefs).length})</summary>
          {#each propFields(dot?.PropDefs) as v_d (v_d.Key)}
            <p  class="muted small propname">{v_d.Label}</p>
            <nav  class="filters">
              {#each F.rng(v_d?.Options) as [k4, d4]}{@const v_o = d4}
                <a  class={"chip " + S((F.t(F.m(dot?.Query, "Has", F.prop(v_d?.Key), v_o)) ? ("on") : ""))}  href={(S(dot?.Base) + S(F.toggleProp(dot?.Query, dot?.ViewKind, v_d?.Key, v_o)))}>{v_o}</a>
              {/each}
            </nav>
          {/each}
        </details>
      {/if}
    </div>

    <button  type="button"  class="chip tb"  popovertarget="pop-group"><svg  viewBox="0 0 16 16"  width="14"  height="14"  aria-hidden="true"  fill="none"  stroke="currentColor"  stroke-width="1.4"  stroke-linecap="round"  stroke-linejoin="round"><path d="M2 4h12M2 8h8M2 12h5"/></svg>Group by</button>
    <div  id="pop-group"  popover class="popover">
      <label  for="group">Group by</label>
      <select  id="group"  name="group"  {@attach A("form", "viewform")}  data-autosubmit>
        {#each F.rng(dot?.GroupOpts) as [k5, d5]}<option  value={S(d5?.Key)}  {...(F.t(d5?.On) ? {"selected": true} : {})}>{d5?.Label}</option>{/each}
      </select>
      <noscript><button  type="submit"  {@attach A("form", "viewform")}>Apply</button></noscript>
    </div>

    <button  type="button"  class="chip tb"  popovertarget="pop-cols"><svg  viewBox="0 0 16 16"  width="14"  height="14"  aria-hidden="true"  fill="none"  stroke="currentColor"  stroke-width="1.4"  stroke-linecap="round"  stroke-linejoin="round"><path d="M2.5 3h11v10h-11zM6.2 3v10M9.8 3v10"/></svg>Columns</button>
    <div  id="pop-cols"  popover class="popover">
      <label  for="cols">Columns</label>
      <select  id="cols"  name="cols"  multiple size="6"  {@attach A("form", "viewform")}  data-autosubmit>
        {#each F.rng(dot?.ColumnOpts) as [k6, d6]}<option  value={S(d6?.Key)}  {...(F.t(d6?.On) ? {"selected": true} : {})}>{d6?.Label}</option>{/each}
      </select>
      <noscript><button  type="submit"  {@attach A("form", "viewform")}>Apply</button></noscript>
    </div>

    <button  type="button"  class="chip tb"  popovertarget="pop-sort"><svg  viewBox="0 0 16 16"  width="14"  height="14"  aria-hidden="true"  fill="none"  stroke="currentColor"  stroke-width="1.4"  stroke-linecap="round"  stroke-linejoin="round"><path d="M5 13V3m0 0L2.5 5.5M5 3l2.5 2.5M11 3v10m0 0 2.5-2.5M11 13 8.5 10.5"/></svg>Sort</button>
    <div  id="pop-sort"  popover class="popover">
      <label  for="sort">Sort</label>
      <select  id="sort"  name="sort"  {@attach A("form", "viewform")}  data-autosubmit>
        <option  value="">Recently updated</option>
        {#each F.rng(dot?.ColumnOpts) as [k7, d7]}
          <option  value={S(d7?.Key)}  {...(F.t(F.sortedBy(dot?.Query, d7?.Key, false)) ? {"selected": true} : {})}>{d7?.Label} up</option>
          <option  value={S(d7?.Key) + ":desc"}  {...(F.t(F.sortedBy(dot?.Query, d7?.Key, true)) ? {"selected": true} : {})}>{d7?.Label} down</option>
        {/each}
      </select>
      <noscript><button  type="submit"  {@attach A("form", "viewform")}>Apply</button></noscript>
    </div>

    
    <DeptFilter pg={dot} />
    <a  class={"chip tb " + S((F.t(dot?.Query?.Closed) ? ("on") : ""))}         href={(S(dot?.Base) + S(F.toggleClosed(dot?.Query, dot?.ViewKind)))}>Show closed</a>

    <button  type="button"  class="chip tb"  popovertarget="pop-save"><svg  viewBox="0 0 16 16"  width="14"  height="14"  aria-hidden="true"  fill="none"  stroke="currentColor"  stroke-width="1.4"  stroke-linecap="round"  stroke-linejoin="round"><path d="M4 2.5h8v11L8 10.5l-4 3z"/></svg>Save view</button>
    <div  id="pop-save"  popover class="popover">
      <form  class="row saveview"  method="post"  action="/views">
        <input  type="hidden"  name="from"  value={S(dot?.SaveTarget)}>
        <input  name="name"  placeholder="Save this list as…"                 value={S((F.t(dot?.SavedView) ? (S(dot?.SavedView?.Name)) : ""))}>
        <label  class="check"><input  type="checkbox"  name="shared"            {...(F.t(F.and(dot?.SavedView, dot?.SavedView?.Shared)) ? {"checked": true} : {})}> Shared</label>
        <button  type="submit">Save view</button>
      </form>
    </div>
  </div>
{/snippet}
{#snippet listbody(dot)}
  {#if F.t(F.eq(dot?.ViewKind, "board"))}{@render board(dot)}
  {:else if F.t(F.eq(dot?.ViewKind, "calendar"))}{@render calendar(dot)}
  {:else if F.t(F.eq(dot?.ViewKind, "timeline"))}{@render timeline(dot)}
  {:else}{@render table(dot)}{/if}
{/snippet}
{#snippet table(dot)}
  {#if F.t(dot?.GroupedTable)}
    {#if F.t(taskKind)}
      <form  method="post"  action="/documents"  class="quickadd"  aria-label="Add a task">
        <input  type="hidden"  name="kind"  value={S(dot?.Kind)}>
        <input  type="hidden"  name="back"  value={S(dot?.CurrentURL)}>
        <span  class="qa-plus"  aria-hidden="true">+</span>
        <input  name="title"  placeholder="Add a task"  aria-label="Add a task"  required  autocomplete="off">
        <select  name="status"  aria-label="Status of the new task">
          {#each F.rng(statuses) as [ks, ds]}<option  value={S(ds)}>{F.statusLabel(ds)}</option>{/each}
        </select>
        <button  type="submit"  class="ghost small">Add</button>
      </form>
    {/if}
    <div  class={"tasklist" + (picked.length ? " selecting" : "")}  onkeydown={listKeys}  role="presentation">
    <table  class="list tl-head"  aria-hidden="true">
      <colgroup>{#each cols as { c }}<col  style={colw(c) ? "width:" + colw(c) : ""}>{/each}<col  class="tl-actcol"></colgroup>
      <thead><tr>
        {#each cols as { c }, n}<th>{#if n === 0 && taskKind}<input  type="checkbox"  class="selbox"  aria-label="Select every task in the list"  title="Select all"  onclick={pickAll}>{/if}{F.fieldLabel(c, dot?.PropDefs)}</th>{/each}
        <th  class="tl-act"></th>
      </tr></thead>
    </table>
    {#each F.rng(dot?.GroupedTable) as [k8, d8]}
      {#if F.t(d8?.Rows)}
      <details  class="tablegroup"  data-value={S(d8?.Value)}  open>
        <summary>{#if taskKind}<input  type="checkbox"  class="selbox"  aria-label={"Select every task in " + S(d8?.Label)}  title="Select this group"  onclick={pickGroup}>{/if}<span  class={"gdot " + S(d8?.Value)}  aria-hidden="true"></span><span  class="gname">{d8?.Label}</span> <span  class="gcount">{F.len(d8?.Rows)}</span></summary>
        <table  class="list tl-body">
          <colgroup>{#each cols as { c }}<col  style={colw(c) ? "width:" + colw(c) : ""}>{/each}<col  class="tl-actcol"></colgroup>
          <tbody>
            {#each F.rng(d8?.Rows) as [k10, d10] (d10?.Doc?.ID)}{@const v_row = d10}
              <tr  data-doc={S(v_row?.Doc?.ID)}  use:ctxTrigger={{ open: (pt) => { if (v_row?.Doc?.Task) openTaskMenu(pt, S(v_row?.Doc?.ID), titleOf(v_row)); } }}  tabindex={S(v_row?.Doc?.ID) === firstId ? 0 : -1}  class={"trow " + (statusOf(v_row) === "done" ? "isdone" : "") + (sel[S(v_row?.Doc?.ID)] ? " picked" : "") + (v_row?.Depth ? " subrow depth" + S(v_row?.Depth) : "")}  onclick={(e) => rowClick(e, S(v_row?.Doc?.ID))}  {...(F.t(v_row?.Depth) ? {"data-child-of": S(v_row?.Parent), "hidden": true} : {})}>
                {#each cols as { c, i }}
                  {@const d11 = v_row?.Cells?.[i]}
                  <td  class={S((F.t(d11?.Muted) ? ("muted") : "")) + (c?.Column === "title" || d11?.Link ? " tl-title" : "")}  data-label={F.fieldLabel(c, dot?.PropDefs)}>
                    {#if F.t(d11?.Link)}
                      {#if v_row?.Doc?.Task}<input  type="checkbox"  class="selbox"  data-sel={S(v_row?.Doc?.ID)}  checked={!!sel[S(v_row?.Doc?.ID)]}  aria-label={"Select " + S(d11?.Text)}  onclick={(e) => pick(e, S(v_row?.Doc?.ID))}>{/if}
                      {#if F.t(taskKind) && v_row?.Doc?.Task}<button  type="button"  class="donebox"  role="checkbox"  aria-checked={statusOf(v_row) === "done" ? "true" : "false"}  aria-label={"Mark " + S(d11?.Text) + " done"}  title="Mark done (x)"  onclick={(e) => toggleDone(e, S(v_row?.Doc?.ID), S(statusOf(v_row)))}></button>{/if}
                      {#if F.t(v_row?.Children)}<button  type="button"  class="ghost small subtoggle"  data-subtasks={S(v_row?.Doc?.ID)}  aria-expanded="false"  title="Show subtasks">&#9656; {v_row?.Children}</button>{/if}
                      {#if F.t(v_row?.Subtask)}<span  class="tag small"  title="A subtask of something not in this list">subtask</span>{/if}
                      <a  class="tl-link"  href={("/documents/" + S(v_row?.Doc?.ID))}>{d11?.Text}</a>
                    {:else if F.t(d11?.Class)}<span  class={S(d11?.Class)}>{d11?.Text}</span>
                    {:else}{d11?.Text}{/if}
                  </td>
                {/each}
                <td  class="tl-act">
                  {#if v_row?.Eye}
                    <button  type="button"  class={"eyebtn iconbtn " + S(eyeOf(v_row) ? "on" : "")}  data-eyeball={S(v_row?.Doc?.ID)}  aria-pressed={eyeOf(v_row) ? "true" : "false"}  title={eyeOf(v_row) ? "Everyone in this department can see this task. Click to close it again." : "Open this task to everyone in its department"}  aria-label={"Let everyone in the department see " + titleOf(v_row)}  onclick={() => flipEye(S(v_row?.Doc?.ID), eyeOf(v_row))}>
                      <svg  viewBox="0 0 16 16"  width="16"  height="16"  aria-hidden="true"><path  d="M1.5 8s2.3-4.25 6.5-4.25S14.5 8 14.5 8s-2.3 4.25-6.5 4.25S1.5 8 1.5 8Z"  fill="none"  stroke="currentColor"  stroke-width="1.4"  stroke-linejoin="round"/><circle  cx="8"  cy="8"  r="1.9"  fill="none"  stroke="currentColor"  stroke-width="1.4"/>{#if !eyeOf(v_row)}<path  d="M2.5 13.5 13.5 2.5"  stroke="currentColor"  stroke-width="1.4"  stroke-linecap="round"/>{/if}</svg>
                    </button>
                  {/if}
                  <button  type="button"  class="peekbtn iconbtn"  popovertarget="taskpanel"  onclick={() => (peek = { url: "/documents/" + S(v_row?.Doc?.ID) + "?peek=1", n: Date.now() })}  title="Open the side panel (Space)"  aria-label={"Open " + titleOf(v_row) + " in the side panel"}>
                    <svg  viewBox="0 0 16 16"  width="16"  height="16"  aria-hidden="true"><rect  x="1.75"  y="2.75"  width="12.5"  height="10.5"  rx="2"  fill="none"  stroke="currentColor"  stroke-width="1.4"/><path  d="M10 3v10"  stroke="currentColor"  stroke-width="1.4"/></svg>
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </details>
      {/if}
    {/each}
    {#if !anyRows}
      <p  class="tl-empty">{#if F.t(taskKind)}No tasks here yet. Type one in the line above, or clear a filter.{:else}Nothing here yet, or a filter is hiding it.{/if}</p>
    {/if}
    </div>
  {:else}
    <p  class="muted">Nothing matches.</p>
  {/if}
{/snippet}
{#snippet board(dot)}
  
  <div  class={"board" + (picked.length ? " selecting" : "")}  data-group={S(dot?.GroupBy)}>
    {#each F.rng(dot?.Groups) as [k12, d12]}
      <div  class="boardcol"  data-value={S(d12?.Value)}>
        <h3>{d12?.Label} <span  class="muted small">{F.len(d12?.Rows)}</span></h3>
        <div  class="cards"  data-drop>
          {#each F.rng(d12?.Rows) as [k13, d13]}
            <article  class={"card2" + (sel[S(d13?.ID)] ? " picked" : "")}  draggable="true"  data-id={S(d13?.ID)}  use:ctxTrigger={{ open: (pt) => { if (d13?.Task) openTaskMenu(pt, S(d13?.ID), d13?.Title || 'Untitled'); } }}>
              {#if d13?.Task}<input  type="checkbox"  class="selbox"  data-sel={S(d13?.ID)}  checked={!!sel[S(d13?.ID)]}  aria-label={"Select " + S(d13?.Title)}  onclick={(e) => pick(e, S(d13?.ID))}>{/if}
              <a  href={("/documents/" + S(d13?.ID))}>{#if F.t(d13?.Title)}{d13?.Title}{:else}Untitled{/if}</a>
              <div  class="meta">
                {#if !dot?.Kind}<span  class="tag">{d13?.Kind}</span>{/if}
                {#if F.t(d13?.Task)}
                  <span  class={"prio p" + S(d13?.Task?.Priority)}>{F.priority(d13?.Task?.Priority)}</span>
                  {#if F.t(d13?.Task?.DueAt)}<span  class="muted small">{F.date(d13?.Task?.DueAt)}</span>{/if}
                {/if}
              </div>
            </article>
          {/each}
        </div>
      </div>
    {/each}
  </div>
{/snippet}
{#snippet calendar(dot)}
  <div  class="row spread calhead">
    <a  class="chip"  href={(S(dot?.Base) + "?view=calendar&month=" + S(dot?.PrevMonth))}>Previous</a>
    <h3>{F.month(dot?.Month)}</h3>
    <a  class="chip"  href={(S(dot?.Base) + "?view=calendar&month=" + S(dot?.NextMonth))}>Next</a>
  </div>
  <table  class="calendar">
    <thead><tr>
      <th>Mon</th><th>Tue</th><th>Wed</th><th>Thu</th><th>Fri</th><th>Sat</th><th>Sun</th>
    </tr></thead>
    <tbody>
      {#each F.rng(dot?.Weeks) as [k14, d14]}
        <tr>
          {#each F.rng(d14) as [k15, d15]}
            <td  class={S((F.t(F.not(d15?.InMonth)) ? ("outside") : "")) + " " + S((F.t(d15?.Today) ? ("today") : ""))}>
              <span  class="daynum">{F.day(d15?.Date)}</span>
              {#each F.rng(d15?.Rows) as [k16, d16]}
                <a  class={"calitem " + S((F.t(d16?.Task) ? (S(d16?.Task?.Status)) : ""))}                     href={("/documents/" + S(d16?.ID))}>{#if F.t(d16?.Title)}{d16?.Title}{:else}Untitled{/if}</a>
              {/each}
            </td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
  <p  class="muted small">Only things with a due date appear. An undated job is
    not happening on any particular day.</p>
{/snippet}
{#snippet timeline(dot)}
  {#if F.t(dot?.Bars)}
    <div  class="timeline">
      <div  class="row spread muted small">
        <span>{F.date(dot?.TimelineFrom)}</span><span>{F.date(dot?.TimelineTo)}</span>
      </div>
      {#each F.rng(dot?.Bars) as [k17, d17]}
        <div  class="tlrow">
          <a  class="tllabel"  href={("/documents/" + S(d17?.Doc?.ID))}>
            {#if F.t(d17?.Doc?.Title)}{d17?.Doc?.Title}{:else}Untitled{/if}</a>
          <div  class="tltrack">
            <a  class={"tlbar " + S(d17?.Status)}  href={("/documents/" + S(d17?.Doc?.ID))}                 style={"left:" + S(F.pct(d17?.LeftPct)) + ";width:" + S(F.pct(d17?.WidthPct))}></a>
          </div>
        </div>
      {/each}
    </div>
  {:else}
    <p  class="muted">Nothing here has both a start and an end, so there is
      nothing to draw.</p>
  {/if}
{/snippet}

{#snippet content(dot: any)}
<section>
  {#if dot?.Added}<p  class="card small"  role="status"  data-added>Added <a  href={"/documents/" + S(dot?.Added?.ID)}>{dot?.Added?.Title}</a>. Open it to fill in the details.</p>{/if}
  
  <div  class="row spread pageheader">
    <div  class="row">
      <h1>{#if dot?.SpaceName && !dot?.Kind && !dot?.SavedView}{dot?.SpaceName}{:else}{dot?.Heading}{/if}</h1>
      
      <span  class="muted small">
        {#if F.t(F.lt(dot?.Shown, dot?.Total))}{dot?.Shown} of {dot?.Total}{:else}{dot?.Total}{/if}
      </span>
      {#if dot?.MoreHref}<a  class="small"  data-more-rows  href={S(dot?.MoreHref)}>Show more</a>{/if}
      {#if dot?.ClosedHidden}<a  class="muted small"  data-closed-hidden  href={(S(dot?.Base) + S(F.toggleClosed(dot?.Query, dot?.ViewKind)))}>{dot?.ClosedHidden} closed</a>{/if}
      {#if dot?.Viewing}
        <button  type="button"  class="chip tb"  popovertarget="pop-viewing"  data-viewing>Viewing: {dot?.Viewing?.Label}</button>
        <div  id="pop-viewing"  popover class="popover">
          <p  class="muted small">Whose tasks</p>
          <nav  class="filters">
            {#each F.rng(dot?.Viewing?.Options) as [kw, dw]}<a  class={"chip " + S((F.t(dw?.On) ? ("on") : ""))}  href={(S(dw?.Href))}>{dw?.Label}</a>{/each}
          </nav>
        </div>
      {/if}
      {#if dot?.ScopeToggle}
        <nav  class="typechips scopetoggle"  data-scope-toggle  aria-label="Whose tasks">
          {#each F.rng(dot?.ScopeToggle?.Options) as [ks, ds]}<a  class={"chip " + S((F.t(ds?.On) ? ("on") : ""))}  href={(S(ds?.Href))}  aria-current={ds?.On ? "true" : undefined}>{ds?.Label}</a>{/each}
        </nav>
      {/if}
      <nav  class="viewtabs">
        {#each F.rng(dot?.Tabs) as [k18, d18]}<a  class={"chip " + S((F.t(d18?.On) ? ("on") : ""))}  href={(S(d18?.Href))}>{d18?.Label}</a>{/each}
      </nav>
    </div>
    <button  class="primary"  popovertarget="newpanel" onclick={() => (neu = { url: "/documents/new?kind=" + S(dot?.Kind) + S((((w19) => F.t(w19) ? ("&space=" + S(F.deref_s(w19))) : "")(dot?.Query?.SpaceID))), n: Date.now() })}>New</button>
    {#if F.t(F.eq(dot?.Kind, "doc"))}
      <form  method="post"  action="/documents/import"  enctype="multipart/form-data"  class="inline"  data-quickupload>
        <label  class="ghost small chip"  for="docimport"  title="Open a Word, OpenDocument, Rich Text, EPUB, PDF, web page, Markdown or text file as a new document">Import a file</label>
        <input  id="docimport"  type="file"  name="file"  accept=".docx,.odt,.rtf,.epub,.pdf,.html,.htm,.md,.markdown,.txt">
        <button  type="submit"  hidden>Import</button>
      </form>
      <a  class="ghost small chip"  href="/documents/export-all?format=docx"  data-export-all  title="Download every document you own as one zip of Word files">Download all my documents</a>
    {/if}
  </div>

  <DeptTiles tiles={dot?.DeptTiles} />

  <Directory pg={dot} />

  
  {#if F.t(F.and(dot?.Query?.SpaceID, F.ne(dot?.Query?.Kind, "daily_report")))}
    <section  class="dailyreports">
      <h3  class="row spread">
        <span>Daily reports</span>
        <a  class="ghost small"  href={("/reports/daily/new?space=" + S(F.deref_s(dot?.Query?.SpaceID)))}>New daily report</a>
      </h3>
      {#if F.t(dot?.DailyReports)}
        <ul  class="files">
          {#each F.rng(dot?.DailyReports) as [k21, d21]}
            <li>
              <a  href={("/documents/" + S(d21?.ID))}>{#if F.t(d21?.Title)}{d21?.Title}{:else}Untitled{/if}</a>
              <span  class="muted small">{F.date(d21?.UpdatedAt)}</span>
            </li>
          {/each}
        </ul>
      {:else}
        <p  class="muted small">No daily reports yet.</p>
      {/if}
    </section>
  {:else if F.t(F.and(F.not(dot?.Query?.SpaceID), F.eq(dot?.Query?.Kind, "")))}
    
    <section  class="dailyreports">
      <h3  class="row spread">
        <span>Daily reports</span>
        <form  method="get"  action="/documents"  class="inline row" onchange={(e) => e.currentTarget.requestSubmit()}>
          <label  for="reports"  class="muted small">Department</label>
          <select  id="reports"  name="reports">
            <option  value="">All departments</option>
            {#each F.rng(dot?.ReportSpaces) as [k22, d22]}
              <option  value={S(d22?.ID)}  {...(F.t(F.eq(d22?.ID, dot?.ReportSpace)) ? {"selected": true} : {})}>{d22?.Name}</option>
            {/each}
          </select>
          <noscript><button  type="submit"  class="ghost small">Show</button></noscript>
        </form>
        
        <a  class="ghost small"  href={("/reports/daily/new" + S((F.t(dot?.ReportSpace) ? ("?space=" + S(dot?.ReportSpace)) : "")))}>New daily report</a>
      </h3>
      {#if F.t(dot?.DailyReports)}
        <ul  class="files">
          {#each F.rng(dot?.DailyReports) as [k23, d23]}
            <li>
              <a  href={("/documents/" + S(d23?.ID))}>{#if F.t(d23?.Title)}{d23?.Title}{:else}Untitled{/if}</a>
              <span  class="tag">{#if F.t(d23?.SpaceID)}{@const w24 = d23?.SpaceID}{#if F.t(F.index(dot?.ReportSpaceNames, F.deref_s(w24)))}{@const w25 = F.index(dot?.ReportSpaceNames, F.deref_s(w24))}{w25}{:else}Elsewhere{/if}{:else}No department{/if}</span>
              <span  class="muted small">{F.date(d23?.UpdatedAt)}</span>
            </li>
          {/each}
        </ul>
      {:else}
        <p  class="muted small">No daily reports{#if F.t(dot?.ReportSpace)} in this department{/if} yet.</p>
      {/if}
    </section>
  {/if}

  {@render controls(dot)}

  
  <BulkBar  ids={picked}  {targets}  onclear={clearSel} />

  <div  id="newpanel"  popover class="popover popover-lg popover-new"><div  id="panel">{#if neu}{#key neu.n}<Embedded url={neu.url} />{/key}{/if}</div></div>

  <div  id="doclist"  data-live>
    {@render listbody(dot)}
  </div>

  
  <ContextMenu at={tmenu ? { x: tmenu.x, y: tmenu.y } : null} label="Task" title={tmenu?.title} items={taskItems} onpick={pickTask} onclose={closeTaskMenu}>
    {#snippet panel(view)}
      {#if !tinfo}<p class="muted small">Loading&hellip;</p>
      {:else if view === 'assign'}
        <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => toggleWho(tinfo.me)} disabled={tbusy}><span class="ctxck">{tinfo.assignees.includes(tinfo.me) ? '\u2713' : ''}</span>Me</button>
        {#if tinfo.people.length > 7}<input type="search" placeholder="Find a person" aria-label="Find a person" bind:value={who}>{/if}
        {#each shownPeople.filter((p) => p.id !== tinfo.me) as p (p.id)}
          <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => toggleWho(p.id)} disabled={tbusy}><span class="ctxck">{tinfo.assignees.includes(p.id) ? '\u2713' : ''}</span>{p.name}</button>
        {/each}
      {:else if view === 'due'}
        <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => setDue(inDays(0))} disabled={tbusy}>Today</button>
        <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => setDue(inDays(1))} disabled={tbusy}>Tomorrow</button>
        <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => setDue(nextMonday())} disabled={tbusy}>Next Monday</button>
        <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => setDue(inDays(7))} disabled={tbusy}>In a week</button>
        <input type="date" aria-label="Pick a date" bind:value={day} min="2000-01-01">
        <button type="button" role="menuitem" class="hc-ctxrow" disabled={!day || tbusy} onclick={() => setDue(day)}>Set the date above</button>
        {#if tinfo.due}<button type="button" role="menuitem" class="hc-ctxrow" onclick={() => setDue('')} disabled={tbusy}>Clear {tinfo.due}</button>{/if}
      {:else if view === 'move'}
        {#each tinfo.spaces as sp (sp.id)}
          <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => moveTo(sp.id)} disabled={tbusy}><span class="ctxck">{tinfo.space === sp.id ? '\u2713' : ''}</span>{sp.name}</button>
        {/each}
        <button type="button" role="menuitem" class="hc-ctxrow" onclick={() => moveTo('')} disabled={tbusy}><span class="ctxck">{tinfo.space === '' ? '\u2713' : ''}</span>No department</button>
      {/if}
    {/snippet}
  </ContextMenu>
  {#if tnote}<p class="ctxnote" role="status">{tnote}</p>{/if}

  <div  id="taskpanel"  popover class="popover popover-xl">
    <div  id="taskpanel-body">{#if peek}{#key peek.n}<Embedded url={peek.url} />{/key}{:else}<Loader />{/if}</div>
  </div>
</section>
{/snippet}
{@render content(dot)}

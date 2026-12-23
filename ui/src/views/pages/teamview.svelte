<script lang="ts">
  // @ts-nocheck
  // The Team view for managers (/tasks/team): every task they may see, by person or by department, with counts and a Reassign.
  // What each person may see is decided on the server; this page only draws what it was sent.
  import { F, S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const tp: any = $derived(pg?.TeamPage);
  const view: any = $derived(tp?.View);
  const people: any[] = $derived(view?.People ?? []);
  const depts: any[] = $derived(view?.Depts ?? []);
  const tasks: any[] = $derived(view?.Tasks ?? []);
  const byDept = $derived(tp?.Group === 'department');

  // the side panel folds, and is remembered; shut to begin with on a phone
  let side = $state(true);
  $effect(() => {
    try {
      const saved = localStorage.getItem('hearth.team.side');
      side = saved === null ? window.innerWidth >= 900 : saved === '1';
    } catch { /* storage may be off */ }
  });
  const toggleSide = () => {
    side = !side;
    try { localStorage.setItem('hearth.team.side', side ? '1' : '0'); } catch { /* storage may be off */ }
  };

  // an address that keeps the filters and changes some
  const href = (over: Record<string, string>) => {
    const cur: Record<string, string> = { group: tp?.Group === 'department' ? 'department' : '', person: tp?.Person || '', dept: tp?.Dept || '', due: tp?.Due || '', closed: tp?.Closed ? '1' : '' };
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries({ ...cur, ...over })) if (v) q.set(k, v);
    const s = q.toString();
    return '/tasks/team' + (s ? '?' + s : '');
  };

  // the list in groups, in the order of the side panel
  const groups = $derived.by(() => {
    const order = byDept ? depts : people;
    const key = (t: any) => (byDept ? (t.DeptID || 'none') : (t.AssigneeID || 'none'));
    const map = new Map<string, any>();
    for (const c of order) map.set(c.ID, { id: c.ID, name: c.Name, open: c.Open, overdue: c.Overdue, week: c.Week, rows: [] });
    for (const t of tasks) {
      const k = key(t);
      if (!map.has(k)) map.set(k, { id: k, name: byDept ? t.Dept || 'No department' : t.Assignee || 'Unassigned', open: 0, overdue: 0, week: 0, rows: [] });
      map.get(k).rows.push(t);
    }
    return [...map.values()].filter((g) => g.rows.length);
  });
  const due = (t: any) => (t.Due ? F.date(t.Due) : '');
</script>

{#if tp}
<section class="teampage">
  <div class="pageheader row spread">
    <div class="row">
      <h1>Team tasks</h1>
      <span class="muted small">{tp.Scope}</span>
    </div>
    <div class="row">
      <button type="button" class="chip tb" aria-expanded={side} aria-controls="team-side" data-team-side onclick={toggleSide}>{side ? 'Hide' : 'Show'} people and departments</button>
      <a class="chip tb" href="/tasks">My tasks</a>
    </div>
  </div>
  {#if F.t(tp.Notice)}<p class="card small" role="status">{tp.Notice}</p>{/if}

  <div class={"teamgrid" + (side ? "" : " noside")}>
    <aside id="team-side" class="teamside" aria-label="People and departments" hidden={!side}>
      <a class={"allrow" + (!tp.Person && !tp.Dept ? " on" : "")} href={href({ person: '', dept: '' })}>
        <span class="nm">Everyone</span><span class="n">{view.Open}</span>
        {#if view.Overdue}<span class="n over" title="Overdue">{view.Overdue}</span>{/if}
      </a>
      <h2 class="sidehead">Departments</h2>
      <ul class="sidelist" data-team-depts>
        {#each depts as c (c.ID)}
          <li><a class={tp.Dept === c.ID ? "on" : ""} href={href({ dept: tp.Dept === c.ID ? '' : c.ID, person: '' })}>
            <span class="nm">{c.Name}</span><span class="n">{c.Open}</span>{#if c.Overdue}<span class="n over" title="Overdue">{c.Overdue}</span>{/if}
          </a></li>
        {/each}
      </ul>
      <h2 class="sidehead">People</h2>
      <ul class="sidelist" data-team-people>
        {#each people as c (c.ID)}
          <li><a class={tp.Person === c.ID ? "on" : ""} href={href({ person: tp.Person === c.ID ? '' : c.ID, dept: '' })}>
            <span class="nm">{c.Name}</span><span class="n">{c.Open}</span>{#if c.Overdue}<span class="n over" title="Overdue">{c.Overdue}</span>{/if}
          </a></li>
        {/each}
      </ul>
    </aside>

    <div class="teammain">
      <div class="tsum" data-team-summary>
        <span><b>{view.Open}</b> open</span>
        <a class={"cnt" + (tp.Due === 'overdue' ? " on" : "")} href={href({ due: tp.Due === 'overdue' ? '' : 'overdue' })}><b class={view.Overdue ? "over" : ""}>{view.Overdue}</b> overdue</a>
        <a class={"cnt" + (tp.Due === 'week' ? " on" : "")} href={href({ due: tp.Due === 'week' ? '' : 'week' })}><b>{view.Week}</b> due this week</a>
        <span class="grow"></span>
        <nav class="viewtabs" aria-label="Group by">
          <a class={"chip " + (byDept ? "" : "on")} href={href({ group: '' })}>By person</a>
          <a class={"chip " + (byDept ? "on" : "")} href={href({ group: 'department' })}>By department</a>
        </nav>
        <a class="chip tb" href={href({ closed: tp.Closed ? '' : '1' })}>{tp.Closed ? 'Hide closed' : 'Show closed'}</a>
      </div>
      {#if tp.PersonName || tp.DeptName}
        <p class="muted small">Showing {tp.PersonName || tp.DeptName}. <a href={href({ person: '', dept: '' })}>Clear</a></p>
      {/if}

      <div class="tasklist" data-team-list>
        {#each groups as g (g.id)}
          <details class="tablegroup" open data-group={g.id}>
            <summary><span class="gname">{g.name}</span> <span class="gcount">{g.rows.length}</span>
              {#if g.overdue}<span class="gover">{g.overdue} overdue</span>{/if}
              {#if g.week}<span class="gweek">{g.week} due this week</span>{/if}
            </summary>
            <table class="list tl-body">
              <colgroup><col><col class="c-who"><col class="c-st"><col class="c-due"><col class="c-act"></colgroup>
              <tbody>
                {#each g.rows as t (t.ID)}
                  <tr class={"trow " + (t.Overdue ? "isover" : "")} data-doc={t.ID}>
                    <td class="tl-title"><a class="tl-link" href={"/documents/" + t.ID}>{t.Title || 'Untitled'}</a>
                      {#if byDept}<span class="muted small"> {t.Assignee || 'Unassigned'}</span>{:else if t.Dept}<span class="muted small"> {t.Dept}</span>{/if}</td>
                    <td class="c-who">
                      {#if t.CanAssign}
                        <form method="post" action={"/tasks/team/" + t.ID + "/assign"} class="reassign">
                          <input type="hidden" name="back" value={href({})}>
                          <select name="assignee" aria-label={"Reassign " + (t.Title || 'task')}>
                            <option value="">Unassigned</option>
                            {#each tp.Assignable as p (p.ID)}<option value={p.ID} selected={p.ID === t.AssigneeID}>{p.Name}</option>{/each}
                          </select>
                          <button type="submit" class="ghost small">Reassign</button>
                        </form>
                      {:else}<span class="muted small">{t.Assignee || 'Unassigned'}</span>{/if}
                    </td>
                    <td class="c-st"><span class={"status " + t.Status}>{F.statusLabel(t.Status)}</span></td>
                    <td class={"c-due" + (t.Overdue ? " over" : "")}>{due(t)}</td>
                    <td class="c-act"><a class="ghost small" href={"/documents/" + t.ID}>Open</a></td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </details>
        {:else}
          <p class="tl-empty">Nothing here. Clear a filter, or show closed tasks.</p>
        {/each}
      </div>
      {#if view.Capped}<p class="muted small">Showing the first {tasks.length} of {view.Total}. Narrow it by person, department or due date.</p>{/if}
    </div>
  </div>
</section>
{/if}

<style>
  .teampage { display: grid; gap: var(--s-2); }
  .teamgrid { display: grid; grid-template-columns: 15rem minmax(0, 1fr); gap: var(--s-4); align-items: start; }
  .teamgrid.noside { grid-template-columns: minmax(0, 1fr); }
  .teamside { display: grid; gap: 2px; align-content: start; min-width: 0; position: sticky; top: var(--s-3); max-height: calc(100vh - 6rem); overflow: auto; }
  .teamside[hidden] { display: none; }
  .sidehead { margin: var(--s-3) 0 2px; font-size: var(--t-xs); text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); font-weight: 600; }
  .sidelist { list-style: none; margin: 0; padding: 0; display: grid; gap: 1px; }
  .teamside a { display: flex; align-items: center; gap: var(--s-2); padding: 3px var(--s-2); border-radius: 6px; color: var(--fg); text-decoration: none; font-size: var(--t-sm); min-height: 1.75rem; }
  .teamside a:hover { background: var(--hover); }
  .teamside a.on { background: var(--tint); color: var(--accent); font-weight: 600; }
  .teamside .nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .teamside .n { flex: none; font-variant-numeric: tabular-nums; color: var(--muted); font-size: var(--t-xs); }
  .teamside .n.over, .over { color: var(--err); }
  .teamside .n.over { font-weight: 650; }
  .tsum { display: flex; align-items: center; flex-wrap: wrap; gap: var(--s-3); padding: 0 0 var(--s-1); border-bottom: 1px solid var(--line); font-size: var(--t-sm); }
  .tsum .grow { flex: 1; }
  .tsum .cnt { color: var(--fg); text-decoration: none; padding: 2px var(--s-2); border-radius: 6px; }
  .tsum .cnt:hover { background: var(--hover); }
  .tsum .cnt.on { background: var(--tint); }
  .tasklist { margin-top: var(--s-1); }
  .tasklist table { width: 100%; table-layout: fixed; margin: 0; }
  .tasklist col.c-who { width: 15rem; }
  .tasklist col.c-st { width: 6.5rem; }
  .tasklist col.c-due { width: 7.5rem; }
  .tasklist col.c-act { width: 3.5rem; }
  .tasklist td { padding: 0 var(--s-3); height: 2.3rem; border-bottom: 1px solid var(--line); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .tasklist tr.trow:hover { background: var(--hover); }
  .tasklist .tl-link { color: var(--fg); text-decoration: none; font-weight: 500; }
  .tasklist .tl-link:hover { text-decoration: underline; }
  .tasklist details > summary { display: flex; align-items: center; gap: var(--s-2); margin: var(--s-2) 0 0; padding: 6px var(--s-3); background: var(--surface); border-radius: 6px; font-size: var(--t-sm); font-weight: 650; cursor: pointer; user-select: none; }
  .tasklist details > summary:hover { background: var(--hover); }
  .gcount, .gweek { color: var(--muted); font-weight: 400; font-size: var(--t-xs); }
  .gover { color: var(--err); font-weight: 600; font-size: var(--t-xs); }
  .reassign { display: flex; gap: var(--s-1); align-items: center; }
  .reassign select { min-width: 0; flex: 1; height: 1.8rem; padding-top: 0; padding-bottom: 0; font-size: var(--t-xs); }
  .reassign button { flex: none; min-height: 0; height: 1.8rem; }
  .c-due.over { color: var(--err); font-weight: 600; }
  .tl-empty { color: var(--muted); padding: var(--s-4) 0; }
  @media (max-width: 900px) {
    .teamgrid { grid-template-columns: minmax(0, 1fr); }
    .teamside { position: static; max-height: none; }
    .tasklist table, .tasklist tbody, .tasklist colgroup { display: block; }
    .tasklist colgroup { display: none; }
    .tasklist tr.trow { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 2px var(--s-3); padding: var(--s-2) var(--s-2); border-bottom: 1px solid var(--line); }
    .tasklist td { display: block; height: auto; padding: 0; border: 0; white-space: normal; }
    .tasklist td.tl-title { grid-column: 1 / -1; white-space: normal; }
    .tasklist td.c-who { grid-column: 1 / -1; }
    .tasklist td.c-st { display: none; }
    .tasklist td.c-due { grid-column: 1; font-size: var(--t-xs); color: var(--muted); }
    .tasklist td.c-due.over { color: var(--err); }
    .tasklist td.c-act { grid-column: 2; text-align: right; }
  }
</style>

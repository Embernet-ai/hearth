<script lang="ts">
  // @ts-nocheck
  // The University screen. A person sees their own training: who assigned each course, when it is due, how far along they are, its status,
  // the date they finished and their certificate, with a button that opens the course on the learning platform. A manager also sees the people
  // of their departments, and Executive leadership and the people who may assign everyone see everybody: per person and per course, who is
  // overdue, with Assign. Hearth owns the assignment (a task with a due date, a bell, chased when overdue); the platform owns the courses.
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  const u: any = $derived(dot?.Uni);
  const sees = $derived((u?.Team ?? []).length > 0 || u?.CanAssign);
  const mineRows = $derived(u?.Mine ?? []);
  const pct = (r: any) => `${r.Progress ?? 0}%`;
  const certs = $derived(mineRows.filter((r: any) => r.CertView));
  const nextDue = $derived(
    mineRows.filter((r: any) => r.Status !== 'completed' && r.Due).map((r: any) => r.Due).sort()[0] ?? '',
  );
  const hasSide = $derived(!!u?.CanAssign || certs.length > 0);
  const tone = (r: any) => (r.Status === 'completed' ? 'ok' : r.Overdue ? 'bad' : 'plain');
</script>

<section data-university data-level={u?.Level} class="uni">
  <div class="row spread uni-head">
    <div>
      <h1>University</h1>
      <p class="muted small uni-sub">
        {#if u?.Level === 'executive'}Your training, and everyone's: who holds which course, who is behind, and assign a course to anybody.
        {:else if u?.Level === 'manager'}Your training, and your people's: who holds which course and who is behind{#if u?.CanAssign}, with Assign{/if}.
        {:else}The courses you are assigned, how far along you are, and your certificates.{/if}
      </p>
    </div>
    <div class="row wrap uni-actions">
      {#if u?.OpenURL}<a class="chip primary" href={u.OpenURL} target="_blank" rel="noopener">Open the courses</a>{/if}
    </div>
  </div>
  {#if u?.Notice}<p class="notice" role="status" data-university-notice>{u.Notice}</p>{/if}

  <div class="uni-tiles" data-university-tiles aria-label="Summary">
    <div class="uni-tile"><span class="uni-n">{u?.MineOpen ?? 0}</span><span class="small muted">open</span></div>
    <div class="uni-tile" class:hot={u?.MineOverdue}><span class="uni-n">{u?.MineOverdue ?? 0}</span><span class="small muted">overdue</span></div>
    <div class="uni-tile"><span class="uni-n">{u?.MineDone ?? 0}</span><span class="small muted">done</span></div>
    <div class="uni-tile"><span class="uni-n uni-d">{nextDue || 'None'}</span><span class="small muted">next due</span></div>
    {#if sees}
      <div class="uni-tile" class:hot={u?.TeamOverdue}><span class="uni-n">{u?.TeamOverdue ?? 0}</span><span class="small muted">{u?.Level === 'executive' ? 'overdue company wide' : 'overdue in your people'}</span></div>
      <div class="uni-tile"><span class="uni-n">{(u?.Team ?? []).length}</span><span class="small muted">people</span></div>
    {/if}
  </div>

  <div class="uni-grid" class:alone={!hasSide}>
    <div class="uni-main">
      <section class="uni-block" aria-label="My training">
        <div class="row spread">
          <h2>My training</h2>
          <p class="uni-count small muted" data-university-mine-count>
            {u?.MineOpen ?? 0} open{#if u?.MineOverdue}, <strong class="bad">{u.MineOverdue} overdue</strong>{/if}, {u?.MineDone ?? 0} done
          </p>
        </div>
        {#if mineRows.length === 0}
          <p class="muted uni-empty" data-university-mine-empty>Nothing is assigned to you.</p>
        {/if}
        <div class="uni-scroll" hidden={mineRows.length === 0}>
          <table class="list uni-table" data-university-mine>
            <thead><tr><th>Course</th><th>Assigned by</th><th>Due</th><th>Progress</th><th>Status</th><th>Completed</th><th>Certificate</th><th></th></tr></thead>
            <tbody>
              {#each mineRows as r (r.ID)}
                <tr data-assignment={r.ID} class={r.Overdue ? 'overdue' : ''}>
                  <td class="uni-course"><strong>{r.CourseTitle}</strong></td>
                  <td class="muted small">{r.AssignedBy}{#if r.AssignedOn}<span class="uni-on"> on {r.AssignedOn}</span>{/if}</td>
                  <td class="small">{r.Due || 'No date'}</td>
                  <td class="uni-prog">
                    <span class="uni-bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={r.Progress} aria-label="Progress"><span class={`fill ${tone(r)}`} style={`width:${pct(r)}`}></span></span>
                    <span class="small uni-pct">{pct(r)}</span>
                  </td>
                  <td class="small"><span class={`uni-status ${tone(r)}`}>{r.StatusLabel}</span></td>
                  <td class="small">{r.CompletedOn || ''}</td>
                  <td class="small uni-cert">
                    {#if r.CertView}
                      <a class="chip small" href={r.CertView} target="_blank" rel="noopener" data-certificate-view>View</a>
                      <a class="chip small" href={r.CertDownload} download data-certificate-download>Download</a>
                    {:else if r.Status === 'completed'}<span class="muted">Being issued</span>{/if}
                  </td>
                  <td class="small uni-open">
                    {#if r.Status !== 'completed' && r.OpenHref}<a class="chip small primary" href={r.OpenHref} target="_blank" rel="noopener">{r.Progress > 0 ? 'Continue' : 'Open course'}</a>
                    {:else if r.OpenHref}<a class="chip small" href={r.OpenHref} target="_blank" rel="noopener">Open course</a>{/if}
                    {#if r.TaskHref}<a class="chip small" href={r.TaskHref}>Task</a>{/if}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </section>

      {#if sees}
        {#if (u?.Behind ?? []).length}
          <section class="uni-block" aria-label="Overdue">
            <div class="row spread">
              <h2>Overdue</h2>
              <p class="small muted">{u.TeamOverdue} overdue across {(u.Behind ?? []).length === 1 ? 'one person' : 'your people'}</p>
            </div>
            <div class="uni-scroll">
              <table class="list uni-table" data-university-behind>
                <thead><tr><th>Person</th><th>Course</th><th>Due</th><th>Progress</th><th>Assigned by</th>{#if u?.CanAssign}<th></th>{/if}</tr></thead>
                <tbody>
                  {#each u.Behind as r (r.ID)}
                    <tr data-assignment={r.ID} class="overdue">
                      <td><strong>{r.Person}</strong></td>
                      <td>{r.CourseTitle}</td>
                      <td class="small bad">{r.Due}</td>
                      <td class="uni-prog"><span class="uni-bar"><span class="fill bad" style={`width:${pct(r)}`}></span></span><span class="small uni-pct">{pct(r)}</span></td>
                      <td class="muted small">{r.AssignedBy}</td>
                      {#if u?.CanAssign}<td class="small"><a class="chip small" href={`/university?assign=${r.PersonID}#assign`}>Assign</a></td>{/if}
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          </section>
        {/if}

        <section class="uni-block" aria-label="People">
          <div class="row spread">
            <h2>{u?.Level === 'executive' ? "Everyone's training" : "Your people's training"}</h2>
            <p class="small muted" data-university-team-count>{u?.TeamOpen ?? 0} open, {u?.TeamDone ?? 0} done, <span class:bad={u?.TeamOverdue}>{u?.TeamOverdue ?? 0} overdue</span></p>
          </div>
          <div class="uni-people" data-university-all>
            {#each u?.Team ?? [] as p (p.ID)}
              <details class="uni-person" class:behind={p.Overdue > 0} data-person={p.ID}>
                <summary>
                  <span class="uni-pname"><strong>{p.Name}</strong></span>
                  <span class="uni-pnums small">
                    <span>{p.Total} assigned</span>
                    <span>{p.Done} done</span>
                    <span>{p.Open} open</span>
                    {#if p.Overdue}<span class="bad">{p.Overdue} overdue</span>{/if}
                  </span>
                  {#if u?.CanAssign}<a class="chip small uni-passign" href={p.AssignHref}>Assign</a>{/if}
                </summary>
                {#if (p.Rows ?? []).length}
                  <div class="uni-scroll">
                    <table class="list uni-table">
                      <thead><tr><th>Course</th><th>Assigned by</th><th>Due</th><th>Progress</th><th>Status</th><th>Completed</th><th>Certificate</th></tr></thead>
                      <tbody>
                        {#each p.Rows ?? [] as r (r.ID)}
                          <tr data-assignment={r.ID} class={r.Overdue ? 'overdue' : ''}>
                            <td>{r.CourseTitle}</td>
                            <td class="muted small">{r.AssignedBy}</td>
                            <td class="small">{r.Due}</td>
                            <td class="uni-prog"><span class="uni-bar"><span class={`fill ${tone(r)}`} style={`width:${pct(r)}`}></span></span><span class="small uni-pct">{pct(r)}</span></td>
                            <td class="small"><span class={`uni-status ${tone(r)}`}>{r.StatusLabel}</span>{#if r.Error}<span class="muted"> ({r.Error})</span>{/if}</td>
                            <td class="small">{r.CompletedOn}</td>
                            <td class="small">{#if r.CertView}<a href={r.CertView} target="_blank" rel="noopener">{r.Certificate}</a>{/if}</td>
                          </tr>
                        {/each}
                      </tbody>
                    </table>
                  </div>
                {:else}
                  <p class="muted small uni-none">Nothing is assigned yet.</p>
                {/if}
              </details>
            {:else}
              <p class="muted">There is nobody on your team yet.</p>
            {/each}
          </div>
        </section>

        <section class="uni-block" aria-label="By course">
          <h2>By course</h2>
          <div class="uni-scroll">
            <table class="list uni-table" data-university-courses>
              <thead><tr><th>Course</th><th>Assigned</th><th>Done</th><th>Open</th><th>Overdue</th><th>Who is behind</th></tr></thead>
              <tbody>
                {#each u?.ByCourse ?? [] as c (c.Course)}
                  <tr>
                    <td><strong>{c.Title}</strong></td>
                    <td class="small">{c.Total}</td>
                    <td class="small">{c.Done}</td>
                    <td class="small">{c.Open}</td>
                    <td class="small"><span class:bad={c.Overdue}>{c.Overdue}</span></td>
                    <td class="small">{(c.Behind ?? []).join(', ')}</td>
                  </tr>
                {:else}
                  <tr><td colspan="6" class="muted">No training has been assigned yet.</td></tr>
                {/each}
              </tbody>
            </table>
          </div>
        </section>
      {/if}
    </div>

    {#if hasSide}
      <aside class="uni-side" id="assign">
        {#if certs.length}
          <details open class="uni-panel" data-university-certificates>
            <summary><h2>My certificates</h2></summary>
            <ul class="uni-certs">
              {#each certs as r (r.ID)}
                <li>
                  <span><strong>{r.CourseTitle}</strong><span class="muted small"> {r.CompletedOn}</span></span>
                  <span class="uni-certact"><a class="chip small" href={r.CertView} target="_blank" rel="noopener">View</a> <a class="chip small" href={r.CertDownload} download>Download</a></span>
                </li>
              {/each}
            </ul>
          </details>
        {/if}
        {#if u?.CanAssign}
        <details open class="uni-panel" data-university-panel>
          <summary><h2>Assign a course</h2></summary>
          {#if !u?.Available}
            <p class="muted">The learning platform is not connected on this deployment, so nothing can be assigned yet.</p>
          {:else if u?.CourseErr}
            <p class="muted">{u.CourseErr}</p>
          {:else}
            <form method="post" action="/university/assign" data-university-assign class="stack">
              <label>Course
                <select name="course" required aria-label="Course">
                  {#each u?.Courses ?? [] as c (c.ID)}<option value={c.ID}>{c.Title}</option>{/each}
                </select>
              </label>
              <label>Due
                <input name="due" type="date" aria-label="Due date">
              </label>
              <fieldset>
                <legend>People</legend>
                <div class="uni-pick">
                  {#each u?.People ?? [] as p (p.ID)}
                    <label class="uni-who"><input type="checkbox" name="people" value={p.ID} checked={u?.Preselect === p.ID}> {p.Name}</label>
                  {/each}
                </div>
              </fieldset>
              <button type="submit">Assign</button>
            </form>
          {/if}
        </details>
        {/if}

        {#if u?.CanName}
          <details open class="uni-panel">
            <summary><h2>Who can assign</h2></summary>
            <ul class="list" data-university-assigners>
              {#each u?.Assigners ?? [] as p (p.ID)}
                <li class="row spread">
                  <span>{p.Name} <span class="muted small">{p.Email}</span></span>
                  <form method="post" action="/university/assigners/remove"><input type="hidden" name="person" value={p.ID}><button type="submit" class="ghost small">Remove</button></form>
                </li>
              {/each}
            </ul>
            <form method="post" action="/university/assigners/add" class="stack" data-university-add-assigner>
              <select name="person" required aria-label="Person">
                {#each u?.People ?? [] as p (p.ID)}<option value={p.ID}>{p.Name}</option>{/each}
              </select>
              <select name="scope" aria-label="Whom they may assign">
                <option value="department">Their own department</option>
                <option value="all">Everyone</option>
              </select>
              <button type="submit">Let them assign</button>
            </form>
          </details>
        {/if}
      </aside>
    {/if}
  </div>
</section>

<style>
  .uni { width: 100%; }
  .uni-head { align-items: flex-end; gap: var(--s-3); flex-wrap: wrap; margin-bottom: var(--s-3); }
  .uni-head h1 { margin: 0; }
  .uni-sub { margin: var(--s-1) 0 0; }
  .uni h2 { margin: 0 0 var(--s-2); font-size: 1.05rem; }
  .uni-tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(8.5rem, 1fr)); gap: var(--s-3); margin-bottom: var(--s-4); }
  .uni-tile { border: 1px solid var(--line); border-radius: 12px; background: var(--panel); box-shadow: var(--shadow); padding: var(--s-2) var(--s-4); display: flex; flex-direction: column; }
  .uni-tile.hot { border-color: var(--warn); background: var(--warn-tint); }
  .uni-n { font-size: 1.6rem; font-weight: 700; line-height: 1.2; font-variant-numeric: tabular-nums; }
  .uni-n.uni-d { font-size: 1.15rem; line-height: 1.9rem; }
  .uni-empty { margin: 0; }
  .uni-certs { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--s-2); }
  .uni-certs li { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: var(--s-2); }
  .uni-grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--s-4); align-items: start; }
  .uni-main { min-width: 0; display: grid; gap: var(--s-4); }
  .uni-block { min-width: 0; }
  .uni-scroll { overflow-x: auto; }
  .uni-table { width: 100%; }
  .uni-prog { white-space: nowrap; min-width: 9rem; }
  .uni-bar { display: inline-block; vertical-align: middle; width: 6.5rem; height: 0.5rem; border-radius: 999px; background: var(--line); overflow: hidden; margin-right: var(--s-2); }
  .uni-bar .fill { display: block; height: 100%; background: var(--accent); border-radius: 999px; }
  .uni-bar .fill.ok { background: var(--ok); }
  .uni-bar .fill.bad { background: var(--warn); }
  .uni-pct { font-variant-numeric: tabular-nums; }
  .uni-status.ok { color: var(--ok); font-weight: 600; }
  .uni-status.bad, .bad { color: var(--warn); font-weight: 600; }
  .uni-on { opacity: 0.8; }
  .uni-cert, .uni-open { white-space: nowrap; }
  .uni-people { display: grid; gap: var(--s-2); }
  .uni-person { border: 1px solid var(--line); border-radius: 10px; background: var(--panel); padding: 0 var(--s-3); }
  .uni-person.behind { border-left: 3px solid var(--warn); }
  .uni-person > summary { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s-1) var(--s-4); padding: var(--s-2) 0; cursor: pointer; }
  .uni-pname { flex: 0 1 16rem; min-width: 8rem; }
  .uni-pnums { display: flex; flex-wrap: wrap; gap: var(--s-3); flex: 1 1 14rem; }
  .uni-person[open] > summary { border-bottom: 1px solid var(--line); margin-bottom: var(--s-2); }
  .uni-person .uni-scroll { padding-bottom: var(--s-2); }
  .uni-none { margin: 0 0 var(--s-2); }
  .uni-side { min-width: 0; display: grid; gap: var(--s-3); }
  .uni-panel { border: 1px solid var(--line); border-radius: 12px; background: var(--panel); box-shadow: var(--shadow); padding: var(--s-2) var(--s-4) var(--s-3); }
  .uni-panel > summary { cursor: pointer; list-style: revert; padding: var(--s-1) 0; }
  .uni-panel > summary h2 { display: inline; margin: 0; }
  .uni-panel .stack { display: grid; gap: var(--s-3); }
  .uni-panel select, .uni-panel input[type='date'] { width: 100%; }
  .uni-pick { display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: var(--s-1) var(--s-3); max-height: 18rem; overflow: auto; }
  .uni-who { display: flex; align-items: center; gap: var(--s-2); }
  @media (min-width: 1100px) {
    .uni-grid:not(.alone) { grid-template-columns: minmax(0, 1fr) clamp(18rem, 22vw, 26rem); }
    /* a side panel that is folded away gives its room to the lists */
    .uni-grid:not(.alone):has(.uni-side > details:not([open]):only-child) { grid-template-columns: minmax(0, 1fr) 12rem; }
    .uni-side { position: sticky; top: calc(3.25rem + var(--s-4)); }
  }
  @media (max-width: 640px) {
    .uni-bar { width: 4.5rem; }
    .uni-prog { min-width: 7rem; }
  }
</style>

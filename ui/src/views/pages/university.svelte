<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  const u: any = $derived(dot?.Uni);
</script>

<section data-university>
  <div class="row spread">
    <h1>University</h1>
    {#if u?.OpenURL}<a class="chip" href={u.OpenURL} target="_blank" rel="noopener">Open the courses</a>{/if}
  </div>
  {#if u?.Notice}<p class="notice" role="status" data-university-notice>{u.Notice}</p>{/if}

  <h2>My training</h2>
  <table class="list" data-university-mine>
    <thead><tr><th>Course</th><th>Due</th><th>Status</th><th>Assigned by</th><th></th></tr></thead>
    <tbody>
      {#each u?.Mine ?? [] as r (r.ID)}
        <tr data-assignment={r.ID} class={r.Overdue ? 'overdue' : ''}>
          <td>{r.CourseTitle}</td>
          <td class="small">{r.Due}</td>
          <td class="small">{r.StatusLabel}{#if r.CompletedOn}, {r.CompletedOn}{/if}</td>
          <td class="muted small">{r.AssignedBy}</td>
          <td class="small">
            {#if r.Status !== 'completed' && u?.OpenURL}<a class="chip small" href={u.OpenURL + '/lms/courses/' + r.Course} target="_blank" rel="noopener">Open</a>{/if}
            {#if r.TaskHref}<a class="chip small" href={r.TaskHref}>Task</a>{/if}
          </td>
        </tr>
      {:else}
        <tr><td colspan="5" class="muted">Nothing is assigned to you.</td></tr>
      {/each}
    </tbody>
  </table>

  {#if u?.CanAssign}
    <h2>Assign a course</h2>
    {#if !u?.Available}
      <p class="muted">The learning platform is not connected on this deployment, so nothing can be assigned yet.</p>
    {:else if u?.CourseErr}
      <p class="muted">{u.CourseErr}</p>
    {:else}
      <form method="post" action="/university/assign" data-university-assign>
        <div class="row wrap">
          <label>Course
            <select name="course" required aria-label="Course">
              {#each u?.Courses ?? [] as c (c.ID)}<option value={c.ID}>{c.Title}</option>{/each}
            </select>
          </label>
          <label>Due
            <input name="due" type="date" aria-label="Due date">
          </label>
        </div>
        <fieldset>
          <legend>People</legend>
          <div class="row wrap">
            {#each u?.People ?? [] as p (p.ID)}
              <label class="chip"><input type="checkbox" name="people" value={p.ID}> {p.Name}</label>
            {/each}
          </div>
        </fieldset>
        <button type="submit">Assign</button>
      </form>
    {/if}

    <h2>Everyone's training</h2>
    <table class="list" data-university-all>
      <thead><tr><th>Person</th><th>Course</th><th>Due</th><th>Status</th><th>Assigned by</th></tr></thead>
      <tbody>
        {#each u?.All ?? [] as r (r.ID)}
          <tr data-assignment={r.ID} class={r.Overdue ? 'overdue' : ''}>
            <td>{r.Person}</td>
            <td>{r.CourseTitle}</td>
            <td class="small">{r.Due}</td>
            <td class="small">{r.StatusLabel}{#if r.Certificate}, certificate {r.Certificate}{/if}{#if r.Error}<span class="muted"> ({r.Error})</span>{/if}</td>
            <td class="muted small">{r.AssignedBy}</td>
          </tr>
        {:else}
          <tr><td colspan="5" class="muted">No training has been assigned yet.</td></tr>
        {/each}
      </tbody>
    </table>

    <h2>Who can assign</h2>
    <ul class="list" data-university-assigners>
      {#each u?.Assigners ?? [] as p (p.ID)}
        <li class="row spread">
          <span>{p.Name} <span class="muted small">{p.Email}</span></span>
          <form method="post" action="/university/assigners/remove"><input type="hidden" name="person" value={p.ID}><button type="submit" class="ghost small">Remove</button></form>
        </li>
      {/each}
    </ul>
    <form method="post" action="/university/assigners/add" class="row wrap" data-university-add-assigner>
      <select name="person" required aria-label="Person">
        {#each u?.People ?? [] as p (p.ID)}<option value={p.ID}>{p.Name}</option>{/each}
      </select>
      <button type="submit">Let them assign</button>
    </form>
  {/if}
</section>

<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Report approvals</h1><a  class="chip"  href={("/reports/daily")}>Daily reports</a></div>
  {#if F.t(dot?.RA?.Notice)}<p  class="card small"  data-ra-notice>{dot?.RA?.Notice}</p>{/if}
  <p  class="muted small">Daily reports wait here for the person who approves them. A report from someone who is auto-approved, or filed into a department that approves on filing, is approved the moment it is filed.</p>
  {#if F.t(dot?.RA?.Waiting)}
  <table  class="list"  style="width:100%"  data-ra-waiting>
    <thead><tr><th>Report</th><th>From</th><th>Approver</th><th>Filed</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(dot?.RA?.Waiting) as [k1, w]}
      <tr>
        <td><a  href={("/documents/" + S(w.DocID))}>{w.Title}</a></td><td>{w.Author}</td>
        <td>{#if F.t(w.Approver)}{w.Approver}{:else}<span  class="muted">nobody set</span>{/if}</td><td>{w.FiledAt}</td>
        <td><form  method="post"  action={("/reports/daily/approvals/" + S(w.DocID))}  style="display:inline"><button  type="submit"  class="primary small">Approve</button></form></td>
      </tr>
      {/each}
    </tbody>
  </table>
  {:else}<p  class="muted"  data-ra-empty>Nothing is waiting for approval.</p>{/if}

  {#if F.t(dot?.RA?.Admin)}
  <div  class="card"  data-ra-departments>
    <h3>Departments that approve on filing</h3>
    <p  class="muted small">Every report filed into one of these, or a folder inside it, is approved as it is filed. Change who approves a person, or auto-approve them, on their page under People.</p>
    {#each F.rng(dot?.RA?.Departments) as [k2, d]}
    <form  method="post"  action="/reports/daily/approvals/department"  class="row">
      <input  type="hidden"  name="space"  value={d.ID}>
      <label  class="small"><input  type="checkbox"  name="auto" {...(F.t(d.AutoApprove) ? {"checked": true} : {})}> {d.Name}</label>
      <button  type="submit"  class="ghost small">Save</button>
    </form>
    {/each}
  </div>
  {/if}
</section>
{/snippet}
{@render content(dot)}

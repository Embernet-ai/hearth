<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>eDiscovery</h1><span><a  class="chip"  href={("/settings/retention")}>Retention and holds</a> <a  class="chip"  href={("/settings/matters")}>Matters</a> <a  class="chip"  href={("/settings")}>Settings</a></span></div>
  <p  class="muted small">Search messages, documents and file names, archived ones included. Every search is written to the audit log. Download the result as CSV.</p>
  <form  method="get"  action="/settings/ediscovery"  class="row wrap"  data-discovery>
    <input  name="term"  value={S(dot?.WS?.Term)}  placeholder="words to find"  aria-label="Search term">
    <select  name="custodian"  aria-label="Custodian"><option  value="">Everybody</option>{#each F.rng(dot?.WS?.People) as [k1, d1]}<option  value={S(d1?.PrincipalID)}  {...(F.t(F.eq(d1?.PrincipalID, dot?.WS?.Custodian)) ? {"selected": true} : {})}>{d1?.DisplayName}</option>{/each}</select>
    <input  name="from"  type="date"  value={S(dot?.WS?.From)}  aria-label="From">
    <input  name="to"  type="date"  value={S(dot?.WS?.To)}  aria-label="To">
    <button  type="submit">Search</button>
    {#if F.t(dot?.WS?.CSVURL)}<a  class="chip"  href={(S(dot?.WS?.CSVURL))}>Download CSV</a>{/if}
  </form>
  {#if F.t(dot?.WS?.Searched)}
  <table  class="list"  data-hits>
    <thead><tr><th>Kind</th><th>Author</th><th>When</th><th>Title</th><th>Excerpt</th><th>State</th></tr></thead>
    <tbody>
      {#each F.rng(dot?.WS?.Hits) as [k2, d2]}
      <tr  data-hit={S(d2?.ID)}><td>{d2?.Kind}</td><td>{d2?.Author}</td><td  class="muted small">{F.date(d2?.When)}</td><td>{d2?.Title}</td><td  class="muted small">{d2?.Excerpt}</td><td>{#if F.t(d2?.Archived)}Archived{:else}Live{/if}</td></tr>
      {:else}
      <tr><td  colspan="6"  class="muted">Nothing found.</td></tr>
      {/each}
    </tbody>
  </table>
  {/if}
</section>
{/snippet}
{@render content(dot)}

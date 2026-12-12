<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Usage report</h1><a  class="chip"  href={("/settings")}>Settings</a></div>
  <form  method="get"  action="/settings/usage"  class="row wrap"  data-usage-range>
    <label  class="muted small">From <input  name="from"  type="date"  value={S(dot?.WS?.From)}></label>
    <label  class="muted small">To <input  name="to"  type="date"  value={S(dot?.WS?.To)}></label>
    <button  type="submit"  class="ghost small">Apply</button>
    <a  class="chip"  href={(S(dot?.WS?.CSVURL))}>Download CSV</a>
  </form>
  <p  data-usage-totals>{dot?.WS?.Totals?.ActivePeople} of {dot?.WS?.Totals?.People} people were active. {dot?.WS?.Totals?.Messages} messages, {dot?.WS?.Totals?.Documents} documents and {dot?.WS?.Totals?.Files} files. Storage in use: {dot?.WS?.Bytes}.</p>
  <table  class="list"  data-usage>
    <thead><tr><th>Person</th><th>Messages</th><th>Documents</th><th>Files</th><th>Bookings</th><th>Devices</th><th>Last seen</th></tr></thead>
    <tbody>
      {#each F.rng(dot?.WS?.Usage) as [k1, d1]}
      <tr><td>{d1?.Name}</td><td>{d1?.Messages}</td><td>{d1?.Documents}</td><td>{d1?.Files}</td><td>{d1?.Bookings}</td><td>{d1?.Devices}</td><td  class="muted small">{#if F.t(d1?.LastSeen)}{F.date(d1?.LastSeen)}{/if}</td></tr>
      {:else}
      <tr><td  colspan="7"  class="muted">Nobody yet.</td></tr>
      {/each}
    </tbody>
  </table>
</section>
{/snippet}
{@render content(dot)}

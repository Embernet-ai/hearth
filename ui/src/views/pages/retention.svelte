<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Retention and legal hold</h1><span><a  class="chip"  href={("/settings/ediscovery")}>eDiscovery</a> <a  class="chip"  href={("/settings/matters")}>Matters</a> <a  class="chip"  href={("/settings")}>Settings</a></span></div>
  <p  class="muted small">Retention archives what is older than its policy: messages, files and documents. Nothing is deleted. Archived items are kept, searchable by eDiscovery, and restorable here. A legal hold keeps its custodians' content out of every sweep until it is released. Retention runs on its own every six hours.</p>
  {#if F.t(dot?.WS?.Ran)}<p  class="ok"  role="status"  data-ran>Archived: {dot?.WS?.Ran}</p>{/if}

  <h2>Policies</h2>
  <table  class="list"  data-policies>
    <thead><tr><th>Kind</th><th>Archive after</th><th>State</th><th>Archived and kept</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(dot?.WS?.Policies) as [k1, d1]}
      <tr  data-policy={S(d1?.ID)}>
        <td>{d1?.Scope}</td><td>{d1?.Days} days</td><td>{#if F.t(d1?.Enabled)}On{:else}Off{/if}</td>
        <td>{F.index(dot?.WS?.Swept, d1?.Scope)}</td>
        <td><form  method="post"  action={"/settings/retention/policy/" + S(d1?.ID) + "/remove"}><button  type="submit"  class="ghost small">Remove</button></form></td>
      </tr>
      {:else}
      <tr><td  colspan="5"  class="muted">No policy. Everything is kept in place.</td></tr>
      {/each}
    </tbody>
  </table>
  <form  method="post"  action="/settings/retention/policy"  class="row wrap"  data-new-policy>
    <select  name="scope"  aria-label="Kind">{#each F.rng(dot?.WS?.Scopes) as [k2, d2]}<option  value={S(d2)}>{d2}</option>{/each}</select>
    <input  name="days"  type="number"  min="1"  placeholder="days"  required  aria-label="Days">
    <label  class="small"><input  type="checkbox"  name="enabled"  value="1"  checked> On</label>
    <button  type="submit">Save policy</button>
  </form>
  <div  class="row wrap">
    <form  method="post"  action="/settings/retention/sweep"><button  type="submit"  class="ghost">Run retention now</button></form>
    <form  method="post"  action="/settings/retention/restore"  class="row"  data-restore>
      <select  name="scope"  aria-label="Kind to restore">{#each F.rng(dot?.WS?.Scopes) as [k3, d3]}<option  value={S(d3)}>{d3}</option>{/each}</select>
      <button  type="submit"  class="ghost">Restore what retention archived</button>
    </form>
  </div>

  <h2>Legal holds</h2>
  <table  class="list"  data-holds>
    <thead><tr><th>Hold</th><th>Matter</th><th>Custodians</th><th>Placed</th><th>State</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(dot?.WS?.Holds) as [k4, d4]}
      <tr  data-hold={S(d4?.ID)}>
        <td>{d4?.Name}</td><td  class="muted small">{d4?.Matter}</td>
        <td  class="muted small">{#if F.t(d4?.CustodianNames)}{#each F.rng(d4?.CustodianNames) as [k5, d5]}{d5} {/each}{:else}Everybody{/if}</td>
        <td  class="muted small">{d4?.CreatedBy} {F.date(d4?.CreatedAt)}</td>
        <td>{#if F.t(d4?.ReleasedAt)}Released {F.date(d4?.ReleasedAt)} by {d4?.ReleasedBy}{:else}Holding{/if}</td>
        <td>{#if F.not(d4?.ReleasedAt)}<form  method="post"  action={"/settings/retention/hold/" + S(d4?.ID) + "/release"}><button  type="submit"  class="ghost small">Release</button></form>{/if}</td>
      </tr>
      {:else}
      <tr><td  colspan="6"  class="muted">No legal holds.</td></tr>
      {/each}
    </tbody>
  </table>
  <h3>Place a hold</h3>
  <form  method="post"  action="/settings/retention/hold"  class="fields"  data-new-hold>
    <label  for="hname">Name</label><input  id="hname"  name="name"  required>
    <label  for="hmatter">Matter</label><input  id="hmatter"  name="matter">
    <label  for="hcust">Custodians</label>
    <select  id="hcust"  name="custodian"  multiple  size="5">{#each F.rng(dot?.WS?.People) as [k6, d6]}<option  value={S(d6?.PrincipalID)}>{d6?.DisplayName}</option>{/each}</select>
    <p  class="muted small">Choose none to hold everybody's content.</p>
    <label  for="hfrom">From</label><input  id="hfrom"  name="from"  type="date">
    <label  for="hto">To</label><input  id="hto"  name="to"  type="date">
    <div  class="row"><button  type="submit"  class="primary">Place hold</button></div>
  </form>
</section>
{/snippet}
{@render content(dot)}

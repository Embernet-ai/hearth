<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread">
    <h1>Block list</h1>
    <a  class="chip"  href={("/settings")}>Settings</a>
  </div>
  <p  class="muted small">People and companies nobody contacts. A person is held by name and email address, a company by name and email domain.
    Everything that matches is blocked: the contacts, companies and deals that exist and the ones made later, and any address at a blocked domain.
    Every email, reply, campaign and send in Hearth refuses them and says who blocked them.
    {#if F.t(F.not(dot?.CanManageBlocklist))}An admin adds and removes.{/if}</p>

  <table  class="list"  data-blocklist>
    <thead><tr><th>Who</th><th>Kind</th><th>Email or domain</th><th>Reason</th><th>Added by</th><th>Added</th>{#if F.t(dot?.CanManageBlocklist)}<th></th>{/if}</tr></thead>
    <tbody>
      {#each F.rng(dot?.Blocklist) as [k1, d1]}
      <tr  data-block={S(d1?.ID)}>
        <td>{d1?.Name}</td>
        <td  class="muted small">{#if F.t(F.eq(d1?.Kind, "company"))}Company{:else}Person{/if}</td>
        <td  class="muted small">{#if F.t(F.eq(d1?.Kind, "company"))}{d1?.Domain}{:else}{d1?.Email}{/if}</td>
        <td  class="muted small">{d1?.Reason}</td>
        <td  class="muted small">{d1?.By}</td>
        <td  class="muted small">{d1?.When}</td>
        {#if F.t(dot?.CanManageBlocklist)}
          <td><form  method="post"  action={"/settings/blocklist/" + S(d1?.ID) + "/remove"}><button  type="submit"  class="ghost small">Remove</button></form></td>
        {/if}
      </tr>
      {:else}
      <tr><td  colspan="7"  class="muted">Nobody is blocked.</td></tr>
      {/each}
    </tbody>
  </table>

  {#if F.t(dot?.CanManageBlocklist)}
  <h2>Block a person</h2>
  <form  method="post"  action="/settings/blocklist"  class="row wrap"  data-new-block-person>
    <input  type="hidden"  name="kind"  value="person">
    <input  name="name"  placeholder="Name"  required aria-label="Name">
    <input  name="email"  type="email"  placeholder="name@example.com"  required aria-label="Email address">
    <input  name="reason"  placeholder="Why"  aria-label="Reason">
    <button  type="submit">Block</button>
  </form>
  <h2>Block a company</h2>
  <form  method="post"  action="/settings/blocklist"  class="row wrap"  data-new-block-company>
    <input  type="hidden"  name="kind"  value="company">
    <input  name="name"  placeholder="Company name"  required aria-label="Company name">
    <input  name="domain"  placeholder="example.com"  aria-label="Email domain">
    <input  name="reason"  placeholder="Why"  aria-label="Reason">
    <button  type="submit">Block</button>
  </form>
  {/if}

  {#if F.t(dot?.BlocklistRemoved)}
  <h2>Taken off</h2>
  <table  class="list"  data-blocklist-removed>
    <thead><tr><th>Who</th><th>Email or domain</th><th>Reason</th><th>Added by</th><th>Removed by</th><th>Removed</th></tr></thead>
    <tbody>
      {#each F.rng(dot?.BlocklistRemoved) as [k2, d2]}
      <tr  class="muted">
        <td>{d2?.Name}</td>
        <td  class="small">{#if F.t(F.eq(d2?.Kind, "company"))}{d2?.Domain}{:else}{d2?.Email}{/if}</td>
        <td  class="small">{d2?.Reason}</td>
        <td  class="small">{d2?.By}</td>
        <td  class="small">{d2?.RemovedBy}</td>
        <td  class="small">{d2?.RemovedAt}</td>
      </tr>
      {/each}
    </tbody>
  </table>
  {/if}
</section>
{/snippet}
{@render content(dot)}

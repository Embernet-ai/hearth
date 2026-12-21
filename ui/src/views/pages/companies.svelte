<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  import { fieldfilter, bulkbar, pager, groupselect, grouprow, crmviewsbar, typechips, crmmore, crmsearch } from './shared.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  let addOpen = $state(typeof localStorage === 'undefined' ? false : localStorage.getItem('hearth-cadd') === '1');
  const flipAdd = () => { addOpen = !addOpen; try { localStorage.setItem('hearth-cadd', addOpen ? '1' : '0'); } catch { /* the toggle still works for this page */ } };
</script>

{#snippet content(dot: any)}
<section>
  <h1>Companies</h1>
  {@render typechips(dot, "/companies", "companies")}
  <div  class="crmtoolbar"  data-company-filters>
    <form  id="crmfilters"  method="get"  action="/companies">
      <input  type="hidden"  name="type"  value={S(dot?.TypeSel)}>
      <input  type="hidden"  name="kind"  value={S(dot?.Filter)}>
    </form>
    {@render crmsearch(dot, { placeholder: "Search name or domain" })}
    {#if F.t(dot?.SalesOn)}
    <select  name="owner"  form="crmfilters"  aria-label="Owner filter"  data-autosubmit>
      <option  value="">Owner: anyone</option>
      <option  value="none"  {...(F.t(F.eq(dot?.OwnerSel, "none")) ? {"selected": true} : {})}>Nobody</option>
      {#each F.rng(dot?.Owners) as [k2, d2]}<option  value={S(d2?.PrincipalID)}  {...(F.t(F.eq(d2?.PrincipalID, dot?.OwnerSel)) ? {"selected": true} : {})}>{d2?.DisplayName}</option>{/each}
    </select>
    <input  name="tag"  form="crmfilters"  value={S(dot?.TagSel)}  list="company-tags"  placeholder="Tag"  style="width:7rem"  aria-label="Tag filter"  data-autosubmit>
    <datalist  id="company-tags">{#each F.rng(dot?.TagList) as [k4, d4]}<option  value={S(d4)}></option>{/each}</datalist>
    {@render groupselect(dot)}
    {@render crmmore(dot, { exportURL: dot?.ExportURL, types: true })}
    {/if}
  </div>
  {@render crmviewsbar(dot)}
  <p  class="caddbar"><button  type="button"  class="chip"  data-cadd-toggle  aria-expanded={addOpen}  onclick={flipAdd}>{addOpen ? 'Hide the add form' : 'Add a company'}</button></p>

  <div  class="cpage"  class:addhidden={!addOpen}>
  <div  class="clist">
  {#if F.t(dot?.SalesOn)}
    {#if F.t(dot?.CompanyRows)}
    <table  class="list"  data-sales-list>
      <thead><tr>
        <th></th>
        <th><a  href={(S(F.index(dot?.SortLinks, "name")))}>Company</a></th>
        <th>Type</th>
        <th>Domain</th>
        <th><a  href={(S(F.index(dot?.SortLinks, "owner")))}>Owner</a></th>
        <th>Location</th>
        <th><a  href={(S(F.index(dot?.SortLinks, "revenue")))}>Revenue</a></th>
        <th><a  href={(S(F.index(dot?.SortLinks, "contacts")))}>People</a></th>
        <th><a  href={(S(F.index(dot?.SortLinks, "deals")))}>Deals</a></th>
      </tr></thead>
      <tbody>
        {#each F.rng(dot?.CompanyRows) as [k5, d5]}
          {@render grouprow(dot, k5, 9)}
          <tr  data-company={S(d5?.ID)}>
            <td><input  type="checkbox"  name="ids"  value={S(d5?.ID)}  form="bulkform"  aria-label="Select"></td>
            <td><a  href={("/companies/" + S(d5?.ID))}>{d5?.Name}</a></td>
            <td>{#each F.rng(d5?.TypeLabels) as [k6, d6]}<span  class="tag"  data-type-badge>{d6}</span> {/each}{#if !d5?.TypeLabels?.length && d5?.Kind && d5?.Kind !== "other"}<span  class="tag muted">{d5?.Kind}</span> {/if}{#each F.rng(d5?.Tags) as [k7, d7]}<span  class="tag muted">#{d7}</span> {/each}</td>
            <td  class="muted small">{d5?.Domain}</td>
            <td  class="muted small">{d5?.OwnerName}</td>
            <td  class="muted small">{d5?.City}{#if F.t(F.and(d5?.City, d5?.State))}, {/if}{d5?.State}</td>
            <td  class="muted small">{d5?.Revenue}</td>
            <td  class="muted"  data-contacts={S(d5?.Contacts)}>{d5?.Contacts}</td>
            <td  class="muted">{d5?.Deals}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {@render pager(dot?.Pager)}
    {@render bulkbar(dot, "company")}
    {:else}
      <p  class="muted">Nothing here yet.</p>
    {/if}
  {:else if F.t(dot?.Companies)}
    <table  class="list">
      <thead><tr><th>Company</th><th>Kind</th><th>Domain</th><th>Contacts</th></tr></thead>
      <tbody>
        {#each F.rng(dot?.Companies) as [k8, d8]}
          <tr  data-company={S(d8?.ID)}>
            <td><a  href={("/companies/" + S(d8?.ID))}>{d8?.Name}</a></td>
            <td><span  class="tag">{d8?.Kind}</span></td>
            <td  class="muted small">{d8?.Domain}</td>
            <td  class="muted"  data-contacts={S(d8?.Contacts)}>{d8?.Contacts}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <p  class="muted">Nothing here yet.</p>
  {/if}

  </div>

  <aside  class="cadd card">
  <h2>Add a company</h2>
  <form  method="post"  action="/companies"  class="row wrap">
    <input  name="name"  placeholder="Baldor Electric"  required aria-label="Name">
    <select  name="kind"  aria-label="Kind">
      {#each F.rng(dot?.CompanyKinds) as [k9, d9]}<option  value={S(d9)}>{d9}</option>{/each}
    </select>
    <input  name="domain"  placeholder="baldor.com"  style="width:12rem"  aria-label="Domain">
    <input  name="notes"  placeholder="notes"  aria-label="Notes">
    <button  type="submit">Add</button>
  </form>
  </aside>
  </div>
</section>
{/snippet}
{@render content(dot)}

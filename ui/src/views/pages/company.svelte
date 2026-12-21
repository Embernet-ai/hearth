<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  import { callHref } from '../../lib/phone';
  import { fieldspanel, emberopspanel, followupspanel, mailpanel, timeline, addactivity, ownerselect, favstar } from './shared.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  let side = $state(typeof localStorage === 'undefined' ? true : localStorage.getItem('hearth-recside') !== '0');
  const flip = () => { side = !side; try { localStorage.setItem('hearth-recside', side ? '1' : '0'); } catch { /* the toggle still works for this page */ } };
</script>

{#snippet content(dot: any)}
<article  class="card rec">
  <div  class="row spread">
    <h1>{dot?.Company?.Name}</h1>
    <div  class="row">
      <span  class="tag">{dot?.Company?.Kind}</span>
      <button  type="button"  class="chip"  data-recside-toggle  aria-expanded={side}  onclick={flip}>{side ? 'Hide details' : 'Show details'}</button>
      {@render favstar(dot, "company", dot?.Company?.ID)}
      <a  class="chip"  href={("/companies")}>All companies</a>
    </div>
  </div>
  {#if F.t(dot?.Blocked)}
  <div  class="notice blocked"  data-blocked  role="alert"><strong>Blocked</strong><p>{dot?.Blocked?.Message}</p><a  class="chip"  href={("/settings/blocklist")}>Block list</a></div>
  {/if}

  {#if (dot?.Labels?.Types || []).length}
  <p  class="row wrap small"  data-types>{#each dot.Labels.Types as t}<a  class="tag"  data-type-badge  href={"/companies?type=" + t.Key}>{t.Label}</a>{/each}</p>
  {/if}
  {#if F.t(dot?.EmberOps)}
  <p  class="row wrap small"  data-emberops>In EmberOps: {#each F.rng(dot?.EmberOps) as [ke, de]}<a  class="chip"  href={S(de?.URL)}  target="_blank"  rel="noopener">{de?.Label}</a>{/each}</p>
  {/if}
  <div  class="recgrid"  class:sidehidden={!side}>
  <aside  class="recside">
  <form  class="fields"  method="post"  action={"/companies/" + S(dot?.Company?.ID)}>
    <label  for="name">Name</label>
    <input  id="name"  name="name"  value={S(dot?.Company?.Name)}  required>
    <label  for="kind">Kind</label>
    <select  id="kind"  name="kind">
      {#each F.rng(dot?.CompanyKinds) as [k1, d1]}
        <option  value={S(d1)}  {...(F.t(F.eq(d1, dot?.Company?.Kind)) ? {"selected": true} : {})}>{d1}</option>
      {/each}
    </select>
    <label  for="domain">Domain</label>
    <input  id="domain"  name="domain"  value={S(dot?.Company?.Domain)}  placeholder="baldor.com">
    <label  for="notes">Notes</label>
    <textarea  id="notes"  name="notes"  rows="3">{dot?.Company?.Notes}</textarea>
    <div  class="row">
      <button  type="submit"  class="primary">Save</button>
    </div>
  </form>

  {#if F.t(dot?.SalesOn)}
  <h3>Sales</h3>
  <form  class="fields"  method="post"  action={"/companies/" + S(dot?.Company?.ID) + "/sales"}  data-sales-details>
    <label>Owner</label>
    {@render ownerselect(F.dict("Name", "owner", "People", dot?.Owners, "Selected", dot?.Details?.OwnerID))}
    <label  for="website">Website</label>
    <input  id="website"  name="website"  value={S(dot?.Details?.Website)}  placeholder="https://baldor.com">
    <label  for="linkedin">LinkedIn</label>
    <input  id="linkedin"  name="linkedin"  value={S(dot?.Details?.LinkedIn)}>
    <label  for="tax_id">Tax ID (EIN)</label>
    <input  id="tax_id"  name="tax_id"  value={S(dot?.Details?.TaxID)}  maxlength="32"  placeholder="12-3456789">
    <label  for="street">Street</label>
    <input  id="street"  name="street"  value={S(dot?.Details?.Street)}>
    <label  for="city">City</label>
    <input  id="city"  name="city"  value={S(dot?.Details?.City)}>
    <label  for="state">State</label>
    <input  id="state"  name="state"  value={S(dot?.Details?.State)}>
    <label  for="postcode">Postcode</label>
    <input  id="postcode"  name="postcode"  value={S(dot?.Details?.Postcode)}>
    <label  for="country">Country</label>
    <input  id="country"  name="country"  value={S(dot?.Details?.Country)}>
    <input  type="hidden"  name="labels"  value="1">
    <label>Types</label>
    <div  class="row wrap"  data-company-types>
      {#each F.rng(dot?.CompanyTypes) as [k2, d2]}
        <label  class="small"><input  type="checkbox"  name="types"  value={S(d2?.Key)}  {...F.attrs(((dot) => (((v_k) => ((F.t(dot?.Labels) ? (F.rng(dot?.Labels?.Types).map(([k3, d3]) => {  return ((F.t(F.eq(d3?.Key, v_k)) ? ("checked") : "")); }).join('')) : "")))(dot?.Key)))(F.dict("Key", d2?.Key, "Labels", dot?.Labels)))}> {d2?.Label}</label>
      {/each}
    </div>
    <label  for="tags">Tags</label>
    <input  id="tags"  name="tags"  value={S((F.t(dot?.Labels) ? (F.rng(dot?.Labels?.Tags).map(([k4, d4]) => { const v_i = k4; const v_t = d4; return ((F.t(v_i) ? (", ") : "") + S(v_t)); }).join('')) : ""))}  list="company-tags"  placeholder="comma separated">
    <datalist  id="company-tags">{#each F.rng(dot?.TagList) as [k5, d5]}<option  value={S(d5)}></option>{/each}</datalist>
    <label  for="revenue">Annual revenue</label>
    <input  id="revenue"  name="revenue"  value={S(F.dollars(dot?.Details?.RevenueCents))}  placeholder="2500000">
    <div  class="row"><button  type="submit"  class="primary">Save sales details</button></div>
  </form>
  {/if}
  </aside>
  <div  class="recpanes">
  {#if F.t(dot?.SalesOn)}

  <h3>Deals</h3>
  {#if F.t(dot?.Deals)}
    <ul  class="files"  data-deals>
      {#each F.rng(dot?.Deals) as [k6, d6]}
        <li><a  href={("/deals/" + S(d6?.ID))}>{d6?.Name}</a> <span  class="tag">{F.stageName(d6?.Stage)}</span>
          <span  class="muted small">{d6?.Amount}</span>{#if F.t(d6?.OwnerName)} <span  class="muted small">{d6?.OwnerName}</span>{/if}</li>
      {/each}
    </ul>
  {:else}
    <p  class="muted small">No deals with this company.</p>
  {/if}
  <form  method="post"  action="/deals"  class="row wrap">
    <input  type="hidden"  name="company"  value={S(dot?.Company?.ID)}>
    <input  name="name"  placeholder="Deal name"  required aria-label="Deal name">
    <input  name="amount"  placeholder="Amount"  style="width:8rem"  aria-label="Amount">
    <button  type="submit">Add a deal</button>
  </form>

  <h3>Sites</h3>
  {#if F.t(dot?.Sites)}
    <ul  class="files"  data-sites>
      {#each F.rng(dot?.Sites) as [ks, ds]}
        <li>
          <details>
            <summary><strong>{ds?.Name}</strong> <span  class="tag">{ds?.Kind}</span>
              {#if F.t(ds?.Location) || F.t(ds?.Street) || F.t(ds?.City)}<span  class="muted small">{ds?.Street}{#if F.t(ds?.Street) && F.t(ds?.City)}, {/if}{ds?.City}{#if F.t(ds?.State)}, {ds?.State}{/if} {ds?.Postcode} {#if !F.t(ds?.Street) && !F.t(ds?.City)}{ds?.Location}{/if}</span>{/if}</summary>
            <form  class="fields"  method="post"  action={"/companies/" + S(dot?.Company?.ID) + "/sites"}>
              <input  type="hidden"  name="site"  value={S(ds?.ID)}>
              <label  for={"sn" + S(ds?.ID)}>Name</label>
              <input  id={"sn" + S(ds?.ID)}  name="name"  value={S(ds?.Name)}  required>
              <label  for={"sk" + S(ds?.ID)}>Kind</label>
              <input  id={"sk" + S(ds?.ID)}  name="kind"  value={S(ds?.Kind)}  placeholder="site, plant, project, office">
              <label  for={"sl" + S(ds?.ID)}>Location</label>
              <input  id={"sl" + S(ds?.ID)}  name="location"  value={S(ds?.Location)}>
              <label  for={"ss" + S(ds?.ID)}>Street</label>
              <input  id={"ss" + S(ds?.ID)}  name="street"  value={S(ds?.Street)}>
              <label  for={"sc" + S(ds?.ID)}>City</label>
              <input  id={"sc" + S(ds?.ID)}  name="city"  value={S(ds?.City)}>
              <label  for={"st" + S(ds?.ID)}>State</label>
              <input  id={"st" + S(ds?.ID)}  name="state"  value={S(ds?.State)}>
              <label  for={"sp" + S(ds?.ID)}>Postcode</label>
              <input  id={"sp" + S(ds?.ID)}  name="postcode"  value={S(ds?.Postcode)}>
              <label  for={"sy" + S(ds?.ID)}>Country</label>
              <input  id={"sy" + S(ds?.ID)}  name="country"  value={S(ds?.Country)}>
              <label  for={"se" + S(ds?.ID)}>Equipment</label>
              <textarea  id={"se" + S(ds?.ID)}  name="equipment"  rows="3">{ds?.EquipmentNotes}</textarea>
              <label  for={"so" + S(ds?.ID)}>Notes</label>
              <textarea  id={"so" + S(ds?.ID)}  name="notes"  rows="3">{ds?.Notes}</textarea>
              <div  class="row"><button  type="submit"  class="primary small">Save site</button></div>
            </form>
            <form  method="post"  action={"/companies/" + S(dot?.Company?.ID) + "/sites/" + S(ds?.ID) + "/delete"}  class="row">
              <button  type="submit"  class="ghost small">Remove this site</button>
            </form>
          </details>
        </li>
      {/each}
    </ul>
  {:else}
    <p  class="muted small">No sites on file for this company.</p>
  {/if}
  <form  method="post"  action={"/companies/" + S(dot?.Company?.ID) + "/sites"}  class="row wrap"  data-add-site>
    <input  name="name"  placeholder="Site name"  required aria-label="Site name">
    <input  name="location"  placeholder="Address or location"  aria-label="Site address">
    <button  type="submit">Add a site</button>
  </form>

  {#if F.t(dot?.ServiceSpaces) && F.t(dot?.KBURL)}
  <h3>Service history</h3>
  <ul  class="files"  data-service-history>
    {#each F.rng(dot?.ServiceSpaces) as [kh, dh]}
      <li><a  href={S(dot?.KBURL) + "/app/service-history?space=" + S(dh?.ID)}>Service history in EmberOps: {dh?.Name}</a> <span  class="muted small">{dh?.Path}</span></li>
    {/each}
  </ul>
  {/if}

  {@render fieldspanel(dot)}
  {@render emberopspanel(dot)}
  {@render followupspanel(dot)}
  {@render mailpanel(dot)}
  <div  class="rectimeline">
  {@render timeline(dot)}
  {@render addactivity(F.dict("Type", "company", "ID", dot?.Company?.ID))}
  </div>
  {/if}

  <h3>People</h3>
  {#if F.t(dot?.Contacts)}
    <ul  class="files"  data-people>
      {#each F.rng(dot?.Contacts) as [k7, d7]}
        <li>
          <a  href={("/contacts/" + S(d7?.ID))}>{d7?.Name}</a>
          {#if F.t(d7?.Title)}<span  class="muted small">{d7?.Title}</span>{/if}
          {#if F.t(d7?.Email)}<a  class="muted small"  href={("mailto:" + S(d7?.Email))}>{d7?.Email}</a>{/if}
          {#if F.t(d7?.Phone)}{#if callHref(dot?.PhoneURL, d7?.Phone)}<a  class="muted small"  href={callHref(dot?.PhoneURL, d7?.Phone)}  target="_blank"  rel="noopener noreferrer"  data-call  title="Call with Rung">{d7?.Phone}</a>{:else}<span  class="muted small">{d7?.Phone}</span>{/if}{/if}
        </li>
      {/each}
    </ul>
  {:else}
    <p  class="muted small">Nobody on file here yet.</p>
  {/if}
  <form  method="post"  action="/contacts"  class="row wrap">
    <input  type="hidden"  name="company"  value={S(dot?.Company?.ID)}>
    <input  name="name"  placeholder="Name"  required aria-label="Name">
    <input  name="title"  placeholder="Service manager"  aria-label="Title">
    <input  name="email"  type="email"  placeholder="name@example.com"  aria-label="Email">
    <input  name="phone"  placeholder="Phone"  style="width:9rem"  aria-label="Phone">
    <button  type="submit">Add a person</button>
  </form>

  
  <h3>Work and assets</h3>
  {#if F.t(dot?.Links)}
    <ul  class="files"  data-linked>
      {#each F.rng(dot?.Links) as [k8, d8]}
        <li>
          <a  href={("/documents/" + S(d8?.ID))}>{#if F.t(d8?.Title)}{d8?.Title}{:else}Untitled{/if}</a>
          <span  class="tag">{d8?.Kind}</span>
          {#if F.t(d8?.Task)}<span  class={"status " + S(d8?.Task?.Status)}>{F.statusLabel(d8?.Task?.Status)}</span>{/if}
          <form  method="post"  action={"/companies/" + S(dot?.Company?.ID) + "/link"}  class="inline">
            <input  type="hidden"  name="target"  value={S(d8?.ID)}>
            <input  type="hidden"  name="unlink"  value="1">
            <button  type="submit"  class="ghost small">Remove</button>
          </form>
        </li>
      {/each}
    </ul>
  {:else}
    <p  class="muted small">Not attached to anything yet.</p>
  {/if}
  <form  method="post"  action={"/companies/" + S(dot?.Company?.ID) + "/link"}  class="row">
    <select  name="target"  aria-label="Attach to">
      {#each F.rng(dot?.Assignable) as [k9, d9]}
        <option  value={S(d9?.ID)}>{d9?.Kind} · {#if F.t(d9?.Title)}{d9?.Title}{:else}Untitled{/if}</option>
      {/each}
    </select>
    <button  type="submit">Attach</button>
  </form>

  <form  method="post"  action={"/companies/" + S(dot?.Company?.ID) + "/delete"}  class="row">
    <button  type="submit"  class="ghost small">Remove this company</button>
    <span  class="muted small">Its people stay, with no company, because they are
      a record of somebody who was on site.</span>
  </form>
  </div>
  </div>
</article>
{/snippet}
{@render content(dot)}

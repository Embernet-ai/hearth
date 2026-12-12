<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="wiki">
  <div  class="row spread"><h1>{#if F.t(dot?.WS?.Wiki)}{dot?.WS?.Wiki?.Title}{:else}Wiki{/if}</h1><a  class="chip"  href={("/wiki/new")}>New page</a></div>
  <div  class="row wrap top">
    <nav  class="card"  data-wiki-tree  aria-label="Wiki pages">
      {#each F.rng(dot?.WS?.Tree) as [k1, d1]}
      <div  style={"padding-left:" + S(d1?.Depth) + "rem"}><a  href={("/wiki/" + S(d1?.Slug))}>{d1?.Title}</a>{#if F.t(d1?.Published)} <span  class="tag">public</span>{/if}</div>
      {:else}
      <p  class="muted small">No pages yet.</p>
      {/each}
    </nav>
    <div  class="grow">
    {#if F.t(dot?.WS?.Editing)}
      <form  method="post"  action={F.t(dot?.WS?.Wiki) ? ("/wiki/" + S(dot?.WS?.Wiki?.Slug)) : "/wiki"}  class="fields"  data-wiki-form>
        <input  type="hidden"  name="version"  value={S(dot?.WS?.Wiki?.Version)}>
        <label  for="wt">Title</label><input  id="wt"  name="title"  value={S(dot?.WS?.Wiki?.Title)}  required>
        {#if F.not(dot?.WS?.Wiki)}<label  for="ws">Address</label><input  id="ws"  name="slug"  placeholder="made from the title">{/if}
        <label  for="wp">Under</label>
        <select  id="wp"  name="parent"><option  value="">Top level</option>{#each F.rng(dot?.WS?.Parents) as [k2, d2]}<option  value={S(d2?.ID)}  {...(F.t(F.eq(d2?.ID, dot?.WS?.Wiki?.ParentID)) ? {"selected": true} : {})}>{d2?.Title}</option>{/each}</select>
        <label  for="wo">Order</label><input  id="wo"  name="position"  type="number"  value={S(dot?.WS?.Wiki?.Position)}>
        <label  for="wb">Page</label><textarea  id="wb"  name="body"  rows="18"  data-rich>{dot?.WS?.Wiki?.Body}</textarea>
        <label  class="small"><input  type="checkbox"  name="published"  value="1"  {...(F.t(dot?.WS?.Wiki?.Published) ? {"checked": true} : {})}> Publish on the public team site</label>
        <div  class="row"><button  type="submit"  class="primary">Save</button>{#if F.t(dot?.WS?.Wiki)}<a  class="chip"  href={("/wiki/" + S(dot?.WS?.Wiki?.Slug))}>Cancel</a>{/if}</div>
      </form>
    {:else if F.t(dot?.WS?.Wiki)}
      <p  class="muted small">Version {dot?.WS?.Wiki?.Version}, saved {F.date(dot?.WS?.Wiki?.UpdatedAt)} by {dot?.WS?.Wiki?.UpdatedBy}.
        <a  href={("/wiki/" + S(dot?.WS?.Wiki?.Slug) + "?edit=1")}>Edit</a> · <a  href={("/wiki/" + S(dot?.WS?.Wiki?.Slug) + "/history")}>History</a>
        {#if F.t(dot?.WS?.PublicURL)} · Public at <a  href={(S(dot?.WS?.PublicURL))}>{dot?.WS?.PublicURL}</a>{/if}</p>
      <article  class="prose"  data-wiki-body>{@html dot?.WS?.WikiMD}</article>
      <form  method="post"  action={"/wiki/" + S(dot?.WS?.Wiki?.Slug) + "/archive"}><button  type="submit"  class="ghost small">Archive this page</button></form>
    {:else}
      <p  class="muted">Pick a page, or <a  href={("/wiki/new")}>write the first one</a>. The wiki is your team's handbook: runbooks, policies and how things are done. Publish a page and it is on your public team site.</p>
    {/if}
    </div>
  </div>
</section>
{/snippet}
{@render content(dot)}

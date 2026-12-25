<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread">
    <h1>History</h1>
    <a  href={("/documents/" + S(dot?.Doc?.ID))}>Back to {#if F.t(dot?.Doc?.Title)}{dot?.Doc?.Title}{:else}the document{/if}</a>
  </div>
  <p  class="muted small">
    Every edit has written a full snapshot since the beginning. Restoring one
    writes a new version rather than rewinding the counter, because undoing an
    edit is itself an edit and the record of it matters.
  </p>

  {#if F.t(dot?.Diff)}
    <h3>
      {#if F.t(dot?.DiffFrom?.Version)}Version {dot?.DiffFrom?.Version} to {dot?.DiffTo?.Version}
      {:else}Version {dot?.DiffTo?.Version}, as first written{/if}
    </h3>
    <div  class="diff">
      {#each F.rng(dot?.Diff) as [k1, d1]}
        <div  class={"dl " + S((F.t(F.eq(d1?.Kind, "+")) ? ("add") : (F.t(F.eq(d1?.Kind, "-")) ? ("del") : "")))}><span            class="ln">{#if F.t(d1?.Old)}{d1?.Old}{/if}</span><span            class="ln">{#if F.t(d1?.New)}{d1?.New}{/if}</span><span            class="dk">{d1?.Kind}</span><span  class="dt">{#if F.t(d1?.Words)}{#each F.rng(d1?.Words) as [kw, w1]}{#if F.t(F.eq(w1?.Kind, "-"))}<del  class="dw">{w1?.Text}</del>{:else if F.t(F.eq(w1?.Kind, "+"))}<ins  class="dw">{w1?.Text}</ins>{:else}{w1?.Text}{/if}{/each}{:else}{d1?.Text}{/if}</span></div>
      {/each}
    </div>
  {/if}

  <form  method="get"  class="row"  action={"/documents/" + S(dot?.Doc?.ID) + "/history"}  aria-label="Compare two versions">
    <label  class="small">Compare
      <select  name="from"  class="rd-select"  aria-label="Older version">
        {#each F.rng(dot?.History) as [kf, df]}<option  value={df?.Version}>{df?.Version}{#if F.t(df?.Name)}: {df?.Name}{/if}</option>{/each}
      </select>
    </label>
    <label  class="small">with
      <select  name="v"  class="rd-select"  aria-label="Newer version">
        {#each F.rng(dot?.History) as [kv, dv]}<option  value={dv?.Version}>{dv?.Version}{#if F.t(dv?.Name)}: {dv?.Name}{/if}</option>{/each}
      </select>
    </label>
    <button  type="submit"  class="ghost small">Compare</button>
    <a  class="small"  href={"/documents/" + S(dot?.Doc?.ID) + "/history?named=1"}>Named versions only</a>
    <a  class="small"  href={"/documents/" + S(dot?.Doc?.ID) + "/history"}>All versions</a>
    <a  class="small"  href={"/documents/" + S(dot?.Doc?.ID) + "/history?archived=1"}>Archived versions</a>
  </form>
  {#if F.t(dot?.ShowArchived)}
    <form  method="post"  action={"/documents/" + S(dot?.Doc?.ID) + "/history/unarchive"}  class="row">
      <span  class="muted small">These versions are archived: out of the list, kept, and restorable.</span>
      <button  type="submit"  class="ghost small">Bring them all back</button>
    </form>
  {:else}
    <form  method="post"  action={"/documents/" + S(dot?.Doc?.ID) + "/history/archive"}  class="row"  data-confirm="Archive every unnamed version? They leave this list, stay stored, and can be brought back.">
      <button  type="submit"  class="ghost small">Archive all unnamed versions</button>
    </form>
  {/if}

  <table  class="list">
    <thead><tr><th>Version</th><th>Name</th><th>Title</th><th>By</th><th>When</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(dot?.History) as [k2, d2]}
        <tr>
          <td>
            <a  href={("/documents/" + S(dot?.Doc?.ID) + "/history?v=" + S(d2?.Version))}>{d2?.Version}</a>
            {#if F.t(d2?.Current)}<span  class="tag">current</span>{/if}
          </td>
          <td>
            <form  method="post"  action={"/documents/" + S(dot?.Doc?.ID) + "/versions/" + S(d2?.Version) + "/name"}  class="inline">
              <input  type="text"  name="name"  value={d2?.Name}  maxlength="120"  placeholder="Name this version"  aria-label={"Name for version " + S(d2?.Version)}>
              <button  type="submit"  class="ghost small">Save</button>
            </form>
          </td>
          <td>{#if F.t(d2?.Title)}{d2?.Title}{:else}Untitled{/if}</td>
          <td  class="muted"><span  class="rd-author-dot"  style={"background:" + S(d2?.AuthorColor)}  aria-hidden="true"></span> {d2?.AuthorName}</td>
          <td  class="muted">{F.ago(d2?.CreatedAt)}</td>
          <td>
            <form  method="post"  action={"/documents/" + S(dot?.Doc?.ID) + "/versions/" + S(d2?.Version) + "/copy"}  class="inline">
              <button  type="submit"  class="ghost small">Make a copy</button>
            </form>
            {#if F.t(F.not(d2?.Current))}{#if F.t(F.not(dot?.ShowArchived))}
              <form  method="post"  action={"/documents/" + S(dot?.Doc?.ID) + "/history/archive"}  class="inline"  data-confirm={"Archive version " + S(d2?.Version) + " and every unnamed version before it? They stay stored and can be brought back."}>
                <input  type="hidden"  name="upto"  value={d2?.Version}>
                <button  type="submit"  class="ghost small">Archive this and older</button>
              </form>
            {/if}{/if}
            {#if F.t(F.not(d2?.Current))}
              <form  method="post"  action={"/documents/" + S(dot?.Doc?.ID) + "/restore/" + S(d2?.Version)}                      class="inline"                      data-confirm={"Restore version " + S(d2?.Version) + "? It becomes a new version, so nothing is lost."}>
                <button  type="submit"  class="ghost small">Restore</button>
              </form>
            {/if}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
</section>
{/snippet}
{@render content(dot)}

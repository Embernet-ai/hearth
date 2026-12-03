<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="card stack">
  <div  class="row spread">
    <h1>Archive</h1>
    <a  class="chip"  href={("/settings")}>Settings</a>
  </div>
  <p  class="muted small">Nothing in Hearth is deleted. What was removed is kept here, with who removed it and when, and Restore puts it back exactly as it was.</p>
  {#if F.t(dot?.Flash)}<p  class="card small"  role="status">{dot?.Flash}</p>{/if}
  {#if F.t(dot?.ArchiveGroups)}
    {#each F.rng(dot?.ArchiveGroups) as [g1, group]}
      <h2  data-archive-group={S(group?.Title)}>{group?.Title}</h2>
      <table  class="list"  data-archive>
        <thead><tr><th>What</th><th>Kind</th><th>Archived by</th><th>When</th><th></th></tr></thead>
        <tbody>
          {#each F.rng(group?.Items) as [k1, d1]}
            <tr>
              <td>{d1?.Name}{#if F.t(d1?.Detail)} <span  class="muted small">{d1?.Detail}</span>{/if}</td>
              <td><span  class="tag">{d1?.Label}</span></td>
              <td  class="muted small">{#if F.t(d1?.By)}{d1?.By}{:else}not recorded{/if}</td>
              <td  class="muted small">{d1?.At}</td>
              <td>
                <form  class="inline"  method="post"  action="/archive/restore">
                  <input  type="hidden"  name="kind"  value={S(d1?.Kind)}>
                  <input  type="hidden"  name="id"  value={S(d1?.ID)}>
                  {#if F.t(d1?.ParentID)}<input  type="hidden"  name="parent"  value={S(d1?.ParentID)}>{/if}
                  {#if F.t(d1?.Scope)}<input  type="hidden"  name="scope"  value={S(d1?.Scope)}>{/if}
                  <button  type="submit"  class="chip"  title={("Restore " + S(d1?.Name))}>Restore</button>
                </form>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/each}
  {:else}
    <p  class="muted"  data-archive-empty>Nothing is archived that you could restore.</p>
  {/if}
</section>
{/snippet}
{@render content(dot)}

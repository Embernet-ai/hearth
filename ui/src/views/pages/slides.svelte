<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="slides">
  <div  class="row spread"><h1>Slides</h1></div>
  {#if F.t(dot?.Decks?.Error)}<p  class="notice">{dot?.Decks?.Error}</p>{/if}
  <div  class="sheets-new">
    <form  method="post"  action="/slides"  class="card stack"  data-deck-new>
      <h2>New presentation</h2>
      <label  for="deck-title">Name</label><input  id="deck-title"  name="title"  placeholder="Untitled presentation">
      <label  for="deck-space">Folder</label>
      <select  id="deck-space"  name="space"><option  value="">Not filed</option>{#each F.rng(dot?.Decks?.Spaces) as [k1, d1]}<option  value={S(d1?.ID)}>{d1?.Path}</option>{/each}</select>
      <div  class="row"><button  type="submit"  class="primary">Make a presentation</button></div>
    </form>
    <form  method="post"  action="/slides"  enctype="multipart/form-data"  class="card stack"  data-deck-import>
      <h2>Bring in a file</h2>
      <p  class="muted small">A PowerPoint (.pptx) or OpenDocument (.odp) file becomes a presentation, with its text, shapes, pictures and backgrounds.</p>
      <label  for="deck-file">File</label><input  id="deck-file"  name="file"  type="file"  accept=".pptx,.odp"  required>
      <label  for="deck-ititle">Name</label><input  id="deck-ititle"  name="title"  placeholder="The file's name">
      <label  for="deck-ispace">Folder</label>
      <select  id="deck-ispace"  name="space"><option  value="">Not filed</option>{#each F.rng(dot?.Decks?.Spaces) as [k2, d2]}<option  value={S(d2?.ID)}>{d2?.Path}</option>{/each}</select>
      <div  class="row"><button  type="submit"  class="primary">Import</button></div>
    </form>
  </div>
  <div  class="card">
    {#if F.t(dot?.Decks?.List)}
    <table  class="list"  data-deck-list>
      <thead><tr><th>Deck</th><th>Edited</th></tr></thead>
      <tbody>
      {#each F.rng(dot?.Decks?.List) as [k3, d3]}
        <tr><td><a  href={("/slides/" + S(d3?.ID))}>{F.t(d3?.Title) ? d3?.Title : "Untitled presentation"}</a></td><td  class="muted">{F.ago(d3?.UpdatedAt)}</td></tr>
      {/each}
      </tbody>
    </table>
    {:else}
    <p  class="muted">No presentations yet. Make one, or bring in a PowerPoint file. Several people can work on a deck at the same time, and folder access works the way it does for documents.</p>
    {/if}
  </div>
</section>
{/snippet}
{@render content(dot)}

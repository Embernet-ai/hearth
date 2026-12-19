<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="sheets">
  <div  class="row spread"><h1>Sheets</h1></div>
  {#if F.t(dot?.Sheets?.Error)}<p  class="notice">{dot?.Sheets?.Error}</p>{/if}
  <div  class="sheets-new">
    <form  method="post"  action="/sheets"  class="card stack"  data-sheet-new>
      <h2>New sheet</h2>
      <label  for="sheet-title">Name</label><input  id="sheet-title"  name="title"  placeholder="Untitled sheet">
      <label  for="sheet-space">Folder</label>
      <select  id="sheet-space"  name="space"><option  value="">Not filed</option>{#each F.rng(dot?.Sheets?.Spaces) as [k1, d1]}<option  value={S(d1?.ID)}>{d1?.Path}</option>{/each}</select>
      <div  class="row"><button  type="submit"  class="primary">Make a sheet</button></div>
    </form>
    <form  method="post"  action="/sheets"  enctype="multipart/form-data"  class="card stack"  data-sheet-import>
      <h2>Bring in a file</h2>
      <p  class="muted small">An Excel (.xlsx), OpenDocument (.ods) or CSV file becomes a sheet, with its formulas, fonts, fills and number formats.</p>
      <label  for="sheet-file">File</label><input  id="sheet-file"  name="file"  type="file"  accept=".xlsx,.xlsm,.ods,.csv,.tsv,.txt"  required>
      <label  for="sheet-ititle">Name</label><input  id="sheet-ititle"  name="title"  placeholder="The file's name">
      <label  for="sheet-ispace">Folder</label>
      <select  id="sheet-ispace"  name="space"><option  value="">Not filed</option>{#each F.rng(dot?.Sheets?.Spaces) as [k2, d2]}<option  value={S(d2?.ID)}>{d2?.Path}</option>{/each}</select>
      <div  class="row"><button  type="submit"  class="primary">Import</button></div>
    </form>
  </div>
  <div  class="card">
    {#if F.t(dot?.Sheets?.List)}
    <table  class="list"  data-sheet-list>
      <thead><tr><th>Sheet</th><th>Edited</th></tr></thead>
      <tbody>
      {#each F.rng(dot?.Sheets?.List) as [k3, d3]}
        <tr><td><a  href={("/sheets/" + S(d3?.ID))}>{F.t(d3?.Title) ? d3?.Title : "Untitled sheet"}</a></td><td  class="muted">{F.ago(d3?.UpdatedAt)}</td></tr>
      {/each}
      </tbody>
    </table>
    {:else}
    <p  class="muted">No sheets yet. Make one, or bring in an Excel or CSV file. Several people can type in a sheet at the same time, and folder access works the way it does for documents.</p>
    {/if}
  </div>
</section>
{/snippet}
{@render content(dot)}

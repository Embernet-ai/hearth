<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  import EditorBack from '../../components/EditorBack.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="sheet-page">
  <div  class="row spread sheet-head">
    <span  class="row editor-lead">
      <EditorBack id={S(dot?.Sheets?.Doc?.ID)} list="/files?kind=sheet" host=".sheet" noun="sheets" />
      {#if F.t(dot?.Sheets?.CanEdit)}
      <form  method="post"  action={"/sheets/" + S(dot?.Sheets?.Doc?.ID) + "/title"}  class="row"><input  name="title"  class="sheet-title"  value={S(dot?.Sheets?.Doc?.Title)}  aria-label="Name of the sheet"><button  type="submit"  class="ghost small">Rename</button></form>
      {:else}
      <h1>{dot?.Sheets?.Doc?.Title}</h1>
      {/if}
    </span>
    <span  class="row small">
      <a  class="chip"  href="/files?kind=sheet">All sheets</a>
      <a  class="chip"  href={("/sheets/" + S(dot?.Sheets?.Doc?.ID) + "/export/xlsx")}>Download Excel</a>
      <a  class="chip"  href={("/sheets/" + S(dot?.Sheets?.Doc?.ID) + "/export/csv")}>Download CSV</a>
      <a  class="chip"  href={("/sheets/" + S(dot?.Sheets?.Doc?.ID) + "/export/tsv")}>Download TSV</a>
      <a  class="chip"  href={("/sheets/" + S(dot?.Sheets?.Doc?.ID) + "/export/ods")}>Download OpenDocument</a>
      <a  class="chip"  href={("/sheets/" + S(dot?.Sheets?.Doc?.ID) + "/export/pdf")}>Download PDF</a>
      <a  class="chip"  href={("/sheets/" + S(dot?.Sheets?.Doc?.ID) + "/export/html")}>Download web page</a>
      <a  class="chip"  href={("/documents/" + S(dot?.Sheets?.Doc?.ID) + "/history")}>History</a>
      {#if F.t(dot?.Sheets?.CanEdit)}<form  method="post"  action={"/documents/" + S(dot?.Sheets?.Doc?.ID) + "/delete"}><button  type="submit"  class="ghost small">Archive</button></form>{/if}
    </span>
  </div>
  <div  class="sheet"  data-sheet={S(dot?.Sheets?.Doc?.ID)}  data-edit={F.t(dot?.Sheets?.CanEdit) ? "1" : "0"}  aria-label="Spreadsheet"></div>
</section>
{/snippet}
{@render content(dot)}

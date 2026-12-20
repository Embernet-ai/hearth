<script lang="ts">
  // @ts-nocheck
  // Files: every Document, Sheet and Slides deck in one list, with one New / import launcher that opens the right editor.
  import { F, S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const f: any = $derived(pg?.Files);
  const kinds = [
    { key: '', label: 'All' },
    { key: 'doc', label: 'Documents' },
    { key: 'sheet', label: 'Sheets' },
    { key: 'deck', label: 'Slides' },
    { key: 'pdf', label: 'PDFs' },
  ];
  let kind = $state('doc');
  const namePh = $derived(kind === 'sheet' ? 'Untitled sheet' : kind === 'deck' ? 'Untitled presentation' : 'Untitled document');
</script>

<section class="files">
  <div class="row spread"><h1>Files</h1></div>
  {#if f?.Error}<p class="notice">{f.Error}</p>{/if}

  <div class="files-new" data-files-launcher>
    <form method="post" action="/files/new" class="card stack" data-file-new>
      <h2>New</h2>
      <fieldset class="kindpick" aria-label="What to make">
        <label class="chip" class:on={kind === 'doc'}><input type="radio" name="kind" value="doc" bind:group={kind}> Documents</label>
        <label class="chip" class:on={kind === 'sheet'}><input type="radio" name="kind" value="sheet" bind:group={kind}> Sheets</label>
        <label class="chip" class:on={kind === 'deck'}><input type="radio" name="kind" value="deck" bind:group={kind}> Slides</label>
      </fieldset>
      <label for="file-title">Name</label><input id="file-title" name="title" placeholder={namePh}>
      <label for="file-space">Folder</label>
      <select id="file-space" name="space"><option value="">Not filed</option>{#each F.rng(f?.Spaces) as [k1, d1]}<option value={S(d1?.ID)}>{d1?.Path}</option>{/each}</select>
      <div class="row"><button type="submit" class="primary">Make it and open it</button></div>
    </form>
    <form method="post" action="/files/import" enctype="multipart/form-data" class="card stack" data-file-import>
      <h2>Import a file</h2>
      <p class="muted small">A PDF opens in the viewer, as it is. Word, OpenDocument, Rich Text, EPUB, web page, Markdown and text files open as a Document. Excel, OpenDocument and CSV files open as a Sheet. PowerPoint and OpenDocument presentations open as Slides.</p>
      <label for="file-file">File</label><input id="file-file" name="file" type="file" required
        accept=".docx,.odt,.rtf,.epub,.pdf,.html,.htm,.md,.markdown,.txt,.xlsx,.xlsm,.xls,.ods,.csv,.tsv,.pptx,.odp">
      <label for="file-ititle">Name</label><input id="file-ititle" name="title" placeholder="The file's name">
      <label for="file-ispace">Folder</label>
      <select id="file-ispace" name="space"><option value="">Not filed</option>{#each F.rng(f?.Spaces) as [k2, d2]}<option value={S(d2?.ID)}>{d2?.Path}</option>{/each}</select>
      <label class="check small"><input type="checkbox" name="convert" value="1"> A PDF becomes an editable Document (its text) instead of opening in the viewer</label>
      <div class="row"><button type="submit" class="primary">Import and open</button></div>
    </form>
  </div>

  <nav class="filters" aria-label="Kind of file">
    {#each kinds as k}<a class={'chip ' + ((f?.Filter ?? '') === k.key ? 'on' : '')} href={k.key ? '/files?kind=' + k.key : '/files'}>{k.label}</a>{/each}
    <a class="chip" href="/documents" title="Tasks and every other kind of item, together with the files">Everything</a>
  </nav>

  <div class="card">
    {#if F.t(f?.List)}
    <table class="list" data-file-list>
      <thead><tr><th>Name</th><th>Kind</th><th>Edited</th></tr></thead>
      <tbody>
        {#each F.rng(f?.List) as [k3, d3]}
        <tr data-file={S(d3?.ID)}><td><a href={d3?.Href}>{d3?.Title}</a></td><td><span class="tag">{d3?.KindLabel}</span></td><td class="muted">{F.ago(d3?.UpdatedAt)}</td></tr>
        {/each}
      </tbody>
    </table>
    {:else}
    <p class="muted">No files yet. Make one above, or bring in a Word, Excel or PowerPoint file. Several people can work in a file at the same time, and folder access works the way it does for every document.</p>
    {/if}
  </div>
</section>

<style>
  .files-new { display: grid; grid-template-columns: repeat(auto-fit, minmax(18rem, 1fr)); gap: 1rem; margin-bottom: 1rem; }
  .kindpick { display: flex; gap: 0.5rem; flex-wrap: wrap; border: 0; padding: 0; margin: 0; }
  .kindpick input { position: absolute; opacity: 0; pointer-events: none; }
  .kindpick label { cursor: pointer; }
</style>

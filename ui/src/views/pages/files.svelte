<script lang="ts">
  // @ts-nocheck
  // Files: everything in Documents, Sheets and Slides in one list, with one New / import launcher that opens the right editor.
  import { F, S } from '../../lib/gofuncs';
  import ContextMenu from '../../components/ContextMenu.svelte';
  import { ctxTrigger } from '../../lib/ctxmenu';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const f: any = $derived(pg?.Files);
  const kinds = [
    { key: '', label: 'All' },
    { key: 'doc', label: 'Documents' },
    { key: 'sheet', label: 'Sheets' },
    { key: 'deck', label: 'Slides' },
    { key: 'pdf', label: 'PDFs' },
    { key: 'image', label: 'Images' },
    { key: 'video', label: 'Video' },
    { key: 'page', label: 'Web pages' },
    { key: 'other', label: 'Other files' },
    { key: 'standin', label: 'Import stand-ins' },
  ];
  let kind = $state('doc');
  // This view's address with some of it changed: '' takes a parameter off.
  const keep = $derived.by(() => {
    const o: Record<string, string> = {};
    if (f?.Filter) o.kind = f.Filter;
    if (f?.Space) o.space = f.Space;
    if (f?.Inside) o.inside = '1';
    if (f?.All) o.all = '1';
    if (f?.Query) o.q = f.Query;
    if (f?.Sort && !(f.Sort === 'updated' && f.Desc)) { o.sort = f.Sort; o.dir = f.Desc ? 'desc' : 'asc'; }
    return o;
  });
  function url(over: Record<string, string>) {
    const o = { ...keep, ...(f?.Author ? { author: f.Author } : {}), ...over };
    const q = new URLSearchParams(Object.entries(o).filter(([, v]) => v));
    return '/files' + (q.size ? '?' + q : '');
  }
  const pages = $derived(Array.from({ length: f?.Pages ?? 1 }, (_, i) => i + 1));
  const cols = [
    { key: 'name', label: 'Name', cls: '' }, { key: 'author', label: 'Author', cls: '' }, { key: 'kind', label: 'Type', cls: '' },
    { key: 'folder', label: 'Folder', cls: '' }, { key: 'updated', label: 'Updated', cls: '' }, { key: 'size', label: 'Size', cls: 'num' },
  ];
  function sortUrl(key: string) {
    const same = f?.Sort === key;
    return url({ sort: key, dir: same ? (f?.Desc ? 'asc' : 'desc') : key === 'updated' || key === 'size' ? 'desc' : 'asc' });
  }
  const namePh = $derived(kind === 'sheet' ? 'Untitled sheet' : kind === 'deck' ? 'Untitled presentation' : 'Untitled document');

  // The right-click menu of a file (a long press on a phone): rename, move, share, version history, open as PDF. It asks the server what this
  // person may do with this file, and each change is the server's own check again, so what you are not offered is refused anyway.
  type FileInfo = { id: string; title: string; kind: string; href: string; history: string; pdf: string; rename: boolean; move: boolean; share: boolean; space: string; guests: { id: string; name: string; level: string; expires?: string }[]; people: { id: string; name: string }[]; spaces: { id: string; name: string }[] };
  let fmenu = $state<{ x: number; y: number; row: any } | null>(null);
  let finfo = $state<FileInfo | null>(null);
  let fnote = $state('');
  let fnoteTimer: any;
  let fbusy = $state(false);
  let newName = $state('');
  let sharePerson = $state('');
  let shareLevel = $state('view');
  let shareUntil = $state('');
  // What changed since the page was drawn, by file id, so the row shows it at once.
  let names = $state<Record<string, string>>({});
  let placed = $state<Record<string, { id: string; name: string }>>({});
  let gone = $state<Record<string, boolean>>({});
  const say = (t: string) => { fnote = t; clearTimeout(fnoteTimer); fnoteTimer = setTimeout(() => (fnote = ''), 6000); };
  const nameOf = (r: any) => names[S(r?.ID)] ?? r?.Title;
  const inFolder = (r: any) => placed[S(r?.ID)] ?? { id: r?.FolderID, name: r?.Folder };
  async function openFileMenu(pt: { x: number; y: number }, row: any) {
    fmenu = { x: pt.x, y: pt.y, row }; finfo = null; sharePerson = ''; shareUntil = ''; shareLevel = 'view'; newName = nameOf(row);
    if (row?.Attached) return;
    const id = S(row?.ID);
    try {
      const r = await fetch('/files/menu/' + id, { credentials: 'same-origin' });
      if (S(fmenu?.row?.ID) !== id) return;
      if (r.ok) finfo = await r.json();
      else { fmenu = null; say('You can no longer open that file.'); }
    } catch { if (S(fmenu?.row?.ID) === id) { fmenu = null; say('Could not reach the server.'); } }
  }
  const closeFileMenu = () => { fmenu = null; };
  const fileItems = $derived.by(() => {
    const row = fmenu?.row;
    if (!row) return [];
    if (row.Attached) return [
      { id: 'open', label: row.Raw ? 'Edit' : 'Open' },
      ...(row.Raw ? [{ id: 'download', label: 'Download the file' }] : []),
      ...(row.ParentHref ? [{ id: 'parent', label: 'Open what it is attached to', hint: row.ParentTitle || undefined }] : []),
    ];
    const i = finfo;
    return [
      { id: 'open', label: 'Open' },
      { id: 'rename', label: 'Rename', more: true, sep: true, disabled: !i?.rename },
      { id: 'move', label: 'Move to a folder', more: true, disabled: !i?.move },
      { id: 'share', label: 'Share', more: true, disabled: !i?.share, hint: i && !i.share ? 'Only its owner, a folder manager or an admin' : undefined },
      { id: 'history', label: 'Version history', sep: true, disabled: !i },
      ...(!i || i.pdf ? [{ id: 'pdf', label: row.Kind === 'pdf' ? 'Open in the PDF viewer' : 'Open as PDF', disabled: !i }] : []),
    ];
  });
  function pickFile(id: string) {
    const row = fmenu?.row; if (!row) return;
    if (id === 'open') location.href = row.Href;
    else if (id === 'parent') location.href = row.ParentHref;
    else if (id === 'download' && row.Raw) location.href = row.Raw;
    else if (id === 'history' && finfo) location.href = finfo.history;
    else if (id === 'pdf' && finfo?.pdf) { closeFileMenu(); window.open(finfo.pdf, '_blank', 'noopener'); }
  }
  async function act(path: string, body: Record<string, unknown>): Promise<any | null> {
    const row = fmenu?.row; if (!row || fbusy) return null;
    fbusy = true;
    try {
      const r = await fetch('/files/menu/' + S(row.ID) + '/' + path, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      const j = await r.json().catch(() => ({}));
      if (!r.ok) { say((j.error ?? 'That was refused') + '.'); return null; }
      return j;
    } catch { say('Could not reach the server.'); return null; }
    finally { fbusy = false; }
  }
  async function doRename() {
    const row = fmenu?.row; const t = newName.trim(); if (!row || !t) return;
    const j = await act('rename', { title: t });
    if (j) { names[S(row.ID)] = j.title; closeFileMenu(); say('Renamed'); }
  }
  async function doMove(sid: string, label: string) {
    const row = fmenu?.row; if (!row) return;
    const j = await act('move', { space: sid });
    if (!j) return;
    placed[S(row.ID)] = { id: sid, name: label };
    // A list of one folder (not everything inside it, not all files) no longer holds a file that left it.
    if (f?.Space && !f?.Inside && !f?.All && sid !== f.Space) gone[S(row.ID)] = true;
    closeFileMenu(); say(sid ? 'Moved to ' + label : 'Taken out of its folder');
  }
  async function doShare() {
    if (!sharePerson || !finfo) return;
    const j = await act('share', { person: sharePerson, level: shareLevel, expires: shareUntil });
    if (!j) return;
    const p = finfo.people.find((x) => x.id === sharePerson);
    finfo.guests = [...finfo.guests.filter((g) => g.id !== sharePerson), { id: sharePerson, name: p?.name ?? 'Someone', level: shareLevel, expires: shareUntil || undefined }];
    sharePerson = ''; shareUntil = ''; say('Shared');
  }
  async function doUnshare(pid: string) {
    if (!finfo) return;
    const j = await act('unshare', { person: pid });
    if (j) { finfo.guests = finfo.guests.filter((g) => g.id !== pid); say('Removed'); }
  }
  const levelLabel: Record<string, string> = { view: 'Viewer', comment: 'Commenter', edit: 'Editor' };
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
        <label class="chip" class:on={kind === 'sealed'} title="Locked on your device before it reaches Hearth. The server stores only scrambled text."><input type="radio" name="kind" value="sealed" bind:group={kind}> Encrypted document</label>
      </fieldset>
      {#if kind === 'sealed'}<p class="muted small" data-sealed-note>An encrypted document is locked on your device. Hearth search cannot read inside it, and the assistant, translate, email and server downloads are off for it. You name it inside the editor.</p>{:else}<label for="file-title">Name</label><input id="file-title" name="title" placeholder={namePh}>{/if}
      <label for="file-space">Folder</label>
      <select id="file-space" name="space"><option value="">Not filed</option>{#each F.rng(f?.Spaces) as [k1, d1]}<option value={S(d1?.ID)} selected={d1?.ID === f?.Space}>{d1?.Path}</option>{/each}</select>
      <div class="row"><button type="submit" class="primary">Make it and open it</button></div>
    </form>
    <form method="post" action="/files/import" enctype="multipart/form-data" class="card stack" data-file-import>
      <h2>Import a file</h2>
      <p class="muted small">A PDF opens in the viewer, as it is. Word, OpenDocument, Rich Text, EPUB, web page, Markdown and text files open in Documents. Excel, OpenDocument and CSV files open in Sheets. PowerPoint and OpenDocument presentations open in Slides.</p>
      <label for="file-file">File</label><input id="file-file" name="file" type="file" required
        accept=".docx,.odt,.rtf,.epub,.pdf,.html,.htm,.md,.markdown,.txt,.xlsx,.xlsm,.xls,.ods,.csv,.tsv,.pptx,.odp">
      <label for="file-ititle">Name</label><input id="file-ititle" name="title" placeholder="The file's name">
      <label for="file-ispace">Folder</label>
      <select id="file-ispace" name="space"><option value="">Not filed</option>{#each F.rng(f?.Spaces) as [k2, d2]}<option value={S(d2?.ID)} selected={d2?.ID === f?.Space}>{d2?.Path}</option>{/each}</select>
      <label class="check small"><input type="checkbox" name="convert" value="1"> A PDF becomes an editable file in Documents (its text) instead of opening in the viewer</label>
      <div class="row"><button type="submit" class="primary">Import and open</button></div>
    </form>
  </div>

  <!-- Where you are: the departments are the top level, folders are inside them. -->
  <nav class="dirpath" data-files-path aria-label="Where you are">
    {#if f?.All}<strong aria-current="page">All files</strong>
    {:else}
      {#if (f?.Crumbs ?? []).length}<a href={url({ space: '', inside: '' })}>Files</a>{:else}<strong aria-current="page">Files</strong>{/if}
      {#each f?.Crumbs ?? [] as c, i (c.ID)}
        <span class="sep" aria-hidden="true">/</span>
        {#if i === f.Crumbs.length - 1}<strong aria-current="page">{c.Name}</strong>{:else}<a href={url({ space: c.ID, inside: '' })}>{c.Name}</a>{/if}
      {/each}
    {/if}
    <span class="grow"></span>
    <a class="small" href="/templates" data-files-templates>Templates</a>
    {#if f?.All}<a class="small" href={url({ all: '' })}>Back to folders</a>{:else}
      {#if f?.Space}<a class="small" href={url({ inside: f?.Inside ? '' : '1' })} data-files-inside>{f?.Inside ? 'Only this folder' : 'Everything inside'}</a>{/if}
      <a class="small" href={url({ all: '1', space: '', inside: '' })} data-files-all>All files, one list</a>
    {/if}
  </nav>

  <nav class="filters" aria-label="Kind of file">
    {#each kinds as k}<a class={'chip ' + ((f?.Filter ?? '') === k.key ? 'on' : '')} href={url({ kind: k.key })}>{k.label}</a>{/each}
    <a class="chip" href="/documents" title="Tasks and every other kind of item, together with the files">Everything</a>
    <form method="get" class="authorfilter row" data-files-author>
      {#each Object.entries(keep) as [k, v]}<input type="hidden" name={k} value={v}>{/each}
      <label class="small" for="file-author">Author</label>
      <select id="file-author" name="author" onchange={(e) => e.currentTarget.form.submit()}>
        <option value="">Everyone</option>
        {#each f?.Authors ?? [] as a (a.ID)}<option value={a.ID} selected={f?.Author === a.ID}>{a.Name} ({a.Files})</option>{/each}
      </select>
      <noscript><button type="submit" class="ghost small">Apply</button></noscript>
    </form>
  </nav>

  <form method="get" class="filesearch row" data-files-search>
    {#each Object.entries(keep) as [k, v]}{#if k !== 'q'}<input type="hidden" name={k} value={v}>{/if}{/each}
    {#if f?.Author}<input type="hidden" name="author" value={f.Author}>{/if}
    <label class="small" for="file-q">Find</label>
    <input id="file-q" type="search" name="q" value={f?.Query ?? ''} placeholder="A file name, a task, a folder or an author">
    <button type="submit" class="ghost small">Search</button>
    <span class="muted small grow num" data-files-total>{f?.Total} file{f?.Total === 1 ? '' : 's'}</span>
  </form>

  <div class="card filelist">
    {#if (f?.Folders ?? []).length}
      <ul class="folderlist" data-folder-list>
        {#each f.Folders as d (d.ID)}
          <li data-folder={d.ID}>
            <a class="foldername" href={url({ space: d.ID, inside: '' })}><span class="dirglyph" aria-hidden="true"></span>{d.Name}</a>
            <span class="muted small">{d.Sub ? `${d.Sub} folder${d.Sub === 1 ? '' : 's'}` : ''}</span>
            <span class="muted small num">{d.Files} file{d.Files === 1 ? '' : 's'}</span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if F.t(f?.List)}
    <table class="list" data-file-list>
      <thead><tr>
        {#each cols as c}<th class={c.cls} aria-sort={f?.Sort === c.key ? (f?.Desc ? 'descending' : 'ascending') : 'none'}><a href={sortUrl(c.key)} data-sort={c.key}>{c.label}{#if f?.Sort === c.key}<span aria-hidden="true"> {f?.Desc ? '\u2193' : '\u2191'}</span>{/if}</a></th>{/each}
        {#if f?.CanMove}<th></th>{/if}
      </tr></thead>
      <tbody>
        {#each F.rng(f?.List) as [k3, d3]}
        {#if !gone[S(d3?.ID)]}
        <tr data-file={S(d3?.ID)} use:ctxTrigger={{ open: (pt) => openFileMenu(pt, d3) }}>
          <td class="namecell">
            {#if d3?.Thumb}<a class="thumb" href={d3?.Href} aria-hidden="true" tabindex="-1"><img src={d3?.Thumb} alt="" loading="lazy" width="36" height="36"></a>{/if}
            <span>
              <a href={d3?.Href} data-file-open={d3?.Preview}>{nameOf(d3)}</a>
              {#if d3?.Attached && d3?.ParentTitle}<span class="muted small attached" data-attached-to>attached to <a href={d3?.ParentHref}>{d3?.ParentTitle}</a></span>{/if}
            </span>
          </td>
          <td>{d3?.Author}</td>
          <td><span class="tag">{d3?.KindLabel}</span></td>
          <td class="muted">{#if inFolder(d3).id}<a href={url({ space: inFolder(d3).id, inside: '', all: '' })}>{inFolder(d3).name}</a>{:else}Not filed{/if}</td>
          <td class="muted">{F.ago(d3?.UpdatedAt)}</td>
          <td class="muted num">{d3?.SizeLabel}</td>
          {#if f?.CanMove}
            <td>
              {#if !d3?.Attached}<details class="rowedit"><summary class="ghost small">Move</summary>
                <form method="post" action={`/documents/${d3?.ID}/space`} class="row">
                  <input type="hidden" name="back" value={f?.Here}>
                  <select name="space" aria-label={`Move ${d3?.Title} to`}>
                    <option value="">Not filed</option>
                    {#each F.rng(f?.Spaces) as [k4, d4]}<option value={S(d4?.ID)} selected={d4?.ID === d3?.FolderID}>{d4?.Path}</option>{/each}
                  </select>
                  <button type="submit" class="ghost small">Move</button>
                </form>
              </details>{/if}
            </td>
          {/if}
        </tr>
        {/if}
        {/each}
      </tbody>
    </table>
    {#if (f?.Pages ?? 1) > 1}
    <nav class="pager row small" data-files-pager aria-label="Pages">
      {#if f.Page > 1}<a href={url({ page: String(f.Page - 1) })}>Previous</a>{/if}
      <span class="muted">Page {f.Page} of {f.Pages}</span>
      {#if f.Page < f.Pages}<a href={url({ page: String(f.Page + 1) })}>Next</a>{/if}
    </nav>
    {/if}
    {:else if !(f?.Folders ?? []).length}
    <p class="muted">No files here yet. Make one above, or bring in a Word, Excel, PowerPoint or PDF file. Several people can work in a file at the same time, and folder access works the way it does for every document.</p>
    {/if}
  </div>

  <ContextMenu at={fmenu ? { x: fmenu.x, y: fmenu.y } : null} label="File" title={fmenu ? nameOf(fmenu.row) : ''} items={fileItems} onpick={pickFile} onclose={closeFileMenu}>
    {#snippet panel(view)}
      {#if !finfo}<p class="muted small">Loading&hellip;</p>
      {:else if view === 'rename'}
        <form class="ctxform" onsubmit={(e) => { e.preventDefault(); doRename(); }}>
          <input aria-label="New name" bind:value={newName} maxlength="300" required>
          <button type="submit" class="primary" disabled={fbusy || !newName.trim()}>Rename</button>
        </form>
      {:else if view === 'move'}
        {#each finfo.spaces as sp (sp.id)}
          <button type="button" role="menuitem" class="hc-ctxrow" disabled={fbusy} onclick={() => doMove(sp.id, sp.name)}><span class="ctxck">{finfo.space === sp.id ? '\u2713' : ''}</span>{sp.name}</button>
        {/each}
        <button type="button" role="menuitem" class="hc-ctxrow" disabled={fbusy} onclick={() => doMove('', 'Not filed')}><span class="ctxck">{finfo.space === '' ? '\u2713' : ''}</span>Not filed</button>
      {:else if view === 'share'}
        {#if finfo.guests.length}
          <p class="muted small">Shared with</p>
          {#each finfo.guests as g (g.id)}
            <div class="hc-ctxrow guest"><span>{g.name} <span class="muted small">{levelLabel[g.level] ?? g.level}{g.expires ? ' until ' + g.expires : ''}</span></span><button type="button" class="ghost small" aria-label={'Stop sharing with ' + g.name} disabled={fbusy} onclick={() => doUnshare(g.id)}>&times;</button></div>
          {/each}
        {:else}<p class="muted small">Only the people who work on it can open it.</p>{/if}
        <form class="ctxform" onsubmit={(e) => { e.preventDefault(); doShare(); }}>
          <select aria-label="Person" bind:value={sharePerson} required><option value="">Add someone&hellip;</option>{#each finfo.people as p (p.id)}<option value={p.id}>{p.name}</option>{/each}</select>
          <select aria-label="As" bind:value={shareLevel}><option value="view">Viewer (read only)</option><option value="comment">Commenter</option><option value="edit">Editor</option></select>
          <label class="muted small">Until (optional)<input type="date" bind:value={shareUntil} aria-label="Last day"></label>
          <button type="submit" class="primary" disabled={fbusy || !sharePerson}>Share</button>
        </form>
      {/if}
    {/snippet}
  </ContextMenu>
  {#if fnote}<p class="ctxnote" role="status">{fnote}</p>{/if}
</section>

<style>
  .guest { justify-content: space-between !important; cursor: default !important; }
  .ctxform { display: flex; flex-direction: column; gap: 6px; }
  .files-new { display: grid; grid-template-columns: repeat(auto-fit, minmax(18rem, 1fr)); gap: 1rem; margin-bottom: 1rem; }
  .kindpick { display: flex; gap: 0.5rem; flex-wrap: wrap; border: 0; padding: 0; margin: 0; }
  .kindpick input { position: absolute; opacity: 0; pointer-events: none; }
  .kindpick label { cursor: pointer; }
  .dirpath { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--s-1) var(--s-2); margin: 0 0 var(--s-2); font-size: var(--t-sm); }
  .dirpath .sep { color: var(--muted); }
  .grow { flex: 1 1 0; }
  .authorfilter { margin-left: auto; align-items: center; gap: var(--s-2); }
  .folderlist { list-style: none; margin: 0 0 var(--s-2); padding: 0; border-top: 1px solid var(--line); }
  .folderlist li { display: flex; align-items: baseline; gap: var(--s-3); padding: var(--s-1); border-bottom: 1px solid var(--line); }
  .foldername { display: flex; align-items: center; gap: var(--s-2); font-weight: 600; flex: 0 1 16rem; min-width: 0; text-decoration: none; color: var(--fg); }
  .folderlist .num { margin-left: auto; }
  .dirglyph { flex: none; width: 1.1rem; height: 0.85rem; border: 1.5px solid currentColor; border-radius: 2px 2px 3px 3px; position: relative; opacity: 0.7; }
  .dirglyph::before { content: ''; position: absolute; left: -1.5px; top: -4px; width: 0.55rem; height: 3px; border: 1.5px solid currentColor; border-bottom: 0; border-radius: 2px 2px 0 0; }
  .filesearch { align-items: center; gap: var(--s-2); margin: 0 0 var(--s-2); flex-wrap: wrap; }
  .filesearch input[type='search'] { flex: 1 1 14rem; min-width: 0; }
  .namecell { display: flex; align-items: center; gap: var(--s-2); min-width: 0; }
  .namecell .attached { display: block; }
  .thumb { flex: none; width: 36px; height: 36px; border-radius: 4px; overflow: hidden; background: var(--line); }
  .thumb img { width: 36px; height: 36px; object-fit: cover; display: block; }
  .pager { justify-content: center; gap: var(--s-3); padding: var(--s-2); }
  th a { color: inherit; text-decoration: none; }
  th.num, td.num { text-align: right; font-variant-numeric: tabular-nums; }
  .filelist :global(button), .authorfilter select { border-radius: 4px; }
</style>

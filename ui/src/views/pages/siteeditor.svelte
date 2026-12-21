<script lang="ts">
  // @ts-nocheck
  // The site builder: pages and news down the side, blocks in the middle, each block edited where it stands, and a panel for the site's settings, who has it
  // and each page's history. Edits go live as they are saved, unless the site asks for approval; a draft is kept apart until it is published.
  import { onMount } from 'svelte';
  import SiteBlocks from '../../components/SiteBlocks.svelte';
  import { stamp } from '../../lib/companytime';
  let { pg }: { pg: any; onEnv?: any } = $props();
  // the site is the last part of the address, /sites/edit/<id>
  const sid = decodeURIComponent((typeof location !== 'undefined' ? location.pathname : (pg?.Path ?? '')).split('/').filter(Boolean).pop() ?? '');
  const q = (k: string) => (typeof location !== 'undefined' ? new URLSearchParams(location.search).get(k) : null);
  let site = $state<any>(pg?.SiteSeed ?? null);
  let cur = $state<string>(q('page') || 'home');
  let blocks = $state<any[]>(structuredClone(pg?.SiteSeed?.pages?.[0]?.blocks ?? []));
  let title = $state(pg?.SiteSeed?.pages?.[0]?.title ?? '');
  let summary = $state('');
  let thumb = $state('');
  let promoted = $state(false);
  let announce = $state(false);
  let pageObj = $state<any>(null);
  let err = $state('');
  let note = $state('');
  const keep = (k: string, d: boolean) => { try { const v = localStorage.getItem('sb.' + k); return v === null ? d : v === '1'; } catch { return d; } };
  let pagesOpen = $state(keep('pages', true));
  let setOpen = $state(keep('set', true));
  let panel = $state<'settings' | 'share' | 'history'>(q('panel') === 'share' ? 'share' : 'settings');
  let preview = $state(false);
  let dirty = $state(false);
  let refs = $state<{ folders: any[]; views: any[] }>({ folders: [], views: [] });
  let templates = $state<any[]>([]);
  let hubs = $state<any[]>([]);
  let members = $state<any>(null);
  let versions = $state<any[]>([]);
  let viewing = $state<any>(null);
  let newKind = $state('page');
  let newTemplate = $state('');
  const flip = (k: string, v: boolean) => { try { localStorage.setItem('sb.' + k, v ? '1' : '0'); } catch {} };
  onMount(() => { if (window.innerWidth <= 900) { pagesOpen = false; setOpen = false; } });
  $effect(() => { JSON.stringify(blocks); title; summary; thumb; promoted; dirty = true; });
  const TYPES = [['heading', 'Heading'], ['text', 'Text'], ['richtext', 'Rich text'], ['image', 'Picture'], ['button', 'Button'], ['columns', 'Columns'], ['video', 'Video'], ['divider', 'Divider'], ['spacer', 'Spacer'],
    ['hero', 'Hero'], ['callout', 'Call to action'], ['quicklinks', 'Quick links'], ['news', 'News'], ['library', 'Document library'], ['list', 'List'], ['events', 'Events'], ['people', 'People'],
    ['recent', 'Recent documents'], ['gallery', 'Image gallery'], ['countdown', 'Countdown']];
  const label = (t: string) => TYPES.find((x) => x[0] === t)?.[1] ?? t;
  const level = $derived(site?.level);
  const owner = $derived(level === 'admin');
  const curPage = $derived(site?.pages?.find((p: any) => p.slug === cur));

  async function call(url: string, body?: any) {
    const res = await fetch(url, { method: body ? 'POST' : 'GET', credentials: 'same-origin', headers: { Accept: 'application/json', ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'That did not work.'; throw new Error(err); }
    err = '';
    return j;
  }
  let kc = 0;
  const keyed = (arr: any[]) => { for (const b of arr) { b._k = b._k ?? 'k' + kc++; for (const c of b.cols ?? []) keyed(c); } return arr; };
  function open(slug: string) {
    cur = slug;
    const p = site.pages.find((x: any) => x.slug === slug);
    pageObj = p;
    const src = p.draft ?? p;
    blocks = keyed(structuredClone($state.snapshot(src.blocks || [])));
    title = src.title; summary = src.summary ?? p.summary ?? ''; thumb = p.thumb ?? ''; promoted = !!p.promoted; announce = false;
    viewing = null;
  }
  async function load() {
    site = await call('/sites/api/' + sid);
    open(site.pages.find((p: any) => p.slug === cur) ? cur : 'home');
    setTimeout(() => (dirty = false), 0);
  }
  const goPage = (slug: string) => { if (dirty && !confirm('This page has changes that are not saved. Leave them?')) return; open(slug); setTimeout(() => (dirty = false), 0); if (panel === 'history') history_(); };
  onMount(async () => {
    if (!site) await load(); else open(site.pages.find((p: any) => p.slug === cur) ? cur : 'home');
    call('/sites/api/refs').then((j) => (refs = j)).catch(() => {});
    call('/sites/api').then((j) => { templates = j.templates || []; hubs = (j.sites || []).filter((s: any) => s.hub && s.id !== sid); }).catch(() => {});
    if (panel === 'share') loadMembers();
  });

  const fresh = (t: string) => ({ heading: { type: 'heading', text: 'A heading', level: 2 }, text: { type: 'text', text: 'Some words' }, richtext: { type: 'richtext', text: 'Write here. **Bold**, *italic*, lists and links work.' },
    image: { type: 'image', file: '', alt: '' }, button: { type: 'button', label: 'Read more', url: '' }, columns: { type: 'columns', cols: [[{ type: 'text', text: 'Left' }], [{ type: 'text', text: 'Right' }]] },
    video: { type: 'video', url: '' }, divider: { type: 'divider' }, spacer: { type: 'spacer', size: 2 }, hero: { type: 'hero', title: 'A headline', text: '', file: '', label: '', url: '' },
    callout: { type: 'callout', title: 'Heads up', text: 'The one thing to know.', label: '', url: '', tone: '' }, quicklinks: { type: 'quicklinks', title: 'Quick links', links: [{ label: 'Files', url: '/files' }] },
    news: { type: 'news', title: 'News', scope: 'site', limit: 5 }, library: { type: 'library', title: 'Documents', ref: site?.space_id ?? '', limit: 8 }, list: { type: 'list', title: 'Tasks', ref: site?.space_id ?? '', kind: 'task', limit: 8 },
    events: { type: 'events', title: 'Events', limit: 5 }, people: { type: 'people', title: 'People', limit: 12 }, recent: { type: 'recent', title: 'Recent documents', ref: site?.space_id ?? '', limit: 6 },
    gallery: { type: 'gallery', title: 'Gallery', files: [] }, countdown: { type: 'countdown', title: 'Starts in', until: new Date(Date.now() + 12096e5).toISOString().slice(0, 10) + 'T09:00' } }[t]);
  const add = (arr: any[], t: string) => arr.push(keyed([fresh(t)])[0]);
  const move = (arr: any[], i: number, d: number) => { const j = i + d; if (j < 0 || j >= arr.length) return; [arr[i], arr[j]] = [arr[j], arr[i]]; };
  const clean = (arr: any[]) => arr.map((b: any) => { const { _k, html, ...r } = b; if (r.cols) r.cols = r.cols.map(clean); return r; });
  const body = (extra: any = {}) => ({ title, blocks: clean($state.snapshot(blocks)), kind: curPage?.kind, summary, thumb, ...(owner ? { promoted } : {}), ...extra });

  const shown = (p: any) => { pageObj = p; site.pages = site.pages.map((x: any) => (x.slug === p.slug ? p : x)); };
  async function save(extra: any = {}, msg = 'Saved.') {
    const p = await call('/sites/api/' + sid + '/page/' + cur, body(extra));
    note = p.status === 'pending' || p.draft?.submitted ? 'Sent for approval.' : p.draft ? 'Draft saved.' : msg;
    setTimeout(() => (note = ''), 3500);
    await load(); dirty = false; return p;
  }
  const savePage = () => save({});
  const saveDraft = () => save({ draft: true }, 'Draft saved.');
  async function doAct(what: string, extra: any = {}) {
    if (dirty) await save({ draft: true });
    const j = await call('/sites/api/' + sid + '/page/' + cur + '/do', { do: what, ...extra });
    note = { publish: site.require_approval && !owner ? 'Sent for approval.' : 'Published.', approve: 'Approved and published.', reject: 'Sent back.', discard: 'Draft dropped.' }[what] || 'Done.';
    setTimeout(() => (note = ''), 3500);
    await load();
    if (j.gone) { cur = 'home'; open('home'); }
    dirty = false;
  }
  async function addPage() {
    const name = prompt(newKind === 'news' ? 'Headline of the news post' : 'Name of the new page');
    if (!name) return;
    let slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 38) || 'page';
    if (site.pages.some((p: any) => p.slug === slug)) slug += '-' + Math.random().toString(36).slice(2, 5);
    await call('/sites/api/' + sid + '/page/' + slug, { title: name, template: newTemplate || (newKind === 'news' ? 'news-post' : 'blank'), kind: newKind, status: newKind === 'news' ? 'draft' : '' });
    cur = slug; await load();
  }
  async function dropPage() { if (cur === 'home' || !confirm('Take this page off the site?')) return; await call('/sites/api/' + sid + '/page/' + cur, { archive: true }); cur = 'home'; await load(); }
  async function setSite(patch: any) { site = { ...site, ...(await call('/sites/api/' + sid, patch)) }; note = 'Saved.'; setTimeout(() => (note = ''), 2500); }
  async function upload(b: any, ev: Event, field = 'file') {
    const f = (ev.target as HTMLInputElement).files?.[0];
    if (!f) return null;
    const res = await fetch('/sites/api/' + sid + '/image', { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json' }, body: f });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'The picture was not kept.'; return null; }
    if (b) { b[field] = j.file; if (field === 'file' && b.type === 'image' && !b.alt) b.alt = f.name.replace(/\.[^.]+$/, ''); }
    return j.file;
  }
  async function addGallery(b: any, ev: Event) { const id = await upload(null, ev); if (id) b.files.push(id); }
  async function setLogo(ev: Event) { const id = await upload(null, ev); if (id) await setSite({ logo: id }); }
  async function saveTemplate() {
    const name = prompt('Name of the template');
    if (!name) return;
    await call('/sites/api/tools/templates', { name, kind: curPage?.kind ?? 'page', blocks: clean($state.snapshot(blocks)) });
    templates = (await call('/sites/api')).templates; note = 'Template saved.'; setTimeout(() => (note = ''), 3000);
  }
  async function fillHTML(arr: any[]) { for (const b of arr) { if (b.type === 'richtext') b.html = (await call('/sites/api/tools/render', { text: b.text })).html; for (const c of b.cols ?? []) await fillHTML(c); } }
  async function togglePreview() { if (!preview) await fillHTML(blocks); preview = !preview; }
  async function loadMembers() { members = await call('/sites/api/' + sid + '/members'); }
  async function setMember(subject: string, lvl: string) { const j = await call('/sites/api/' + sid + '/members', { subject, level: lvl }); members = { ...members, members: j.members }; }
  let addWho = $state('');
  let addLevel = $state('view');
  async function history_() { versions = (await call('/sites/api/' + sid + '/page/' + cur + '/versions')).versions; }
  async function see(n: number) { viewing = await call('/sites/api/' + sid + '/page/' + cur + '/versions/' + n); }
  async function restore(n: number) { if (!confirm('Bring version ' + n + ' back as the newest?')) return; await call('/sites/api/' + sid + '/page/' + cur + '/restore', { version: n }); await load(); await history_(); }
  function tab(t: 'settings' | 'share' | 'history') { panel = t; setOpen = true; if (t === 'share' && !members) loadMembers(); if (t === 'history') history_(); }
  const mine = (b: any) => ['heading', 'text', 'richtext', 'image', 'button', 'video'].includes(b.type);
  // a rich text box gets the Hearth editor once it is on the page
  const rich = (node: HTMLElement) => { queueMicrotask(() => node.dispatchEvent(new CustomEvent('hearth:load', { bubbles: true, detail: { elt: node } }))); };
  const WEBP = ['news', 'library', 'list', 'events', 'people', 'recent'];
  const moveLink = (arr: any[], i: number, d: number) => move(arr, i, d);
  let navDraft = $state<any[] | null>(null);
  const navNow = $derived(navDraft ?? site?.nav ?? []);
  async function saveNav() { await setSite({ nav: $state.snapshot(navDraft) }); navDraft = null; }
  const waiting = $derived((site?.pages ?? []).filter((p: any) => p.draft?.submitted));
</script>

{#snippet links(arr)}
  {#each arr as l, i}
    <div class="row sb-link"><input type="text" bind:value={l.label} placeholder="Label" aria-label="Label"><input type="text" bind:value={l.url} placeholder="Page name, web address or /place" aria-label="Address">
      <button type="button" class="ghost small" aria-label="Up" onclick={() => moveLink(arr, i, -1)}>Up</button><button type="button" class="ghost small" aria-label="Down" onclick={() => moveLink(arr, i, 1)}>Down</button><button type="button" class="ghost small" onclick={() => arr.splice(i, 1)}>Remove</button></div>
  {/each}
{/snippet}

{#snippet edit(b, arr, i)}
  <div class="sb-block card" data-block={b.type}>
    <div class="row spread"><b>{label(b.type)}</b>
      <span class="row"><button type="button" class="ghost small" aria-label="Move up" onclick={() => move(arr, i, -1)}>Up</button><button type="button" class="ghost small" aria-label="Move down" onclick={() => move(arr, i, 1)}>Down</button><button type="button" class="ghost small" onclick={() => arr.splice(i, 1)}>Remove</button></span></div>
    {#if b.type === 'heading'}
      <input type="text" bind:value={b.text} maxlength="200" aria-label="Heading">
      <label class="small">Size <select bind:value={b.level}><option value={1}>Large</option><option value={2}>Medium</option><option value={3}>Small</option></select></label>
    {:else if b.type === 'text'}
      <textarea rows="4" bind:value={b.text} aria-label="Text"></textarea>
    {:else if b.type === 'richtext'}
      <textarea rows="6" bind:value={b.text} aria-label="Rich text" data-rich use:rich></textarea>
    {:else if b.type === 'image'}
      {#if b.file}<img src={'/sites/api/' + sid + '/img/' + b.file} alt={b.alt} style="max-width:12rem">{/if}
      <input type="file" accept="image/*" onchange={(e) => upload(b, e)} aria-label="Choose a picture">
      <input type="text" bind:value={b.alt} placeholder="Describe the picture" maxlength="300" aria-label="Describe the picture">
    {:else if b.type === 'button'}
      <input type="text" bind:value={b.label} placeholder="Button words" maxlength="80" aria-label="Button words">
      <input type="text" bind:value={b.url} placeholder="https://... or mailto: or the name of a page or /place" aria-label="Where it goes">
    {:else if b.type === 'video'}
      <input type="text" bind:value={b.url} placeholder="A YouTube address" aria-label="YouTube address">
    {:else if b.type === 'spacer'}
      <label class="small">Height <input type="number" min="1" max="12" bind:value={b.size}> rem</label>
    {:else if b.type === 'hero'}
      <input type="text" bind:value={b.title} placeholder="Headline" maxlength="200" aria-label="Headline"><input type="text" bind:value={b.text} placeholder="A line under it" maxlength="600" aria-label="Subtitle">
      {#if b.file}<img src={'/sites/api/' + sid + '/img/' + b.file} alt="" style="max-width:12rem">{/if}<input type="file" accept="image/*" onchange={(e) => upload(b, e)} aria-label="Background picture">
      <input type="text" bind:value={b.label} placeholder="Button words" maxlength="80" aria-label="Button words"><input type="text" bind:value={b.url} placeholder="Where the button goes" aria-label="Where it goes">
    {:else if b.type === 'callout'}
      <input type="text" bind:value={b.title} placeholder="Title" maxlength="200" aria-label="Title"><textarea rows="2" bind:value={b.text} aria-label="Text"></textarea>
      <input type="text" bind:value={b.label} placeholder="Button words" maxlength="80" aria-label="Button words"><input type="text" bind:value={b.url} placeholder="Where it goes" aria-label="Where it goes">
      <label class="small">Tone <select bind:value={b.tone}><option value="">Info</option><option value="good">Good news</option><option value="warn">Warning</option></select></label>
    {:else if b.type === 'quicklinks'}
      <input type="text" bind:value={b.title} placeholder="Title" maxlength="120" aria-label="Title">{@render links(b.links)}
      <button type="button" class="ghost small" onclick={() => b.links.push({ label: '', url: '' })}>Add a link</button>
    {:else if b.type === 'gallery'}
      <input type="text" bind:value={b.title} placeholder="Title" maxlength="120" aria-label="Title">
      <div class="row wrap">{#each b.files as f, k}<span class="sb-th"><img src={'/sites/api/' + sid + '/img/' + f} alt=""><button type="button" class="ghost small" onclick={() => b.files.splice(k, 1)}>Remove</button></span>{/each}</div>
      <input type="file" accept="image/*" onchange={(e) => addGallery(b, e)} aria-label="Add a picture">
    {:else if b.type === 'countdown'}
      <input type="text" bind:value={b.title} placeholder="Title" maxlength="120" aria-label="Title"><label class="small">Until <input type="datetime-local" bind:value={b.until}></label>
    {:else if WEBP.includes(b.type)}
      <input type="text" bind:value={b.title} placeholder="Title" maxlength="120" aria-label="Title">
      <div class="row wrap">
        <label class="small">Show <input type="number" min="1" max="25" bind:value={b.limit}></label>
        {#if b.type === 'news'}<label class="small">From <select bind:value={b.scope}><option value="site">This site</option><option value="hub">This site's hub</option><option value="org">Every site I can read</option></select></label>{/if}
        {#if b.type === 'library' || b.type === 'recent'}<label class="small">Folder <select bind:value={b.ref}><option value="">{site.space_id ? 'This department' : 'Everything I can open'}</option>{#each refs.folders as f}<option value={f.id}>{f.name}</option>{/each}</select></label>{/if}
        {#if b.type === 'list'}
          <label class="small">Shows <select bind:value={b.ref}><option value="">{site.space_id ? 'This department' : 'Everything I can open'}</option>
            <optgroup label="A saved view">{#each refs.views as v}<option value={v.id}>{v.name}</option>{/each}</optgroup><optgroup label="A folder">{#each refs.folders as f}<option value={f.id}>{f.name}</option>{/each}</optgroup></select></label>
          <label class="small">Of <select bind:value={b.kind}><option value="task">Tasks</option><option value="doc">Documents</option><option value="wiki">Wiki pages</option><option value="">Everything</option></select></label>
        {/if}
      </div>
    {:else if b.type === 'columns'}
      <div class="sb-cols">{#each b.cols as col, c}
        <div class="sb-col">{#each col as inner, k (inner._k)}{@render edit(inner, col, k)}{/each}
          <select aria-label="Add to this column" onchange={(e) => { const t = e.currentTarget.value; if (t) add(col, t); e.currentTarget.value = ''; }}>
            <option value="">Add to column {c + 1}</option>{#each TYPES.filter((t) => t[0] !== 'columns') as t}<option value={t[0]}>{t[1]}</option>{/each}</select></div>
      {/each}</div>
    {/if}
    {#if mine(b)}<label class="small"><input type="checkbox" checked={b.align === 'center'} onchange={(e) => (b.align = e.currentTarget.checked ? 'center' : '')}> Centered</label>{/if}
  </div>
{/snippet}

<section data-site-editor class="sb">
  {#if site}
    <header class="sb-bar">
      <a class="chip" href="/sites">All sites</a>
      <a class="chip" href={'/sites/' + sid + (cur !== 'home' ? '?page=' + cur : '')}>Read it</a>
      <h1>{site.title}</h1>
      <span class={'sb-state ' + (site.published ? 'live' : 'draft')} data-site-state>{site.published ? 'Published at /s/' + site.slug : 'Draft, not published'}</span>
      <span class="grow"></span>
      {#if note}<span class="muted" role="status">{note}</span>{:else if dirty}<span class="muted small" data-site-dirty>Unsaved changes</span>{/if}
      <span class="row">
        <button type="button" class="ghost" aria-pressed={preview} data-site-preview onclick={togglePreview}>{preview ? 'Back to editing' : 'Preview'}</button>
        {#if site.published}<a class="chip" href={'/s/' + site.slug} target="_blank" rel="noopener">View the site</a>{/if}
        <button type="button" class="ghost" onclick={saveDraft} data-page-draft>Save draft</button>
        <button type="button" onclick={savePage} data-site-save>Save this page</button>
        {#if owner}<button type="button" class={site.published ? 'ghost' : ''} onclick={() => setSite({ published: !site.published })} data-site-publish>{site.published ? 'Unpublish' : 'Publish'}</button>{/if}
      </span>
    </header>
    {#if err}<p class="muted" role="alert">{err}</p>{/if}
    <div class="sb-layout" class:nopages={!pagesOpen} class:noset={!setOpen}>
      <aside class="sb-side" data-sb-pages hidden={!pagesOpen}>
        <div class="row spread"><h2>Pages</h2><button type="button" class="ghost small" aria-label="Fold the page list" onclick={() => { pagesOpen = false; flip('pages', false); }}>&lsaquo;</button></div>
        <ul>{#each site.pages.filter((p) => p.kind !== 'news') as p}<li><button type="button" class="ghost" class:on={p.slug === cur} onclick={() => goPage(p.slug)}>{p.title}{#if p.status !== 'published'} <span class="chip small">{p.status === 'pending' ? 'Waiting' : 'Draft'}</span>{:else if p.draft} <span class="chip small">{p.draft.submitted ? 'Waiting' : 'Unpublished edits'}</span>{/if}</button></li>{/each}</ul>
        {#if site.pages.some((p) => p.kind === 'news')}<h3>News posts</h3>
          <ul>{#each site.pages.filter((p) => p.kind === 'news') as p}<li><button type="button" class="ghost" class:on={p.slug === cur} onclick={() => goPage(p.slug)}>{p.title}{#if p.status !== 'published'} <span class="chip small">{p.status === 'pending' ? 'Waiting' : 'Draft'}</span>{:else if p.draft} <span class="chip small">{p.draft.submitted ? 'Waiting' : 'Edits'}</span>{/if}</button></li>{/each}</ul>{/if}
        <div class="stack">
          <label class="small">New <select bind:value={newKind}><option value="page">Page</option><option value="news">News post</option></select></label>
          <label class="small">Start from <select bind:value={newTemplate}><option value="">{newKind === 'news' ? 'News post' : 'Blank'}</option>{#each templates.filter((t) => t.kind === newKind) as t}<option value={t.id}>{t.name}</option>{/each}</select></label>
          <button type="button" class="ghost small" onclick={addPage} data-site-addpage>Add a page</button>
        </div>
        {#if waiting.length && owner}<p class="chip" data-site-waiting>{waiting.length} waiting for approval</p>{/if}
      </aside>
      <div class="sb-main">
        <div class="sb-tools row">
          {#if !pagesOpen}<button type="button" class="ghost small" data-sb-pages-open onclick={() => { pagesOpen = true; flip('pages', true); }}>Pages</button>{/if}
          <span class="grow"></span>
          {#if !setOpen}<button type="button" class="ghost small" data-sb-set-open onclick={() => { setOpen = true; flip('set', true); }}>Settings</button>{/if}
        </div>
        {#if curPage && (curPage.status !== 'published' || curPage.draft)}
          <p class="card sb-flag" data-page-state>
            {#if curPage.draft?.submitted || curPage.status === 'pending'}<b>Waiting for approval.</b> {#if owner}<button type="button" class="small" onclick={() => doAct('approve')} data-page-approve>Approve and publish</button> <button type="button" class="ghost small" onclick={() => { const n = prompt('Why is it sent back?') ?? ''; doAct('reject', { note: n }); }}>Send back</button>{/if}
            {:else}<b>{curPage.status === 'draft' ? 'A draft.' : 'Unpublished edits.'}</b> Readers see {curPage.status === 'draft' ? 'nothing' : 'the last published version'} until it is published.
              <button type="button" class="small" onclick={() => doAct('publish', { announce })} data-page-publish>{site.require_approval && !owner ? 'Submit for approval' : 'Publish this page'}</button>{/if}
            <button type="button" class="ghost small" onclick={() => confirm('Drop this draft?') && doAct('discard')}>Drop the draft</button>
            {#if curPage.draft?.note}<span class="muted small">Note: {curPage.draft.note}</span>{/if}
          </p>
        {/if}
        {#if preview}
          {#key JSON.stringify(blocks)}<article class="sb-preview" data-site-previewing><SiteBlocks blocks={clean($state.snapshot(blocks))} {sid} {site} /></article>{/key}
        {:else if viewing}
          <div class="card"><div class="row spread"><b>Version {viewing.version} by {viewing.author || 'unknown'}, {stamp(viewing.created_at)}</b><span class="row"><button type="button" class="small" onclick={() => restore(viewing.version)}>Restore this version</button><button type="button" class="ghost small" onclick={() => (viewing = null)}>Close</button></span></div>
            <h2>{viewing.title}</h2><SiteBlocks blocks={viewing.blocks} {sid} {site} /></div>
        {:else}
          <label>Page name <input type="text" bind:value={title} maxlength="120"></label>
          {#if curPage?.kind === 'news'}
            <div class="card sb-news">
              <label>Summary <textarea rows="2" bind:value={summary} maxlength="400" aria-label="Summary"></textarea></label>
              <div class="row wrap">{#if thumb}<img src={'/sites/api/' + sid + '/img/' + thumb} alt="" style="max-width:9rem">{/if}<label class="small">Picture for the news list <input type="file" accept="image/*" onchange={async (e) => { const f = await upload(null, e); if (f) thumb = f; }}></label>
                {#if owner}<label class="small"><input type="checkbox" bind:checked={promoted}> Promoted: show it first</label>{/if}
                <label class="small"><input type="checkbox" bind:checked={announce}> Tell Announcements when it is published</label></div>
            </div>
          {/if}
          {#each blocks as b, i (b._k)}{@render edit(b, blocks, i)}{/each}
          <div class="row">
            <select aria-label="Add a block" onchange={(e) => { const t = e.currentTarget.value; if (t) add(blocks, t); e.currentTarget.value = ''; }} data-add-block>
              <option value="">Add a block</option>
              <optgroup label="Content">{#each TYPES.slice(0, 9) as t}<option value={t[0]}>{t[1]}</option>{/each}</optgroup>
              <optgroup label="Web parts">{#each TYPES.slice(9) as t}<option value={t[0]}>{t[1]}</option>{/each}</optgroup></select>
          </div>
        {/if}
      </div>
      <aside class="sb-set" data-sb-settings hidden={!setOpen}>
        <div class="row spread"><div class="sb-tabs" role="tablist"><button type="button" class="ghost small" class:on={panel === 'settings'} onclick={() => tab('settings')}>Settings</button><button type="button" class="ghost small" class:on={panel === 'share'} onclick={() => tab('share')} data-tab-share>Share</button><button type="button" class="ghost small" class:on={panel === 'history'} onclick={() => tab('history')} data-tab-history>History</button></div><button type="button" class="ghost small" aria-label="Fold the settings" onclick={() => { setOpen = false; flip('set', false); }}>&rsaquo;</button></div>
        {#if panel === 'settings'}
          <h3>Look</h3>
          <label class="small">Color <input type="color" value={site.theme.color} disabled={!owner} onchange={(e) => setSite({ theme: { ...site.theme, color: e.currentTarget.value } })}></label>
          <label class="small">Font <select value={site.theme.font} disabled={!owner} onchange={(e) => setSite({ theme: { ...site.theme, font: e.currentTarget.value } })}><option value="sans">Sans</option><option value="serif">Serif</option><option value="mono">Mono</option></select></label>
          {#if owner}
            <label class="small">Logo <input type="file" accept="image/*" onchange={setLogo}></label>{#if site.logo}<button type="button" class="ghost small" onclick={() => setSite({ logo: '' })}>Remove the logo</button>{/if}
            <h3>About</h3>
            <label class="small">Description <textarea rows="2" value={site.description} onchange={(e) => setSite({ description: e.currentTarget.value })}></textarea></label>
            <label class="small">Footer <input type="text" value={site.footer} maxlength="400" onchange={(e) => setSite({ footer: e.currentTarget.value })}></label>
            <h3>Navigation</h3>
            <p class="muted small">{site.nav.length ? 'Your own links.' : 'Showing every page. Add links to choose and order what readers see.'}</p>
            {#if navDraft}{@render links(navDraft)}<div class="row"><button type="button" class="ghost small" onclick={() => navDraft.push({ label: '', url: '' })}>Add a link</button><button type="button" class="small" onclick={saveNav}>Save navigation</button><button type="button" class="ghost small" onclick={() => (navDraft = null)}>Cancel</button></div>
            {:else}<button type="button" class="ghost small" onclick={() => (navDraft = structuredClone($state.snapshot(site.nav)))} data-nav-edit>Edit navigation</button>{/if}
            <h3>Approval</h3>
            <label class="small"><input type="checkbox" checked={site.require_approval} onchange={(e) => setSite({ require_approval: e.currentTarget.checked })}> Changes by members wait for an owner to approve them</label>
            <h3>Hub</h3>
            <label class="small"><input type="checkbox" checked={site.hub} onchange={(e) => setSite({ hub: e.currentTarget.checked })}> This is a hub other sites join</label>
            {#if !site.hub}<label class="small">Joined to <select value={site.hub_id || ''} onchange={(e) => setSite({ hub_id: e.currentTarget.value })}><option value="">No hub</option>{#each hubs as h}<option value={h.id}>{h.title}</option>{/each}</select></label>{/if}
          {/if}
          <h3>Page</h3>
          <div class="stack">
            <button type="button" class="ghost" onclick={saveTemplate}>Save this page as a template</button>
            {#if cur !== 'home'}<button type="button" class="ghost" onclick={dropPage}>Remove the page</button>{:else}<p class="muted small">The home page stays on the site.</p>{/if}
            {#if curPage}<p class="muted small">{curPage.views} views, {curPage.likes} likes, {curPage.comments} comments.</p>{/if}
          </div>
          <h3>Publishing</h3>
          <p class="muted small">{site.published ? 'Live at /s/' + site.slug + ' for anybody with the link. Only pages without company data show there.' : 'Only your team sees this until it is published.'}</p>
          {#if owner}<button type="button" class="ghost small" onclick={() => confirm('Archive this site? It comes off the web and out of the list; nothing is deleted.') && call('/sites/api/' + sid, { archive: true }).then(() => location.assign('/sites'))}>Archive the site</button>{/if}
        {:else if panel === 'share'}
          <h3>Who has this site</h3>
          {#if !owner}<p class="muted small">Only the owners of a site change who has it.</p>
          {:else if members}
            {#if members.department}<p class="muted small">Everybody in {members.department} reads this site, and the department's managers run it. The people below were given it by name.</p>{/if}
            {#each [['owners', 'Owners (full control)', 'admin'], ['members', 'Members (edit)', 'edit'], ['visitors', 'Visitors (read)', 'view']] as g}
              <h4>{g[1]}</h4>
              <ul class="sb-people">{#each members.members.filter((m) => m.group === g[0]) as m}
                <li><span>{m.name}</span><span class="row"><select value={m.level} aria-label={'Level of ' + m.name} onchange={(e) => setMember(m.subject, e.currentTarget.value)}><option value="admin">Owner</option><option value="edit">Member</option><option value="view">Visitor</option></select><button type="button" class="ghost small" onclick={() => setMember(m.subject, '')}>Remove</button></span></li>
              {:else}<li class="muted small">Nobody.</li>{/each}</ul>
            {/each}
            <h4>Add somebody</h4>
            <div class="row wrap"><select bind:value={addWho} aria-label="Person"><option value="">Choose a person</option>{#each members.people as p}<option value={'principal:' + p.id}>{p.name}</option>{/each}</select>
              <select bind:value={addLevel} aria-label="Level"><option value="view">Visitor</option><option value="edit">Member</option><option value="admin">Owner</option></select>
              <button type="button" class="small" disabled={!addWho} onclick={() => { setMember(addWho, addLevel); addWho = ''; }}>Add</button></div>
            <label class="small"><input type="checkbox" checked={members.members.some((m) => m.subject.startsWith('org:'))} onchange={(e) => setMember('org:' + pg?.Identity?.OrgID, e.currentTarget.checked ? 'view' : '')}> Everybody in the company can read it</label>
          {:else}<p class="muted small">Loading...</p>{/if}
        {:else}
          <h3>History of this page</h3>
          <ul class="sb-vers" data-site-history>{#each versions as v}<li><button type="button" class="ghost small" onclick={() => see(v.version)}>Version {v.version}</button> <span class="muted small">{v.author || 'unknown'}, {stamp(v.created_at)}{v.note ? ' - ' + v.note : ''}</span></li>{:else}<li class="muted small">No earlier versions.</li>{/each}</ul>
        {/if}
      </aside>
    </div>
  {:else if err}<p class="muted" role="alert">{err}</p>{/if}
</section>

<style>
  .sb-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem 0.8rem; margin-bottom: 0.6rem; }
  .sb-bar h1 { margin: 0; font-size: 1.25rem; }
  .grow { flex: 1; }
  .sb-state { font-size: 0.8rem; border-radius: 999px; padding: 0.1rem 0.6rem; border: 1px solid var(--line); }
  .sb-state.live { border-color: var(--accent); }
  .sb-layout { display: grid; grid-template-columns: 14rem minmax(0, 1fr) 19rem; gap: 1rem; align-items: start; }
  .sb-layout.nopages { grid-template-columns: minmax(0, 1fr) 19rem; }
  .sb-layout.noset { grid-template-columns: 14rem minmax(0, 1fr); }
  .sb-layout.nopages.noset { grid-template-columns: minmax(0, 1fr); }
  .sb-side[hidden], .sb-set[hidden] { display: none; }
  .sb-side, .sb-set { position: sticky; top: 0.5rem; max-height: calc(100vh - 1rem); overflow: auto; }
  .sb-side ul { list-style: none; margin: 0 0 0.6rem; padding: 0; display: grid; gap: 0.2rem; }
  .sb-side h3 { margin: 0.5rem 0 0.2rem; font-size: 0.8rem; }
  .sb-side .on { border-color: var(--accent); }
  .sb-set { display: grid; gap: 0.5rem; align-content: start; }
  .sb-set h3 { margin: 0.4rem 0 0; font-size: 0.85rem; }
  .sb-set h4 { margin: 0.3rem 0 0; font-size: 0.8rem; color: var(--muted); }
  .sb-tabs { display: flex; gap: 0.2rem; } .sb-tabs .on { border-color: var(--accent); }
  .sb-people, .sb-vers { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.3rem; }
  .sb-people li { display: flex; justify-content: space-between; gap: 0.4rem; align-items: center; flex-wrap: wrap; }
  .sb-block { display: grid; gap: 0.4rem; margin: 0.5rem 0; padding: 0.6rem; }
  .sb-cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: 0.6rem; }
  .sb-link { flex-wrap: wrap; align-items: center; }
  .sb-main .sb-link input[type='text'] { flex: 1 1 7rem; width: auto; min-width: 0; }
  .sb-th { display: grid; gap: 0.2rem; } .sb-th img { width: 5rem; height: 3.5rem; object-fit: cover; border-radius: 4px; }
  .sb-news { display: grid; gap: 0.4rem; margin: 0.5rem 0; padding: 0.6rem; }
  .sb-flag { margin: 0 0 0.6rem; padding: 0.5rem 0.8rem; }
  .sb-main { min-width: 0; }
  .sb-main input[type='text'], .sb-main textarea { width: 100%; }
  .sb-preview { background: var(--panel); border: 1px solid var(--line); border-radius: 12px; padding: 1.2rem 1.6rem; }
  .sb-tools:empty { display: none; }
  @media (max-width: 900px) { .sb-layout, .sb-layout.nopages, .sb-layout.noset, .sb-layout.nopages.noset { grid-template-columns: 1fr; } .sb-side, .sb-set { position: static; max-height: none; } }
</style>

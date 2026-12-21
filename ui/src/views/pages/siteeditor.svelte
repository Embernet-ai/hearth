<script lang="ts">
  // @ts-nocheck
  // The site builder: pages down the side, blocks in the middle, each block edited where it stands. Saved a page at a time; Publish puts the site at /s/<address>.
  import { onMount } from 'svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  // the site is the last part of the address, /sites/<id>
  const sid = decodeURIComponent((typeof location !== 'undefined' ? location.pathname : (pg?.Path ?? '')).split('/').filter(Boolean).pop() ?? '');
  let site = $state<any>(pg?.SiteSeed ?? null);
  let cur = $state<string>('home');
  let blocks = $state<any[]>(structuredClone(pg?.SiteSeed?.pages?.[0]?.blocks ?? []));
  let title = $state(pg?.SiteSeed?.pages?.[0]?.title ?? '');
  let err = $state('');
  let note = $state('');
  // what is open: the pages list and the settings panel fold away and stay that way; a phone starts with both closed. Edit and Preview share the canvas.
  const keep = (k: string, d: boolean) => { try { const v = localStorage.getItem('sb.' + k); return v === null ? d : v === '1'; } catch { return d; } };
  let pagesOpen = $state(keep('pages', true));
  let setOpen = $state(keep('set', true));
  let preview = $state(false);
  let dirty = $state(false);
  const flip = (k: string, v: boolean) => { try { localStorage.setItem('sb.' + k, v ? '1' : '0'); } catch {} };
  onMount(() => { if (window.innerWidth <= 900) { pagesOpen = false; setOpen = false; } });
  $effect(() => { JSON.stringify(blocks); title; dirty = true; });
  const TYPES = [['heading', 'Heading'], ['text', 'Text'], ['image', 'Picture'], ['button', 'Button'], ['columns', 'Columns'], ['video', 'Video'], ['divider', 'Divider']];

  async function call(url: string, body?: any) {
    const res = await fetch(url, { method: body ? 'POST' : 'GET', credentials: 'same-origin', headers: { Accept: 'application/json', ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'That did not work.'; throw new Error(err); }
    err = '';
    return j;
  }
  function open(slug: string) {
    cur = slug;
    const p = site.pages.find((x: any) => x.slug === slug);
    blocks = structuredClone($state.snapshot(p.blocks || []));
    title = p.title;
  }
  async function load() { site = await call('/sites/api/' + sid); open(site.pages.find((p: any) => p.slug === cur) ? cur : 'home'); setTimeout(() => (dirty = false), 0); }
  const goPage = (slug: string) => { if (dirty && !confirm('This page has changes that are not saved. Leave them?')) return; open(slug); setTimeout(() => (dirty = false), 0); };
  onMount(() => { if (!site) load(); else open('home'); });

  const fresh = (t: string) => ({ heading: { type: 'heading', text: 'A heading', level: 2 }, text: { type: 'text', text: 'Some words' }, image: { type: 'image', file: '', alt: '' },
    button: { type: 'button', label: 'Read more', url: '' }, columns: { type: 'columns', cols: [[{ type: 'text', text: 'Left' }], [{ type: 'text', text: 'Right' }]] }, video: { type: 'video', url: '' }, divider: { type: 'divider' } }[t]);
  const move = (arr: any[], i: number, d: number) => { const j = i + d; if (j < 0 || j >= arr.length) return; [arr[i], arr[j]] = [arr[j], arr[i]]; };
  async function savePage() {
    const p = await call('/sites/api/' + sid + '/page/' + cur, { title, blocks });
    note = 'Saved.'; setTimeout(() => (note = ''), 3000);
    await load(); dirty = false; return p;
  }
  async function addPage() {
    const name = prompt('Name of the new page');
    if (!name) return;
    const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 38) || 'page';
    await call('/sites/api/' + sid + '/page/' + slug, { title: name, blocks: [{ type: 'heading', text: name, level: 1 }] });
    cur = slug; await load();
  }
  async function dropPage() { if (cur === 'home' || !confirm('Take this page off the site?')) return; await call('/sites/api/' + sid + '/page/' + cur, { archive: true }); cur = 'home'; await load(); }
  async function setSite(patch: any) { site = { ...site, ...(await call('/sites/api/' + sid, patch)) }; }
  async function upload(b: any, ev: Event) {
    const f = (ev.target as HTMLInputElement).files?.[0];
    if (!f) return;
    const res = await fetch('/sites/api/' + sid + '/image', { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json' }, body: f });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'The picture was not kept.'; return; }
    b.file = j.file;
    if (!b.alt) b.alt = f.name.replace(/\.[^.]+$/, '');
  }
  const mine = (b: any) => ['heading', 'text', 'image', 'button', 'video'].includes(b.type);
</script>

{#snippet edit(b, arr, i)}
  <div class="sb-block card" data-block={b.type}>
    <div class="row spread"><b>{TYPES.find((t) => t[0] === b.type)?.[1]}</b>
      <span class="row"><button type="button" class="ghost small" aria-label="Move up" onclick={() => move(arr, i, -1)}>Up</button><button type="button" class="ghost small" aria-label="Move down" onclick={() => move(arr, i, 1)}>Down</button><button type="button" class="ghost small" onclick={() => arr.splice(i, 1)}>Remove</button></span></div>
    {#if b.type === 'heading'}
      <input type="text" bind:value={b.text} maxlength="200" aria-label="Heading">
      <label class="small">Size <select bind:value={b.level}><option value={1}>Large</option><option value={2}>Medium</option><option value={3}>Small</option></select></label>
    {:else if b.type === 'text'}
      <textarea rows="4" bind:value={b.text} aria-label="Text"></textarea>
    {:else if b.type === 'image'}
      {#if b.file}<img src={'/sites/api/' + sid + '/img/' + b.file} alt={b.alt} style="max-width:12rem">{/if}
      <input type="file" accept="image/*" onchange={(e) => upload(b, e)} aria-label="Choose a picture">
      <input type="text" bind:value={b.alt} placeholder="Describe the picture" maxlength="300" aria-label="Describe the picture">
    {:else if b.type === 'button'}
      <input type="text" bind:value={b.label} placeholder="Button words" maxlength="80" aria-label="Button words">
      <input type="text" bind:value={b.url} placeholder="https://... or mailto: or the name of a page" aria-label="Where it goes">
    {:else if b.type === 'video'}
      <input type="text" bind:value={b.url} placeholder="A YouTube address" aria-label="YouTube address">
    {:else if b.type === 'columns'}
      <div class="sb-cols">{#each b.cols as col, c}
        <div class="sb-col">{#each col as inner, k}{@render edit(inner, col, k)}{/each}
          <select aria-label="Add to this column" onchange={(e) => { const t = e.currentTarget.value; if (t) col.push(fresh(t)); e.currentTarget.value = ''; }}>
            <option value="">Add to column {c + 1}</option>{#each TYPES.filter((t) => t[0] !== 'columns') as t}<option value={t[0]}>{t[1]}</option>{/each}</select></div>
      {/each}</div>
    {/if}
    {#if mine(b)}<label class="small"><input type="checkbox" checked={b.align === 'center'} onchange={(e) => (b.align = e.currentTarget.checked ? 'center' : '')}> Centered</label>{/if}
  </div>
{/snippet}

{#snippet shown(b)}
  {#if b.type === 'heading'}<svelte:element this={'h' + (b.level || 2)} class={b.align === 'center' ? 'ctr' : ''}>{b.text}</svelte:element>
  {:else if b.type === 'text'}<p class={b.align === 'center' ? 'ctr' : ''}>{b.text}</p>
  {:else if b.type === 'image'}{#if b.file}<p class={b.align === 'center' ? 'ctr' : ''}><img src={'/sites/api/' + sid + '/img/' + b.file} alt={b.alt} style="max-width:100%"></p>{/if}
  {:else if b.type === 'button'}<p class={b.align === 'center' ? 'ctr' : ''}><span class="button primary">{b.label}</span></p>
  {:else if b.type === 'video'}<p class="muted small">Video: {b.url}</p>
  {:else if b.type === 'divider'}<hr>
  {:else if b.type === 'columns'}<div class="sb-cols">{#each b.cols as col}<div>{#each col as inner}{@render shown(inner)}{/each}</div>{/each}</div>{/if}
{/snippet}

<section data-site-editor class="sb">
  {#if site}
    <header class="sb-bar">
      <a class="chip" href="/sites">All sites</a>
      <h1>{site.title}</h1>
      <span class={'sb-state ' + (site.published ? 'live' : 'draft')} data-site-state>{site.published ? 'Published at /s/' + site.slug : 'Draft, not published'}</span>
      <span class="grow"></span>
      {#if note}<span class="muted" role="status">{note}</span>{:else if dirty}<span class="muted small" data-site-dirty>Unsaved changes</span>{/if}
      <span class="row">
        <button type="button" class="ghost" aria-pressed={preview} data-site-preview onclick={() => (preview = !preview)}>{preview ? 'Back to editing' : 'Preview'}</button>
        {#if site.published}<a class="chip" href={'/s/' + site.slug} target="_blank" rel="noopener">View the site</a>{/if}
        <button type="button" onclick={savePage} data-site-save>Save this page</button>
        <button type="button" class={site.published ? 'ghost' : ''} onclick={() => setSite({ published: !site.published })} data-site-publish>{site.published ? 'Unpublish' : 'Publish'}</button>
      </span>
    </header>
    {#if err}<p class="muted" role="alert">{err}</p>{/if}
    <div class="sb-layout" class:nopages={!pagesOpen} class:noset={!setOpen}>
      <aside class="sb-side" data-sb-pages hidden={!pagesOpen}>
        <div class="row spread"><h2>Pages</h2><button type="button" class="ghost small" aria-label="Fold the page list" onclick={() => { pagesOpen = false; flip('pages', false); }}>&lsaquo;</button></div>
        <ul>{#each site.pages as p}<li><button type="button" class="ghost" class:on={p.slug === cur} onclick={() => goPage(p.slug)}>{p.title}</button></li>{/each}</ul>
        <button type="button" class="ghost small" onclick={addPage} data-site-addpage>Add a page</button>
      </aside>
      <div class="sb-main">
        <div class="sb-tools row">
          {#if !pagesOpen}<button type="button" class="ghost small" data-sb-pages-open onclick={() => { pagesOpen = true; flip('pages', true); }}>Pages</button>{/if}
          <span class="grow"></span>
          {#if !setOpen}<button type="button" class="ghost small" data-sb-set-open onclick={() => { setOpen = true; flip('set', true); }}>Settings</button>{/if}
        </div>
        {#if preview}
          <article class="sb-preview" data-site-previewing>{#each blocks as b}{@render shown(b)}{/each}</article>
        {:else}
          <label>Page name <input type="text" bind:value={title} maxlength="120"></label>
          {#each blocks as b, i (i + b.type)}{@render edit(b, blocks, i)}{/each}
          <div class="row">
            <select aria-label="Add a block" onchange={(e) => { const t = e.currentTarget.value; if (t) blocks.push(fresh(t)); e.currentTarget.value = ''; }} data-add-block>
              <option value="">Add a block</option>{#each TYPES as t}<option value={t[0]}>{t[1]}</option>{/each}</select>
          </div>
        {/if}
      </div>
      <aside class="sb-set" data-sb-settings hidden={!setOpen}>
        <div class="row spread"><h2>Settings</h2><button type="button" class="ghost small" aria-label="Fold the settings" onclick={() => { setOpen = false; flip('set', false); }}>&rsaquo;</button></div>
        <h3>Look</h3>
        <label class="small">Color <input type="color" value={site.theme.color} onchange={(e) => setSite({ theme: { ...site.theme, color: e.currentTarget.value } })}></label>
        <label class="small">Font <select value={site.theme.font} onchange={(e) => setSite({ theme: { ...site.theme, font: e.currentTarget.value } })}><option value="sans">Sans</option><option value="serif">Serif</option><option value="mono">Mono</option></select></label>
        <h3>Page</h3>
        {#if cur !== 'home'}<button type="button" class="ghost" onclick={dropPage}>Remove the page</button>{:else}<p class="muted small">The home page stays on the site.</p>{/if}
        <h3>Publishing</h3>
        <p class="muted small">{site.published ? 'Live at /s/' + site.slug + ' for anybody with the link.' : 'Only your team sees this until it is published.'}</p>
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
  .sb-layout { display: grid; grid-template-columns: 14rem minmax(0, 1fr) 18rem; gap: 1rem; align-items: start; }
  .sb-layout.nopages { grid-template-columns: minmax(0, 1fr) 18rem; }
  .sb-layout.noset { grid-template-columns: 14rem minmax(0, 1fr); }
  .sb-layout.nopages.noset { grid-template-columns: minmax(0, 1fr); }
  .sb-side[hidden], .sb-set[hidden] { display: none; }
  .sb-side, .sb-set { position: sticky; top: 0.5rem; }
  .sb-side ul { list-style: none; margin: 0 0 0.6rem; padding: 0; display: grid; gap: 0.2rem; }
  .sb-side .on { border-color: var(--accent); }
  .sb-set { display: grid; gap: 0.5rem; }
  .sb-set h3 { margin: 0.4rem 0 0; font-size: 0.85rem; }
  .sb-block { display: grid; gap: 0.4rem; margin: 0.5rem 0; padding: 0.6rem; }
  .sb-cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: 0.6rem; }
  .sb-main { min-width: 0; }
  .sb-main input[type='text'], .sb-main textarea { width: 100%; }
  .sb-preview { background: var(--panel); border: 1px solid var(--line); border-radius: 12px; padding: 1.2rem 1.6rem; }
  .sb-preview .ctr { text-align: center; }
  .sb-tools:empty { display: none; }
  @media (max-width: 900px) { .sb-layout, .sb-layout.nopages, .sb-layout.noset, .sb-layout.nopages.noset { grid-template-columns: 1fr; } .sb-side, .sb-set { position: static; } }
</style>

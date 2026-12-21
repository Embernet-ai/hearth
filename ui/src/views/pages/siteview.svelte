<script lang="ts">
  // @ts-nocheck
  // A site for reading, as a visitor sees a SharePoint site: its header and navigation (a team site on the left, a communication site along the top), the
  // home page and every other page, the news with its likes and comments, and search inside the site. People who may edit it get Edit and Share.
  import { onMount } from 'svelte';
  import SiteBlocks from '../../components/SiteBlocks.svelte';
  import { dateOnly, stamp } from '../../lib/companytime';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const sid = decodeURIComponent((typeof location !== 'undefined' ? location.pathname : (pg?.Path ?? '')).split('/').filter(Boolean).pop() ?? '');
  const param = (k: string) => (typeof location !== 'undefined' ? new URLSearchParams(location.search).get(k) : null);
  let site = $state<any>(pg?.SiteSeed ?? null);
  let page = $state<any>(pg?.PageSeed ?? null);
  let comments = $state<any[]>([]);
  let news = $state<any[]>([]);
  let hits = $state<any[]>([]);
  let mode = $state<'page' | 'news' | 'search'>('page');
  let slug = $state('home');
  let q = $state('');
  let err = $state('');
  let navOpen = $state(false);
  let body = $state('');
  let ready = $state(!!pg?.SiteSeed);

  async function call(url: string, payload?: any) {
    const res = await fetch(url, { method: payload ? 'POST' : 'GET', credentials: 'same-origin', headers: { Accept: 'application/json', ...(payload ? { 'Content-Type': 'application/json' } : {}) }, body: payload ? JSON.stringify(payload) : undefined });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'That did not work.'; throw new Error(err); }
    err = '';
    return j;
  }
  async function show() {
    const view = param('view'), p = param('page'), s = param('q');
    if (!site) site = await call('/sites/api/' + sid + '?visit=1');
    ready = true;
    if (s) { mode = 'search'; q = s; hits = (await call('/sites/api/' + sid + '/search?q=' + encodeURIComponent(s))).hits; return; }
    if (view === 'news') { mode = 'news'; news = (await call('/sites/api/' + sid + '/news?scope=site&limit=50')).news; return; }
    mode = 'page'; slug = p || 'home';
    try {
      const j = await call('/sites/api/' + sid + '/page/' + slug + '?view=1&comments=1');
      page = j.page; comments = j.comments || [];
    } catch { page = null; }
  }
  onMount(() => { show(); const pop = () => show(); window.addEventListener('popstate', pop); return () => window.removeEventListener('popstate', pop); });
  function nav(e: Event, href: string) {
    if ((e as MouseEvent).metaKey || (e as MouseEvent).ctrlKey) return;
    e.preventDefault();
    history.pushState({}, '', href);
    navOpen = false;
    show();
  }
  const pageHref = (s: string) => '/sites/' + sid + (s === 'home' ? '' : '?page=' + s);
  const items = $derived.by(() => {
    if (!site) return [];
    if (site.nav?.length) return site.nav;
    return site.pages.filter((p: any) => p.kind === 'page' && p.status === 'published').map((p: any) => ({ label: p.title, url: p.slug }));
  });
  const itemHref = (u: string) => (/^[a-z][a-z0-9+.-]*:/i.test(u) || u.startsWith('/') ? u : pageHref(u));
  const internal = (u: string) => !/^[a-z][a-z0-9+.-]*:/i.test(u) && !u.startsWith('/');
  const canEdit = $derived(site && (site.level === 'edit' || site.level === 'admin'));
  const isTeam = $derived(site?.kind === 'team');
  const imgOf = (f: string) => '/sites/api/' + sid + '/img/' + f;
  async function follow() { const j = await call('/sites/api/' + sid, { follow: !site.following }); site.following = j.following; }
  function search(e: Event) { e.preventDefault(); if (q.trim()) { history.pushState({}, '', '/sites/' + sid + '?q=' + encodeURIComponent(q.trim())); show(); } }
  async function act(what: string, extra: any = {}) { const j = await call('/sites/api/' + sid + '/page/' + slug + '/do', { do: what, ...extra }); if (j.comments) comments = j.comments; else if (j.id) page = { ...page, ...j }; return j; }
  async function comment() { if (!body.trim()) return; await act('comment', { body }); body = ''; page.comments = comments.length; }
  const mine = (c: any) => c.author_id === pg?.Identity?.PrincipalID;
</script>

<section class={'sv ' + (isTeam ? 'team' : 'comm')} data-site-view>
  {#if site}
    <header class="sv-head" style={'--sv:' + (site.theme?.color || '#1a73e8') + ';font-family:' + ({ serif: 'Georgia, serif', mono: 'ui-monospace, monospace' }[site.theme?.font] || 'inherit')}>
      <div class="sv-top">
        {#if site.logo}<img class="sv-logo" src={imgOf(site.logo)} alt="">{/if}
        <h1><a href={'/sites/' + sid} onclick={(e) => nav(e, pageHref('home'))}>{site.title}</a></h1>
        <span class="chip small">{isTeam ? 'Team site' : 'Communication site'}</span>
        {#if site.hub_title}<span class="muted small">Part of <a href={'/sites/' + site.hub_id}>{site.hub_title}</a></span>{/if}
        <span class="grow"></span>
        <form class="row" onsubmit={search}><input type="search" placeholder="Search this site" aria-label="Search this site" bind:value={q} data-site-search></form>
        <button type="button" class="ghost small" aria-pressed={site.following} onclick={follow} data-site-follow>{site.following ? 'Following' : 'Follow'}</button>
        {#if canEdit}<a class="button small" href={'/sites/edit/' + sid + (mode === 'page' && slug !== 'home' ? '?page=' + slug : '')} data-site-edit>Edit</a>{/if}
        {#if site.level === 'admin'}<a class="button ghost small" href={'/sites/edit/' + sid + '?panel=share'} data-site-share>Share</a>{/if}
        <button type="button" class="ghost small sv-burger" aria-label="Menu" onclick={() => (navOpen = !navOpen)}>Menu</button>
      </div>
      {#if !isTeam}
        <nav class={'sv-nav ' + (navOpen ? 'open' : '')} aria-label="Site">
          {#each items as it}{#if it.children?.length}<span class="sv-group">{it.label}<span class="sv-sub">{#each it.children as c}<a href={itemHref(c.url)} onclick={(e) => internal(c.url) && nav(e, itemHref(c.url))}>{c.label}</a>{/each}</span></span>
          {:else}<a href={itemHref(it.url)} class:on={mode === 'page' && internal(it.url) && it.url === slug} onclick={(e) => internal(it.url) && nav(e, itemHref(it.url))}>{it.label}</a>{/if}{/each}
          <a href={'/sites/' + sid + '?view=news'} class:on={mode === 'news'} onclick={(e) => nav(e, '/sites/' + sid + '?view=news')}>News</a>
        </nav>
      {/if}
    </header>
    {#if err}<p class="muted" role="alert">{err}</p>{/if}
    <div class="sv-body">
      {#if isTeam}
        <nav class={'sv-left ' + (navOpen ? 'open' : '')} aria-label="Site">
          {#each items as it}{#if it.children?.length}<span class="sv-lg">{it.label}</span>{#each it.children as c}<a class="sub" href={itemHref(c.url)} onclick={(e) => internal(c.url) && nav(e, itemHref(c.url))}>{c.label}</a>{/each}
          {:else}<a href={itemHref(it.url)} class:on={mode === 'page' && internal(it.url) && it.url === slug} onclick={(e) => internal(it.url) && nav(e, itemHref(it.url))}>{it.label}</a>{/if}{/each}
          <a href={'/sites/' + sid + '?view=news'} class:on={mode === 'news'} onclick={(e) => nav(e, '/sites/' + sid + '?view=news')}>News</a>
          {#if site.space_id}<a href={'/files?space=' + site.space_id}>Files</a>{/if}
        </nav>
      {/if}
      <main class="sv-main">
        {#if mode === 'search'}
          <h2>Results for "{q}"</h2>
          <ul class="sv-hits">{#each hits as h}<li><a href={'/sites/' + h.site_id + '?page=' + h.slug}><b>{h.title}</b></a> <span class="muted small">{h.kind === 'news' ? 'News' : 'Page'}</span><br><span class="muted small">{h.snippet}</span></li>{:else}<li class="muted">Nothing on this site matches.</li>{/each}</ul>
        {:else if mode === 'news'}
          <h2>News</h2>
          <ul class="sv-news" data-site-newslist>{#each news as n}
            <li class="card"><a href={'/sites/' + n.site_id + '?page=' + n.slug}>{#if n.thumb}<img src={'/sites/api/' + n.site_id + '/img/' + n.thumb} alt="">{/if}<span><b>{n.title}</b>{#if n.promoted} <span class="chip small">Promoted</span>{/if}<br><span class="muted small">{n.summary}</span><br><span class="muted small">{n.author} &middot; {n.published_at ? dateOnly(n.published_at) : ''} &middot; {n.likes} likes &middot; {n.comments} comments</span></span></a></li>
          {:else}<li class="muted">No news yet.</li>{/each}</ul>
        {:else if page}
          {#if page.status !== 'published' || page.draft}
            <p class="card sv-flag" role="status" data-site-draft>{page.status === 'pending' || page.draft?.submitted ? 'This page is waiting for approval.' : page.status === 'draft' ? 'This page is a draft; readers do not see it yet.' : 'This page has changes that are not published.'} <a href={'/sites/edit/' + sid + '?page=' + slug}>Open in the editor</a></p>
          {/if}
          {#if page.kind === 'news'}<div class="sv-byline"><h1>{page.title}</h1><p class="muted small">{page.author}{page.published_at ? ' - ' + dateOnly(page.published_at) : ''}</p></div>{/if}
          <SiteBlocks blocks={page.blocks} {sid} {site} />
          <footer class="sv-social" data-site-social>
            <button type="button" class="ghost small" aria-pressed={page.liked} onclick={() => act(page.liked ? 'unlike' : 'like')} data-site-like>{page.liked ? 'Liked' : 'Like'} ({page.likes})</button>
            <span class="muted small">{page.views} views{page.published_at ? ' - published ' + stamp(page.published_at) : ''}</span>
          </footer>
          <section class="sv-comments" data-site-comments>
            <h3>Comments ({comments.length})</h3>
            <ul>{#each comments as c}<li><b>{c.author}</b> <span class="muted small">{stamp(c.created_at)}</span>{#if mine(c) || site.level === 'admin'} <button type="button" class="ghost small" onclick={() => act('uncomment', { comment: c.id })}>Remove</button>{/if}<p>{c.body}</p></li>{:else}<li class="muted small">No comments yet.</li>{/each}</ul>
            <form class="row" onsubmit={(e) => { e.preventDefault(); comment(); }}><input type="text" class="grow" placeholder="Write a comment" aria-label="Write a comment" bind:value={body} maxlength="4000" data-site-comment><button type="submit" class="small">Post</button></form>
          </section>
        {:else}<p class="muted">That page is not on this site.</p>{/if}
        {#if site.footer}<footer class="sv-footer muted small">{site.footer}</footer>{/if}
        {#if site.published}<p class="muted small">This site is also public at <a href={'/s/' + site.slug} target="_blank" rel="noopener">/s/{site.slug}</a>.</p>{/if}
      </main>
    </div>
  {:else if err}<p class="muted" role="alert">{err}</p>{:else}<p class="muted">Loading...</p>{/if}
</section>

<style>
  .sv-head { border-bottom: 3px solid var(--sv, var(--accent)); margin-bottom: 0.8rem; }
  .sv-top { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.8rem; padding-bottom: 0.4rem; }
  .sv-top h1 { margin: 0; font-size: 1.35rem; }
  .sv-top h1 a { color: inherit; text-decoration: none; }
  .sv-logo { height: 2.2rem; width: auto; border-radius: 4px; }
  .grow { flex: 1; }
  .sv-nav { display: flex; flex-wrap: wrap; gap: 0.2rem 1rem; padding: 0.3rem 0; }
  .sv-nav a, .sv-group { color: inherit; text-decoration: none; padding: 0.2rem 0; border-bottom: 2px solid transparent; position: relative; cursor: pointer; }
  .sv-nav a.on { border-color: var(--sv, var(--accent)); }
  .sv-sub { display: none; position: absolute; top: 100%; left: 0; background: var(--panel); border: 1px solid var(--line); border-radius: 8px; padding: 0.4rem 0.7rem; min-width: 10rem; z-index: 5; flex-direction: column; }
  .sv-group:hover .sv-sub, .sv-group:focus-within .sv-sub { display: flex; }
  .sv-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.2rem; align-items: start; }
  .team .sv-body { grid-template-columns: 13rem minmax(0, 1fr); }
  .sv-left { display: grid; gap: 0.1rem; position: sticky; top: 0.5rem; }
  .sv-left a { color: inherit; text-decoration: none; padding: 0.35rem 0.6rem; border-radius: 6px; border-left: 3px solid transparent; }
  .sv-left a.on { background: var(--panel); border-color: var(--sv, var(--accent)); }
  .sv-left a.sub { margin-left: 0.8rem; }
  .sv-lg { font-size: 0.8rem; color: var(--muted); padding: 0.4rem 0.6rem 0; }
  .sv-main { min-width: 0; }
  .sv-hits, .sv-news { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.6rem; }
  .sv-news a { display: flex; gap: 0.7rem; color: inherit; text-decoration: none; }
  .sv-news img { width: 7rem; height: 4.6rem; object-fit: cover; border-radius: 6px; flex: none; }
  .sv-flag { margin: 0 0 0.6rem; padding: 0.5rem 0.8rem; }
  .sv-byline h1 { margin: 0.2rem 0 0; }
  .sv-social { display: flex; gap: 0.8rem; align-items: center; margin: 1rem 0 0.4rem; }
  .sv-comments ul { list-style: none; margin: 0 0 0.5rem; padding: 0; display: grid; gap: 0.4rem; }
  .sv-comments p { margin: 0.1rem 0 0; white-space: pre-wrap; }
  .sv-footer { margin-top: 1.5rem; border-top: 1px solid var(--line); padding-top: 0.5rem; }
  .sv-burger { display: none; }
  @media (max-width: 900px) {
    .team .sv-body { grid-template-columns: 1fr; }
    .sv-left { position: static; display: none; } .sv-left.open { display: grid; }
    .sv-nav { display: none; } .sv-nav.open { display: flex; flex-direction: column; }
    .sv-burger { display: inline-block; }
  }
</style>

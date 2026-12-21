<script lang="ts">
  // @ts-nocheck
  // Sites: the company's intranet, as SharePoint has it. Every department and project has a site of its own; a team or a communication site can be made
  // for anything else. This start page is the sites you follow and use most, the ones you run, all of them, and the news from them. A site that is
  // published is also at /s/<address> for anybody with the link.
  import { onMount } from 'svelte';
  import { dateOnly } from '../../lib/companytime';
  let { pg }: { pg: any; onEnv?: any } = $props();
  let list = $state(pg?.SitesSeed ?? []);
  let news = $state<any[]>(pg?.NewsSeed ?? []);
  let templates = $state<any[]>([]);
  let departments = $state<any[]>([]);
  let err = $state('');
  let title = $state('');
  let slug = $state('');
  let kind = $state('communication');
  let department = $state('');
  let template = $state('');
  let making = $state(false);
  let q = $state('');
  let hits = $state<any[] | null>(null);
  const me = pg?.Identity?.PrincipalID;
  // Only an admin makes a site (the server refuses everybody else); the owner or a super admin, the same test as the rail's Admin entry.
  const canCreate = !!(pg?.IsAdmin || pg?.Can?.super_admin);
  async function load() {
    const r = await fetch('/sites/api', { credentials: 'same-origin', headers: { Accept: 'application/json' } });
    const j = await r.json().catch(() => ({}));
    list = j.sites || []; news = j.news || []; templates = j.templates || []; departments = j.departments || [];
  }
  onMount(load);
  const guess = (t: string) => t.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 38);
  async function make() {
    const res = await fetch('/sites/api', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify({ title, slug: slug || guess(title), kind, space_id: department, template }) });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'That did not work.'; return; }
    location.assign('/sites/' + j.id);
  }
  let timer: any;
  function typed() {
    clearTimeout(timer);
    if (q.trim().length < 2) { hits = null; return; }
    timer = setTimeout(async () => {
      const r = await fetch('/sites/api/search?q=' + encodeURIComponent(q.trim()), { credentials: 'same-origin', headers: { Accept: 'application/json' } });
      hits = (await r.json().catch(() => ({}))).hits || [];
    }, 250);
  }
  async function follow(s: any) {
    await fetch('/sites/api/' + s.id, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify({ follow: !s.following }) });
    s.following = !s.following;
    list = [...list];
  }
  const following = $derived(list.filter((s: any) => s.following));
  const frequent = $derived([...list].filter((s: any) => s.visits > 0).sort((a: any, b: any) => b.visits - a.visits).slice(0, 6));
  const mine = $derived(list.filter((s: any) => s.level === 'admin' || s.owner_id === me));
  const starts = $derived(templates.filter((t: any) => t.kind === 'page' && ['team-home', 'communication-home', 'blank'].includes(t.id)));
</script>

{#snippet card(s)}
  <li class="card sl-card" data-site-card={s.id}>
    <span class="sl-bar" style={'background:' + (s.theme?.color || '#1a73e8')}></span>
    <div class="grow">
      <a href={'/sites/' + s.id}><b>{s.title}</b></a>
      <span class="chip small">{s.kind === 'team' ? 'Team site' : 'Communication site'}</span>{#if s.hub}<span class="chip small">Hub</span>{/if}
      {#if s.description}<p class="muted small">{s.description}</p>{/if}
      <p class="muted small"><span class={'sb-state ' + (s.published ? 'live' : 'draft')}>{s.published ? 'Published at /s/' + s.slug : 'Draft, not published'}</span>{#if s.space_name} &middot; {s.space_name}{/if}</p>
    </div>
    <button type="button" class="ghost small" aria-pressed={s.following} aria-label={s.following ? 'Stop following ' + s.title : 'Follow ' + s.title} onclick={() => follow(s)}>{s.following ? 'Following' : 'Follow'}</button>
  </li>
{/snippet}

<section data-sites class="sl">
  <div class="row spread wrap">
    <h1>Sites</h1>
    <div class="row">
      <input type="search" placeholder="Search sites and pages" aria-label="Search sites and pages" bind:value={q} oninput={typed} data-sites-search>
      {#if canCreate}<button type="button" onclick={() => (making = !making)} data-site-new aria-expanded={making}>{making ? 'Close' : 'Create site'}</button>{/if}
    </div>
  </div>
  <p class="muted">Your company's intranet. Each department and project has its own site, with news, its documents, its tasks, quick links, events and people. Published, a site is also at <code>/s/your-address</code> for anybody with the link.</p>
  {#if err}<p class="muted" role="alert">{err}</p>{/if}

  {#if hits}
    <div class="card" data-sites-hits><h2>Results</h2>
      <ul class="sl-hits">{#each hits as h}<li><a href={'/sites/' + h.site_id + '?page=' + h.slug}><b>{h.title}</b></a> <span class="muted small">{h.kind === 'news' ? 'News' : 'Page'} on {h.site_title}</span><br><span class="muted small">{h.snippet}</span></li>{:else}<li class="muted">Nothing matches.</li>{/each}</ul>
    </div>
  {/if}

  <div class="sl-grid">
    <div class="sl-main">
      {#if canCreate}<details class="sl-make card" data-site-make-panel open={making}>
          <summary><b>Create a site</b></summary>
          <div class="stack">
            <div class="row wrap">
              <label class={'sl-kind ' + (kind === 'team' ? 'on' : '')}><input type="radio" bind:group={kind} value="team"> <b>Team site</b><br><span class="muted small">Where a group works together: news, documents, tasks, events.</span></label>
              <label class={'sl-kind ' + (kind === 'communication' ? 'on' : '')}><input type="radio" bind:group={kind} value="communication"> <b>Communication site</b><br><span class="muted small">Where a group tells the company something.</span></label>
            </div>
            <label>Name<input type="text" bind:value={title} maxlength="120" data-site-title></label>
            <label>Address<input type="text" bind:value={slug} placeholder={guess(title)} maxlength="40" data-site-slug></label>
            <label>Department <select bind:value={department}><option value="">None, open to the whole company</option>{#each departments as d}<option value={d.ID ?? d.id}>{d.Name ?? d.name}</option>{/each}</select></label>
            <label>Start from <select bind:value={template}><option value="">{kind === 'team' ? 'Team home' : 'Communication home'}</option>{#each starts as t}<option value={t.id}>{t.name}</option>{/each}</select></label>
            <div class="row"><button type="button" onclick={make} data-site-make>Make the site</button></div>
          </div>
      </details>{/if}

      {#if following.length}<h2>Following</h2><ul class="sl-list" data-sites-following>{#each following as s (s.id)}{@render card(s)}{/each}</ul>{/if}
      {#if frequent.length}<h2>Frequent</h2><ul class="sl-list" data-sites-frequent>{#each frequent as s (s.id)}{@render card(s)}{/each}</ul>{/if}
      {#if mine.length}<h2>Sites you run</h2><ul class="sl-list" data-sites-mine>{#each mine as s (s.id)}{@render card(s)}{/each}</ul>{/if}
      <h2>All sites</h2>
      <ul class="sl-list" data-sites-all>
        {#each list as s (s.id)}{@render card(s)}{:else}<li class="muted">No sites yet.</li>{/each}
      </ul>
    </div>
    <aside class="sl-news">
      <h2>News</h2>
      <ul class="sl-newslist" data-sites-news>
        {#each news as n}
          <li class="card"><a href={'/sites/' + n.site_id + '?page=' + n.slug}><b>{n.title}</b></a>{#if n.summary}<p class="muted small">{n.summary}</p>{/if}
            <p class="muted small">{n.site_title} &middot; {n.published_at ? dateOnly(n.published_at) : ''}{#if n.author} &middot; {n.author}{/if}</p></li>
        {:else}<li class="muted">No news yet. News posts on any site you can read show here.</li>{/each}
      </ul>
    </aside>
  </div>
</section>

<style>
  .sl-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(16rem, 24rem); gap: 1.2rem; align-items: start; }
  .sl-main h2, .sl-news h2 { font-size: 1rem; margin: 1rem 0 0.4rem; }
  .sl-list, .sl-newslist, .sl-hits { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.5rem; }
  .sl-list { grid-template-columns: repeat(auto-fill, minmax(min(24rem, 100%), 1fr)); }
  .sl-card { display: flex; gap: 0.7rem; align-items: flex-start; padding: 0.7rem 0.8rem; }
  .sl-card p { margin: 0.15rem 0 0; }
  .sl-bar { width: 0.35rem; align-self: stretch; border-radius: 4px; flex: none; }
  .grow { flex: 1; min-width: 0; }
  .sl-kind { display: block; flex: 1; min-width: 14rem; border: 1px solid var(--line); border-radius: 8px; padding: 0.6rem; cursor: pointer; }
  .sl-kind.on { border-color: var(--accent); }
  .sl-make { margin-bottom: 0.8rem; }
  .sl-make summary { cursor: pointer; }
  .sb-state { font-size: 0.8rem; border-radius: 999px; padding: 0.1rem 0.6rem; border: 1px solid var(--line); }
  .sb-state.live { border-color: var(--accent); }
  .sl-news { position: sticky; top: 0.5rem; }
  .sl-newslist p { margin: 0.2rem 0 0; }
  @media (max-width: 900px) { .sl-grid { grid-template-columns: 1fr; } .sl-news { position: static; } }
</style>

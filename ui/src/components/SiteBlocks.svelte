<script lang="ts">
  // @ts-nocheck
  // A page's blocks drawn for reading: the text, picture and button blocks of the first builder and the web parts of the intranet (news, a document
  // library, a list, quick links, events, people, recent documents, a gallery, a countdown). A web part asks for its own data, as the reader, so it
  // shows only what that person may open.
  import { onMount } from 'svelte';
  import { stamp, dateOnly } from '../lib/companytime';
  let { blocks = [], sid, site = null }: { blocks: any[]; sid: string; site?: any } = $props();
  const img = (id: string, f: string) => '/sites/api/' + id + '/img/' + f;
  const go = (u: string) => (u && !/^[a-z][a-z0-9+.-]*:/i.test(u) && !u.startsWith('/') ? '/sites/' + sid + '?page=' + u : u);
  const yt = (u: string) => (u.match(/(?:youtube\.com\/(?:watch\?(?:.*&)?v=|embed\/|shorts\/)|youtu\.be\/)([\w-]{11})/) ?? [])[1];

  // one web part's data
  let parts = $state<Record<string, any>>({});
  async function load(b: any, key: string) {
    const kind = b.type === 'news' ? 'news' : b.type;
    try {
      let url = '';
      if (b.type === 'news') url = '/sites/api/' + sid + '/news?scope=' + (b.scope || 'site') + '&limit=' + (b.limit || 5);
      else url = '/sites/api/' + sid + '/part/' + b.type + '?ref=' + encodeURIComponent(b.ref || '') + '&limit=' + (b.limit || 5) + '&kind=' + (b.kind || '');
      const r = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } });
      const j = await r.json().catch(() => ({}));
      parts[key] = r.ok ? j : { error: j.error || 'That part could not be loaded.' };
    } catch { parts[key] = { error: 'That part could not be loaded.' }; }
  }
  const WEB = ['news', 'library', 'list', 'events', 'people', 'recent'];
  const sig = (b: any) => JSON.stringify([b.type, b.scope, b.limit, b.ref, b.kind]);
  let k = 0;
  const keys = new WeakMap();
  const keyOf = (b: any) => { if (!keys.has(b)) keys.set(b, 'p' + k++); return keys.get(b); };
  function watch(node: HTMLElement, b: any) {
    const key = keyOf(b);
    load(b, key);
    return { update(nb: any) { load(nb, keyOf(nb)); } };
  }
  // a countdown ticks once a minute
  let now = $state(Date.now());
  onMount(() => { const t = setInterval(() => (now = Date.now()), 30000); return () => clearInterval(t); });
  const left = (until: string) => {
    const ms = new Date(until).getTime() - now;
    if (isNaN(ms)) return '';
    if (ms <= 0) return 'It has started.';
    const d = Math.floor(ms / 864e5), h = Math.floor((ms % 864e5) / 36e5), m = Math.floor((ms % 36e5) / 6e4);
    return (d ? d + ' d ' : '') + h + ' h ' + m + ' min';
  };
</script>

{#snippet one(b)}
  {#if b.type === 'heading'}<svelte:element this={'h' + (b.level || 2)} class={b.align === 'center' ? 'ctr' : ''}>{b.text}</svelte:element>
  {:else if b.type === 'text'}<p class={'sbk-text ' + (b.align === 'center' ? 'ctr' : '')}>{b.text}</p>
  {:else if b.type === 'richtext'}<div class={'sbk-rich ' + (b.align === 'center' ? 'ctr' : '')}>{@html b.html ?? ''}</div>
  {:else if b.type === 'image'}{#if b.file}<p class={b.align === 'center' ? 'ctr' : ''}><img src={img(sid, b.file)} alt={b.alt} loading="lazy"></p>{/if}
  {:else if b.type === 'button'}<p class={b.align === 'center' ? 'ctr' : ''}><a class="button primary" href={go(b.url)}>{b.label}</a></p>
  {:else if b.type === 'video'}{#if yt(b.url)}<div class="sbk-video"><iframe src={'https://www.youtube-nocookie.com/embed/' + yt(b.url)} title="Video" allowfullscreen loading="lazy" referrerpolicy="no-referrer"></iframe></div>{/if}
  {:else if b.type === 'divider'}<hr>
  {:else if b.type === 'spacer'}<div style={'height:' + (b.size || 2) + 'rem'}></div>
  {:else if b.type === 'hero'}
    <section class="sbk-hero" style={b.file ? 'background-image:linear-gradient(#0008,#0008),url(' + img(sid, b.file) + ')' : ''}>
      <h1>{b.title}</h1>{#if b.text}<p>{b.text}</p>{/if}{#if b.url}<a class="button primary" href={go(b.url)}>{b.label || 'Open'}</a>{/if}
    </section>
  {:else if b.type === 'callout'}
    <aside class={'sbk-callout ' + (b.tone || '')}>{#if b.title}<b>{b.title}</b>{/if}{#if b.text}<p>{b.text}</p>{/if}{#if b.url}<a class="button" href={go(b.url)}>{b.label || 'Open'}</a>{/if}</aside>
  {:else if b.type === 'quicklinks'}
    <nav class="sbk-part sbk-links" data-part="quicklinks">{#if b.title}<h3>{b.title}</h3>{/if}
      <ul>{#each b.links ?? [] as l}<li>{#if l.url}<a href={go(l.url)}>{l.label}</a>{:else}<b>{l.label}</b>{/if}
        {#if l.children?.length}<ul>{#each l.children as c}<li><a href={go(c.url)}>{c.label}</a></li>{/each}</ul>{/if}</li>{/each}</ul></nav>
  {:else if b.type === 'gallery'}
    <section class="sbk-part" data-part="gallery">{#if b.title}<h3>{b.title}</h3>{/if}<div class="sbk-gal">{#each b.files ?? [] as f}<img src={img(sid, f)} alt="" loading="lazy">{/each}</div></section>
  {:else if b.type === 'countdown'}
    <section class="sbk-part sbk-count" data-part="countdown">{#if b.title}<h3>{b.title}</h3>{/if}<p class="big">{left(b.until)}</p><p class="muted small">{dateOnly(b.until)}</p></section>
  {:else if b.type === 'columns'}<div class="sbk-cols" style={'--n:' + b.cols.length}>{#each b.cols as col}<div>{#each col as inner}{@render one(inner)}{/each}</div>{/each}</div>
  {:else if WEB.includes(b.type)}
    {@const d = parts[keyOf(b)]}
    <section class="sbk-part" data-part={b.type} use:watch={b}>
      <h3>{b.title || ({ news: 'News', library: 'Documents', list: 'List', events: 'Events', people: 'People', recent: 'Recent documents' })[b.type]}</h3>
      {#if !d}<p class="muted small">Loading...</p>
      {:else if d.error}<p class="muted small">{d.error}</p>
      {:else if b.type === 'news'}
        <ul class="sbk-news">{#each d.news ?? [] as n}
          <li><a href={'/sites/' + n.site_id + '?page=' + n.slug}>{#if n.thumb}<img src={img(n.site_id, n.thumb)} alt="" loading="lazy">{/if}
            <span><b>{n.title}</b>{#if n.summary}<br><span class="muted small">{n.summary}</span>{/if}<br><span class="muted small">{n.site_title} &middot; {n.published_at ? dateOnly(n.published_at) : ''}{#if n.promoted} &middot; Promoted{/if}</span></span></a></li>
        {:else}<li class="muted small">No news yet.</li>{/each}</ul>
      {:else if b.type === 'people'}
        <ul class="sbk-people">{#each d.items ?? [] as p}<li><span class="av">{p.title.slice(0, 1)}</span><span>{p.title}<br><span class="muted small">{p.role}</span></span></li>{:else}<li class="muted small">Nobody yet.</li>{/each}</ul>
      {:else if b.type === 'events'}
        <ul class="sbk-rows">{#each d.items ?? [] as e}<li><a href={e.href}>{e.title}</a><span class="muted small">{e.status === 'true' ? dateOnly(e.updated) : stamp(e.updated)}{e.place ? ' - ' + e.place : ''}</span></li>{:else}<li class="muted small">Nothing coming up.</li>{/each}</ul>
      {:else}
        <ul class="sbk-rows">{#each d.items ?? [] as x}<li><a href={x.href}>{x.title}</a><span class="muted small">{x.kind === 'task' ? (x.status || '') + (x.due ? ' - due ' + x.due : '') : (x.kind || '')}{x.kind !== 'task' && x.updated ? ' - ' + dateOnly(x.updated) : ''}</span></li>{:else}<li class="muted small">Nothing here yet.</li>{/each}</ul>
      {/if}
      {#if d && d.more}<p class="small"><a href={d.more}>{b.type === 'library' ? 'Open in Files' : 'See all'}</a></p>{/if}
    </section>
  {/if}
{/snippet}

<div class="sbk">{#each blocks as b}{@render one(b)}{/each}</div>

<style>
  .sbk :global(img) { max-width: 100%; border-radius: 6px; }
  .sbk .ctr { text-align: center; }
  .sbk-text { white-space: pre-wrap; }
  .sbk-cols { display: grid; grid-template-columns: repeat(var(--n), minmax(0, 1fr)); gap: 1.2rem; align-items: start; }
  .sbk-hero { border-radius: 12px; padding: 2.6rem 1.6rem; margin: 0.4rem 0 1rem; background: var(--accent-dim, #1a4fa0) center / cover; color: #fff; display: grid; gap: 0.5rem; justify-items: start; }
  .sbk-hero, .sbk-hero h1, .sbk-hero p { color: #fff; }
  .sbk-hero h1 { margin: 0; font-size: clamp(1.5rem, 4vw, 2.3rem); }
  .sbk-hero p { margin: 0; max-width: 40rem; opacity: 0.95; }
  .sbk-callout { border-left: 4px solid var(--accent); background: var(--panel); padding: 0.7rem 1rem; margin: 0.8rem 0; border-radius: 6px; }
  .sbk-callout.warn { border-color: #c2410c; } .sbk-callout.good { border-color: #15803d; }
  .sbk-part { background: var(--panel); border: 1px solid var(--line); border-radius: 10px; padding: 0.7rem 0.9rem; margin: 0.6rem 0; }
  .sbk-part h3 { margin: 0 0 0.4rem; font-size: 0.95rem; }
  .sbk-links ul, .sbk-rows, .sbk-news, .sbk-people { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.35rem; }
  .sbk-links ul ul { margin-left: 1rem; }
  .sbk-rows li { display: flex; justify-content: space-between; gap: 0.6rem; flex-wrap: wrap; }
  .sbk-news a { display: flex; gap: 0.6rem; color: inherit; text-decoration: none; }
  .sbk-news img { width: 4.5rem; height: 3.2rem; object-fit: cover; flex: none; }
  .sbk-people { grid-template-columns: repeat(auto-fill, minmax(9rem, 1fr)); }
  .sbk-people li { display: flex; gap: 0.5rem; align-items: center; }
  .av { width: 2rem; height: 2rem; border-radius: 50%; background: var(--accent-dim, #1a4fa0); color: #fff; display: inline-grid; place-items: center; font-weight: 600; flex: none; }
  .sbk-gal { display: grid; grid-template-columns: repeat(auto-fill, minmax(8rem, 1fr)); gap: 0.4rem; }
  .sbk-count .big { font-size: 1.6rem; margin: 0; font-weight: 600; }
  .sbk-video { position: relative; padding-top: 56.25%; margin: 0.8rem 0; } .sbk-video iframe { position: absolute; inset: 0; width: 100%; height: 100%; border: 0; }
  .sbk-rich :global(p) { margin: 0.5rem 0; }
  @media (max-width: 700px) { .sbk-cols { grid-template-columns: 1fr; } }
</style>

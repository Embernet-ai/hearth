<script lang="ts">
  // @ts-nocheck
  // The search page: the cited answer on top, then every hit the person may open, across Hearth and EmberOps, with filters that live
  // in the address. The top field's dropdown sends Enter here.
  import { router } from '../lib/router.svelte';
  import { run, ordered, toHits, status, applyFilters, facets, parseSearchURL, searchURL, activeCount, emptyFilters, dedupeBy, PAGE_SIZE, MIN_CHARS } from '../lib/usearch';
  import AskCard from './AskCard.svelte';
  import ResultRow from './ResultRow.svelte';

  let { pg }: { pg: any; onEnv?: any } = $props();

  const start = parseSearchURL(location.search);
  let q = $state(start.q);
  let filters = $state(start.filters);
  let pageNo = $state(start.page);
  let st = $state(null);
  let panel = $state(typeof matchMedia === 'function' ? !matchMedia('(max-width: 860px)').matches : true);
  let sheet = $state(false);
  let wrote = '';

  // A new question arriving by the router (the top field) replaces this one; our own filter edits do not come back through it.
  $effect(() => {
    const cur = router.current;
    if (cur === wrote) return;
    const p = parseSearchURL(new URL(cur, location.origin).search);
    q = p.q; filters = p.filters; pageNo = p.page;
  });

  function write(replacePage = true) {
    const url = searchURL(q, filters, pageNo);
    wrote = url;
    history.replaceState(null, '', url);
  }
  function setFilters(f) { filters = f; pageNo = 1; write(); }
  function toggle(k, v) {
    const on = filters[k].includes(v);
    setFilters({ ...filters, [k]: on ? filters[k].filter((x) => x !== v) : [...filters[k], v] });
  }
  function setDate(k, v) { setFilters({ ...filters, [k]: v }); }
  function clearAll() { setFilters(emptyFilters()); }
  function goPage(n) { pageNo = n; write(); window.scrollTo({ top: 0 }); }

  $effect(() => {
    const text = q.trim();
    if (text.length < MIN_CHARS) { st = null; return; }
    const ctl = new AbortController();
    void run(text, ctl.signal, (s) => (st = s));
    return () => ctl.abort();
  });

  const all = $derived(st ? dedupeBy(toHits(ordered(st)), (h) => h.app + ':' + h.url) : []);
  const shown = $derived(applyFilters(all, filters));
  const fac = $derived(facets(all, filters));
  const pages = $derived(Math.max(1, Math.ceil(shown.length / PAGE_SIZE)));
  const cur = $derived(Math.min(pageNo, pages));
  const slice = $derived(shown.slice((cur - 1) * PAGE_SIZE, cur * PAGE_SIZE));
  const searching = $derived(!!st && st.pending.length > 0);
  const line = $derived(st ? status(st) : '');
  const n = $derived(activeCount(filters));
  const typed = $derived(q.trim().length >= MIN_CHARS);
  const FACETS = [['type', 'Type'], ['person', 'Person'], ['place', 'Department, folder or space'], ['status', 'Status'], ['tag', 'Tags']];
  const apps = $derived(fac.app);
  const appTotal = $derived(apps.reduce((s, a) => s + a.n, 0));
</script>

{#snippet filterBody()}
  <div class="sp-fhead">
    <strong>Filters</strong>
    {#if n}<button type="button" class="sp-link" onclick={clearAll}>Clear all ({n})</button>{/if}
  </div>
  <fieldset class="sp-fs"><legend>App</legend>
    {#each fac.app as f (f.key)}
      <label class="sp-check"><input type="checkbox" checked={filters.app.includes(f.key)} onchange={() => toggle('app', f.key)}><span>{f.label}</span><em>{f.n}</em></label>
    {/each}
  </fieldset>
  {#each FACETS as [k, label] (k)}
    {#if fac[k].length}
      <fieldset class="sp-fs"><legend>{label}</legend>
        {#each fac[k].slice(0, 8) as f (f.key)}
          <label class="sp-check"><input type="checkbox" checked={filters[k].includes(f.key)} onchange={() => toggle(k, f.key)}><span>{f.label}</span><em>{f.n}</em></label>
        {/each}
      </fieldset>
    {/if}
  {/each}
  <fieldset class="sp-fs"><legend>Updated</legend>
    <label class="sp-date"><span>From</span><input type="date" value={filters.from} onchange={(e) => setDate('from', e.currentTarget.value)}></label>
    <label class="sp-date"><span>To</span><input type="date" value={filters.to} onchange={(e) => setDate('to', e.currentTarget.value)}></label>
  </fieldset>
{/snippet}

<section class="sp" aria-busy={searching}>
  <div class="sp-head">
    <h1>{#if typed}Results for “{q.trim()}”{:else}Search{/if}</h1>
    {#if typed}<p class="sp-count" role="status">{#if searching && !all.length}Searching…{:else}{shown.length} {shown.length === 1 ? 'result' : 'results'}{#if searching} so far{/if}{/if}</p>{/if}
  </div>

  {#if typed}
    <AskCard query={q} ready={true} page onUse={(t) => { q = t; write(); }} />
  {/if}

  {#if !typed}
    <div class="sp-empty"><strong>Search everything you can open</strong><span>Type in the field at the top. Tasks, documents, chat, mail, people, tickets, work orders and more, in one place.</span></div>
  {:else}
    <div class="sp-bar">
      <div class="sp-tabs" role="tablist" aria-label="App">
        <button type="button" role="tab" class="sp-tab" class:on={!filters.app.length} aria-selected={!filters.app.length} onclick={() => setFilters({ ...filters, app: [] })}>All <em>{appTotal}</em></button>
        {#each apps as a (a.key)}
          <button type="button" role="tab" class="sp-tab" class:on={filters.app.length === 1 && filters.app[0] === a.key} aria-selected={filters.app.length === 1 && filters.app[0] === a.key} onclick={() => setFilters({ ...filters, app: [a.key] })}>{a.label} <em>{a.n}</em></button>
        {/each}
      </div>
      <button type="button" class="sp-fbtn" aria-expanded={panel} onclick={() => { if (matchMedia('(max-width: 860px)').matches) sheet = true; else panel = !panel; }}>
        Filters{#if n} ({n}){/if}
      </button>
    </div>

    <div class="sp-cols" class:nopanel={!panel}>
      {#if panel}<aside class="sp-filters" aria-label="Filters">{@render filterBody()}</aside>{/if}
      <div class="sp-list" role="listbox" aria-label="Results">
        {#if searching && !slice.length}
          <div class="sp-skel" aria-hidden="true">{#each [0, 1, 2, 3, 4, 5] as k (k)}<div class="sp-skel-row"><i></i><div><b></b><u></u></div></div>{/each}</div>
        {:else if !slice.length}
          <div class="sp-empty">
            <strong>{n ? 'No results with these filters' : 'Nothing found for “' + q.trim() + '”'}</strong>
            <span>{n ? 'Take a filter off, or clear them all.' : 'Try fewer words, or check the spelling.'}</span>
            {#if n}<button type="button" class="sp-link" onclick={clearAll}>Clear all filters</button>{/if}
          </div>
        {:else}
          {#each slice as h (h.app + ':' + h.id)}
            <ResultRow hit={h} onopen={(e) => { if (!h.external && e.button === 0 && !e.ctrlKey && !e.metaKey) { e.preventDefault(); router.go(h.url); } }} />
          {/each}
        {/if}
        {#if line}<p class="sp-status" role="status">{line}</p>{/if}
        {#if pages > 1}
          <nav class="sp-pager" aria-label="Pages">
            <button type="button" disabled={cur <= 1} onclick={() => goPage(cur - 1)}>Previous</button>
            <span>Page {cur} of {pages}</span>
            <button type="button" disabled={cur >= pages} onclick={() => goPage(cur + 1)}>Next</button>
          </nav>
        {/if}
      </div>
    </div>
  {/if}

  {#if sheet}
    <div class="sp-sheet-wrap">
      <button type="button" class="sp-scrim" aria-label="Close filters" onclick={() => (sheet = false)}></button>
      <div class="sp-sheet" role="dialog" aria-label="Filters">
        {@render filterBody()}
        <button type="button" class="sp-done" onclick={() => (sheet = false)}>Show {shown.length} {shown.length === 1 ? 'result' : 'results'}</button>
      </div>
    </div>
  {/if}
</section>

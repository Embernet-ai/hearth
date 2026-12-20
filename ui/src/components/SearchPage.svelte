<script lang="ts">
  // @ts-nocheck
  // The search page: the cited answer on top, then every hit the person may open, across Hearth and EmberOps, with filters that live
  // in the address. The top field's dropdown sends Enter here.
  import { untrack } from 'svelte';
  import { router } from '../lib/router.svelte';
  import { fromApi, apiURL, defaultFetcher, parseSearchURL, searchURL, activeCount, emptyFilters, SINGLE, APP_LABELS, PAGE_SIZE, MIN_CHARS, type ApiResponse, type ApiFacet, type Filters } from '../lib/usearch';
  import AskCard from './AskCard.svelte';
  import ResultRow from './ResultRow.svelte';

  let { pg }: { pg: any; onEnv?: any } = $props();

  const start = parseSearchURL(location.search);
  let q = $state(start.q);
  let filters = $state<Filters>(start.filters);
  let pageNo = $state(start.page);
  let res = $state<ApiResponse | null>(null);
  let loading = $state(false);
  let failed = $state(false);
  let panel = $state(typeof matchMedia === 'function' ? !matchMedia('(max-width: 860px)').matches : true);
  let sheet = $state(false);

  // A new question arriving by the router (the top field) replaces this one; our own filter edits only touch the address bar.
  $effect(() => {
    const cur = router.current;
    const p = parseSearchURL(new URL(cur, location.origin).search);
    untrack(() => {
      if (p.q === q && JSON.stringify(p.filters) === JSON.stringify(filters) && p.page === pageNo) return;
      q = p.q; filters = p.filters; pageNo = p.page;
    });
  });

  function write() {
    history.replaceState(null, '', searchURL(q, filters, pageNo));
  }
  function setFilters(f: Filters) { filters = f; pageNo = 1; write(); }
  function toggle(k: keyof Filters, v: string) {
    const list = filters[k] as string[];
    const on = list.includes(v);
    const next = on ? list.filter((x) => x !== v) : SINGLE.includes(k) ? [v] : [...list, v];
    setFilters({ ...filters, [k]: next });
  }
  function setDate(k: 'from' | 'to', v: string) { setFilters({ ...filters, [k]: v }); }
  function clearAll() { setFilters(emptyFilters()); }
  function goPage(n: number) { pageNo = n; write(); window.scrollTo({ top: 0 }); }

  // Every change to the question, the filters or the page is one call to the shared search; the one before it is given up.
  $effect(() => {
    const text = q.trim();
    const f = $state.snapshot(filters);
    const n = pageNo;
    if (text.length < MIN_CHARS) { res = null; return; }
    const ctl = new AbortController();
    loading = true;
    failed = false;
    defaultFetcher(apiURL(text, f, n, PAGE_SIZE), ctl.signal)
      .then((r) => { if (!ctl.signal.aborted) { res = r; loading = false; } })
      .catch(() => { if (!ctl.signal.aborted) { failed = true; loading = false; } });
    return () => ctl.abort();
  });

  const typeFacets = $derived(res?.facets?.type ?? []);
  const hits = $derived((res?.hits ?? []).map((h) => fromApi(h, typeFacets)));
  const total = $derived(res?.total ?? 0);
  const pages = $derived(Math.max(1, Math.ceil(total / PAGE_SIZE)));
  const cur = $derived(Math.min(pageNo, pages));
  const n = $derived(activeCount(filters));
  const typed = $derived(q.trim().length >= MIN_CHARS);
  const notes = $derived((res?.partial ?? []).map((p) => `${APP_LABELS[p.app] ?? p.app}: ${p.note}.`).join(' '));
  const appFacets = $derived<ApiFacet[]>(res?.facets?.app ?? []);
  const appTotal = $derived(appFacets.reduce((s, a) => s + a.n, 0));
  const FACETS = [['type', 'Type'], ['person', 'Person'], ['place', 'Department, folder or space'], ['status', 'Status'], ['tag', 'Tags']] as const;
  const fac = (k: string): ApiFacet[] => (res?.facets as any)?.[k] ?? [];
  const chosen = (k: keyof Filters, v: string) => (filters[k] as string[]).includes(v);
</script>

{#snippet filterBody()}
  <div class="sp-fhead">
    <strong>Filters</strong>
    {#if n}<button type="button" class="sp-link" onclick={clearAll}>Clear all ({n})</button>{/if}
  </div>
  <fieldset class="sp-fs"><legend>App</legend>
    {#each appFacets as f (f.key)}
      <label class="sp-check"><input type="checkbox" checked={chosen('app', f.key)} onchange={() => toggle('app', f.key)}><span>{f.label}</span><em>{f.n}</em></label>
    {/each}
  </fieldset>
  {#each FACETS as [k, label] (k)}
    {#if fac(k).length}
      <fieldset class="sp-fs"><legend>{label}</legend>
        {#each fac(k).slice(0, 8) as f (f.key)}
          <label class="sp-check"><input type="checkbox" checked={chosen(k, f.key)} onchange={() => toggle(k, f.key)}><span>{f.label}</span><em>{f.n}</em></label>
        {/each}
      </fieldset>
    {/if}
  {/each}
  <fieldset class="sp-fs"><legend>Updated</legend>
    <label class="sp-date"><span>From</span><input type="date" value={filters.from} onchange={(e) => setDate('from', e.currentTarget.value)}></label>
    <label class="sp-date"><span>To</span><input type="date" value={filters.to} onchange={(e) => setDate('to', e.currentTarget.value)}></label>
  </fieldset>
{/snippet}

<section class="sp" aria-busy={loading}>
  <div class="sp-head">
    <h1>{#if typed}Results for “{q.trim()}”{:else}Search{/if}</h1>
    {#if typed}<p class="sp-count" role="status">{#if loading && !res}Searching…{:else}{total} {total === 1 ? 'result' : 'results'}{/if}</p>{/if}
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
        {#each appFacets as a (a.key)}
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
        {#if loading && !hits.length}
          <div class="sp-skel" aria-hidden="true">{#each [0, 1, 2, 3, 4, 5] as k (k)}<div class="sp-skel-row"><i></i><div><b></b><u></u></div></div>{/each}</div>
        {:else if failed}
          <div class="sp-empty"><strong>Search could not be reached</strong><span>Check the connection and try again.</span><button type="button" class="sp-link" onclick={() => location.reload()}>Try again</button></div>
        {:else if !hits.length}
          <div class="sp-empty">
            <strong>{n ? 'No results with these filters' : 'Nothing found for “' + q.trim() + '”'}</strong>
            <span>{n ? 'Take a filter off, or clear them all.' : 'Try fewer words, or check the spelling.'}</span>
            {#if n}<button type="button" class="sp-link" onclick={clearAll}>Clear all filters</button>{/if}
          </div>
        {:else}
          {#each hits as h (h.app + ':' + h.id)}
            <ResultRow hit={h} onopen={(e) => { if (!h.external && e.button === 0 && !e.ctrlKey && !e.metaKey) { e.preventDefault(); router.go(h.url); } }} />
          {/each}
        {/if}
        {#if notes}<p class="sp-status" role="status">{notes}</p>{/if}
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
        <button type="button" class="sp-done" onclick={() => (sheet = false)}>Show {total} {total === 1 ? 'result' : 'results'}</button>
      </div>
    </div>
  {/if}
</section>

<script lang="ts">
  // The top field. Typing opens a dropdown under it: the cited answer when the text is a question, then the best hits of every app
  // and type, then "See all results". Enter with nothing highlighted opens /search, where the filters are.
  import { router } from '../lib/router.svelte';
  import { usearch, openSearch, closeSearch } from '../lib/usearch.svelte';
  import { runQuick, quickStatus, quick, MIN_CHARS, searchURL, emptyFilters, type QuickState, type Hit } from '../lib/usearch';
  import { APPBAR_ICONS } from '../vendor/ember-ui/icons/appbar.mjs';
  import { iconPaths } from '../lib/usearchicons';
  import { searchHook } from '../lib/searchhook';
  import { layer } from '../lib/kbd';
  import AskCard from './AskCard.svelte';
  import ResultRow from './ResultRow.svelte';

  const RECENT_KEY = 'hearth.recent-searches';
  const ALL = '__all';

  let query = $state('');
  let st = $state<QuickState | null>(null);
  let activeId = $state('');
  let input = $state<HTMLInputElement | null>(null);
  let drop = $state<HTMLDivElement | null>(null);
  let field = $state<HTMLDivElement | null>(null);
  let pos = $state({ top: 0, left: 0, width: 0 });
  let askNow = $state(0);
  let recent = $state<string[]>(readRecent());

  const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent);
  const hits = $derived(st ? quick(st.hits) : []);
  const ready = $derived(query.trim().length >= MIN_CHARS);
  const searching = $derived(!!st && st.pending.length > 0);
  const line = $derived(st ? quickStatus(st) : '');
  const nothing = $derived(ready && !!st && st.pending.length === 0 && hits.length === 0);
  // Rows in the order they are drawn: grouped by app then type, then the "See all" line.
  const groups = $derived.by(() => {
    const m = new Map<string, { key: string; label: string; app: string; hits: Hit[] }>();
    for (const h of hits) {
      const k = h.app + ':' + h.type;
      if (!m.has(k)) m.set(k, { key: k, label: h.typeLabel, app: h.appLabel, hits: [] });
      m.get(k)!.hits.push(h);
    }
    return [...m.values()];
  });
  const flatHits = $derived(groups.flatMap((g) => g.hits));
  const navIds = $derived([...flatHits.map((h) => h.app + ':' + h.id), ...(ready ? [ALL] : [])]);
  const keyOf = (h: Hit) => h.app + ':' + h.id;
  const opened = $derived(usearch.open);
  const multiApp = $derived(new Set(hits.map((h) => h.app)).size > 1);

  function readRecent(): string[] {
    try {
      return JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]').filter((x: unknown) => typeof x === 'string').slice(0, 6);
    } catch {
      return [];
    }
  }
  function remember(q: string) {
    q = q.trim();
    if (q.length < MIN_CHARS) return;
    recent = [q, ...recent.filter((r) => r.toLowerCase() !== q.toLowerCase())].slice(0, 6);
    try { localStorage.setItem(RECENT_KEY, JSON.stringify(recent)); } catch { /* private mode: it just is not kept */ }
  }

  $effect(() => {
    searchHook.open = () => { openSearch(); input?.focus(); input?.select(); };
    return () => { searchHook.open = undefined; };
  });

  // The old Notebook address lands here as /?search=<question>.
  $effect(() => {
    const u = new URL(router.current, location.origin);
    if (!u.searchParams.has('search')) return;
    const text = u.searchParams.get('search') ?? '';
    u.searchParams.delete('search');
    router.go(u.pathname + u.search, true);
    query = text;
    openSearch();
    input?.focus();
  });

  // On the search page the field carries the page's own question.
  $effect(() => {
    const u = new URL(router.current, location.origin);
    if (u.pathname === '/search' && !usearch.open) query = u.searchParams.get('q') ?? '';
  });

  function place() {
    if (!field) return;
    const r = field.getBoundingClientRect();
    const width = Math.min(Math.max(r.width, 34 * 16), window.innerWidth - 16);
    pos = { top: r.bottom + 6, left: Math.max(8, Math.min(r.left, window.innerWidth - width - 8)), width };
  }

  $effect(() => {
    if (!opened) return;
    place();
    const off = layer(() => { closeSearch(); input?.blur(); });
    const down = (e: PointerEvent) => {
      const t = e.target as Node;
      if (field?.contains(t) || drop?.contains(t)) return;
      closeSearch();
    };
    document.addEventListener('pointerdown', down, true);
    window.addEventListener('resize', place);
    return () => {
      off();
      document.removeEventListener('pointerdown', down, true);
      window.removeEventListener('resize', place);
      activeId = '';
    };
  });

  function onFocus() {
    openSearch();
  }

  // Each change to the text is a new search a moment after the last key; the one before it is given up.
  $effect(() => {
    const q = query.trim();
    if (!opened) return;
    if (q.length < MIN_CHARS) { st = null; return; }
    const ctl = new AbortController();
    const t = setTimeout(() => void runQuick(q, ctl.signal, (s) => (st = s)), 140);
    return () => { clearTimeout(t); ctl.abort(); };
  });

  // New results clear the highlight, so Enter means "see all" until the person arrows into the list.
  $effect(() => {
    void query;
    activeId = '';
  });

  $effect(() => {
    if (!activeId || !drop) return;
    drop.querySelector<HTMLElement>(`[data-nav="${CSS.escape(activeId)}"]`)?.scrollIntoView({ block: 'nearest' });
  });

  function move(by: number) {
    if (!navIds.length) return;
    const i = navIds.indexOf(activeId);
    activeId = i < 0 ? (by > 0 ? navIds[0] : navIds[navIds.length - 1]) : navIds[(i + by + navIds.length) % navIds.length];
  }

  /** Tab walks from group to group, so a long list is two keystrokes deep, not twelve. */
  function jumpGroup(by: number) {
    const starts = groups.map((g) => keyOf(g.hits[0]));
    if (ready) starts.push(ALL);
    if (!starts.length) return false;
    const cur = navIds.indexOf(activeId);
    const idxs = starts.map((s) => navIds.indexOf(s));
    let n = -1;
    if (by > 0) n = idxs.findIndex((i) => i > cur);
    else for (let k = idxs.length - 1; k >= 0; k--) if (idxs[k] < cur) { n = k; break; }
    if (n < 0) return false;
    activeId = starts[n];
    return true;
  }

  function seeAll() {
    const q = query.trim();
    if (!q) return;
    remember(q);
    closeSearch();
    input?.blur();
    router.go(searchURL(q, emptyFilters()));
  }

  function openHit(h: Hit, e?: MouseEvent) {
    remember(query);
    if (h.external) { if (!e) window.open(h.url, '_blank', 'noopener,noreferrer'); return; }
    e?.preventDefault();
    closeSearch();
    input?.blur();
    router.go(h.url);
  }

  function plain(e: MouseEvent) {
    return e.button === 0 && !e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey;
  }

  function onKey(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); move(1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); move(-1); }
    else if (e.key === 'Tab' && opened && ready && jumpGroup(e.shiftKey ? -1 : 1)) e.preventDefault();
    else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); askNow += 1; }
    else if (e.key === 'Enter') {
      e.preventDefault();
      const h = flatHits.find((x) => keyOf(x) === activeId);
      if (h) openHit(h);
      else seeAll();
    }
  }

  function useRecent(q: string) {
    query = q;
    input?.focus();
  }
</script>

<div class="us-field" class:open={opened} bind:this={field}>
  <label class="us-input en-abs__field">
    <svg class="us-glass en-abs__glass" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={APPBAR_ICONS.search} /></svg>
    <input
      class="en-abs__input"
      bind:this={input}
      bind:value={query}
      onfocus={onFocus}
      onkeydown={onKey}
      type="text"
      role="combobox"
      aria-expanded={opened}
      aria-controls="us-list"
      aria-activedescendant={activeId ? 'us-opt-' + navIds.indexOf(activeId) : undefined}
      aria-autocomplete="list"
      autocomplete="off"
      autocapitalize="off"
      spellcheck="false"
      enterkeyhint="search"
      placeholder="Search everything"
      aria-label="Search"
    />
    {#if opened}
      <button type="button" class="us-x" aria-label="Close search" onclick={() => { closeSearch(); input?.blur(); }}>
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">{@html iconPaths('close')}</svg>
      </button>
    {:else}
      <kbd class="us-kbd en-abs__kbd">{mac ? '⌘' : 'Ctrl'} K</kbd>
    {/if}
  </label>
  <div class="us-bar" class:on={searching && opened} aria-hidden="true"></div>

  {#if opened}
    <div class="us-drop" bind:this={drop} style:top={pos.top + 'px'} style:left={pos.left + 'px'} style:width={pos.width + 'px'} role="dialog" aria-label="Search results">
      <div class="us-scroll">
        <AskCard {query} {ready} {askNow} onUse={useRecent} />
        <div id="us-list" role="listbox" aria-label="Results">
          {#if !ready}
            {#if recent.length}
              <section class="us-recent" aria-label="Recent searches">
                <h3 class="us-gh"><span>Recent searches</span></h3>
                {#each recent as r (r)}
                  <button type="button" class="us-recent-row" onclick={() => useRecent(r)}>
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>
                    <span>{r}</span>
                  </button>
                {/each}
              </section>
            {:else}
              <p class="us-hint">Search tasks, documents, chat, mail, people, tickets and work orders. Ask a question to get an answer with sources.</p>
            {/if}
          {:else}
            {#each groups as g (g.key)}
              <section class="us-group" aria-label={g.label}>
                <h3 class="us-gh"><span>{g.label}</span>{#if multiApp}<span class="us-app">{g.app}</span>{/if}</h3>
                {#each g.hits as h (keyOf(h))}
                  <div data-nav={keyOf(h)}>
                    <ResultRow hit={h} compact active={activeId === keyOf(h)} id={'us-opt-' + navIds.indexOf(keyOf(h))}
                      onhover={() => (activeId = keyOf(h))} onopen={(e) => { if (h.external) { remember(query); return; } if (plain(e)) openHit(h, e); }} />
                  </div>
                {/each}
              </section>
            {/each}
            {#if searching && !hits.length}
              <div class="us-skel" aria-hidden="true">{#each [0, 1, 2, 3] as n (n)}<div class="us-skel-row"><i></i><b></b></div>{/each}</div>
            {/if}
            {#if nothing}
              <div class="us-none"><strong>Nothing found for “{query.trim()}”</strong><span>Try fewer words, or check the spelling.</span></div>
            {/if}
          {/if}
        </div>
      </div>
      {#if ready}
        <button type="button" class="us-all" class:active={activeId === ALL} data-nav={ALL} id={'us-opt-' + navIds.indexOf(ALL)} role="option" aria-selected={activeId === ALL}
          onmousemove={() => (activeId = ALL)} onclick={seeAll}>
          <span>See all results for “{query.trim()}”</span>
          <kbd>↵</kbd>
        </button>
      {/if}
      {#if ready || line}
      <div class="us-foot" class:quiet={!line}>
        <span class="us-status" role="status" aria-live="polite">{line}</span>
        <span class="us-keys"><kbd>↑</kbd><kbd>↓</kbd> move <kbd>Tab</kbd> next group <kbd>Esc</kbd> close</span>
      </div>
      {/if}
    </div>
  {/if}
</div>

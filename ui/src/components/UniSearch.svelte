<script lang="ts">
  import { router } from '../lib/router.svelte';
  import { usearch, openSearch, closeSearch } from '../lib/usearch.svelte';
  import { run, ordered, flat, status, marked, MIN_CHARS, type USearchState, type UItem } from '../lib/usearch';
  import { iconPaths } from '../lib/usearchicons';
  import { searchHook } from '../lib/searchhook';
  import { layer } from '../lib/kbd';
  import AskCard from './AskCard.svelte';

  let query = $state('');
  let st = $state<USearchState | null>(null);
  let activeId = $state('');
  let input = $state<HTMLInputElement | null>(null);
  let list = $state<HTMLDivElement | null>(null);
  let opener: HTMLElement | null = null;
  // Ctrl or Cmd with Enter asks the Notebook whatever is typed; the answer card counts these.
  let askNow = $state(0);

  const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent);
  let scope = $state<'all' | 'hearth' | 'ops'>('all');
  const everything = $derived(st ? ordered(st) : []);
  const countOf = (sys?: string) => everything.filter((g) => !sys || g.system === sys).reduce((n, g) => n + g.items.length, 0);
  // In All, each kind shows its first few so both systems are on screen; Hearth and EmberOps show a system's kinds whole.
  const groups = $derived(
    everything
      .filter((g) => scope === 'all' || g.system === scope)
      .map((g) => (scope === 'all' && g.items.length > 3 ? { ...g, items: g.items.slice(0, 3), more: g.items.length - 3 } : g)),
  );
  const items = $derived(flat(groups));
  const searching = $derived(!!st && st.pending.length > 0);
  const line = $derived(st ? status(st) : '');
  const ready = $derived(query.trim().length >= MIN_CHARS);
  const nothing = $derived(ready && !!st && st.pending.length === 0 && items.length === 0);

  // Ctrl or Cmd with K and "/" are the keyboard module's: it calls searchHook.open, and Escape closes the layer registered below.
  $effect(() => {
    searchHook.open = () => {
      opener = document.activeElement as HTMLElement | null;
      openSearch();
    };
    return () => { searchHook.open = undefined; };
  });

  // The old Notebook address lands here as /?search=<question>: the search bar opens with the question in it.
  $effect(() => {
    const u = new URL(router.current, location.origin);
    if (!u.searchParams.has('search')) return;
    const text = u.searchParams.get('search') ?? '';
    u.searchParams.delete('search');
    router.go(u.pathname + u.search, true);
    opener = document.activeElement as HTMLElement | null;
    openSearch();
    query = text;
  });

  function openFromButton(e: MouseEvent) {
    opener = e.currentTarget as HTMLElement;
    openSearch();
  }

  // The panel opening: focus the field, lock the page behind it. Closing: give focus back to where it came from.
  $effect(() => {
    if (!usearch.open) return;
    const root = document.documentElement;
    const was = root.style.overflow;
    root.style.overflow = 'hidden';
    const off = layer(() => closeSearch());
    return () => {
      root.style.overflow = was;
      off();
      st = null;
      scope = 'all';
      query = '';
      if (opener && opener.isConnected) opener.focus();
      opener = null;
    };
  });

  // The field takes the cursor the moment it is drawn, so keys typed straight after "/" are not lost.
  $effect(() => {
    if (usearch.open && input) input.focus();
  });

  // Each change to the text is a new search, a moment after the last key; the one before it is given up.
  $effect(() => {
    const q = query.trim();
    if (!usearch.open) return;
    if (q.length < MIN_CHARS) {
      st = null;
      return;
    }
    const ctl = new AbortController();
    const t = setTimeout(() => {
      void run(q, ctl.signal, (s) => (st = s));
    }, 160);
    return () => {
      clearTimeout(t);
      ctl.abort();
    };
  });

  // Keep the highlighted row valid as results arrive: stay on the one chosen, else start at the first.
  $effect(() => {
    if (!items.length) {
      activeId = '';
      return;
    }
    if (!items.some((i) => i.id === activeId)) activeId = items[0].id;
  });

  $effect(() => {
    if (!activeId || !list) return;
    list.querySelector<HTMLElement>(`[data-id="${CSS.escape(activeId)}"]`)?.scrollIntoView({ block: 'nearest' });
  });

  function move(by: number) {
    if (!items.length) return;
    const i = items.findIndex((x) => x.id === activeId);
    activeId = items[(i + by + items.length) % items.length].id;
  }

  function openItem(it: UItem, e?: Event) {
    if (it.external) {
      window.open(it.href, '_blank', 'noopener,noreferrer');
      return;
    }
    e?.preventDefault();
    closeSearch();
    router.go(it.href);
  }

  function onInputKey(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); move(1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); move(-1); }
    else if (e.key === 'Home' && items.length && e.ctrlKey) { e.preventDefault(); activeId = items[0].id; }
    else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); askNow += 1; }
    else if (e.key === 'Enter') {
      const it = items.find((x) => x.id === activeId);
      if (it) { e.preventDefault(); openItem(it); }
    }
  }

  function plainClick(e: MouseEvent) {
    return e.button === 0 && !e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey;
  }

  // The panel is drawn on the page itself, not inside the top bar: the bar is its own layer and would hold the panel under it.
  function portal(node: HTMLElement) {
    document.body.appendChild(node);
    return { destroy() { node.remove(); } };
  }

  const idx = (it: UItem) => items.findIndex((x) => x.id === it.id);
</script>

<button type="button" class="us-trigger" aria-label="Search Hearth and EmberOps" aria-haspopup="dialog" onclick={openFromButton}>
  <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html iconPaths('search')}</svg>
  <span class="us-trigger-text">Search</span>
  <kbd class="us-kbd">{mac ? '⌘' : 'Ctrl'} K</kbd>
</button>

{#if usearch.open}
<div class="us-root" use:portal>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="us-backdrop" onclick={closeSearch}></div>
  <div class="us-panel" class:compact={!ready} role="dialog" aria-modal="true" aria-label="Search Hearth and EmberOps">
    <div class="us-head">
      <svg class="us-glass" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html iconPaths('search')}</svg>
      <input
        bind:this={input}
        bind:value={query}
        onkeydown={onInputKey}
        type="text"
        role="combobox"
        aria-expanded={items.length > 0}
        aria-controls="us-list"
        aria-activedescendant={activeId ? `us-opt-${idx(items.find((x) => x.id === activeId) as UItem)}` : undefined}
        aria-autocomplete="list"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        enterkeyhint="go"
        placeholder="Search Hearth and EmberOps"
        aria-label="Search"
      />
      <kbd class="us-kbd us-esc">Esc</kbd>
      <button type="button" class="us-close" onclick={closeSearch} aria-label="Close search">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html iconPaths('close')}</svg>
      </button>
      <div class="us-bar" class:on={searching} aria-hidden="true"></div>
    </div>

    {#if ready && everything.length}
      <div class="us-scope" role="tablist" aria-label="Where to look">
        {#each [['all', 'All', countOf()], ['hearth', 'Hearth', countOf('hearth')], ['ops', 'EmberOps', countOf('ops')]] as [key, label, n] (key)}
          <button type="button" role="tab" class="us-chip" class:on={scope === key} aria-selected={scope === key} onclick={() => { scope = key as typeof scope; input?.focus(); }}>
            {label} <span>{n}</span>
          </button>
        {/each}
      </div>
    {/if}

    <div class="us-body" bind:this={list}>
      <AskCard query={query} {ready} {askNow} onUse={(t) => { query = t; input?.focus(); }} />
      <div id="us-list" role="listbox" aria-label="Results">
      {#if !ready}
        <div class="us-hint">
          <p>Find anything you can open, in one place.</p>
          <ul>
            <li><span>Hearth</span> tasks, documents, contacts, companies, deals, chat, mail and people</li>
            <li><span class="ops">EmberOps</span> work orders, assets, purchase orders, suppliers, customers, items and the knowledge base</li>
            <li><span>Notebook</span> ask a question and get an answer that names its sources</li>
          </ul>
        </div>
      {:else}
        {#each groups as g (g.key)}
          <section class="us-group" aria-label={g.label}>
            <h3 class="us-gh">
              <span>{g.label}</span>
              {#if g.system === 'ops'}<span class="us-tag">EmberOps</span>{/if}
              <span class="us-count">{#if 'more' in g}{g.items.length} of {g.items.length + (g as any).more}{:else}{g.items.length}{/if}</span>
            </h3>
            {#each g.items as it (it.id)}
              {#if it.external}
                <!-- svelte-ignore a11y_click_events_have_key_events -->
                <div class="us-row ops" class:active={it.id === activeId} role="option" aria-selected={it.id === activeId} id={`us-opt-${idx(it)}`} data-id={it.id}
                  onmousemove={() => (activeId = it.id)} onclick={() => openItem(it)} tabindex="-1">
                  <span class="us-ico ops"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html iconPaths(it.icon)}</svg></span>
                  <span class="us-text">
                    <span class="us-title">{@html marked(it.title)}</span>
                    {#if it.snippet}<span class="us-snip">{@html marked(it.snippet)}</span>{/if}
                  </span>
                  <span class="us-meta">{it.meta ?? ''}</span>
                  <a class="us-open" href={it.href} target="_blank" rel="noopener noreferrer" tabindex="-1" onclick={(e) => e.stopPropagation()}>
                    Open in EmberOps
                    <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html iconPaths('external')}</svg>
                  </a>
                </div>
              {:else}
                <a class="us-row" class:active={it.id === activeId} role="option" aria-selected={it.id === activeId} id={`us-opt-${idx(it)}`} data-id={it.id}
                  href={it.href} tabindex="-1" onmousemove={() => (activeId = it.id)} onclick={(e) => { if (plainClick(e)) openItem(it, e); }}>
                  <span class="us-ico"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html iconPaths(it.icon)}</svg></span>
                  <span class="us-text">
                    <span class="us-title">{@html marked(it.title)}</span>
                    {#if it.snippet}<span class="us-snip">{@html marked(it.snippet)}</span>{/if}
                  </span>
                  {#if it.meta}<span class="us-meta">{it.meta}</span>{/if}
                </a>
              {/if}
            {/each}
          </section>
        {/each}
        {#if nothing}
          <div class="us-none"><strong>Nothing found for “{query.trim()}”</strong><span>Try fewer words, or check the spelling.</span></div>
        {/if}
      {/if}
      </div>
    </div>

    <div class="us-foot" class:quiet={!line}>
      <span class="us-status" role="status" aria-live="polite">{line}</span>
      <span class="us-keys"><kbd>↑</kbd><kbd>↓</kbd> move <kbd>↵</kbd> open <kbd>Esc</kbd> close</span>
    </div>
  </div>
</div>
{/if}

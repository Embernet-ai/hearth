<script lang="ts">
  // Every Unicode emoji, found by name or keyword in the browser's languages, with skin tones, recents and frequents. Used for the
  // message composer and for reactions. The data is bundled with the app (lib/emoji); nothing is fetched from anyone else.
  import { onMount } from 'svelte';
  import { load, search, withTone, readPrefs, writePrefs, used, frequent, TONES, TONE_NAMES, GROUP_LABELS, GROUP_ICONS, type EmojiItem, type Prefs } from '../lib/emoji';

  let { onpick, below = false }: { onpick: (emoji: string) => void; below?: boolean } = $props();

  let items: EmojiItem[] = $state([]);
  let groups: string[] = $state([]);
  let wanted: string[] = $state(['en']);
  let ready = $state(false);
  let failed = $state(false);
  let q = $state('');
  let prefs: Prefs = $state(readPrefs());
  let tonesOpen = $state(false);
  let scroller: HTMLDivElement | undefined = $state();
  let searchEl: HTMLInputElement | undefined = $state();

  onMount(async () => {
    searchEl?.focus();
    try {
      const d = await load(typeof navigator !== 'undefined' ? navigator.languages ?? [navigator.language] : ['en']);
      items = d.items; groups = d.groups; wanted = d.langs; ready = true;
    } catch { failed = true; }
  });

  const byChar = $derived(new Map(items.map((i) => [i.char, i])));
  const hits = $derived(ready && q.trim() ? search(items, q, wanted) : []);
  const recentItems = $derived(prefs.recent.map((c) => byChar.get(c)).filter((x): x is EmojiItem => !!x).slice(0, 16));
  const frequentItems = $derived(frequent(prefs, 16).map((c) => byChar.get(c)).filter((x): x is EmojiItem => !!x));
  const sections = $derived(groups.map((g, gi) => ({ key: g, items: items.filter((i) => i.group === gi) })));

  function pick(it: EmojiItem) {
    const e = withTone(it, prefs.tone);
    prefs = used(prefs, it.tones ? e : it.char);
    writePrefs(prefs);
    onpick(e);
  }
  function setTone(n: number) { prefs = { ...prefs, tone: n }; writePrefs(prefs); tonesOpen = false; }
  function jump(g: string) { scroller?.querySelector(`[data-group="${g}"]`)?.scrollIntoView({ block: 'start' }); }
  function shown(it: EmojiItem) { return it.tones ? withTone(it, prefs.tone) : it.char; }
  function submitFirst(e: KeyboardEvent) { if (e.key === 'Enter' && hits[0]) { e.preventDefault(); e.stopPropagation(); pick(hits[0]); } }
</script>

<div class="emojipick" class:below role="dialog" aria-label="Emoji">
  <div class="ephead">
    <input bind:this={searchEl} type="search" bind:value={q} placeholder="Search emoji" aria-label="Search emoji by name or keyword" onkeydown={submitFirst} autocomplete="off" />
    <div class="eptone">
      <button type="button" class="ic" aria-label={'Skin tone: ' + TONE_NAMES[prefs.tone]} aria-expanded={tonesOpen} title="Skin tone" onclick={() => (tonesOpen = !tonesOpen)}>{prefs.tone ? '👋' + TONES[prefs.tone] : '👋'}</button>
      {#if tonesOpen}<div class="eptones" role="listbox" aria-label="Skin tone">{#each TONES as t, n}<button type="button" role="option" aria-selected={prefs.tone === n} class:on={prefs.tone === n} title={TONE_NAMES[n]} aria-label={TONE_NAMES[n]} onclick={() => setTone(n)}>{'👋' + t}</button>{/each}</div>{/if}
    </div>
  </div>
  {#if !q.trim()}
    <div class="eptabs" role="tablist" aria-label="Emoji groups">
      {#if recentItems.length}<button type="button" title="Recent" aria-label="Recent" onclick={() => jump('recent')}>🕘</button>{/if}
      {#each groups as g}<button type="button" title={GROUP_LABELS[g] ?? g} aria-label={GROUP_LABELS[g] ?? g} onclick={() => jump(g)}>{GROUP_ICONS[g] ?? '•'}</button>{/each}
    </div>
  {/if}
  <div class="epbody" bind:this={scroller}>
    {#if failed}
      <p class="muted small pad">The emoji list could not be loaded. Reload the page and try again.</p>
    {:else if !ready}
      <p class="muted small pad">Loading emoji</p>
    {:else if q.trim()}
      {#if hits.length}
        <div class="epgrid">{#each hits as it (it.i)}<button type="button" onclick={() => pick(it)} title={it.label} aria-label={it.label}>{shown(it)}</button>{/each}</div>
      {:else}<p class="muted small pad">No emoji for that. Try another word.</p>{/if}
    {:else}
      {#if recentItems.length}<p class="epgroup" data-group="recent">Recent</p><div class="epgrid">{#each recentItems as it (it.i)}<button type="button" onclick={() => pick(it)} title={it.label} aria-label={it.label}>{shown(it)}</button>{/each}</div>{/if}
      {#if frequentItems.length}<p class="epgroup">Frequently used</p><div class="epgrid">{#each frequentItems as it (it.i)}<button type="button" onclick={() => pick(it)} title={it.label} aria-label={it.label}>{shown(it)}</button>{/each}</div>{/if}
      {#each sections as s (s.key)}
        <p class="epgroup" data-group={s.key}>{GROUP_LABELS[s.key] ?? s.key}</p>
        <div class="epgrid">{#each s.items as it (it.i)}<button type="button" onclick={() => pick(it)} title={it.label} aria-label={it.label}>{shown(it)}</button>{/each}</div>
      {/each}
    {/if}
  </div>
</div>

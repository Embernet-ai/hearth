<script lang="ts">
  // Every Unicode emoji, found by name or keyword in the browser's languages, with skin tones, recents and frequents. Used for the
  // message composer and for reactions. The data is bundled with the app (lib/emoji); nothing is fetched from anyone else.
  import { onMount } from 'svelte';
  import { anchored } from '../lib/anchored';
  import { emojiImg } from '../lib/emojiimg';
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
    searchEl?.focus({ preventScroll: true });
    try {
      const d = await load(typeof navigator !== 'undefined' ? navigator.languages ?? [navigator.language] : ['en']);
      items = d.items; groups = d.groups; wanted = d.langs; ready = true;
    } catch { failed = true; }
  });

  // A recent or frequent emoji is kept exactly as it was sent, skin tone and all, so it is found by the base emoji or by any of its tones.
  const byChar = $derived(new Map(items.flatMap((i) => [[i.char, i] as [string, EmojiItem], ...(i.tones ?? []).map((t) => [t, i] as [string, EmojiItem])])));
  const hits = $derived(ready && q.trim() ? search(items, q, wanted) : []);
  const known = (c: string) => { const it = byChar.get(c); return it ? { it, c } : null; };
  const recentItems = $derived(prefs.recent.map(known).filter((x): x is { it: EmojiItem; c: string } => !!x).slice(0, 16));
  const frequentItems = $derived(frequent(prefs, 16).map(known).filter((x): x is { it: EmojiItem; c: string } => !!x));
  const sections = $derived(groups.map((g, gi) => ({ key: g, items: items.filter((i) => i.group === gi) })));

  function pick(it: EmojiItem) {
    const e = withTone(it, prefs.tone);
    prefs = used(prefs, it.tones ? e : it.char);
    writePrefs(prefs);
    onpick(e);
  }
  function pickKept(x: { it: EmojiItem; c: string }) {
    prefs = used(prefs, x.c);
    writePrefs(prefs);
    onpick(x.c);
  }
  function setTone(n: number) { prefs = { ...prefs, tone: n }; writePrefs(prefs); tonesOpen = false; }
  function jump(g: string) { scroller?.querySelector(`[data-group="${g}"]`)?.scrollIntoView({ block: 'start' }); }
  function shown(it: EmojiItem) { return it.tones ? withTone(it, prefs.tone) : it.char; }
  function submitFirst(e: KeyboardEvent) { if (e.key === 'Enter' && hits[0]) { e.preventDefault(); e.stopPropagation(); pick(hits[0]); } }
</script>

<div class="emojipick" class:below use:anchored={{ prefer: below ? 'below' : 'above', height: 420, width: 360, sheet: true }} role="dialog" aria-label="Emoji">
  <div class="ephead">
    <input bind:this={searchEl} type="search" bind:value={q} placeholder="Search emoji" aria-label="Search emoji by name or keyword" onkeydown={submitFirst} autocomplete="off" />
    <div class="eptone">
      <button type="button" class="ic" aria-label={'Skin tone: ' + TONE_NAMES[prefs.tone]} aria-expanded={tonesOpen} title="Skin tone" onclick={() => (tonesOpen = !tonesOpen)}>{@html emojiImg(prefs.tone ? '👋' + TONES[prefs.tone] : '👋')}</button>
      {#if tonesOpen}<div class="eptones" role="listbox" aria-label="Skin tone">{#each TONES as t, n}<button type="button" role="option" aria-selected={prefs.tone === n} class:on={prefs.tone === n} title={TONE_NAMES[n]} aria-label={TONE_NAMES[n]} onclick={() => setTone(n)}>{@html emojiImg('👋' + t)}</button>{/each}</div>{/if}
    </div>
  </div>
  {#if !q.trim()}
    <div class="eptabs" role="tablist" aria-label="Emoji groups">
      {#if recentItems.length}<button type="button" title="Recent" aria-label="Recent" onclick={() => jump('recent')}>{@html emojiImg('🕘')}</button>{/if}
      {#each groups as g}<button type="button" title={GROUP_LABELS[g] ?? g} aria-label={GROUP_LABELS[g] ?? g} onclick={() => jump(g)}>{@html emojiImg(GROUP_ICONS[g] ?? '•')}</button>{/each}
    </div>
  {/if}
  <div class="epbody" bind:this={scroller}>
    {#if failed}
      <p class="muted small pad">The emoji list could not be loaded. Reload the page and try again.</p>
    {:else if !ready}
      <p class="muted small pad">Loading emoji</p>
    {:else if q.trim()}
      {#if hits.length}
        <div class="epgrid">{#each hits as it (it.i)}<button type="button" onclick={() => pick(it)} title={it.label} aria-label={it.label}>{@html emojiImg(shown(it))}</button>{/each}</div>
      {:else}<p class="muted small pad">No emoji for that. Try another word.</p>{/if}
    {:else}
      {#if recentItems.length}<p class="epgroup" data-group="recent">Recent</p><div class="epgrid">{#each recentItems as x (x.c)}<button type="button" onclick={() => pickKept(x)} title={x.it.label} aria-label={x.it.label}>{@html emojiImg(x.c)}</button>{/each}</div>{/if}
      {#if frequentItems.length}<p class="epgroup">Frequently used</p><div class="epgrid">{#each frequentItems as x (x.c)}<button type="button" onclick={() => pickKept(x)} title={x.it.label} aria-label={x.it.label}>{@html emojiImg(x.c)}</button>{/each}</div>{/if}
      {#each sections as s (s.key)}
        <p class="epgroup" data-group={s.key}>{GROUP_LABELS[s.key] ?? s.key}</p>
        <div class="epgrid">{#each s.items as it (it.i)}<button type="button" onclick={() => pick(it)} title={it.label} aria-label={it.label}>{@html emojiImg(shown(it))}</button>{/each}</div>
      {/each}
    {/if}
  </div>
</div>

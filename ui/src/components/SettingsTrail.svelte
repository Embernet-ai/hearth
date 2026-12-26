<script lang="ts">
  // The way back from a page Settings opened: an arrow, "Settings > Work tools > Tags", Escape, and the browser's Back (each Settings link is a real
  // link, so Back already returns). It draws nothing on any page Settings did not open. A page outside /settings/ shows it only after a click
  // on a Settings link (settingsmap.ts), so People or Tags reached from the side panel stay as they were.
  import { onMount, untrack } from 'svelte';
  import Breadcrumbs from '../vendor/ember-ui/svelte/Breadcrumbs.svelte';
  import { layerDepth, isEditable, isOwned } from '../lib/kbd';
  import { entryFor, readFrom, trailFor, writeFrom, type From } from '../lib/settingsmap';

  let { title = '', epoch = 0 }: { title?: string; epoch?: number } = $props();
  let from = $state<From | null>(null);
  onMount(() => { from = readFrom(); });
  // Each page is drawn once per visit, so the address is read when the page changes.
  const path = $derived.by(() => { epoch; return typeof location === 'undefined' ? '' : location.pathname; });
  const trail = $derived(trailFor(path, from, title));
  // A Settings link remembers the tab it sits in. Going to any page that is not the one it opened forgets it.
  // Only a change of page forgets it: the click that sets it happens on Settings, before the page changes.
  let lastPath = '';
  $effect(() => {
    const p = path;
    untrack(() => {
      if (p !== lastPath && from && entryFor(p) !== entryFor(from.path)) { from = null; writeFrom(null); }
      lastPath = p;
    });
  });
  onMount(() => {
    const click = (e: MouseEvent) => {
      const a = (e.target as HTMLElement | null)?.closest?.('a.settinglink') as HTMLAnchorElement | null;
      if (!a) return;
      const tab = a.closest('[role="tabpanel"]')?.id.replace(/^settab-/, '');
      if (!tab) return;
      from = { path: new URL(a.href, location.origin).pathname, tab };
      writeFrom(from);
    };
    // Escape goes back when nothing else is open for it (a dialog or a menu takes it first) and the person is not typing.
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || layerDepth() > 0 || isEditable(e.target) || isOwned(e.target)) return;
      const back = document.querySelector<HTMLAnchorElement>('a[data-settings-back]');
      if (!back) return;
      e.preventDefault();
      back.click();
    };
    document.addEventListener('click', click, true);
    document.addEventListener('keydown', key);
    return () => { document.removeEventListener('click', click, true); document.removeEventListener('keydown', key); };
  });
</script>

{#if trail}
  <div class="settrail">
    <a class="settrail-back" href={trail.back} data-settings-back aria-label="Back to Settings" data-tip="Back to Settings">
      <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true" focusable="false"><path d="M12.5 4.5 7 10l5.5 5.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>
    </a>
    <Breadcrumbs items={trail.items} />
  </div>
{/if}

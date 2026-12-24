<script lang="ts">
  import type { Snippet } from 'svelte';
  let { title, collapsed = $bindable(false), side = 'right', children }: { title: string; collapsed?: boolean; side?: 'left' | 'right'; children: Snippet } = $props();
</script>
<aside class="en-side {side === 'left' ? 'en-side--left' : ''}" data-collapsed={collapsed} aria-label={title}>
  <div class="en-side__head">
    <span class="en-side__title">{title}</span>
    <button class="en-btn en-btn--ghost en-btn--icon en-btn--sm" aria-expanded={!collapsed} aria-label={collapsed ? `Expand ${title}` : `Collapse ${title}`} onclick={() => (collapsed = !collapsed)}>{(side === 'right') === !collapsed ? '\u203A' : '\u2039'}</button>
  </div>
  <div class="en-side__body">{@render children()}</div>
</aside>

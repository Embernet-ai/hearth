<script lang="ts" module>
  export type RailItem = { id: string; label: string; icon?: string; href?: string; badge?: number; group?: string };
</script>
<script lang="ts">
  import Icon, { ICONS } from './Icon.svelte';
  import type { Snippet } from 'svelte';
  let { items, current = '', collapsed = false, brand, foot, onnavigate }: { items: RailItem[]; current?: string; collapsed?: boolean; brand?: Snippet; foot?: Snippet; onnavigate?: (id: string) => void } = $props();
</script>
<nav class="en-rail" aria-label="Main">
  {#if brand}<div class="en-rail__brand">{@render brand()}</div>{/if}
  {#each items as it, i}
    {#if it.group && it.group !== items[i - 1]?.group}<div class="en-rail__group">{it.group}</div>{/if}
    <a class="en-rail__item" aria-label={it.label} href={it.href ?? `#${it.id}`} aria-current={current === it.id ? 'page' : undefined} title={collapsed ? it.label : undefined} onclick={() => onnavigate?.(it.id)}>
      <span class="en-rail__icon" aria-hidden="true">{#if it.icon && ICONS[it.icon]}<Icon name={it.icon} />{:else}{it.icon ?? it.label[0]}{/if}</span>
      <span class="en-rail__label">{it.label}</span>
      {#if it.badge}<span class="en-badge">{it.badge}</span>{/if}
    </a>
  {/each}
  {#if foot}<div class="en-rail__foot">{@render foot()}</div>{/if}
</nav>

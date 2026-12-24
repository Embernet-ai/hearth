<script lang="ts">
  import type { Snippet } from 'svelte';
  let { title = '', search = true, query = $bindable(''), placeholder = 'Search', onsearch, children }: { title?: string; search?: boolean; query?: string; placeholder?: string; onsearch?: (q: string) => void; children?: Snippet } = $props();
</script>
<header class="en-topbar">
  {#if title}<h1 class="en-topbar__title">{title}</h1>{/if}
  {#if search}
    <form class="en-search" role="search" onsubmit={(e) => { e.preventDefault(); onsearch?.(query); }}>
      <label class="en-sr" for="en-topsearch">{placeholder}</label>
      <input id="en-topsearch" class="en-input" type="search" {placeholder} bind:value={query} />
    </form>
  {/if}
  <span class="en-topbar__spacer"></span>
  {@render children?.()}
</header>

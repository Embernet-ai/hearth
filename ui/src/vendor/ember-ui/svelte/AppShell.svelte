<script lang="ts">
  import type { Snippet } from 'svelte';
  let { rail, top, side, children, railCollapsed = $bindable(false) }: { rail: Snippet; top: Snippet; side?: Snippet; children: Snippet; railCollapsed?: boolean } = $props();
</script>
<div class="en-shell" data-rail={railCollapsed ? 'collapsed' : 'expanded'}>
  {@render rail()}
  {@render top()}
  <div class="en-shell__body">
    <main class="en-shell__main">{@render children()}</main>
    {#if side}{@render side()}{/if}
  </div>
</div>

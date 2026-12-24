<script lang="ts">
  import type { Snippet } from 'svelte';
  let { title = '', children }: { title?: string; children: Snippet } = $props();
</script>
<section class="en-card">{#if title}<h3 class="en-card__title">{title}</h3>{/if}{@render children()}</section>

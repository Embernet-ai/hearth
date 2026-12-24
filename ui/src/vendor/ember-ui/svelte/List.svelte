<script lang="ts" generics="Item">
  import type { Snippet } from 'svelte';
  let { items, row, actions }: { items: Item[]; row: Snippet<[Item]>; actions?: Snippet<[Item]> } = $props();
</script>
<ul class="en-list">
  {#each items as it}
    <li class="en-list__row"><span class="en-list__main">{@render row(it)}</span>{#if actions}<span class="en-rowact">{@render actions(it)}</span>{/if}</li>
  {/each}
</ul>

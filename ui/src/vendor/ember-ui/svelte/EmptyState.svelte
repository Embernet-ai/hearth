<script lang="ts">
  import type { Snippet } from 'svelte';
  let { title, text = '', icon = '+', error = false, children }: { title: string; text?: string; icon?: string; error?: boolean; children?: Snippet } = $props();
</script>
<div class="en-empty {error ? 'en-empty--error' : ''}" role={error ? 'alert' : undefined}>
  <div class="en-empty__icon" aria-hidden="true">{error ? '!' : icon}</div>
  <h3 class="en-empty__title">{title}</h3>
  {#if text}<p class="en-empty__text">{text}</p>{/if}
  {@render children?.()}
</div>

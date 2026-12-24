<script lang="ts">
  import type { Snippet } from 'svelte';
  let { label, help = '', error = '', id, children }: { label: string; help?: string; error?: string; id: string; children: Snippet<[{ id: string; describedby: string | undefined; invalid: boolean }]> } = $props();
  const describedby = $derived([help && `${id}-help`, error && `${id}-err`].filter(Boolean).join(' ') || undefined);
</script>
<div class="en-field">
  <label class="en-label" for={id}>{label}</label>
  {@render children({ id, describedby, invalid: !!error })}
  {#if error}<span class="en-error" id="{id}-err" role="alert">{error}</span>{/if}
  {#if help && !error}<span class="en-help" id="{id}-help">{help}</span>{/if}
</div>

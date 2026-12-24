<script lang="ts">
  let { value = $bindable(''), type = 'text', label, help = '', error = '', id, multiline = false, ...rest }: {
    value?: string; type?: string; label: string; help?: string; error?: string; id: string; multiline?: boolean; [k: string]: unknown;
  } = $props();
  const describedby = $derived([help && !error && `${id}-help`, error && `${id}-err`].filter(Boolean).join(' ') || undefined);
</script>
<div class="en-field">
  <label class="en-label" for={id}>{label}</label>
  {#if multiline}
    <textarea class="en-textarea" {id} bind:value aria-invalid={error ? 'true' : undefined} aria-describedby={describedby} {...rest}></textarea>
  {:else}
    <input class="en-input" {id} {type} bind:value aria-invalid={error ? 'true' : undefined} aria-describedby={describedby} {...rest} />
  {/if}
  {#if error}<span class="en-error" id="{id}-err" role="alert">{error}</span>{:else if help}<span class="en-help" id="{id}-help">{help}</span>{/if}
</div>

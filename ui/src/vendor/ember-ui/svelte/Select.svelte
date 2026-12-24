<script lang="ts">
  let { value = $bindable(''), options, label, help = '', error = '', id, ...rest }: {
    value?: string; options: { value: string; label: string }[]; label: string; help?: string; error?: string; id: string; [k: string]: unknown;
  } = $props();
</script>
<div class="en-field">
  <label class="en-label" for={id}>{label}</label>
  <select class="en-select" {id} bind:value aria-invalid={error ? 'true' : undefined} {...rest}>
    {#each options as o}<option value={o.value}>{o.label}</option>{/each}
  </select>
  {#if error}<span class="en-error" role="alert">{error}</span>{:else if help}<span class="en-help">{help}</span>{/if}
</div>

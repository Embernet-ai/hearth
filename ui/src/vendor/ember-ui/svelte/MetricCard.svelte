<script lang="ts">
  let { label, value, delta = '', down = false }: { label: string; value: string; delta?: string; down?: boolean } = $props();
</script>
<div class="en-card en-metric"><span class="en-metric__label">{label}</span><span class="en-metric__value">{value}</span>{#if delta}<span class="en-metric__delta {down ? 'en-metric__delta--down' : ''}">{delta}</span>{/if}</div>

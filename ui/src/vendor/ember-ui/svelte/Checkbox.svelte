<script lang="ts">
  let { checked = $bindable(false), label, ...rest }: { checked?: boolean; label: string; [k: string]: unknown } = $props();
</script>
<label class="en-check"><input type="checkbox" bind:checked {...rest} /><span>{label}</span></label>

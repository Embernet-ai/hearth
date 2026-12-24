<script lang="ts">
  let { checked = $bindable(false), label, ...rest }: { checked?: boolean; label: string; [k: string]: unknown } = $props();
</script>
<label class="en-switch"><input type="checkbox" role="switch" bind:checked {...rest} /><span class="en-switch__track"></span><span>{label}</span></label>

<script lang="ts">
  let { count }: { count: number } = $props();
</script>
<span class="en-badge" aria-label="{count} unread">{count > 99 ? '99+' : count}</span>

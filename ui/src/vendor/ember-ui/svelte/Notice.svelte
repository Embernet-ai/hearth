<script lang="ts">
  import type { Snippet } from 'svelte';
  let { tone = 'info', children }: { tone?: 'info' | 'ok' | 'warn' | 'crit'; children: Snippet } = $props();
</script>
<div class="en-notice {tone !== 'info' ? `en-notice--${tone}` : ''}" role={tone === 'crit' ? 'alert' : 'status'}>{@render children()}</div>

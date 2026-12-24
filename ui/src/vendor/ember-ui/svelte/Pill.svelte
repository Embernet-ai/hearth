<script lang="ts">
  import type { Snippet } from 'svelte';
  let { tone = 'neutral', plain = false, children }: { tone?: 'neutral' | 'ok' | 'warn' | 'crit' | 'info' | 'accent'; plain?: boolean; children?: Snippet } = $props();
</script>
<span class="en-pill {tone !== 'neutral' ? `en-pill--${tone}` : ''} {plain ? 'en-pill--plain' : ''}">{@render children?.()}</span>

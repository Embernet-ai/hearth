<script lang="ts">
  import { toasts, dismiss } from './toasts.svelte';
  let { static: isStatic = false }: { static?: boolean } = $props();
</script>
<div class="en-toasts" style:position={isStatic ? 'static' : undefined} aria-live="polite">
  {#each toasts.list as t (t.id)}
    <div class="en-toast {t.tone !== 'info' ? `en-toast--${t.tone}` : ''}" role={t.tone === 'crit' ? 'alert' : 'status'}>
      <span class="en-toast__text">{t.text}</span>
      <button class="en-btn en-btn--ghost en-btn--icon en-btn--sm" aria-label="Dismiss" onclick={() => dismiss(t.id)}>&times;</button>
    </div>
  {/each}
</div>

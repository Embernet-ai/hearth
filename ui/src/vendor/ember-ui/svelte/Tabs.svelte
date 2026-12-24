<script lang="ts">
  import type { Snippet } from 'svelte';
  let { tabs, value = $bindable(), panel }: { tabs: { id: string; label: string; disabled?: boolean }[]; value?: string; panel?: Snippet<[string]> } = $props();
  let cur = $derived(value ?? tabs[0]?.id ?? '');
  function key(e: KeyboardEvent) {
    const enabled = tabs.filter((t) => !t.disabled);
    const i = enabled.findIndex((t) => t.id === cur);
    let n = i;
    if (e.key === 'ArrowRight') n = (i + 1) % enabled.length;
    else if (e.key === 'ArrowLeft') n = (i - 1 + enabled.length) % enabled.length;
    else if (e.key === 'Home') n = 0;
    else if (e.key === 'End') n = enabled.length - 1;
    else return;
    e.preventDefault();
    value = enabled[n]!.id;
    queueMicrotask(() => (document.getElementById(`en-tab-${value}`) as HTMLElement | null)?.focus());
  }
</script>
<div class="en-tabs" role="tablist" tabindex="-1" onkeydown={key}>
  {#each tabs as t}
    <button class="en-tab" role="tab" id="en-tab-{t.id}" aria-selected={cur === t.id} aria-controls="en-panel-{t.id}" tabindex={cur === t.id ? 0 : -1} disabled={t.disabled} onclick={() => (value = t.id)}>{t.label}</button>
  {/each}
</div>
{#if panel}<div class="en-tabpanel" role="tabpanel" id="en-panel-{cur}" aria-labelledby="en-tab-{cur}">{@render panel(cur)}</div>{/if}

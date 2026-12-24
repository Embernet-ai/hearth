<script lang="ts">
  import type { Snippet } from 'svelte';
  let { open = $bindable(false), title, children, footer, inline = false }: { open?: boolean; title: string; children: Snippet; footer?: Snippet; inline?: boolean } = $props();
  let el: HTMLDialogElement | undefined = $state();
  $effect(() => {
    if (inline || !el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  });
</script>
{#if inline}
  <div class="en-dialog en-dialog--static" role="dialog" aria-label={title}>
    <div class="en-dialog__head"><h2 class="en-dialog__title">{title}</h2></div>
    <div class="en-dialog__body">{@render children()}</div>
    {#if footer}<div class="en-dialog__foot">{@render footer()}</div>{/if}
  </div>
{:else}
  <dialog class="en-dialog" bind:this={el} aria-label={title} onclose={() => (open = false)} onclick={(e) => { if (e.target === el) open = false; }}>
    <div class="en-dialog__head"><h2 class="en-dialog__title">{title}</h2><button class="en-btn en-btn--ghost en-btn--icon en-btn--sm" aria-label="Close" onclick={() => (open = false)}>&times;</button></div>
    <div class="en-dialog__body">{@render children()}</div>
    {#if footer}<div class="en-dialog__foot">{@render footer()}</div>{/if}
  </dialog>
{/if}

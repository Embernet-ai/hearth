<script lang="ts">
  import { isSheetKey, keyCaps, groupShortcuts, isMac } from './shortcuts.js';
  // The keyboard shortcuts sheet, the same in Hearth, EmberOps and Thoth. An app hands it its own list: either `groups`
  // ([{ title, items: [{ keys, label }] }]) or a flat `shortcuts` list ([{ keys, label, group }]). "?" opens it unless a person is typing in a
  // field. An app that already routes "?" itself passes listen={false} and sets `open`.
  let { open = $bindable(false), groups = undefined, shortcuts = undefined, title = 'Keyboard shortcuts', listen = true, inline = false }: {
    open?: boolean;
    groups?: { title: string; items: { keys: string; label: string }[] }[];
    shortcuts?: { keys: string; label: string; group?: string }[];
    title?: string;
    listen?: boolean;
    inline?: boolean;
  } = $props();
  let el: HTMLDialogElement | undefined = $state();
  const mac = isMac();
  const shown = $derived(groups ?? groupShortcuts(shortcuts ?? []));
  $effect(() => {
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  });
  function onkey(e: KeyboardEvent) {
    if (listen && isSheetKey(e)) { e.preventDefault(); open = !open; }
  }
</script>
<svelte:window onkeydown={onkey} />
{#snippet sheet()}
  <div class="en-dialog__head"><h2 class="en-dialog__title">{title}</h2><button type="button" class="en-btn en-btn--ghost en-btn--icon en-btn--sm" aria-label="Close" onclick={() => (open = false)}>&times;</button></div>
  <div class="en-dialog__body" data-testid="shortcut-sheet">
    {#each shown as g (g.title)}
      <h3 class="en-shortcuts__group">{g.title}</h3>
      <dl class="en-shortcuts__list">
        {#each g.items as r (r.keys + r.label)}
          <dt>{#each keyCaps(r.keys, mac) as k, i (i)}{#if i > 0}<span class="en-shortcuts__plus">+</span>{/if}<kbd class="en-kbd">{k}</kbd>{/each}</dt>
          <dd>{r.label}</dd>
        {/each}
      </dl>
    {/each}
  </div>
{/snippet}
{#if inline}
  <div class="en-dialog en-dialog--static en-shortcuts" role="dialog" aria-label={title}>{@render sheet()}</div>
{:else}
<dialog class="en-dialog en-shortcuts" bind:this={el} aria-label={title} onclose={() => (open = false)} onclick={(e) => { if (e.target === el) open = false; }}>
  {#if open}{@render sheet()}{/if}
</dialog>
{/if}

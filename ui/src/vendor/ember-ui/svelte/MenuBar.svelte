<script lang="ts" module>
  export type MenuItem = { label: string; shortcut?: string; disabled?: boolean; danger?: boolean; separator?: boolean; onselect?: () => void };
</script>
<script lang="ts">
  let { menus }: { menus: { label: string; items: MenuItem[] }[] } = $props();
  let openIdx = $state(-1);
  let root: HTMLElement | undefined = $state();
  function pick(it: MenuItem) { openIdx = -1; it.onselect?.(); }
  function outside(e: MouseEvent) { if (root && !root.contains(e.target as Node)) openIdx = -1; }
  function key(e: KeyboardEvent) {
    if (e.key === 'Escape') openIdx = -1;
    if (e.key === 'ArrowRight' && openIdx >= 0) openIdx = (openIdx + 1) % menus.length;
    if (e.key === 'ArrowLeft' && openIdx >= 0) openIdx = (openIdx - 1 + menus.length) % menus.length;
  }
</script>
<svelte:window onclick={outside} />
<div class="en-menubar" role="menubar" tabindex="-1" bind:this={root} onkeydown={key}>
  {#each menus as m, i}
    <div class="en-menubar__item">
      <button class="en-menubar__btn" role="menuitem" aria-haspopup="menu" aria-expanded={openIdx === i} onclick={() => (openIdx = openIdx === i ? -1 : i)} onmouseenter={() => { if (openIdx >= 0) openIdx = i; }}>{m.label}</button>
      <div class="en-menu" role="menu" hidden={openIdx !== i}>
        {#each m.items as it}
          {#if it.separator}<div class="en-menusep" role="separator"></div>
          {:else}<button class="en-menuitem {it.danger ? 'en-menuitem--danger' : ''}" role="menuitem" disabled={it.disabled} onclick={() => pick(it)}><span>{it.label}</span>{#if it.shortcut}<kbd>{it.shortcut}</kbd>{/if}</button>{/if}
        {/each}
      </div>
    </div>
  {/each}
</div>

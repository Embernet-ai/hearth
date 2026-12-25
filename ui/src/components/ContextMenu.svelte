<script lang="ts">
  // The one context menu of Hearth: what opens when you right-click a task, a file or a chat message, or press and hold on a phone.
  // It sits where the pointer was, flips to the side with room, becomes a sheet from the bottom on a phone, and closes on Escape or
  // a click anywhere else. Items are a list; an item with `more` opens a panel of its own (a date, a person) drawn by the caller's
  // `panel` snippet, with a back button. The server decides what a person may do, so a caller leaves out what it knows is refused and
  // shows the server's reason when it refuses anyway.
  import type { Snippet } from 'svelte';
  import { anchored } from '../lib/anchored';
  import { layer } from '../lib/kbd';

  export interface CtxItem {
    id: string;
    label: string;
    hint?: string; // a short line under the label
    danger?: boolean;
    disabled?: boolean;
    more?: boolean; // opens a panel instead of acting
    sep?: boolean; // a rule above this item
  }
  let { at, label = 'Menu', items, onpick, onclose, panel, title }: {
    at: { x: number; y: number } | null;
    label?: string;
    items: CtxItem[];
    onpick: (id: string) => void;
    onclose: () => void;
    panel?: Snippet<[string, () => void, () => void]>; // (view, back, close)
    title?: string; // shown above the items on a phone, where the sheet covers the row it came from
  } = $props();

  let view = $state('');
  let opened = 0;
  const key = $derived(at ? at.x * 100003 + at.y : 0);
  $effect(() => { if (at) { view = ''; opened = Date.now(); } });
  $effect(() => { if (at) return layer(() => onclose()); });

  // The click that ends a long press lands where the finger is, which by then is on the menu. It belongs to the press that opened the
  // menu, so a click whose press began before the menu was there is not a choice. A keyboard click (detail 0) always is.
  let lastDown = 0;
  function pick(it: CtxItem, e?: MouseEvent) {
    if (it.disabled) return;
    if (e && e.detail > 0 && lastDown < opened) return;
    if (it.more) { view = it.id; return; }
    onpick(it.id);
  }
  function keys(e: KeyboardEvent) {
    const list = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])')];
    if (!list.length) return;
    const i = list.indexOf(document.activeElement as HTMLElement);
    if (e.key === 'ArrowDown') { e.preventDefault(); list[(i + 1) % list.length].focus(); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); list[(i - 1 + list.length) % list.length].focus(); }
    else if (e.key === 'Home') { e.preventDefault(); list[0].focus(); }
    else if (e.key === 'End') { e.preventDefault(); list[list.length - 1].focus(); }
  }
  // On a phone the sheet sits on the bottom edge of what the person sees. When a page is wider than the screen the browser lays it out wider
  // than the screen, and the bottom of the layout is not the bottom of the screen, so the sheet follows the visible part.
  function sheetFit(node: HTMLElement, _again?: unknown) {
    const fit = () => {
      const vv = window.visualViewport;
      if (!vv || !window.matchMedia('(max-width: 800px)').matches) return;
      const out = Math.abs(window.innerWidth - vv.width) > 1 || Math.abs(window.innerHeight - vv.height) > 1;
      if (!out) return;
      node.style.cssText = `left:${vv.offsetLeft}px;right:auto;width:${vv.width}px;top:auto;bottom:${window.innerHeight - (vv.offsetTop + vv.height)}px`;
    };
    const later = () => requestAnimationFrame(fit);
    later();
    const vv = window.visualViewport;
    vv?.addEventListener('resize', later); vv?.addEventListener('scroll', later);
    window.addEventListener('resize', later); document.addEventListener('scroll', later, true);
    return { update() { later(); }, destroy() { vv?.removeEventListener('resize', later); vv?.removeEventListener('scroll', later); window.removeEventListener('resize', later); document.removeEventListener('scroll', later, true); } };
  }
  function focusFirst(n: HTMLElement) { queueMicrotask(() => n.querySelector<HTMLElement>('[role="menuitem"]:not([disabled]), input, select')?.focus({ preventScroll: true })); }
  // A click or touch outside closes it. The press that opened a menu on a phone ends with a click of its own, so the first moments are ignored.
  function outside(e: Event) {
    lastDown = Date.now();
    if (!at || Date.now() - opened < 400) return;
    if (!(e.target as HTMLElement).closest('.ctxm, .ctxpt')) onclose();
  }
  const back = () => { view = ''; };
</script>

<svelte:window onpointerdown={outside} oncontextmenu={(e) => { if (at && Date.now() - opened > 400 && !(e.target as HTMLElement).closest('.ctxm, .ctxpt')) onclose(); }} />

{#if at}
  <div class="ctxpt" style={`left:${at.x}px;top:${at.y}px`}>
    <div class="ctxm ctxmenu" role="menu" aria-label={label} tabindex="-1" onkeydown={keys} use:anchored={{ prefer: 'below', align: 'start', width: 248, key: key + ':' + view, sheet: true }} use:sheetFit={key + ':' + view} use:focusFirst data-ctx-menu>
      {#if title}<p class="ctxt">{title}</p>{/if}
      {#if view && panel}
        <button type="button" class="hc-ctxi hc-ctxback" role="menuitem" onclick={back}><span aria-hidden="true">&#8249;</span> {items.find((i) => i.id === view)?.label ?? 'Back'}</button>
        <div class="ctxpanel">{@render panel(view, back, onclose)}</div>
      {:else}
        {#each items as it (it.id)}
          {#if it.sep}<hr>{/if}
          <button type="button" role="menuitem" class="hc-ctxi" class:danger={it.danger} disabled={it.disabled} aria-haspopup={it.more ? 'true' : undefined} data-ctx={it.id} onclick={(e) => pick(it, e)}>
            <span class="ctxl">{it.label}{#if it.hint}<small>{it.hint}</small>{/if}</span>
            {#if it.more}<span class="ctxmore" aria-hidden="true">&#8250;</span>{/if}
          </button>
        {/each}
      {/if}
    </div>
  </div>
{/if}

<style>
  .ctxpt { position: fixed; width: 1px; height: 1px; z-index: 80; }
  .ctxm { z-index: 80; min-width: 200px; background: var(--panel); color: var(--fg); border: 1px solid var(--line); border-radius: 10px; padding: 6px; box-shadow: var(--shadow-pop); display: flex; flex-direction: column; gap: 0; font-size: 14px; }
  .ctxm :global(.hc-ctxi) { display: flex; align-items: center; justify-content: space-between; gap: 8px; width: 100%; text-align: left; background: none; border: 0; color: inherit; font: inherit; padding: 8px 10px; border-radius: 6px; cursor: pointer; min-height: 36px; }
  .ctxm :global(.hc-ctxi:hover:not(:disabled)), .ctxm :global(.hc-ctxi:focus-visible) { background: var(--hover); outline: none; }
  .ctxm :global(.hc-ctxi:disabled) { color: var(--muted); cursor: default; opacity: 1; }
  .ctxm :global(.hc-ctxi.danger) { color: var(--danger, #D92D20); }
  .ctxl { display: flex; flex-direction: column; min-width: 0; }
  .ctxl small { color: var(--muted); font-size: 12px; }
  .ctxmore { color: var(--muted); font-size: 18px; line-height: 1; }
  .ctxm hr { border: 0; border-top: 1px solid var(--line); margin: 4px 0; width: 100%; }
  .ctxt { display: none; margin: 2px 10px 6px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ctxm :global(.hc-ctxback) { font-weight: 600; justify-content: flex-start; }
  .ctxpanel { display: flex; flex-direction: column; gap: 4px; padding: 4px 4px 6px; max-height: 60vh; overflow-y: auto; }
  .ctxpanel :global(input), .ctxpanel :global(select) { width: 100%; box-sizing: border-box; }
  
  /* What a caller draws inside a panel: a row you can press, with a tick column in front, and the line that says what just happened. */
  .ctxm :global(.hc-ctxrow) { display: flex; align-items: center; justify-content: flex-start; gap: 8px; width: 100%; text-align: left; background: none; border: 0; color: inherit; font: inherit; padding: 8px 10px; border-radius: 6px; cursor: pointer; min-height: 36px; }
  .ctxm :global(.hc-ctxrow:hover:not(:disabled)), .ctxm :global(.hc-ctxrow:focus-visible) { background: var(--hover); outline: none; }
  .ctxm :global(.hc-ctxrow:disabled) { color: var(--muted); cursor: default; opacity: 1; }
  .ctxm :global(.ctxck) { width: 14px; flex: none; color: var(--accent); }
  :global(.ctxnote) { position: fixed; left: 50%; bottom: 24px; transform: translateX(-50%); z-index: 90; margin: 0; max-width: calc(100vw - 32px); background: var(--panel); color: var(--fg); border: 1px solid var(--line-strong, var(--line)); border-radius: 10px; padding: 10px 16px; box-shadow: var(--shadow-pop); font-size: 14px; }
  /* A phone gets a sheet from the bottom edge, with room for a thumb. */
  @media (max-width: 800px) {
    .ctxpt { inset: auto 0 0 0 !important; width: auto; height: auto; position: fixed; left: 0 !important; top: auto !important; }
    .ctxm { position: fixed; left: 0; right: 0; bottom: 0; width: auto; max-height: 75vh; overflow-y: auto; border-radius: 14px 14px 0 0; padding: 10px 10px calc(14px + env(safe-area-inset-bottom)); box-shadow: 0 -8px 30px rgb(0 0 0 / 0.28); }
    .ctxm :global(.hc-ctxi), .ctxm :global(.hc-ctxrow) { min-height: 48px; font-size: 16px; }
    .ctxpt::before { content: ''; position: fixed; inset: 0; background: rgb(0 0 0 / 0.35); z-index: -1; }
    .ctxt { display: block; }
  }
</style>

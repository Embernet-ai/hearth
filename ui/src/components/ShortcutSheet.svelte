<script lang="ts">
  import { kbdui } from '../lib/kbdui.svelte';
  import { shortcuts, layer, type Shortcut } from '../lib/kbd';
  import { keyCaps } from '../lib/keycaps';

  // "?": every shortcut that works on this screen, read from what the screen registered while it is open, so the sheet cannot list a
  // key that does nothing.
  let el = $state<HTMLDialogElement | null>(null);
  let list = $state<Shortcut[]>([]);
  $effect(() => {
    if (kbdui.sheet) return layer(() => (kbdui.sheet = false));
  });
  $effect(() => {
    if (!el) return;
    if (kbdui.sheet && !el.open) {
      list = shortcuts();
      el.showModal();
    }
    if (!kbdui.sheet && el.open) el.close();
  });
  const groups = $derived.by(() => {
    const m = new Map<string, Shortcut[]>();
    for (const s of list) m.set(s.group ?? 'On every screen', [...(m.get(s.group ?? 'On every screen') ?? []), s]);
    return [...m.entries()];
  });
  const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
</script>

<dialog bind:this={el} class="kbdsheet" aria-label="Keyboard shortcuts" onclose={() => (kbdui.sheet = false)} oncancel={() => (kbdui.sheet = false)}>
  {#if kbdui.sheet}
    <div class="kh"><h2>Keyboard shortcuts</h2><button type="button" class="small" onclick={() => (kbdui.sheet = false)}>Close</button></div>
    <div class="kb" data-testid="shortcut-sheet">
      {#each groups as [g, rows] (g)}
        <h3>{g}</h3>
        <dl>
          {#each rows as r (r.keys + r.label)}
            <dt>{#each keyCaps(r.keys, mac) as k, i (i)}{#if i > 0}<span class="plus">+</span>{/if}<kbd>{k}</kbd>{/each}</dt>
            <dd>{r.label}</dd>
          {/each}
        </dl>
      {/each}
    </div>
  {/if}
</dialog>

<style>
  .kbdsheet { border: 1px solid var(--line, #444); border-radius: 12px; padding: 0; width: min(520px, calc(100vw - 24px)); max-height: calc(100dvh - 48px); overflow: auto; background: var(--panel, #1c1c1c); color: inherit; }
  .kbdsheet::backdrop { background: rgb(0 0 0 / 0.5); }
  .kh { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 14px 16px; border-bottom: 1px solid var(--line, #444); }
  .kh h2 { font-size: 16px; margin: 0; }
  .kb { padding: 12px 16px 16px; }
  h3 { font-size: 12px; text-transform: uppercase; letter-spacing: 0.07em; opacity: 0.7; margin: 12px 0 6px; }
  dl { display: grid; grid-template-columns: minmax(120px, auto) 1fr; gap: 6px 16px; margin: 0; align-items: center; }
  dt { display: flex; gap: 4px; align-items: center; flex-wrap: wrap; }
  dd { margin: 0; }
  kbd { font-family: ui-monospace, monospace; font-size: 12px; padding: 2px 7px; border: 1px solid var(--line, #555); border-bottom-width: 2px; border-radius: 6px; }
  .plus { opacity: 0.6; font-size: 12px; }
</style>

<script lang="ts">
  import { halyardAsked } from '../lib/halyardembed';
  import type { Envelope } from '../lib/types';
    import { post } from '../lib/api';
  import Rail from './Rail.svelte';
  import Topbar from './Topbar.svelte';
  import CrmBar from './CrmBar.svelte';
  import SettingsTrail from './SettingsTrail.svelte';
  import { crmBarOn } from '../lib/crmbar';
  import { view } from '../views';
  import { loadAssets, announce } from '../lib/assets';
  import { navOpen, setNavOpen } from '../lib/store';
  import { fills } from '../lib/fill';
  import { tick } from 'svelte';
  import ShortcutSheet from './ShortcutSheet.svelte';
  import { actions, install as installKeys, layer, pasteTarget, shortcut } from '../lib/kbd';
  import { kbdui } from '../lib/kbdui.svelte';
  import { openSearch } from '../lib/searchhook';
  import { fileInputFor, fillInput, POPOVER_DETAILS } from '../lib/filepaste';

  let { env, epoch, onEnv, onSignOut }: { env: Envelope; epoch: number; onEnv: (e: Envelope, url: string) => void; onSignOut: () => void } = $props();
  let menuOpen = $state(false);
  // The side panel folds away on a wide screen so the page has the whole width, and comes back with the same button. Remembered per browser.
  let railHidden = $state(navOpen('rail-hidden', false));
  const toggleRail = () => { railHidden = !railHidden; setNavOpen('rail-hidden', railHidden); };
  // EmberOps and Thoth show the chat in a frame. The chat then fills the frame with no menu or top bar of its own, because the page around it has its own.
  // Decided in the browser once the page is up: a server-drawn page has no window, and a hard load must not differ from what hydrates.
  let framed = $state(false);
  $effect(() => { framed = typeof window !== 'undefined' && window.self !== window.top; });
  const pg = $derived(env.page);
  const View = $derived(view(env.template));
  // The desktop client shows an editor on its own, with Hearth's menu and top bar left out: the address carries ?embed=1.
  let editorOnly = $state(false);
  $effect(() => { editorOnly = typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('embed') === '1' && (env.template === 'write' || env.template === 'sheet' || env.template === 'slide'); });
  // Inside Halyard the editor holds the keyboard, so Ctrl+1 to 7 (the window's tool keys) go up to the window.
  $effect(() => {
    if (!(editorOnly || halyardAsked) || window.self === window.top) return;
    const up = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && /^[1-7]$/.test(e.key)) { e.preventDefault(); window.parent.postMessage({ halyard: 'tool', key: e.key }, '*'); }
    };
    window.addEventListener('keydown', up, true);
    return () => window.removeEventListener('keydown', up, true);
  });
  // Halyard on a phone draws the chat as the whole page of its own web view, not in a frame, and says so with ?embed=1 once, when it opens the
  // address. The question is asked once and kept, because the chat moves between conversations without that query.
  let asked = $state(false);
  $effect(() => { if (halyardAsked) asked = true; });
  const embed = $derived(editorOnly || ((framed || asked) && (env.template === 'channel' || env.template === 'channels' || env.template === 'calendar')));
  const fill = $derived(fills(env.template));
  // Documents, Sheets and Slides take everything below the top bar and right of the rail (editors.css).
  const ed = $derived(env.template === 'write' || env.template === 'sheet' || env.template === 'slide');

  let mainEl = $state<HTMLElement | null>(null);
  // After each page is drawn, tell the behavior scripts there is new markup to set up.
  $effect(() => {
    const assets = env.assets;
    epoch;
    // After the page is drawn and the behavior scripts have loaded: on a hard load the scripts are still arriving when the page draws,
    // and the signal they listen for would otherwise be missed.
    Promise.all([tick(), loadAssets(assets)]).then(() => announce(mainEl));
  });

  // What live.js needs to know about this page: the build that drew it (a different one reported later means reload) and the
  // document it shows (its comments arrive live).
  $effect(() => {
    document.body.setAttribute('data-build', pg.Build.Revision || '');
    const doc = env.template === 'document' ? (pg.Doc as { ID?: string } | undefined)?.ID : env.template === 'sheet' ? (pg.Sheets as { Doc?: { ID?: string } } | undefined)?.Doc?.ID : env.template === 'slide' ? (pg.Decks as { Doc?: { ID?: string } } | undefined)?.Doc?.ID : env.template === 'write' ? (pg.Write as { Doc?: { ID?: string } } | undefined)?.Doc?.ID : '';
    if (doc) document.body.setAttribute('data-doc', doc);
    else document.body.removeAttribute('data-doc');
  });

  // The keyboard (lib/kbd.ts): Escape closes the top-most thing, Ctrl/Cmd+K and "/" open search, "?" lists the keys, and a pasted file goes
  // to the page's upload.
  $effect(() => {
    const stop = installKeys();
    actions.palette = () => void openSearch();
    actions.search = () => openSearch();
    actions.sheet = () => (kbdui.sheet = !kbdui.sheet);
    const off = [
      shortcut({ keys: 'mod+k', label: 'Search everything' }),
      shortcut({ keys: '/', label: 'Go to search' }),
      shortcut({ keys: '?', label: 'Show this list of shortcuts' }),
      shortcut({ keys: 'escape', label: 'Close the top-most dialog, menu or panel' }),
      shortcut({ keys: 'enter', label: 'Send a single-line form' }),
      shortcut({ keys: 'tab', label: 'Next field' }),
      shortcut({ keys: 'shift+tab', label: 'Previous field' }),
      // Save: the form the editor is in, sent the way its Save button sends it.
      shortcut({
        keys: 'mod+s',
        label: 'Save what you are writing',
        whileTyping: true,
        when: () => !!document.activeElement?.closest?.('form:not([data-nosave])'),
        run: () => (document.activeElement?.closest('form') as HTMLFormElement | null)?.requestSubmit(),
      }),
      pasteTarget({
        onfiles: (files) => {
          const input = fileInputFor(mainEl ?? document, files);
          if (!input) return false;
          fillInput(input, files);
        },
      }),
    ];
    return () => {
      stop();
      for (const f of off) f();
    };
  });
  // A popover-style <details> that opens takes a layer; closing it by any other route takes the layer off.
  $effect(() => {
    const open = new Map<Element, () => void>();
    const on = (ev: Event) => {
      const d = ev.target as HTMLDetailsElement;
      if (!d.matches?.(POPOVER_DETAILS)) return;
      open.get(d)?.();
      open.delete(d);
      if (d.open) {
        const off = layer(() => { d.open = false; });
        open.set(d, off);
      }
    };
    // toggle does not bubble, so it is heard in the capture phase.
    document.addEventListener('toggle', on, true);
    return () => {
      document.removeEventListener('toggle', on, true);
      open.forEach((off) => off());
    };
  });
  // The phone menu closes with Escape and gives focus back to its button.
  $effect(() => {
    if (menuOpen) return layer(() => (menuOpen = false));
  });

  async function leavePlayground(e: SubmitEvent) {
    e.preventDefault();
    const r = await post('/tutorial/leave', new FormData());
    onEnv(r.env, r.url);
  }
</script>

<div class="app" class:railhidden={railHidden} class:embed={embed} class:edfit={ed}>
  {#if !embed}<Rail {pg} bind:open={menuOpen} {onSignOut} />{/if}
  <div class="workspace">
    {#if !embed}<Topbar {pg} onMenu={() => (menuOpen = true)} {onSignOut} {onEnv} {railHidden} onRail={toggleRail} />{/if}
    {#if pg.Identity?.ActingFor}
      <div class="playbanner" role="status">
        <span><strong>PLAYGROUND</strong> &middot; your practice company. Nothing here is real, and nobody else sees it.</span>
        <a href={'/settings/tutorial'}>Lessons &amp; reset</a>
        <form class="inline" onsubmit={leavePlayground}><button type="submit" class="small">Back to Hearth</button></form>
      </div>
    {/if}
    <main class:wide={pg.Wide || fill} class:ed class:fill class:chat={env.template === 'channel' || env.template === 'channels'} data-screen={env.template === 'channels' && pg.ChatPane ? 'channels-pane' : env.template} bind:this={mainEl}>
      {#if pg.NeedsDepartment && !editorOnly && !ed}
        <p class="notice">Which department are you in? Tell us, and a manager or an admin will confirm it.
          <a class="chip" href={'/departments/request'}>Choose my department</a></p>
      {/if}
      {#if !ed && !embed}<SettingsTrail title={pg.Title} {epoch} />{/if}
      {#if crmBarOn(pg) && !ed}<CrmBar {pg} />{/if}
      {#key epoch}<View {pg} {onEnv} />{/key}
    </main>
    <footer>
      <span title={pg.Build.Revision}>{pg.Version || pg.Build.Revision.slice(0, 8)}</span>
      <span>{pg.Build.Profile}</span>
    </footer>
  </div>
</div>

<ShortcutSheet />

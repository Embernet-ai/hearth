<script lang="ts">
  import ShortcutSheet from '../vendor/ember-ui/svelte/ShortcutSheet.svelte';
  import { groupShortcuts } from '../vendor/ember-ui/svelte/shortcuts.js';
  import { kbdui } from '../lib/kbdui.svelte';
  import { shortcuts, layer } from '../lib/kbd';

  // "?": every shortcut that works on this screen, read from what the screen registered while it is open, so the sheet cannot list a key
  // that does nothing. The sheet itself is the shared one from @embernet-ai/ui, the same in Hearth, EmberOps and Thoth; lib/kbd.ts owns the
  // "?" key here (it already keeps out of fields), so the component is told not to listen.
  let open = $state(false);
  let groups = $state<{ title: string; items: { keys: string; label: string }[] }[]>([]);
  $effect(() => {
    if (kbdui.sheet && !open) { groups = groupShortcuts(shortcuts()); open = true; }
    if (!kbdui.sheet && open) open = false;
  });
  $effect(() => { if (!open && kbdui.sheet) kbdui.sheet = false; });
  $effect(() => { if (open) return layer(() => (kbdui.sheet = false)); });
</script>

<ShortcutSheet bind:open {groups} listen={false} />

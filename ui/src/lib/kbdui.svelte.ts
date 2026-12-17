// Whether the shortcut sheet is open. lib/kbd.ts opens it; Shell.svelte draws it.
class KbdUi {
  sheet = $state(false);
}
export const kbdui = new KbdUi();

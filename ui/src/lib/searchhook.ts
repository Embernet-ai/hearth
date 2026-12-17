// What Ctrl/Cmd+K and "/" open. The unified search panel sets `searchHook.open` when it mounts; until it does, the top bar's
// search box takes focus (on a phone, where the box is hidden, the search page opens).
import { router } from './router.svelte';

export const searchHook: { open?: () => void } = {};

export function openSearch(): boolean {
  if (searchHook.open) {
    searchHook.open();
    return true;
  }
  const el = document.querySelector<HTMLInputElement>('.topsearch input');
  if (el && el.offsetParent !== null) {
    el.focus();
    el.select();
    return true;
  }
  router.go('/search');
  return true;
}

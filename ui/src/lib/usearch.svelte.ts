// Whether the search panel is open, shared by the top bar's button and the keys that open it, so one thing answers both. The
// keyboard module (kbd.ts) points its search and palette actions at open() when it lands.
export const usearch = $state({ open: false });

export function openSearch(): void {
  usearch.open = true;
}

export function closeSearch(): void {
  usearch.open = false;
}

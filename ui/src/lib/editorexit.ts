// Leaving a Document, Sheet or Slides deck. A new file exists on the server the moment it is made, so a person who picks New and
// changes their mind would leave an empty one behind. The editor says when it is left, and the server archives the file if it
// is empty and nobody else has touched it (internal/docs/blank.go decides; anything with content, a new name, a comment or
// another person on it stays). Archived means restorable, the same as every delete in Hearth.

const WAIT_AFTER_EDIT = 2500;

/** Ask the server to archive the file if it is empty. Fire and forget: the answer changes nothing on screen. */
export function discardIfEmpty(id: string, keep = true): void {
  const url = `/documents/${encodeURIComponent(id)}/discard-empty`;
  try {
    if (!keep && navigator.sendBeacon?.(url)) return;
    void fetch(url, { method: 'POST', credentials: 'same-origin', keepalive: true }).catch(() => undefined);
  } catch {
    /* the sweep catches it */
  }
}

/**
 * Watch one open editor. Returns a function that stops watching and reports the person has left (use it when the page goes away
 * inside the app). Closing the tab or navigating away from Hearth is reported on pagehide.
 *
 * An edit that was made a moment ago may not have reached the server yet, so after any edit in the editor the report waits for
 * it to land; a tab closed right after typing is not reported at all and the server's sweep decides later.
 */
export function watchEditor(id: string, host: string): () => void {
  const mine = location.pathname;
  let touched = false;
  const mark = (e: Event) => {
    const t = e.target as Element | null;
    if (t && typeof t.closest === 'function' && t.closest(host)) touched = true;
  };
  const kinds = ['input', 'keydown', 'paste', 'drop', 'cut', 'change', 'pointerdown'] as const;
  for (const k of kinds) document.addEventListener(k, mark, true);
  const hide = () => {
    if (!touched) discardIfEmpty(id, false);
  };
  addEventListener('pagehide', hide);
  return () => {
    for (const k of kinds) document.removeEventListener(k, mark, true);
    removeEventListener('pagehide', hide);
    // Still on the same file (it was drawn again, or renamed): nobody left.
    if (location.pathname === mine) return;
    if (touched) setTimeout(() => discardIfEmpty(id), WAIT_AFTER_EDIT);
    else discardIfEmpty(id);
  };
}

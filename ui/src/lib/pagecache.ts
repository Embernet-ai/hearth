import type { Envelope } from './types';

// What the interface keeps of a page between visits, so going back to it draws at once.
//
// Only the dashboard is kept: it reads a dozen services and is the page everybody returns to. Every other page is read
// when it is opened, as before. A kept page is shown the moment it is asked for and the fresh read replaces it in
// place. It lives in memory only, goes with the tab, and is emptied whenever something is saved (see App.svelte).

const KEEP = new Set(['dashboard']);

/** How long a kept page may be shown before it is not shown at all, so a tab left open overnight opens on a spinner and not on yesterday. */
export const KEEP_MS = 10 * 60 * 1000;

/** The least time between two in-place refreshes of the page on screen. */
export const REFRESH_GAP_MS = 3000;

/** How many times a page the server sent as "still reading" is asked for again. */
export const MAX_STALE_RETRIES = 4;

const kept = new Map<string, { env: Envelope; at: number }>();

export function remember(address: string, env: Envelope, now = Date.now()) {
  if (!KEEP.has(env.template)) return;
  kept.set(address, { env, at: now });
}

export function recall(address: string, now = Date.now()): Envelope | null {
  const hit = kept.get(address);
  if (!hit) return null;
  if (now - hit.at > KEEP_MS) {
    kept.delete(address);
    return null;
  }
  return hit.env;
}

export function forgetAll() {
  kept.clear();
}

/** The wait before asking again, or 0 when the page is final. The dashboard says Stale while a part of it is still being read. */
export function staleRetryMs(env: Envelope, tries: number): number {
  const stale = (env.page as { Dash?: { Stale?: boolean } } | undefined)?.Dash?.Stale;
  if (!stale || tries >= MAX_STALE_RETRIES) return 0;
  return 2500;
}

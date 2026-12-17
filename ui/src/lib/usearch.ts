// The top bar's search: what the panel asks the server, how the answers that arrive one at a time are put together, and the order
// they are shown in. No DOM in here, so it runs under node's test runner.

export interface UItem {
  id: string;
  /** Escaped text with <mark> around the matching words; drawn as HTML. */
  title: string;
  snippet?: string;
  meta?: string;
  href: string;
  external?: boolean;
  icon: string;
}

export interface UGroup {
  key: string;
  label: string;
  system: 'hearth' | 'ops';
  items: UItem[];
}

export interface UEvent {
  source: string;
  groups?: UGroup[];
  error?: string;
  unavailable?: string;
  engine?: string;
}

/** What one request asks for. Hearth's quick sources go together, the mailbox and EmberOps each on their own so a slow one never holds the rest. */
export const REQUESTS: { id: string; sources: string }[] = [
  { id: 'local', sources: 'docs,chat,people' },
  { id: 'mail', sources: 'mail' },
  { id: 'ops', sources: 'ops' },
];

/** The sources a request covers, and what to call them when one is slow or down. */
export const SOURCE_NAMES: Record<string, string> = { docs: 'Hearth', chat: 'Chat', people: 'People', mail: 'Mail', ops: 'EmberOps' };

export const HEARTH_ORDER = ['task', 'document', 'contact', 'company', 'deal', 'note', 'file', 'chat', 'mail', 'person'];

export const MIN_CHARS = 2;

export interface USearchState {
  query: string;
  /** Groups by key, as they arrived. */
  groups: Record<string, UGroup>;
  /** Requests still out. */
  pending: string[];
  /** Why a source has nothing to show: a sentence for a person, by source. */
  notes: Record<string, string>;
  errors: Record<string, string>;
}

export function begin(query: string): USearchState {
  return { query, groups: {}, pending: REQUESTS.map((r) => r.id), notes: {}, errors: {} };
}

/** Put one event into the state. Returns a new state; the old one is left as it was. */
export function merge(s: USearchState, e: UEvent): USearchState {
  const groups = { ...s.groups };
  for (const g of e.groups ?? []) {
    const have = groups[g.key];
    groups[g.key] = have ? { ...have, items: [...have.items, ...g.items.filter((i) => !have.items.some((h) => h.id === i.id))] } : g;
  }
  const notes = { ...s.notes };
  const errors = { ...s.errors };
  if (e.unavailable) notes[e.source] = e.unavailable;
  if (e.error) errors[e.source] = e.error;
  return { ...s, groups, notes, errors };
}

export function settle(s: USearchState, id: string): USearchState {
  return { ...s, pending: s.pending.filter((p) => p !== id) };
}

/** Hearth's groups in the house order, then EmberOps' in the order they arrived. */
export function ordered(s: USearchState): UGroup[] {
  const all = Object.values(s.groups);
  const rank = (g: UGroup) => (g.system === 'ops' ? 100 : HEARTH_ORDER.indexOf(g.key) >= 0 ? HEARTH_ORDER.indexOf(g.key) : 50);
  return all.map((g, i) => ({ g, i })).sort((a, b) => rank(a.g) - rank(b.g) || a.i - b.i).map((x) => x.g);
}

export function flat(groups: UGroup[]): UItem[] {
  return groups.flatMap((g) => g.items);
}

/** The one line under the results: what is still being searched, or what could not be. Empty when there is nothing to say. */
export function status(s: USearchState): string {
  const parts: string[] = [];
  if (s.pending.includes('ops')) parts.push('Searching EmberOps…');
  else if (s.pending.includes('mail')) parts.push('Searching mail…');
  else if (s.pending.length) parts.push('Searching…');
  for (const [src, msg] of Object.entries(s.errors)) parts.push(`${SOURCE_NAMES[src] ?? src} ${msg}.`);
  for (const [src, msg] of Object.entries(s.notes)) if (src === 'ops') parts.push(`EmberOps: ${msg}.`);
  return parts.join(' ');
}

export type Fetcher = (url: string, signal: AbortSignal) => Promise<{ events: UEvent[] }>;

export const defaultFetcher: Fetcher = async (url, signal) => {
  const r = await fetch(url, { signal, headers: { Accept: 'application/json' }, credentials: 'same-origin' });
  if (!r.ok) throw new Error(String(r.status));
  return r.json();
};

/**
 * Ask every request at once and call onUpdate with the state each time one answers. Returns when all have. A request that fails
 * is a note in the state, not a thrown error; an aborted one says nothing.
 */
export async function run(query: string, signal: AbortSignal, onUpdate: (s: USearchState) => void, fetcher: Fetcher = defaultFetcher): Promise<void> {
  let state = begin(query);
  onUpdate(state);
  await Promise.all(
    REQUESTS.map(async (r) => {
      try {
        const res = await fetcher(`/search/unified?q=${encodeURIComponent(query)}&source=${r.sources}`, signal);
        if (signal.aborted) return;
        for (const e of res.events ?? []) state = merge(state, e);
      } catch {
        if (signal.aborted) return;
        state = merge(state, { source: r.id === 'local' ? 'docs' : r.id, error: 'could not be searched right now' });
      }
      if (signal.aborted) return;
      state = settle(state, r.id);
      onUpdate(state);
    }),
  );
}

/** Whether a key press may open the panel from the page: "/" only outside a field, Ctrl or Cmd with K anywhere. */
export function opensSearch(e: { key: string; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean; shiftKey?: boolean; isComposing?: boolean; defaultPrevented?: boolean; target?: unknown }): boolean {
  if (e.defaultPrevented || e.isComposing) return false;
  if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k') return true;
  if (e.ctrlKey || e.metaKey || e.altKey || e.key !== '/') return false;
  const t = e.target as { tagName?: string; isContentEditable?: boolean; closest?: (s: string) => unknown } | null;
  if (!t) return true;
  const tag = (t.tagName ?? '').toUpperCase();
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || t.isContentEditable) return false;
  return !t.closest?.('[contenteditable=""], [contenteditable="true"], [role="textbox"], .xterm, [data-kbd-skip], iframe, canvas');
}

/**
 * Text from the server is escaped with <mark> around matches and nothing else is HTML. This drops any other tag anyway, so a page
 * never draws markup that did not come from the search's own highlighter. (Text is escaped by the server, so a literal "<" in a
 * title arrives as &lt; and is untouched here.)
 */
export function marked(s: string | undefined): string {
  return (s ?? '').replace(/<(?!\/?mark>)[^>]*>/gi, '');
}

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
  /** RFC 3339, when the source says. */
  updated?: string;
  owner?: string;
  place?: string;
  status?: string;
  tags?: string[];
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

/**
 * Text from the server is escaped with <mark> around matches and nothing else is HTML. This drops any other tag anyway, so a page
 * never draws markup that did not come from the search's own highlighter. (Text is escaped by the server, so a literal "<" in a
 * title arrives as &lt; and is untouched here.)
 */
export function marked(s: string | undefined): string {
  return (s ?? '').replace(/<(?!\/?mark>)[^>]*>/gi, '');
}


// ---- the one result shape both the dropdown and the /search page draw (work/notes/2026-12-20-search-result-contract.md) ----

export interface Hit {
  app: 'hearth' | 'ops';
  appLabel: string;
  type: string;
  typeLabel: string;
  id: string;
  title: string;
  snippet: string;
  breadcrumb: string;
  url: string;
  external: boolean;
  icon: string;
  updated: string;
  owner: string;
  place: string;
  status: string;
  tags: string[];
}

export const APP_LABELS: Record<string, string> = { hearth: 'Hearth', ops: 'EmberOps' };

/** Groups from the server, flattened to hits in the house order. The server's group is the hit's type. */
export function toHits(groups: UGroup[]): Hit[] {
  const out: Hit[] = [];
  for (const g of groups) {
    for (const i of g.items) {
      out.push({
        app: g.system, appLabel: APP_LABELS[g.system] ?? g.system, type: g.key, typeLabel: g.label, id: i.id, title: i.title,
        snippet: i.snippet ?? '', breadcrumb: i.meta ?? '', url: i.href, external: !!i.external, icon: i.icon,
        updated: i.updated ?? '', owner: i.owner ?? '', place: i.place ?? '', status: i.status ?? '', tags: i.tags ?? [],
      });
    }
  }
  return out;
}

export interface Filters {
  app: string[];
  type: string[];
  person: string[];
  place: string[];
  status: string[];
  tag: string[];
  from: string;
  to: string;
}

export const emptyFilters = (): Filters => ({ app: [], type: [], person: [], place: [], status: [], tag: [], from: '', to: '' });
const LISTS = ['app', 'type', 'person', 'place', 'status', 'tag'] as const;

export interface SearchURL {
  q: string;
  filters: Filters;
  page: number;
}

/** Every filter lives in the address: ?q=...&app=hearth&type=task&from=2026-01-01&page=2. */
export function parseSearchURL(search: string): SearchURL {
  const u = new URLSearchParams(search);
  const f = emptyFilters();
  for (const k of LISTS) f[k] = u.getAll(k).filter(Boolean);
  f.from = u.get('from') ?? '';
  f.to = u.get('to') ?? '';
  const page = Math.max(1, parseInt(u.get('page') ?? '1', 10) || 1);
  return { q: (u.get('q') ?? '').trim(), filters: f, page };
}

export function searchURL(q: string, f: Filters, page = 1): string {
  const u = new URLSearchParams();
  u.set('q', q);
  for (const k of LISTS) for (const v of f[k]) u.append(k, v);
  if (f.from) u.set('from', f.from);
  if (f.to) u.set('to', f.to);
  if (page > 1) u.set('page', String(page));
  return '/search?' + u.toString();
}

export function activeCount(f: Filters): number {
  return LISTS.reduce((n, k) => n + f[k].length, 0) + (f.from ? 1 : 0) + (f.to ? 1 : 0);
}

function pass(h: Hit, f: Filters, skip?: keyof Filters): boolean {
  const has = (k: (typeof LISTS)[number], v: string | string[]) => skip === k || !f[k].length || (Array.isArray(v) ? v.some((x) => f[k].includes(x)) : f[k].includes(v));
  if (!has('app', h.app) || !has('type', h.type) || !has('person', h.owner) || !has('place', h.place) || !has('status', h.status) || !has('tag', h.tags)) return false;
  if ((f.from || f.to) && skip !== 'from') {
    const t = Date.parse(h.updated);
    if (Number.isNaN(t)) return false;
    if (f.from && t < Date.parse(f.from + 'T00:00:00')) return false;
    if (f.to && t > Date.parse(f.to + 'T23:59:59')) return false;
  }
  return true;
}

export function applyFilters(hits: Hit[], f: Filters): Hit[] {
  return hits.filter((h) => pass(h, f));
}

export interface Facet {
  key: string;
  label: string;
  n: number;
}

export type Facets = Record<(typeof LISTS)[number], Facet[]>;

/** Counts for each filter, taken over the hits that pass every OTHER filter, so choosing one does not zero its siblings. */
export function facets(hits: Hit[], f: Filters): Facets {
  const out = {} as Facets;
  const get: Record<(typeof LISTS)[number], (h: Hit) => { key: string; label: string }[]> = {
    app: (h) => [{ key: h.app, label: h.appLabel }],
    type: (h) => [{ key: h.type, label: h.typeLabel }],
    person: (h) => (h.owner ? [{ key: h.owner, label: h.owner }] : []),
    place: (h) => (h.place ? [{ key: h.place, label: h.place }] : []),
    status: (h) => (h.status ? [{ key: h.status, label: h.status }] : []),
    tag: (h) => h.tags.map((t) => ({ key: t, label: t })),
  };
  for (const k of LISTS) {
    const m = new Map<string, Facet>();
    for (const h of hits) {
      if (!pass(h, f, k)) continue;
      for (const v of get[k](h)) {
        const have = m.get(v.key);
        if (have) have.n += 1;
        else m.set(v.key, { key: v.key, label: v.label, n: 1 });
      }
    }
    // A chosen value stays listed at zero so it can be unticked.
    for (const v of f[k]) if (!m.has(v)) m.set(v, { key: v, label: v, n: 0 });
    out[k] = [...m.values()].sort((a, b) => b.n - a.n || a.label.localeCompare(b.label));
  }
  return out;
}

export const PAGE_SIZE = 10;

/** The dropdown's rows: the best few of every app and type, best first, so one busy group never fills it. */
export function quick(hits: Hit[], max = 8, perType = 3): Hit[] {
  const seen: Record<string, number> = {};
  const out: Hit[] = [];
  for (const h of hits) {
    const k = h.app + ':' + h.type;
    if ((seen[k] ?? 0) >= perType) continue;
    seen[k] = (seen[k] ?? 0) + 1;
    out.push(h);
    if (out.length >= max) break;
  }
  return out;
}

/** The same thing is never shown twice: one row per address, the first (best) kept. */
export function dedupeBy<T>(xs: T[], key: (x: T) => string): T[] {
  const seen = new Set<string>();
  return xs.filter((x) => {
    const k = key(x);
    if (seen.has(k)) return false;
    seen.add(k);
    return true;
  });
}

/** A relative age: "3 h ago", "4 d ago", or the date once it is old. */
export function ago(iso: string, now = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return '';
  const s = Math.max(0, (now - t) / 1000);
  if (s < 90) return 'just now';
  if (s < 3600) return Math.round(s / 60) + ' min ago';
  if (s < 86400) return Math.round(s / 3600) + ' h ago';
  if (s < 86400 * 30) return Math.round(s / 86400) + ' d ago';
  return new Date(t).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
}

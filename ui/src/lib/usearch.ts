// The top field and the /search page: what they ask the one cross-app search (GET /api/search, the shape in codex
// work/notes/2026-12-20-search-result-contract.md), how its answer becomes rows, and the filters kept in the address. No DOM in here,
// so it runs under node's test runner.

export const MIN_CHARS = 2;
export const PAGE_SIZE = 10;

export interface ApiPerson { id: string; name: string }
export interface ApiHit {
  app: string;
  type: string;
  id: string;
  /** Escaped text with <mark> around the matching words. */
  title: string;
  breadcrumb: string[];
  /** Escaped text with <mark> around the matching words. */
  snippet: string;
  url: string;
  external: boolean;
  owner?: ApiPerson;
  updated?: string;
  status?: string;
  tags: string[];
  place?: ApiPerson;
}
export interface ApiFacet { key: string; label: string; n: number; app?: string }
export interface ApiResponse {
  q: string;
  total: number;
  page: number;
  size: number;
  hits: ApiHit[];
  facets?: Partial<Record<'app' | 'type' | 'person' | 'place' | 'status' | 'tag', ApiFacet[]>>;
  partial: { app: string; note: string }[];
  /** Sources that were still working at the quick wait: not a fault, their answer is kept for the next ask of the same words. */
  pending?: string[];
  tookMs?: number;
}

export interface Hit {
  app: string;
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

export const APP_LABELS: Record<string, string> = { hearth: 'Hearth', thoth: 'Thoth', ops: 'EmberOps', university: 'University', public: 'Public sites' };

/** The glyph for a kind of thing, from what the API calls its type. */
export function iconFor(type: string): string {
  const t = type.toLowerCase().replace(/[^a-z]+/g, '');
  const known: Record<string, string> = { task: 'task', document: 'doc', wiki: 'doc', file: 'file', contact: 'contact', company: 'company', deal: 'deal', note: 'note', chat: 'chat', message: 'chat', channel: 'chat', mail: 'mail', person: 'person', event: 'plan', form: 'doc', training: 'task', ticket: 'task', article: 'doc', course: 'doc', lesson: 'doc' };
  if (known[t]) return known[t];
  if (/workorder/.test(t)) return 'workorder';
  if (/asset/.test(t)) return 'asset';
  if (/purchase|supplier/.test(t)) return 'purchase';
  if (/item/.test(t)) return 'item';
  if (/plan|inspection/.test(t)) return 'plan';
  return 'doc';
}

/** A readable plural for a type key the API sends: "work_order" is "Work orders". */
export function typeLabel(type: string, facets?: ApiFacet[]): string {
  if (type === 'public') return 'Public sites';
  const f = facets?.find((x) => x.key === type);
  if (f?.label) return plural(f.label);
  return plural(type.charAt(0).toUpperCase() + type.slice(1).replace(/[_-]+/g, ' '));
}
function plural(s: string): string {
  return /s$/i.test(s) ? s : /y$/i.test(s) ? s.slice(0, -1) + 'ies' : s + 's';
}

export function fromApi(h: ApiHit, typeFacets?: ApiFacet[]): Hit {
  return {
    app: h.app, appLabel: APP_LABELS[h.app] ?? h.app, type: h.type, typeLabel: typeLabel(h.type, typeFacets), id: h.id, title: h.title,
    snippet: h.snippet ?? '', breadcrumb: (h.breadcrumb ?? []).join(' / '), url: h.url, external: !!h.external, icon: iconFor(h.type),
    updated: h.updated ?? '', owner: h.owner?.name ?? '', place: h.place?.name ?? '', status: h.status ?? '', tags: h.tags ?? [],
  };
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
export const LISTS = ['app', 'type', 'person', 'place', 'status', 'tag'] as const;
/** The API takes one person, one place and one status; the rest take several. */
export const SINGLE: readonly string[] = ['person', 'place', 'status'];

export interface SearchURL { q: string; filters: Filters; page: number }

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

function params(q: string, f: Filters): URLSearchParams {
  const u = new URLSearchParams();
  u.set('q', q);
  for (const k of LISTS) for (const v of f[k]) u.append(k, v);
  if (f.from) u.set('from', f.from);
  if (f.to) u.set('to', f.to);
  return u;
}

/** The address of the search page. */
export function searchURL(q: string, f: Filters, page = 1): string {
  const u = params(q, f);
  if (page > 1) u.set('page', String(page));
  return '/search?' + u.toString();
}

/** The address of the API call for the page, or for the dropdown (quick). */
export function apiURL(q: string, f: Filters, page: number, size: number, quickMode = false): string {
  const u = params(q, f);
  u.set('page', String(page));
  u.set('size', String(size));
  if (quickMode) u.set('quick', '1');
  return '/api/search?' + u.toString();
}

export function activeCount(f: Filters): number {
  return LISTS.reduce((n, k) => n + f[k].length, 0) + (f.from ? 1 : 0) + (f.to ? 1 : 0);
}

export type Fetcher = (url: string, signal: AbortSignal) => Promise<ApiResponse>;

export const defaultFetcher: Fetcher = async (url, signal) => {
  const r = await fetch(url, { signal, headers: { Accept: 'application/json' }, credentials: 'same-origin' });
  if (!r.ok) throw new Error(String(r.status));
  return r.json();
};

/** How long the dropdown and the page wait before asking once more for a source that was still working. */
export const PENDING_RETRY_MS = 400;

const pause = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const t = setTimeout(resolve, ms);
    signal.addEventListener('abort', () => { clearTimeout(t); resolve(); }, { once: true });
  });

/** The answer to a second ask for the same words folded into the first: one row per address, the sources' notes and the pending list from the second. */
export function mergeAnswers(first: ApiResponse, second: ApiResponse): ApiResponse {
  const seen = new Set(first.hits.map((h) => h.app + ':' + h.url));
  const extra = (second.hits ?? []).filter((h) => !seen.has(h.app + ':' + h.url));
  return { ...second, hits: [...first.hits, ...extra], total: Math.max(first.total ?? 0, second.total ?? 0, first.hits.length + extra.length), partial: second.partial ?? [], pending: second.pending ?? [] };
}

/**
 * Ask, and when the answer says a source was still working (pending), wait a moment and ask once more, calling onAnswer with each.
 * One more ask only: a source that is still pending after that stays pending, and the next keystroke asks again anyway.
 */
export async function askSettled(url: string, signal: AbortSignal, onAnswer: (r: ApiResponse, final: boolean) => void, fetcher: Fetcher = defaultFetcher, delay = PENDING_RETRY_MS): Promise<void> {
  const first = await fetcher(url, signal);
  if (signal.aborted) return;
  const again = (first.pending ?? []).length > 0;
  onAnswer(first, !again);
  if (!again) return;
  await pause(delay, signal);
  if (signal.aborted) return;
  try {
    const second = await fetcher(url, signal);
    if (signal.aborted) return;
    onAnswer(mergeAnswers(first, second), true);
  } catch {
    if (!signal.aborted) onAnswer(first, true);
  }
}

/** The dropdown asks Hearth and the other apps separately, so a slow sibling never holds the quick answer back. */
export const QUICK_REQUESTS: { id: string; apps: string[] }[] = [
  { id: 'hearth', apps: ['hearth'] },
  { id: 'others', apps: ['thoth', 'ops', 'university', 'public'] },
];

export interface QuickState {
  query: string;
  hits: Hit[];
  pending: string[];
  failed: string[];
  notes: string[];
}

export function beginQuick(query: string): QuickState {
  return { query, hits: [], pending: QUICK_REQUESTS.map((r) => r.id), failed: [], notes: [] };
}

/**
 * Ask every request at once and call onUpdate with the state each time one answers. A request that fails is a note in the state, not a
 * thrown error; an aborted one says nothing.
 */
export async function runQuick(query: string, signal: AbortSignal, onUpdate: (s: QuickState) => void, fetcher: Fetcher = defaultFetcher): Promise<void> {
  let state = beginQuick(query);
  onUpdate(state);
  await Promise.all(
    QUICK_REQUESTS.map(async (r) => {
      try {
        const f = emptyFilters();
        f.app = r.apps;
        let counted = 0; // how many notes this request has already put in the state, so the second answer replaces them
        await askSettled(apiURL(query, f, 1, 30, true), signal, (res, final) => {
          const got = (res.hits ?? []).map((h) => fromApi(h));
          const have = new Set(state.hits.map((h) => h.app + ':' + h.url));
          const notes = (res.partial ?? []).map((p) => `${APP_LABELS[p.app] ?? p.app}: ${p.note}`);
          state = { ...state, hits: [...state.hits, ...got.filter((h) => !have.has(h.app + ':' + h.url))].sort((a, b) => APP_ORDER(a.app) - APP_ORDER(b.app)), notes: [...state.notes.slice(0, state.notes.length - counted), ...notes] };
          counted = notes.length;
          if (!final) onUpdate(state);
        }, fetcher);
      } catch {
        if (signal.aborted) return;
        state = { ...state, failed: [...state.failed, r.id] };
      }
      if (signal.aborted) return;
      state = { ...state, pending: state.pending.filter((p) => p !== r.id) };
      onUpdate(state);
    }),
  );
}

const APP_ORDER = (app: string) => ({ hearth: 0, thoth: 1, ops: 2, university: 3, public: 4 })[app as 'hearth'] ?? 9;

/** The one line under the dropdown: what is still being searched, or what could not be. Empty when there is nothing to say. */
export function quickStatus(s: QuickState): string {
  const parts: string[] = [];
  if (s.pending.length) parts.push('Searching…');
  if (s.failed.length) parts.push('Some results could not be searched right now.');
  parts.push(...s.notes.map((n) => n + '.'));
  return parts.join(' ');
}

/**
 * Text from the server is escaped with <mark> around matches and nothing else is HTML. This drops any other tag anyway, so a page
 * never draws markup that did not come from the search's own highlighter.
 */
export function marked(s: string | undefined): string {
  return (s ?? '').replace(/<(?!\/?mark>)[^>]*>/gi, '');
}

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
  return new Date(t).toLocaleDateString('en-US', { timeZone: (globalThis as { __hearthZone?: string }).__hearthZone || 'America/New_York', day: 'numeric', month: 'short', year: 'numeric' });
}

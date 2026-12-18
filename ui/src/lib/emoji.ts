// The emoji picker's data and rules: the whole Unicode set, searched by name and keyword, skin tones, recents and frequents.
//
// The data is bundled (src/lib/emoji/*.json, built by scripts/emoji-build.mjs from emojibase-data and the Unicode CLDR names), so
// nothing is fetched from anyone else. Names and keywords come in the 14 languages Hearth searches in, one file each, loaded
// when the picker first opens: English always, plus the browser's languages.

export interface EmojiBase { unicode: number; groups: string[]; emojis: Array<[string, number, string, string[]?]> }
export interface EmojiItem { i: number; char: string; group: number; label: string; tones?: string[] }

export const LANGS = ['en', 'es', 'fr', 'it', 'de', 'no', 'bg', 'el', 'ko', 'ja', 'vi', 'hi', 'zh', 'ar'] as const;
export const GROUP_LABELS: Record<string, string> = {
  'smileys-emotion': 'Smileys and emotion', 'people-body': 'People and body', 'animals-nature': 'Animals and nature', 'food-drink': 'Food and drink',
  'travel-places': 'Travel and places', activities: 'Activities', objects: 'Objects', symbols: 'Symbols', flags: 'Flags',
};
export const GROUP_ICONS: Record<string, string> = {
  'smileys-emotion': '😀', 'people-body': '👋', 'animals-nature': '🐻', 'food-drink': '🍔', 'travel-places': '🚗', activities: '⚽', objects: '💡', symbols: '❤️', flags: '🏁',
};
export const TONES = ['', '🏻', '🏼', '🏽', '🏾', '🏿'];
export const TONE_NAMES = ['Default', 'Light', 'Medium light', 'Medium', 'Medium dark', 'Dark'];

type Rows = string[];
let loadBase: () => Promise<EmojiBase> = () => import('./emoji/base.json').then((m) => m.default as unknown as EmojiBase);
let loadLang: (l: string) => Promise<Rows> = (l) => (LOADERS[l] ?? LOADERS.en)().then((m) => m.default as unknown as Rows);
const LOADERS: Record<string, () => Promise<{ default: unknown }>> = {
  en: () => import('./emoji/en.json'), es: () => import('./emoji/es.json'), fr: () => import('./emoji/fr.json'), it: () => import('./emoji/it.json'),
  de: () => import('./emoji/de.json'), no: () => import('./emoji/no.json'), bg: () => import('./emoji/bg.json'), el: () => import('./emoji/el.json'),
  ko: () => import('./emoji/ko.json'), ja: () => import('./emoji/ja.json'), vi: () => import('./emoji/vi.json'), hi: () => import('./emoji/hi.json'),
  zh: () => import('./emoji/zh.json'), ar: () => import('./emoji/ar.json'),
};
// For tests: read the data from somewhere else.
export function useLoaders(b: () => Promise<EmojiBase>, l: (lang: string) => Promise<Rows>) { loadBase = b; loadLang = l; base = null; langs.clear(); }

// A browser language tag to the search language we have for it: nb and nn are no, zh-TW is zh.
export function searchLanguages(tags: readonly string[]): string[] {
  const out = ['en'];
  for (const t of tags) {
    let p = t.toLowerCase().split('-')[0];
    if (p === 'nb' || p === 'nn') p = 'no';
    if ((LANGS as readonly string[]).includes(p) && !out.includes(p)) out.push(p);
  }
  return out;
}

let base: { b: EmojiBase; items: EmojiItem[] } | null = null;
const langs = new Map<string, Rows>();
export async function load(tags: readonly string[]) {
  if (!base) {
    const b = await loadBase();
    base = { b, items: b.emojis.map((e, i) => ({ i, char: e[0], group: e[1], label: e[2], tones: e[3] })) };
  }
  const want = searchLanguages(tags);
  await Promise.all(want.filter((l) => !langs.has(l)).map(async (l) => { langs.set(l, await loadLang(l)); }));
  return { items: base.items, groups: base.b.groups, unicode: base.b.unicode, langs: want };
}

// Names and keywords are lower-cased and the accents left in: a search for "cafe" also finds "café".
const fold = (s: string) => s.toLocaleLowerCase().normalize('NFD').replace(/[̀-ͯ]/g, '');

// Emoji matching the query, best first: a name that starts with it, then a name or keyword word that does, then any that contains it.
export function search(items: EmojiItem[], query: string, wanted: readonly string[], limit = 400): EmojiItem[] {
  const terms = fold(query).split(/\s+/).filter(Boolean);
  if (!terms.length) return [];
  const scored: Array<[number, EmojiItem]> = [];
  for (const it of items) {
    let total = 0;
    for (const t of terms) {
      let best = 0;
      for (const l of wanted) {
        const row = langs.get(l)?.[it.i];
        if (!row) continue;
        const parts = fold(row).split('|');
        const name = parts[0];
        if (name === t) best = Math.max(best, 6);
        else if (name.startsWith(t)) best = Math.max(best, 5);
        else if (parts.some((p) => p === t)) best = Math.max(best, 4);
        else if (name.split(/[\s:,-]+/).some((w) => w.startsWith(t))) best = Math.max(best, 3);
        else if (parts.some((p) => p.startsWith(t))) best = Math.max(best, 2);
        else if (parts.some((p) => p.includes(t))) best = Math.max(best, 1);
      }
      if (!best && it.char === query.trim()) best = 6;
      if (!best) { total = 0; break; }
      total += best;
    }
    if (total) scored.push([total, it]);
  }
  scored.sort((a, b) => b[0] - a[0] || a[1].i - b[1].i);
  return scored.slice(0, limit).map((s) => s[1]);
}

export function withTone(it: EmojiItem, tone: number): string { return tone > 0 && it.tones ? it.tones[tone - 1] ?? it.char : it.char; }

// Recents and frequents, kept on this device. A skin tone chosen once is used the next time.
const KEY = 'hearth.emoji.v1';
export interface Prefs { tone: number; recent: string[]; counts: Record<string, number> }
export function readPrefs(store: Pick<Storage, 'getItem'> | null = typeof localStorage !== 'undefined' ? localStorage : null): Prefs {
  try {
    const p = JSON.parse(store?.getItem(KEY) ?? '{}');
    return { tone: Number.isInteger(p.tone) && p.tone >= 0 && p.tone <= 5 ? p.tone : 0, recent: Array.isArray(p.recent) ? p.recent.filter((x: unknown) => typeof x === 'string').slice(0, 32) : [], counts: p.counts && typeof p.counts === 'object' ? p.counts : {} };
  } catch { return { tone: 0, recent: [], counts: {} }; }
}
export function writePrefs(p: Prefs, store: Pick<Storage, 'setItem'> | null = typeof localStorage !== 'undefined' ? localStorage : null) {
  try { store?.setItem(KEY, JSON.stringify(p)); } catch { /* private mode: the picker still works, it just forgets */ }
}
export function used(p: Prefs, emoji: string): Prefs {
  const recent = [emoji, ...p.recent.filter((e) => e !== emoji)].slice(0, 32);
  return { ...p, recent, counts: { ...p.counts, [emoji]: (p.counts[emoji] ?? 0) + 1 } };
}
export function frequent(p: Prefs, n = 16): string[] {
  return Object.entries(p.counts).sort((a, b) => b[1] - a[1] || p.recent.indexOf(a[0]) - p.recent.indexOf(b[0])).slice(0, n).map((e) => e[0]);
}

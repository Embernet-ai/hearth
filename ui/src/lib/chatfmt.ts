// How a chat message's text is shown, and how the composer writes formatting. The marks are the same ones the server renders
// (internal/platform/markdown/marks.go) and the editor writes (editor/src/hearth-md.js):
//
//   **bold**   _italic_   `code`   ++underline++   ~~strikethrough~~   [size=large]bigger[/size]
//
// A mark opens only where a word could begin and closes only where one could end, so "C++ and C++" is plain text.

export const SIZES = [
  { name: 'tiny', label: 'Tiny' },
  { name: 'small', label: 'Small' },
  { name: '', label: 'Normal' },
  { name: 'large', label: 'Large' },
  { name: 'xlarge', label: 'Extra large' },
  { name: 'huge', label: 'Huge' },
  { name: 'giant', label: 'Giant' },
] as const;
const SIZE_NAMES: string[] = SIZES.map((s) => s.name).filter(Boolean);

// Placeholders stand for a mark while links and emphasis run, so neither ever sees a "+" or a bracket of ours.
const U = 0xe100, S = 0xe102, SZ = 0xe110, SZE = 0xe120, KEEP = 0xf000;
const ch = (n: number) => String.fromCharCode(n);
const isWord = (c: string | undefined) => !!c && /[\p{L}\p{N}]/u.test(c);
const isSpace = (c: string | undefined) => !!c && /\s/.test(c);

function pairMarks(s: string, marker: string, open: string, close: string): string {
  let out = '', i = 0;
  while (i < s.length) {
    const at = s.indexOf(marker, i);
    if (at < 0) break;
    const afterOpen = at + marker.length;
    const prev = s[at - 1], next = s[afterOpen];
    if ((at > 0 && isWord(prev)) || next === undefined || isSpace(next) || s.startsWith(marker, afterOpen)) { out += s.slice(i, afterOpen); i = afterOpen; continue; }
    let end = -1;
    for (let from = afterOpen; from < s.length;) {
      const e = s.indexOf(marker, from);
      if (e < 0) break;
      if (e > afterOpen && !isSpace(s[e - 1]) && !isWord(s[e + marker.length])) { end = e; break; }
      from = e + marker.length;
    }
    if (end < 0) { out += s.slice(i, afterOpen); i = afterOpen; continue; }
    out += s.slice(i, at) + open + s.slice(afterOpen, end) + close;
    i = end + marker.length;
  }
  return out + s.slice(i);
}

function sizeMarks(s: string): string {
  let out = '', i = 0;
  while (i < s.length) {
    const at = s.indexOf('[size=', i);
    if (at < 0) break;
    const closeAt = s.indexOf(']', at);
    if (closeAt < 0) break;
    const idx = SIZE_NAMES.indexOf(s.slice(at + 6, closeAt));
    const end = s.indexOf('[/size]', closeAt + 1);
    if (idx < 0 || end < 0) { out += s.slice(i, at + 6); i = at + 6; continue; }
    out += s.slice(i, at) + ch(SZ + idx) + sizeMarks(s.slice(closeAt + 1, end)) + ch(SZE);
    i = end + 7;
  }
  return out + s.slice(i);
}

function placeholders(s: string): string {
  if (!s.includes('++') && !s.includes('~~') && !s.includes('[size=')) return s;
  const kept: string[] = [];
  s = s.replace(/https?:\/\/[^\s<>"]+/g, (m) => { kept.push(m); return ch(KEEP + kept.length - 1); });
  s = pairMarks(s, '++', ch(U), ch(U + 1));
  s = pairMarks(s, '~~', ch(S), ch(S + 1));
  s = sizeMarks(s);
  return s.replace(/[-￿]/g, (m) => kept[m.charCodeAt(0) - KEEP] ?? m);
}

const TAGS: Record<number, string> = { [U]: '<u>', [U + 1]: '</u>', [S]: '<s>', [S + 1]: '</s>', [SZE]: '</span>' };
SIZE_NAMES.forEach((n, i) => { TAGS[SZ + i] = `<span class="sz sz-${n}">`; });
const toHtml = (s: string) => s.replace(/[-]/g, (m) => TAGS[m.charCodeAt(0)] ?? '');

// The text with its underline, strikethrough and size marks taken out, for a line that cannot show them.
export function plain(body: string): string { return placeholders(body).replace(/[-]/g, ''); }

const esc = (s: string) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c] as string));

// A message body as safe HTML: everything escaped first, then only our own tags put back.
export function renderChat(body: string): string {
  if (body === 'GIF' || body === '​') return '';
  // Code spans keep their text as typed; marks are looked for only outside them.
  const parts = esc(body).split(/(`[^`\n]+`)/);
  let t = parts.map((p, i) => (i % 2 ? p : placeholders(p))).join('');
  // Our own meeting address (a huddle's join line) reads as one link and opens in this tab; every other address opens in a new one.
  t = t.replace(/(https?:\/\/[^\s<-]+[^\s<.,;:!?)'"-])/g, (u) => (/^https?:\/\/[^/\s]+\/meetings\/[0-9A-Za-z-]+(\?audio=1)?$/.test(u) ? `<a href="${u}" class="huddle-join">Join the huddle</a>` : `<a href="${u}" target="_blank" rel="noopener noreferrer">${u}</a>`));
  // A huddle's join line from before it carried the full address: a path on this Hearth, opened in the same tab.
  t = t.replace(/(^|\s)(\/meetings\/[0-9A-Za-z-]+(?:\?audio=1)?)(?=[\s.,;:!?)]|$)/g, '$1<a href="$2" class="huddle-join">Join the huddle</a>');
  t = t.replace(/(^|\s)@([A-Za-z0-9][A-Za-z0-9._-]*)/g, '$1<span class="mention">@$2</span>');
  t = t.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>').replace(/(^|[\s(])_([^_\n]+)_(?=[\s).,!?]|$)/g, '$1<em>$2</em>').replace(/`([^`\n]+)`/g, '<code>$1</code>');
  return toHtml(t);
}

export type Mark = 'bold' | 'italic' | 'underline' | 'strike' | 'code';
export const MARKS: Record<Mark, [string, string]> = { bold: ['**', '**'], italic: ['_', '_'], underline: ['++', '++'], strike: ['~~', '~~'], code: ['`', '`'] };

// Wrap the selection (or a sample word) in a mark. Returns the new text and where the wrapped text now sits.
export function wrapSelection(text: string, a: number, b: number, mark: Mark): { text: string; start: number; end: number } {
  const [l, r] = MARKS[mark];
  const sel = text.slice(a, b);
  // Pressing it again on text that is already wrapped takes the mark off.
  if (sel.length >= l.length + r.length && sel.startsWith(l) && sel.endsWith(r)) {
    const inner = sel.slice(l.length, sel.length - r.length);
    return { text: text.slice(0, a) + inner + text.slice(b), start: a, end: a + inner.length };
  }
  if (a >= l.length && text.slice(a - l.length, a) === l && text.slice(b, b + r.length) === r && sel) {
    return { text: text.slice(0, a - l.length) + sel + text.slice(b + r.length), start: a - l.length, end: b - l.length };
  }
  const word = sel || 'text';
  return { text: text.slice(0, a) + l + word + r + text.slice(b), start: a + l.length, end: a + l.length + word.length };
}

// Set the text size of the selection: wraps it in [size=...], replaces a size already there, and Normal takes it off.
export function sizeSelection(text: string, a: number, b: number, size: string): { text: string; start: number; end: number } {
  const open = /^\[size=[a-z]+\]/, close = '[/size]';
  let sel = text.slice(a, b);
  let from = a, to = b;
  const around = text.slice(0, a).match(/\[size=[a-z]+\]$/);
  if (!sel.startsWith('[size=') && around && text.slice(b).startsWith(close)) { from = a - around[0].length; to = b + close.length; sel = text.slice(from, to); }
  if (open.test(sel) && sel.endsWith(close)) sel = sel.replace(open, '').slice(0, -close.length);
  if (!sel) sel = 'text';
  const wrapped = size ? `[size=${size}]${sel}${close}` : sel;
  const lead = size ? `[size=${size}]`.length : 0;
  return { text: text.slice(0, from) + wrapped + text.slice(to), start: from + lead, end: from + lead + sel.length };
}

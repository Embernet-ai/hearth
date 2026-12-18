// How an emoji is drawn. Every emoji that has a picture in the bundled set (public/emoji/img, Microsoft's Fluent Emoji 3D, MIT) is shown
// as that picture, scaled to the text around it and never cut off. Anything the set does not have (country flags, families and couples,
// keycaps, the newest emoji) is shown from the bundled Noto Color Emoji font, so no emoji is ever a blank box or two letters.
// Nothing is fetched from anyone else. The picture of an emoji is named by its code points with the variation selectors left out:
// 👋🏽 is 1f44b-1f3fd.webp.
import have from './emoji/have.json' with { type: 'json' };

const HAVE: ReadonlySet<string> = new Set(have as string[]);
const PRES = String.raw`(?:\p{Emoji_Presentation}|\p{Extended_Pictographic}\uFE0F)`;
const PART = String.raw`(?:\p{Emoji_Presentation}|\p{Extended_Pictographic})\uFE0F?\p{Emoji_Modifier}?`;
// A flag, a keycap, or one emoji with its skin tone, joined to more by zero width joiners, with a tag sequence (the flag of England) at the end.
const SOURCE = String.raw`\p{Regional_Indicator}{2}|[#*0-9]\uFE0F?\u20E3|${PRES}\p{Emoji_Modifier}?(?:\u200D${PART})*[\u{E0020}-\u{E007E}]*\u{E007F}?`;

export const EMOJI_RE = (): RegExp => new RegExp(SOURCE, 'gu');

export function emojiKey(seq: string): string {
  return [...seq].map((c) => c.codePointAt(0)!.toString(16)).filter((h) => h !== 'fe0f').join('-');
}
export const hasPicture = (seq: string): boolean => HAVE.has(emojiKey(seq));
const attr = (s: string) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c] as string));

// One emoji as HTML: its picture, or the bundled font when there is no picture. The picture's alt text is the emoji itself, so copying a
// message gives back real emoji.
export function emojiImg(seq: string): string {
  const k = emojiKey(seq);
  if (HAVE.has(k)) return `<img class="emj" src="/emoji/img/${k}.webp" alt="${attr(seq)}" width="96" height="96" draggable="false" decoding="async" loading="lazy">`;
  return `<span class="emj emj-font" role="img" aria-label="${attr(seq)}">${attr(seq)}</span>`;
}

// Text that is already HTML, with each emoji in its text (never in a tag) swapped for its picture.
export function withEmoji(html: string): string {
  return html.split(/(<[^>]*>)/).map((part) => (part.startsWith('<') ? part : part.replace(EMOJI_RE(), (m) => emojiImg(m)))).join('');
}

// Plain text as HTML, escaped, with its emoji drawn.
export function textWithEmoji(text: string): string { return withEmoji(attr(text)); }

// How many emoji a message is made of when it is nothing else (spaces aside), 0 otherwise: those few are shown large, like iMessage.
export function emojiOnly(body: string, max = 3): number {
  const t = body.replace(/\s+/g, '');
  if (!t) return 0;
  const found = t.match(EMOJI_RE()) ?? [];
  return found.join('') === t && found.length <= max ? found.length : 0;
}

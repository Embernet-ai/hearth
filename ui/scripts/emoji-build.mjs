// Builds src/lib/emoji/*.json: the whole Unicode emoji set and its names and keywords in every language Hearth searches in.
// Run by hand when the data moves: npm run emoji. The JSON is committed, so the app and its build never fetch anything.
//
// Sources, both bundled, nothing fetched at run time:
//   emojibase-data (MIT, Miles Johnson): the list, its order, groups and skin tone variants.
//   cldr-annotations-full and cldr-annotations-derived-full (Unicode License v3, Unicode Consortium CLDR): each emoji's name and keywords per language.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { createRequire } from 'node:module';
const require = createRequire(import.meta.url);
const out = new URL('../src/lib/emoji/', import.meta.url).pathname;
mkdirSync(out, { recursive: true });

const base = require('emojibase-data/en/data.json');
const groups = require('emojibase-data/en/messages.json').groups.filter((g) => g.key !== 'component');
const gIndex = new Map(groups.map((g, i) => [g.order, i]));
const strip = (s) => s.replace(/️/g, '');

// Whole emoji only: not the skin tone and hair swatches (the component group) and not the lone regional indicator letters.
const list = base.filter((e) => e.order !== undefined && gIndex.has(e.group)).sort((a, b) => a.order - b.order);
const emojis = list.map((e) => {
  const row = [e.emoji, gIndex.get(e.group), e.label];
  if (e.skins?.length) {
    // The five single-tone looks, light to dark. Mixed-tone couples are left to the plain emoji.
    const one = [];
    for (const s of e.skins) if (typeof s.tone === 'number') one[s.tone - 1] = s.emoji;
    if (one.length === 5 && one.every(Boolean)) row.push(one);
  }
  return row;
});
writeFileSync(out + 'base.json', JSON.stringify({ unicode: base.reduce((m, e) => Math.max(m, e.version), 0), groups: groups.map((g) => g.key), emojis }));

// One file per search language: for each emoji (same order as base.json) "name|keyword|keyword".
const LANGS = { en: 'en', es: 'es', fr: 'fr', it: 'it', de: 'de', no: 'no', bg: 'bg', el: 'el', ko: 'ko', ja: 'ja', vi: 'vi', hi: 'hi', zh: 'zh', ar: 'ar' };
for (const [tag, dir] of Object.entries(LANGS)) {
  const a = JSON.parse(readFileSync(require.resolve(`cldr-annotations-full/annotations/${dir}/annotations.json`), 'utf8')).annotations.annotations;
  // The derived file holds what CLDR builds from the others: hair, direction, family and flag sequences.
  const dv = JSON.parse(readFileSync(require.resolve(`cldr-annotations-derived-full/annotationsDerived/${dir}/annotations.json`), 'utf8')).annotationsDerived.annotations;
  const byPlain = new Map();
  for (const k of Object.keys(dv)) byPlain.set(strip(k), dv[k]);
  for (const k of Object.keys(a)) byPlain.set(strip(k), a[k]);
  let hit = 0;
  const rows = list.map((e, i) => {
    const c = byPlain.get(strip(e.emoji));
    const extra = tag === 'en' ? (e.tags ?? []) : [];
    if (!c) return tag === 'en' ? [e.label, ...extra].join('|') : '';
    hit++;
    const name = (c.tts?.[0] ?? e.label);
    return [...new Set([name, ...(c.default ?? []), ...extra])].join("|");
  });
  writeFileSync(out + tag + '.json', JSON.stringify(rows));
  console.log(tag, hit + '/' + list.length);
}
// The licences travel with the data: served beside editor-licenses.txt.
const lic = (pkg) => { const d = require.resolve(pkg + '/package.json').replace(/package\.json$/, ''); return JSON.parse(readFileSync(d + 'package.json', 'utf8')).name + '@' + JSON.parse(readFileSync(d + 'package.json', 'utf8')).version + '\n' + '-'.repeat(60) + '\n' + readFileSync(d + 'LICENSE', 'utf8').trim(); };
writeFileSync(new URL('../../internal/web/static/emoji-licenses.txt', import.meta.url).pathname,
  'The emoji list, names and keywords bundled with Hearth (ui/src/lib/emoji). Built by ui/scripts/emoji-build.mjs from the packages below.\n\n' +
  [lic('emojibase-data'), lic('cldr-annotations-full'), lic('cldr-annotations-derived-full')].join('\n\n') + '\n');
console.log('emoji', list.length, 'unicode', base.reduce((m, e) => Math.max(m, e.version), 0));

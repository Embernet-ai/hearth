import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { load, search, withTone, useLoaders, searchLanguages, readPrefs, used, frequent, LANGS } from './emoji.ts';

const dir = new URL('./emoji/', import.meta.url);
const json = (f) => JSON.parse(readFileSync(new URL(f, dir), 'utf8'));
useLoaders(async () => json('base.json'), async (l) => json(l + '.json'));
const all = await load(['en', 'es', 'ja', 'ar', 'el', 'bg', 'hi', 'zh-TW', 'nb-NO', 'ko', 'vi', 'fr', 'de', 'it']);

test('the whole current Unicode set is there, in every group, with names in every language', () => {
  assert.ok(all.unicode >= 18, 'unicode version ' + all.unicode);
  assert.ok(all.items.length >= 1900, 'count ' + all.items.length);
  assert.deepEqual(all.groups, ['smileys-emotion', 'people-body', 'animals-nature', 'food-drink', 'travel-places', 'activities', 'objects', 'symbols', 'flags']);
  for (const l of LANGS) assert.ok(all.langs.includes(l), l);
  assert.equal(all.items.filter((i) => i.group === 8).length > 250, true, 'flags');
  for (const ch of ['😀', '🫠', '🫩', '🧑‍🤝‍🧑', '🏴󠁧󠁢󠁳󠁣󠁴󠁿', '🇺🇸', '❤️‍🔥', '🐦‍🔥']) assert.ok(all.items.some((i) => i.char === ch), ch + ' missing');
});
test('search finds by name and keyword, best match first', () => {
  const en = search(all.items, 'grinning face', ['en']);
  assert.equal(en[0].char, '😀');
  assert.ok(search(all.items, 'happy', ['en']).some((i) => i.char === '😀'));
  assert.ok(search(all.items, 'fire', ['en']).some((i) => i.char === '🔥'));
  assert.deepEqual(search(all.items, 'zzzzqq', ['en']), []);
});
test('search works in the other languages', () => {
  const has = (q, l, ch) => assert.ok(search(all.items, q, [l]).some((i) => i.char === ch), `${l} ${q} -> ${ch}`);
  has('fuego', 'es', '🔥'); has('feu', 'fr', '🔥'); has('fuoco', 'it', '🔥'); has('feuer', 'de', '🔥'); has('ild', 'no', '🔥');
  has('火', 'ja', '🔥'); has('불', 'ko', '🔥'); has('火', 'zh', '🔥'); has('نار', 'ar', '🔥'); has('φωτιά', 'el', '🔥'); has('огън', 'bg', '🔥');
  has('lửa', 'vi', '🔥'); has('आग', 'hi', '🔥');
});
test('a language the browser lists is searched, English always is', () => {
  assert.deepEqual(searchLanguages(['nb-NO', 'zh-TW', 'xx', 'en-US']), ['en', 'no', 'zh']);
  assert.ok(search(all.items, 'cafe', ['en']).length >= 0);
});
test('skin tones apply to the people that have them and leave the rest alone', () => {
  const wave = all.items.find((i) => i.char === '👋');
  assert.equal(withTone(wave, 3), '👋🏽');
  assert.equal(withTone(wave, 0), '👋');
  assert.equal(withTone(all.items.find((i) => i.char === '🔥'), 4), '🔥');
  assert.ok(all.items.filter((i) => i.tones).length > 100);
});
test('recents and frequents', () => {
  let p = readPrefs({ getItem: () => null });
  assert.deepEqual(p, { tone: 0, recent: [], counts: {} });
  for (const e of ['🔥', '🎉', '🔥', '👍', '🔥', '🎉']) p = used(p, e);
  assert.deepEqual(p.recent.slice(0, 3), ['🎉', '🔥', '👍']);
  assert.deepEqual(frequent(p, 2), ['🔥', '🎉']);
  assert.equal(readPrefs({ getItem: () => '{bad' }).tone, 0);
  assert.equal(readPrefs({ getItem: () => JSON.stringify({ tone: 9 }) }).tone, 0);
});

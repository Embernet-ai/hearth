import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync } from 'node:fs';
import { emojiKey, emojiImg, withEmoji, emojiOnly, hasPicture, EMOJI_RE } from './emojiimg.ts';

test('an emoji is named by its code points, variation selectors left out', () => {
  assert.equal(emojiKey('👋🏽'), '1f44b-1f3fd');
  assert.equal(emojiKey('❤️'), '2764');
  assert.equal(emojiKey('👩🏽‍💻'), '1f469-1f3fd-200d-1f4bb');
});
test('every emoji with a picture has its file, and a skin tone or a profession gets one too', () => {
  for (const e of ['😀', '👍', '👍🏿', '❤️', '🔥', '👩🏽‍💻', '🧑‍🚀', '🏳️‍🌈']) {
    assert.ok(hasPicture(e), e);
    const k = emojiKey(e);
    assert.ok(existsSync(new URL(`../../public/emoji/img/${k}.webp`, import.meta.url)), k);
    assert.match(emojiImg(e), /^<img class="emj" src="\/emoji\/img\//);
  }
});
test('flags, families and keycaps have no picture and come from the bundled font, whole', () => {
  for (const e of ['🇺🇸', '🇯🇵', '👨‍👩‍👧‍👦', '👩🏽‍❤️‍👨🏾', '1️⃣', '🏴󠁧󠁢󠁥󠁮󠁧󠁿']) {
    assert.ok(!hasPicture(e), e);
    assert.ok(emojiImg(e).startsWith('<span class="emj emj-font"'), e);
  }
});
test('a long sequence is one emoji, not several', () => {
  for (const e of ['👨🏽‍👩🏽‍👧🏽‍👦🏽', '👩🏿‍🤝‍👨🏻', '🏴󠁧󠁢󠁳󠁣󠁴󠁿', '🇨🇦', '🧑🏻‍🦽‍➡️']) {
    assert.equal(e.match(EMOJI_RE())?.length, 1, e);
  }
  assert.equal('🇺🇸🇯🇵'.match(EMOJI_RE())?.length, 2);
});
test('only text outside tags is touched, and plain digits and symbols stay text', () => {
  const h = withEmoji('<a href="https://x/😀">hi 😀 1 # © 2</a>');
  assert.ok(h.startsWith('<a href="https://x/😀">hi <img'));
  assert.equal(h.match(/<img/g)?.length, 1);
  assert.ok(h.endsWith(' 1 # © 2</a>'));
});
test('a message of one to three emoji is large, anything else is not', () => {
  assert.equal(emojiOnly('😀'), 1);
  assert.equal(emojiOnly(' 😀 👍🏽 🎉 '), 3);
  assert.equal(emojiOnly('😀😀😀😀'), 0);
  assert.equal(emojiOnly('hi 😀'), 0);
  assert.equal(emojiOnly(''), 0);
  assert.equal(emojiOnly('👨‍👩‍👧‍👦'), 1);
});

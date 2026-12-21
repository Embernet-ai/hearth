import { test } from 'node:test';
import assert from 'node:assert/strict';
import { renderChat, plain, wrapSelection, sizeSelection } from './chatfmt.ts';

test('underline, strike and size render, and the old marks still do', () => {
  assert.equal(renderChat('a ++under++ b'), 'a <u>under</u> b');
  assert.equal(renderChat('a ~~gone~~ b'), 'a <s>gone</s> b');
  assert.equal(renderChat('[size=large]big[/size]'), '<span class="sz sz-large">big</span>');
  assert.equal(renderChat('**b** _i_ `c`'), '<strong>b</strong> <em>i</em> <code>c</code>');
  assert.equal(renderChat('[size=giant]++**x**++[/size]'), '<span class="sz sz-giant"><u><strong>x</strong></u></span>');
});
test('C++ and a stray marker are plain text', () => {
  assert.equal(renderChat('C++ and C++ are fine'), 'C++ and C++ are fine');
  assert.equal(renderChat('[size=nope]x[/size] [size=large]open'), '[size=nope]x[/size] [size=large]open');
});
test('markup in a message never becomes live markup', () => {
  assert.equal(renderChat('++<img src=x onerror=1>++'), '<u>&lt;img src=x onerror=1&gt;</u>');
  assert.equal(renderChat('[size=large"><b>]x[/size]'), '[size=large&quot;&gt;&lt;b&gt;]x[/size]');
});
test('a mark around a link does not swallow the link, and marks inside code are left alone', () => {
  assert.equal(renderChat('++see https://example.com/a++b ok++'), '<u>see <a href="https://example.com/a++b" target="_blank" rel="noopener noreferrer">https://example.com/a++b</a> ok</u>');
  assert.equal(renderChat('`++x++` ++y++'), '<code>++x++</code> <u>y</u>');
});
test('plain strips only our marks', () => {
  assert.equal(plain('a ++b++ ~~c~~ [size=huge]d[/size] **e**'), 'a b c d **e**');
});
test('the composer wraps, unwraps, and sets sizes', () => {
  assert.deepEqual(wrapSelection('hello world', 6, 11, 'underline'), { text: 'hello ++world++', start: 8, end: 13 });
  assert.deepEqual(wrapSelection('hello ++world++', 6, 15, 'underline'), { text: 'hello world', start: 6, end: 11 });
  assert.deepEqual(wrapSelection('hello ++world++', 8, 13, 'underline'), { text: 'hello world', start: 6, end: 11 });
  assert.equal(wrapSelection('', 0, 0, 'strike').text, '~~text~~');
  assert.equal(sizeSelection('hello world', 6, 11, 'large').text, 'hello [size=large]world[/size]');
  assert.equal(sizeSelection('hello [size=large]world[/size]', 18, 23, 'huge').text, 'hello [size=huge]world[/size]');
  assert.equal(sizeSelection('hello [size=large]world[/size]', 18, 23, '').text, 'hello world');
});
test('a huddle join line becomes one link that opens the meeting', () => {
  assert.equal(renderChat('started a huddle. Join: https://hearth.fireballz.ai/meetings/ab12-cd?audio=1'), 'started a huddle. Join: <a href="https://hearth.fireballz.ai/meetings/ab12-cd?audio=1" class="huddle-join">Join the huddle</a>');
  assert.equal(renderChat('started a huddle. Join: /meetings/ab12-cd?audio=1'), 'started a huddle. Join: <a href="/meetings/ab12-cd?audio=1" class="huddle-join">Join the huddle</a>');
});

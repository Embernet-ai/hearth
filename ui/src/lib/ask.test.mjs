import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parts, asksItself, ask, asked } from './ask.ts';

test('an answer is split into its text and its numbered citations, in order', () => {
  assert.deepEqual(parts('Check 85 Nm [1]. Sign the sheet [2][3]'), [{ t: 'Check 85 Nm ' }, { n: '1' }, { t: '. Sign the sheet ' }, { n: '2' }, { n: '3' }]);
  assert.deepEqual(parts(undefined), []);
  assert.deepEqual(parts('no marks'), [{ t: 'no marks' }]);
});

test('only a question that ends in a question mark asks itself', () => {
  assert.equal(asksItself('what torque check does line three need?'), true);
  assert.equal(asksItself('torque check'), false);
  assert.equal(asksItself('a?'), false);
});

test('asking posts the question and returns the reply; a dead server is a sentence, an abort says nothing', async () => {
  const seen = [];
  const ok = await ask('why?', new AbortController().signal, async (url, init) => { seen.push([url, init.method, String(init.body)]); return { On: true, Answer: { Text: 'x' } }; });
  assert.deepEqual(seen, [['/search/ask', 'POST', 'q=why%3F']]);
  assert.equal(ok.Answer.Text, 'x');
  const down = await ask('why?', new AbortController().signal, async () => { throw new Error('500'); });
  assert.match(down.Error, /could not be reached/);
  const ctl = new AbortController();
  ctl.abort();
  assert.equal(await ask('why?', ctl.signal, async () => { throw new Error('x'); }), null);
});

test('the history read is null when it cannot be read, and never a null list', async () => {
  assert.equal(await asked(new AbortController().signal, async () => { throw new Error('404'); }), null);
  assert.deepEqual(await asked(new AbortController().signal, async () => ({ On: true, History: null })), { On: true, History: [] });
});

import { looksLikeQuestion } from './ask.ts';
test('the answer card is offered for questions only', () => {
  assert.equal(looksLikeQuestion('press'), false);
  assert.equal(looksLikeQuestion('press brake cooler'), false);
  assert.equal(looksLikeQuestion('who owns the press brake contract'), true);
  assert.equal(looksLikeQuestion('torque spec?'), true);
});

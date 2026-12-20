import { test } from 'node:test';
import assert from 'node:assert/strict';
import { begin, merge, settle, ordered, flat, status, run, marked, REQUESTS } from './usearch.ts';

const g = (key, system, ...ids) => ({ key, label: key, system, items: ids.map((id) => ({ id, title: id, href: '/x/' + id, icon: 'doc', external: system === 'ops' })) });

test('groups come out in the house order, EmberOps last, whatever order they arrived in', () => {
  let s = begin('bolt');
  s = merge(s, { source: 'ops', groups: [g('ops:Asset', 'ops', 'a1'), g('ops:Item', 'ops', 'i1')] });
  s = merge(s, { source: 'chat', groups: [g('chat', 'hearth', 'm1')] });
  s = merge(s, { source: 'docs', groups: [g('file', 'hearth', 'f1'), g('task', 'hearth', 't1')] });
  assert.deepEqual(ordered(s).map((x) => x.key), ['task', 'file', 'chat', 'ops:Asset', 'ops:Item']);
  assert.deepEqual(flat(ordered(s)).map((i) => i.id), ['t1', 'f1', 'm1', 'a1', 'i1']);
});

test('a group that arrives twice is joined, without repeating an item', () => {
  let s = begin('x');
  s = merge(s, { source: 'docs', groups: [g('chat', 'hearth', 'm1')] });
  s = merge(s, { source: 'mail', groups: [g('chat', 'hearth', 'm1', 'm2')] });
  assert.deepEqual(ordered(s)[0].items.map((i) => i.id), ['m1', 'm2']);
});

test('merging never changes the state it was given', () => {
  const a = begin('x');
  const b = merge(a, { source: 'docs', groups: [g('task', 'hearth', 't1')] });
  assert.equal(Object.keys(a.groups).length, 0);
  assert.equal(Object.keys(b.groups).length, 1);
});

test('the status line says what is still out and what could not be searched', () => {
  let s = begin('x');
  assert.equal(status(s), 'Searching EmberOps…');
  s = settle(s, 'ops');
  assert.equal(status(s), 'Searching mail…');
  s = settle(settle(s, 'mail'), 'local');
  assert.equal(status(s), '');
  s = merge(s, { source: 'ops', error: 'took too long to answer' });
  assert.equal(status(s), 'EmberOps took too long to answer.');
  s = merge(begin('x'), { source: 'ops', unavailable: 'sign in with Vord to search EmberOps' });
  assert.match(status(settle(settle(settle(s, 'ops'), 'mail'), 'local')), /EmberOps: sign in with Vord/);
});

test('the quick requests update at once and a slow one is waited for without holding them', async () => {
  const seen = [];
  const answers = {
    'docs,chat,people': { events: [{ source: 'docs', groups: [g('task', 'hearth', 't1')] }] },
    mail: { events: [] },
    ops: { events: [{ source: 'ops', groups: [g('ops:Asset', 'ops', 'a1')] }] },
  };
  const fetcher = async (url) => {
    const src = new URL(url, 'http://x').searchParams.get('source');
    if (src === 'ops') await new Promise((r) => setTimeout(r, 40));
    return answers[src];
  };
  await run('bolt', new AbortController().signal, (s) => seen.push({ keys: ordered(s).map((x) => x.key), pending: [...s.pending] }), fetcher);
  const firstWithTask = seen.find((x) => x.keys.includes('task'));
  assert.ok(firstWithTask.pending.includes('ops'), 'Hearth results were on screen while EmberOps was still out');
  assert.deepEqual(seen.at(-1).keys, ['task', 'ops:Asset']);
  assert.deepEqual(seen.at(-1).pending, []);
  assert.equal(REQUESTS.length, 3);
});

test('a request that fails is a note, and an aborted search says nothing', async () => {
  let last;
  await run('bolt', new AbortController().signal, (s) => (last = s), async (u) => {
    if (u.includes('source=ops')) throw new Error('500');
    return { events: [] };
  });
  assert.match(status(last), /EmberOps could not be searched/);
  const ctl = new AbortController();
  let calls = 0;
  await run('bolt', ctl.signal, () => calls++, async () => { ctl.abort(); throw new Error('aborted'); });
  assert.equal(calls, 1, 'only the opening update');
});

test('only the highlighter\'s own markup is drawn', () => {
  assert.equal(marked('a <mark>b</mark> &lt;img&gt;'), 'a <mark>b</mark> &lt;img&gt;');
  assert.equal(marked('x <img src=x onerror=alert(1)> <mark onclick=bad>y</mark> <script>z</script>'), 'x  y</mark> z'); // a mark that carries an attribute is dropped, its stray closer is inert
  assert.equal(marked(undefined), '');
});

import { toHits, parseSearchURL, searchURL, emptyFilters, applyFilters, facets, quick, dedupeBy } from './usearch.ts';

const mk = (key, system, id, extra = {}) => ({ key, label: key + 's', system, items: [{ id, title: id, href: '/x/' + id, icon: 'doc', ...extra }] });

test('filters round trip through the address', () => {
  const f = emptyFilters();
  f.app = ['hearth']; f.type = ['task', 'file']; f.from = '2026-01-01';
  const url = searchURL('bolt torque', f, 3);
  const back = parseSearchURL(url.slice(url.indexOf('?')));
  assert.equal(back.q, 'bolt torque');
  assert.deepEqual(back.filters, f);
  assert.equal(back.page, 3);
});

test('facet counts ignore their own filter but honor the others', () => {
  const hits = toHits([mk('task', 'hearth', 't1'), mk('task', 'hearth', 't2'), mk('ops:Asset', 'ops', 'a1')]);
  const f = emptyFilters();
  f.app = ['hearth'];
  const fa = facets(hits, f);
  assert.deepEqual(fa.app.map((x) => [x.key, x.n]), [['hearth', 2], ['ops', 1]]);
  assert.deepEqual(fa.type.map((x) => [x.key, x.n]), [['task', 2]]);
  assert.equal(applyFilters(hits, f).length, 2);
});

test('date filters keep only hits inside the range', () => {
  const hits = toHits([mk('task', 'hearth', 't1', { updated: '2026-02-01T10:00:00Z' }), mk('doc', 'hearth', 'd1', { updated: '2025-02-01T10:00:00Z' })]);
  const f = emptyFilters();
  f.from = '2026-01-01';
  assert.deepEqual(applyFilters(hits, f).map((h) => h.id), ['t1']);
});

test('the dropdown shows the best few of each type and the page drops repeats', () => {
  const items = Array.from({ length: 6 }, (_, i) => ({ id: 'd' + i, title: 'd', href: '/d/' + i, icon: 'doc' }));
  const hits = toHits([{ key: 'document', label: 'Documents', system: 'hearth', items }, mk('task', 'hearth', 't1')]);
  assert.equal(quick(hits).filter((h) => h.type === 'document').length, 3);
  assert.equal(dedupeBy([{ u: 'a' }, { u: 'a' }, { u: 'b' }], (x) => x.u).length, 2);
});

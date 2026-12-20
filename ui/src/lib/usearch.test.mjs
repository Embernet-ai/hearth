import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fromApi, iconFor, typeLabel, apiURL, searchURL, parseSearchURL, emptyFilters, runQuick, quickStatus, quick, dedupeBy, marked, activeCount, askSettled, mergeAnswers } from './usearch.ts';

const hit = (app, type, id, extra = {}) => ({ app, type, id, title: id, breadcrumb: [], snippet: '', url: `/x/${id}`, external: false, tags: [], ...extra });
const reply = (hits, partial = []) => ({ q: 'x', total: hits.length, page: 1, size: 30, hits, partial });

test('an API hit becomes a row with a readable type, an icon and a breadcrumb', () => {
  const h = fromApi(hit('ops', 'work_order', 'w1', { breadcrumb: ['Plant 2', 'Line 3'], owner: { id: 'u', name: 'Dale' }, updated: '2026-02-01T10:00:00Z' }), [{ key: 'work_order', label: 'Work order', n: 2 }]);
  assert.equal(h.typeLabel, 'Work orders');
  assert.equal(h.icon, 'workorder');
  assert.equal(h.breadcrumb, 'Plant 2 / Line 3');
  assert.equal(h.owner, 'Dale');
  assert.equal(h.appLabel, 'EmberOps');
  assert.equal(typeLabel('company'), 'Companies');
  assert.equal(iconFor('Maintenance Work Order'), 'workorder');
  assert.equal(iconFor('task'), 'task');
});

test('filters round trip through the address and into the API call', () => {
  const f = emptyFilters();
  f.app = ['hearth']; f.type = ['task', 'file']; f.from = '2026-01-01'; f.status = ['open'];
  const url = searchURL('bolt torque', f, 3);
  const back = parseSearchURL(url.slice(url.indexOf('?')));
  assert.equal(back.q, 'bolt torque');
  assert.deepEqual(back.filters, f);
  assert.equal(back.page, 3);
  assert.equal(activeCount(f), 5);
  const api = new URL(apiURL('bolt torque', f, 3, 10), 'http://x');
  assert.deepEqual(api.searchParams.getAll('type'), ['task', 'file']);
  assert.equal(api.searchParams.get('page'), '3');
  assert.equal(api.searchParams.get('quick'), null);
  assert.equal(new URL(apiURL('a', f, 1, 30, true), 'http://x').searchParams.get('quick'), '1');
});

test('the dropdown asks Hearth and the other apps on their own and fills in as each answers', async () => {
  const seen = [];
  const fetcher = async (url) => {
    const apps = new URL(url, 'http://x').searchParams.getAll('app');
    if (apps.includes('hearth')) return reply([hit('hearth', 'task', 't1')]);
    return reply([hit('thoth', 'ticket', 'k1'), hit('ops', 'asset', 'a1')], [{ app: 'ops', note: 'took too long to answer' }]);
  };
  let last;
  await runQuick('press', new AbortController().signal, (s) => { seen.push(s.pending.length); last = s; }, fetcher);
  assert.deepEqual(last.hits.map((h) => h.app), ['hearth', 'thoth', 'ops']);
  assert.equal(last.pending.length, 0);
  assert.match(quickStatus(last), /EmberOps: took too long to answer\./);
  assert.ok(seen.includes(2) && seen.includes(0));
});

test('a source that fails is a note, not an error', async () => {
  const fetcher = async (url) => { if (new URL(url, 'http://x').searchParams.getAll('app').includes('hearth')) throw new Error('500'); return reply([hit('thoth', 'ticket', 'k1')]); };
  let last;
  await runQuick('x', new AbortController().signal, (s) => (last = s), fetcher);
  assert.equal(last.hits.length, 1);
  assert.match(quickStatus(last), /could not be searched/);
});

test('an aborted search says nothing', async () => {
  const ctl = new AbortController();
  const updates = [];
  const fetcher = async () => { ctl.abort(); throw new Error('aborted'); };
  await runQuick('x', ctl.signal, (s) => updates.push(s), fetcher);
  assert.equal(updates.length, 1); // only the first, empty state
});

test('the dropdown shows the best few of each type, and nothing is shown twice', () => {
  const rows = Array.from({ length: 6 }, (_, i) => fromApi(hit('hearth', 'document', 'd' + i)));
  rows.push(fromApi(hit('hearth', 'task', 't1')));
  assert.equal(quick(rows).filter((h) => h.type === 'document').length, 3);
  assert.equal(dedupeBy([{ u: 'a' }, { u: 'a' }, { u: 'b' }], (x) => x.u).length, 2);
});

test('only the highlighter\'s own tags are drawn', () => {
  assert.equal(marked('a <mark>b</mark> <script>x</script>'), 'a <mark>b</mark> x');
});

test('a source that was still working is asked for once more, and its hits are merged in', async () => {
  let calls = 0;
  const fetcher = async () => {
    calls += 1;
    if (calls === 1) return { ...reply([hit('hearth', 'task', 't1')]), pending: ['ops'] };
    return { ...reply([hit('hearth', 'task', 't1'), hit('ops', 'asset', 'a1')]), pending: [] };
  };
  const seen = [];
  await askSettled('/api/search?q=press', new AbortController().signal, (r, final) => seen.push([r.hits.length, final]), fetcher, 1);
  assert.equal(calls, 2);
  assert.deepEqual(seen, [[1, false], [2, true]]);
});

test('no source pending means one ask only', async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return { ...reply([hit('hearth', 'task', 't1')]), pending: [] }; };
  const seen = [];
  await askSettled('/api/search?q=press', new AbortController().signal, (r, final) => seen.push(final), fetcher, 1);
  assert.equal(calls, 1);
  assert.deepEqual(seen, [true]);
});

test('a source still pending after the second ask is not asked a third time', async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return { ...reply([hit('hearth', 'task', 't1')]), pending: ['ops'] }; };
  await askSettled('/api/search?q=press', new AbortController().signal, () => {}, fetcher, 1);
  assert.equal(calls, 2);
});

test('an aborted search is not asked again', async () => {
  const ctl = new AbortController();
  let calls = 0;
  const fetcher = async () => { calls += 1; ctl.abort(); return { ...reply([hit('hearth', 'task', 't1')]), pending: ['ops'] }; };
  await askSettled('/api/search?q=press', ctl.signal, () => assert.fail('an aborted search answered'), fetcher, 1);
  assert.equal(calls, 1);
});

test('the dropdown asks the other apps again when one was pending and shows the late hits', async () => {
  const asks = {};
  const fetcher = async (url) => {
    const apps = new URL(url, 'http://x').searchParams.getAll('app');
    const key = apps.join(',');
    asks[key] = (asks[key] ?? 0) + 1;
    if (apps.includes('hearth')) return reply([hit('hearth', 'task', 't1')]);
    if (asks[key] === 1) return { ...reply([hit('thoth', 'ticket', 'k1')]), pending: ['ops'] };
    return { ...reply([hit('thoth', 'ticket', 'k1'), hit('ops', 'asset', 'a1')]), pending: [] };
  };
  let last;
  await runQuick('press', new AbortController().signal, (s) => (last = s), fetcher);
  assert.deepEqual(last.hits.map((h) => h.app), ['hearth', 'thoth', 'ops']);
  assert.equal(last.pending.length, 0);
  assert.equal(quickStatus(last), '');
});

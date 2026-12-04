// The service worker must hand the page the network's answer without waiting on the cache. Live 2026-12-04: a browser with a 151 MB
// CacheStorage sat on its loader for good because the worker awaited its cache writes before returning the response.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';

const source = fs.readFileSync(new URL('../../../internal/web/static/sw.js', import.meta.url), 'utf8').replace('__BUILD__', 'test');

function worker({ openNever = false, putNever = false, putThrows = false, matchNever = false } = {}) {
  const waited = [];
  const never = new Promise(() => {});
  const cache = { put: () => (putNever ? never : putThrows ? Promise.reject(new Error('QuotaExceededError')) : Promise.resolve()) };
  const caches = {
    open: () => (openNever ? never : Promise.resolve(cache)),
    match: () => (matchNever ? never : Promise.resolve(undefined)),
  };
  const sandbox = {
    self: { addEventListener() {}, location: { origin: 'https://h.test' }, clients: {}, registration: {} },
    caches, console, setTimeout, clearTimeout, URL, Request: class extends Request { constructor(u, i) { super(typeof u === 'string' && u.startsWith('/') ? 'https://h.test' + u : u, i); } }, Response, Headers, indexedDB: undefined,
    fetch: () => Promise.resolve(new Response('{"page":{}}', { headers: { 'Content-Type': 'application/json', 'X-Hearth-Page-Data': '1' } })),
  };
  vm.runInNewContext(source, sandbox);
  return { sandbox, waited, event: { waitUntil: (p) => waited.push(p) } };
}

const dataReq = () => new Request('https://h.test/', { headers: { Accept: 'application/json' } });
const answered = (p) => Promise.race([p.then((r) => r), new Promise((r) => setTimeout(() => r('HUNG'), 500))]);

for (const [name, opts] of [
  ['a cache write that never settles', { putNever: true }],
  ['a cache that never opens', { openNever: true }],
  ['a cache write that fails on quota', { putThrows: true }],
]) {
  test(`page data is returned at once with ${name}`, async () => {
    const w = worker(opts);
    const res = await answered(w.sandbox.handleGet(dataReq(), new URL('https://h.test/'), w.event));
    assert.notEqual(res, 'HUNG', 'the response waited on the cache');
    assert.equal(await res.text(), '{"page":{}}');
    assert.equal(w.waited.length, 1, 'the write runs under waitUntil');
    if (opts.putThrows) await assert.doesNotReject(w.waited[0]);
  });
}

test('a hashed asset is fetched when the cache read never answers', async () => {
  const w = worker({ matchNever: true, putNever: true });
  const res = await Promise.race([w.sandbox.handleGet(new Request('https://h.test/_astro/a.js'), new URL('https://h.test/_astro/a.js'), w.event),
    new Promise((r) => setTimeout(() => r('HUNG'), 5000))]);
  assert.notEqual(res, 'HUNG');
});

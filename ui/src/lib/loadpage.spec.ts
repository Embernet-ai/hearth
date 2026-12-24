import { afterEach, describe, expect, test, vi } from 'vitest';
import { loadPage, PageError } from './api';

// Live 2026-12-04: a browser whose data fetch never settled sat on "Loading" for good, with no Try again.
afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); });

const ok = () => {
  const r = new Response(JSON.stringify({ page: {} }), { headers: { 'Content-Type': 'application/json' } });
  Object.defineProperty(r, 'url', { value: 'https://h.test/' });
  return r;
};

describe('loadPage', () => {
  test('a fetch that never settles is retried once past the caches, then reported, never left hanging', async () => {
    vi.useFakeTimers();
    const calls: (RequestCache | undefined)[] = [];
    vi.stubGlobal('fetch', (_p: string, init: RequestInit) => { calls.push(init.cache); return new Promise(() => {}); });
    const out = loadPage('/', undefined, 1000).then(() => 'loaded', (e) => e);
    await vi.advanceTimersByTimeAsync(1000);
    await vi.advanceTimersByTimeAsync(1000);
    const err = await out;
    expect(err).toBeInstanceOf(PageError);
    expect(calls).toEqual([undefined, 'reload']);
  });

  test('the retry that answers is the page', async () => {
    vi.useFakeTimers();
    let n = 0;
    vi.stubGlobal('fetch', () => (++n === 1 ? new Promise(() => {}) : Promise.resolve(ok())));
    const out = loadPage('/', undefined, 1000);
    await vi.advanceTimersByTimeAsync(1000);
    expect((await out).env).toEqual({ page: {} });
    expect(n).toBe(2);
  });

  test('a page that answers at once is fetched once', async () => {
    let n = 0;
    vi.stubGlobal('fetch', () => { n++; return Promise.resolve(ok()); });
    await loadPage('/');
    expect(n).toBe(1);
  });

  test('leaving the page stops the load without a retry', async () => {
    vi.useFakeTimers();
    let n = 0;
    vi.stubGlobal('fetch', () => { n++; return new Promise(() => {}); });
    const ctl = new AbortController();
    const out = loadPage('/', ctl.signal, 1000).then(() => 'loaded', (e) => e);
    ctl.abort();
    await vi.advanceTimersByTimeAsync(1500);
    await out;
    expect(n).toBe(1);
  });
});

describe('a protocol-relative path', () => {
  test.each([['//', '/'], ['///x', '/x'], ['//tasks?a=1', '/tasks?a=1'], ['/tasks', '/tasks']])('%s is fetched as %s, never as a host-less URL', async (given, want) => {
    const seen: string[] = [];
    vi.stubGlobal('fetch', (p: string) => { seen.push(p); return Promise.resolve(ok()); });
    await loadPage(given);
    expect(seen).toEqual([want]);
  });
});

describe('a signed-out fetch that the browser refuses', () => {
  test('a network TypeError (a cross-origin sign-in redirect) reaches the caller as a TypeError, which the app answers by opening the address itself', async () => {
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('Failed to fetch')));
    await expect(loadPage('/')).rejects.toBeInstanceOf(TypeError);
  });
});

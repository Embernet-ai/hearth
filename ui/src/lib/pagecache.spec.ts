import { describe, expect, test } from 'vitest';
import { forgetAll, KEEP_MS, recall, remember, staleRetryMs } from './pagecache';
import type { Envelope } from './types';

const env = (template: string, page: object = {}) => ({ template, page, assets: { css: [], scripts: [] } }) as unknown as Envelope;

// Live 2026-12-18: going back to the dashboard left the page you came from on screen for 3 to 20 seconds.
describe('pagecache', () => {
  test('the dashboard is drawn at once on a return and nothing else is kept', () => {
    forgetAll();
    remember('/', env('dashboard'), 1000);
    remember('/documents', env('documents'), 1000);
    expect(recall('/', 2000)?.template).toBe('dashboard');
    expect(recall('/documents', 2000)).toBeNull();
  });
  test('a kept page is not shown once it is old, and saving anything empties the lot', () => {
    forgetAll();
    remember('/', env('dashboard'), 0);
    expect(recall('/', KEEP_MS + 1)).toBeNull();
    remember('/', env('dashboard'), 0);
    forgetAll();
    expect(recall('/', 1)).toBeNull();
  });
  test('a page the server sent as still being read is asked for again, four times at most', () => {
    const stale = env('dashboard', { Dash: { Stale: true } });
    expect(staleRetryMs(stale, 0)).toBeGreaterThan(0);
    expect(staleRetryMs(stale, 4)).toBe(0);
    expect(staleRetryMs(env('dashboard', { Dash: { Stale: false } }), 0)).toBe(0);
    expect(staleRetryMs(env('documents'), 0)).toBe(0);
  });
});

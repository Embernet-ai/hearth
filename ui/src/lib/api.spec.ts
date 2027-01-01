import { describe, expect, test } from 'vitest';
import { afterEach, vi } from 'vitest';
import { getPage, isFile, isPage, loadPage, PageError, withoutFormat } from './api';

// The interface posts every form to a page through fetch and draws the answer. A post that answers with a redirect to another
// site (Connect my Google Workspace account sends the person to Google to say yes) cannot be followed by fetch, so the service
// worker showed "That one needs a connection" and the button never worked. Those posts are left to the browser.
describe('isPage', () => {
  test('a connect post that leaves for the provider is not a page', () => {
    expect(isPage('/integrations/google/connect')).toBe(false);
    expect(isPage('/integrations/microsoft/connect')).toBe(false);
  });
  test('the pages around it still are', () => {
    expect(isPage('/settings/connectors')).toBe(true);
    expect(isPage('/integrations/google/disconnect')).toBe(true);
    expect(isPage('/integrations/google/sync')).toBe(true);
  });
});

// The time report's Download buttons did nothing in the interface: the format is in the query, so the address looked like a page.
describe('files named by format in the query', () => {
  test('a csv or xlsx request is a file, not a page', () => {
    expect(isFile('/reports/time?from=2026-11-01&format=xlsx')).toBe(true);
    expect(isFile('/reports/time?person=p1&format=csv&approval=pending')).toBe(true);
    expect(isPage('/reports/time?detail=1&all=1&format=csv')).toBe(false);
    expect(isPage('/reports/time?format=xlsx')).toBe(false);
  });
  test('the report page itself is still a page', () => {
    expect(isPage('/reports/time?from=2026-11-01&to=2026-11-30&approval=pending')).toBe(true);
    expect(isFile('/reports/time?note=format%3Dcsv')).toBe(false);
  });
});

describe('returning from sign-in to a file', () => {
  test('the report page is the address without the format', () => {
    expect(withoutFormat('/reports/time?from=2026-11-01&format=xlsx&approval=pending')).toBe('/reports/time?from=2026-11-01&approval=pending');
    expect(withoutFormat('/reports/time?format=csv')).toBe('/reports/time');
  });
});

// Live 2027-01-01: /settings/import-workspace showed "The server answered 200 with something that is not page data" once. The service worker
// answers a page's data with its HTML no-signal page when the network failed and it holds no copy, and a proxy can answer the same while a
// pod restarts. Both are a moment's trouble, so the page is asked for once more before the person is told.
describe('page data that is not JSON', () => {
  afterEach(() => vi.unstubAllGlobals());
  const html = () => new Response('<html>offline</html>', { status: 200, headers: { 'Content-Type': 'text/html' } });
  const json = () => new Response('{"template":"x","page":{}}', { status: 200, headers: { 'Content-Type': 'application/json' } });

  test('an HTML answer is retryable and names its status', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(html()));
    const err = await getPage('/settings/import-workspace').catch((e) => e);
    expect(err).toBeInstanceOf(PageError);
    expect(err.retryable).toBe(true);
    expect(err.status).toBe(200);
  });
  test('the service worker no-signal answer is a lost connection', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"error":"offline"}', { status: 503, headers: { 'Content-Type': 'application/json', 'X-Hearth-Offline': '1' } })));
    const err = await getPage('/settings/import-workspace').catch((e) => e);
    expect(err.status).toBe(0);
  });
  test('loadPage asks again once and opens the page', async () => {
    const f = vi.fn().mockResolvedValueOnce(html()).mockResolvedValueOnce(json());
    vi.stubGlobal('fetch', f);
    const out = await loadPage('/settings/import-workspace');
    expect(out.env.template).toBe('x');
    expect(f).toHaveBeenCalledTimes(2);
  });
  test('a second HTML answer is reported', async () => {
    vi.stubGlobal('fetch', vi.fn().mockImplementation(() => Promise.resolve(html())));
    await expect(loadPage('/settings/import-workspace')).rejects.toThrow(/not page data/);
  });
});

import type { Envelope } from './types';

// Every address the server has is a page of the interface, so an address in the bar and the address the
// data is fetched from are the same string. These are the exceptions: downloads, images, feeds and the
// requests a machine makes. A link to one is left to the browser.
const NOT_PAGES = /^\/(files|avatar|export|calendar\/feed|inbound|static|api|events|login\/sso|auth\/|integrations\/[a-z0-9]+\/connect|logout$|_astro|theme-next\.js|sw\.js|healthz|readyz|manifest)|\.(csv|ics|pdf|png|jpg|svg|zip|xlsx|js|css|webmanifest)(\?|$)|\/(avatar|qr|label|download|export)(\?|$|\/)/;

/** Whether an address (path and query, same origin) is a page the interface draws. */
/**
 * An address with its leading slashes collapsed to one. "//" is a protocol-relative URL with no host, which fetch refuses before
 * any request leaves the browser (the page then said Hearth could not be reached), and "//tasks" would name a host called tasks.
 */
export function cleanPath(address: string): string {
  return address.replace(/^\/{2,}/, '/');
}

export function isPage(address: string): boolean {
  const path = address.split('?')[0];
  return !NOT_PAGES.test(address) && !isFile(address) && !/\.[a-z0-9]{2,4}$/i.test(path);
}

/**
 * Whether an address asks for a file: a report or list in csv or xlsx. The format is in the query, not on the path, so the
 * extension check above cannot see it. Drawn as a page it was fetched as JSON, answered with a file and thrown away: every
 * Download button on the time report did nothing. A link or a form for one is left to the browser, which saves the file or,
 * when the sign-in has ended, is sent to sign in and back.
 */
export function isFile(address: string): boolean {
  const q = address.split('?')[1] ?? '';
  return /(^|&)format=(csv|xlsx)(&|#|$)/i.test(q.split('#')[0]);
}

/** The same address with the file format taken off: the report page a file came from. */
export function withoutFormat(address: string): string {
  const [path, rest = ''] = address.split('?');
  const q = rest.split('&').filter((kv) => !/^format=/i.test(kv)).join('&');
  return q ? `${path}?${q}` : path;
}

export class PageError extends Error {
  /** retryable: the answer was not the server's own (a proxy's page, a redirect to a provider), so asking once more is sound. */
  constructor(public status: number, message: string, public retryable = false) {
    super(message);
  }
}

/**
 * One page's data. The server decides what this person may see exactly as it does
 * for the page: a signed-out request is redirected by the server to the
 * sign-in page, and that arrives here as the login page's data.
 */
export async function getPage(path: string, signal?: AbortSignal, cache?: RequestCache): Promise<{ env: Envelope; url: string; status: number }> {
  path = cleanPath(path);
  const res = await fetch(path, { headers: { Accept: 'application/json' }, credentials: 'same-origin', signal, ...(cache ? { cache } : {}) });
  const ct = res.headers.get('Content-Type') ?? '';
  // The service worker answers a page's data with this when the network failed and it holds no recent copy. It is a lost connection,
  // not a broken page, so it is reported as one (status 0) and loadPage tries once more.
  if (res.status === 503 && res.headers.get('X-Hearth-Offline') === '1') {
    throw new PageError(0, 'Hearth could not be reached. Check the connection and try again.');
  }
  if (!ct.includes('application/json')) {
    // An HTML answer to a data request is whatever sat in the way for a moment (a proxy's page while a pod restarts, the sign-in page of a
    // provider after a redirect). It is retried once like a silence, and only reported if it comes again.
    throw new PageError(res.status, `The server answered ${res.status} with something that is not page data.`, res.status === 200 || res.status >= 500);
  }
  // A response the service worker made itself (a copy it kept, the no-signal page) can carry no address; the address asked for stands in.
  const origin = typeof location === 'undefined' ? 'http://localhost' : location.origin;
  let where: URL;
  try { where = new URL(res.url || path, origin); } catch { where = new URL(path, origin); }
  return { env: (await res.json()) as Envelope, url: where.pathname + where.search, status: res.status };
}

/** AbortSignal.any where the browser has it, and the same thing built by hand where it does not (a phone's web view is often a few versions behind). */
export function anySignal(signals: AbortSignal[]): AbortSignal {
  if (typeof AbortSignal.any === 'function') return AbortSignal.any(signals);
  const c = new AbortController();
  for (const s of signals) {
    if (s.aborted) {
      c.abort(s.reason);
      break;
    }
    s.addEventListener('abort', () => c.abort(s.reason), { once: true });
  }
  return c.signal;
}

/** How long a page's data may take before the load is given up on and tried once more. */
export const PAGE_TIMEOUT_MS = 15000;

/**
 * getPage for opening a page. It never waits forever: a fetch that does not settle in PAGE_TIMEOUT_MS is cancelled and tried
 * once more past the browser's and the service worker's caches (a stuck cache once left a browser on its loader for good), and a
 * second silence is an error the page shows with Try again. The caller's signal still cancels everything.
 */
export async function loadPage(path: string, signal?: AbortSignal, timeoutMs: number = PAGE_TIMEOUT_MS): Promise<{ env: Envelope; url: string; status: number }> {
  path = cleanPath(path);
  const attempt = async (cache?: RequestCache) => {
    const timer = new AbortController();
    const both = signal ? anySignal([signal, timer.signal]) : timer.signal;
    let handle: ReturnType<typeof setTimeout> | undefined;
    const silence = new Promise<never>((_, reject) => {
      handle = setTimeout(() => {
        timer.abort();
        reject(new PageError(0, 'Hearth took too long to answer. Check the connection and try again.'));
      }, timeoutMs);
    });
    try {
      return await Promise.race([getPage(path, both, cache), silence]);
    } finally {
      clearTimeout(handle);
    }
  };
  try {
    return await attempt();
  } catch (err) {
    if (signal?.aborted) throw err;
    if (err instanceof PageError && (err.status === 0 || err.retryable)) return attempt('reload');
    throw err;
  }
}

/**
 * A form post, to the same address with the same fields the form carries.
 * The server answers with a redirect to where the action leads; fetch follows it
 * with the JSON Accept header, so the answer is the next page's data.
 */
/** A form's fields as the form carries them: urlencoded, unless it carries a file (then multipart). */
export function encode(data: FormData): FormData | URLSearchParams {
  for (const [, v] of data.entries()) if (v instanceof File) return data;
  const p = new URLSearchParams();
  for (const [k, v] of data.entries()) p.append(k, v as string);
  return p;
}

export async function post(action: string, body: FormData | URLSearchParams): Promise<{ env: Envelope; url: string; status: number }> {
  const res = await fetch(action, { method: 'POST', body: body instanceof FormData ? encode(body) : body, headers: { Accept: 'application/json' }, credentials: 'same-origin' });
  const ct = res.headers.get('Content-Type') ?? '';
  if (!ct.includes('application/json')) {
    // A sign-in that sends the person back to a file they asked for (a report download whose session had ended): the browser
    // saves the file, and the interface shows the report it came from.
    const to = new URL(res.url).pathname + new URL(res.url).search;
    if (res.redirected && isFile(to)) {
      location.assign(to);
      return getPage(withoutFormat(to));
    }
    throw new PageError(res.status, `The server answered ${res.status}.`);
  }
  return { env: (await res.json()) as Envelope, url: new URL(res.url).pathname + new URL(res.url).search, status: res.status };
}

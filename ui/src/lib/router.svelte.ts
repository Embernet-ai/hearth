import { cleanPath, isPage } from './api';

// A tiny router: the address bar holds the server's own address, and a click on a link inside the
// app is turned into a pushState so the page is not reloaded.
/** Rewrites an address bar that starts with more than one slash to the one path it means, before anything reads it. */
function fixAddressBar() {
  if (typeof location === 'undefined' || !/^\/{2,}/.test(location.pathname)) return;
  history.replaceState(history.state, '', cleanPath(location.pathname) + location.search + location.hash);
}

class Router {
  /** The server path and query being shown. */
  current = $state(location.pathname + location.search);

  /**
   * How many pages of this app sit behind the one on screen in this tab: 0 on a page opened straight from a link, a bookmark or
   * a reload of the first page. A Back button goes back when it is above 0 and to its own list when it is not. It lives in
   * history.state, so a reload keeps it.
   */
  depth = $state(Router.read(typeof history === 'undefined' ? null : history.state));

  private static read(st: unknown): number {
    const d = (st as { d?: unknown } | null)?.d;
    return typeof d === 'number' && d > 0 ? d : 0;
  }

  constructor() {
    if (typeof history !== 'undefined' && history.state?.d === undefined) history.replaceState({ ...(history.state ?? {}), d: 0 }, '');
    addEventListener('popstate', (e) => {
      fixAddressBar();
      this.current = location.pathname + location.search;
      this.depth = Router.read(e.state);
    });
  }

  go(address: string, replace = false) {
    const u = new URL(cleanPath(address), location.origin);
    const url = u.pathname + u.search;
    if (replace) history.replaceState({ d: this.depth }, '', url);
    else {
      this.depth += 1;
      history.pushState({ d: this.depth }, '', url);
    }
    this.current = location.pathname + location.search;
  }
}

fixAddressBar();
export const router = new Router();

/** Click handler for links: plain left clicks on pages stay in the app. */
export function intercept(e: MouseEvent) {
  const a = (e.target as HTMLElement).closest('a');
  if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  if ((a.target && a.target !== '_self') || a.hasAttribute('download')) return;
  const u = new URL(a.href, location.origin);
  if (u.origin !== location.origin || !isPage(u.pathname + u.search) || (u.pathname === location.pathname && u.search === location.search && u.hash)) return;
  e.preventDefault();
  router.go(u.pathname + u.search);
}

// The zone the person reads their clock in. The server names it on every page (Zone) and it is the person's own: taken from this
// device the first time they sign in, and changed in Settings. Until a page has named one, the company zone stands.

export const COMPANY_ZONE = 'America/New_York';

let current = '';

/** The zone every time the browser formats is read in. */
export const zone = (): string => current || COMPANY_ZONE;

/** Called with what a page says the person's zone is. An empty name leaves the company zone. */
export function setZone(name: string | undefined | null): void {
  const n = (name ?? '').trim();
  current = '';
  if (n) { try { new Intl.DateTimeFormat('en', { timeZone: n }); current = n; } catch { current = ''; } }
  // the plain-text helpers (gofuncs.ts, usearch.ts) run under node's test runner and import nothing, so they read the zone from here
  (globalThis as { __hearthZone?: string }).__hearthZone = current;
}

/** The zone this device is set to, or '' when the browser cannot say. A device that says UTC has not been set, and says nothing. */
export function deviceZone(): string {
  try {
    const z = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
    return /^(UTC|Etc\/UTC|Etc\/GMT|GMT|Etc\/Unknown)$/.test(z) ? '' : z;
  } catch { return ''; }
}

const WALL = new Map<string, Intl.DateTimeFormat>();
function wallFormat(tz: string): Intl.DateTimeFormat {
  let f = WALL.get(tz);
  if (!f) {
    f = new Intl.DateTimeFormat('sv-SE', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' });
    WALL.set(tz, f);
  }
  return f;
}

/**
 * An RFC 3339 instant as the same text with the clock of the person's zone, 2026-12-21T09:00:00, for the layouts that show a time.
 * Text with no offset, and an instant that sits exactly at midnight on the clock it was written in (a date, such as an all-day event
 * or a due day), are returned as they came: a date reads the same everywhere and is never moved to the evening before.
 */
export function inPersonZone(v: string): string {
  const m = /^(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(Z|[+-]\d{2}:\d{2})$/.exec(v);
  if (!m) return v;
  if (m[2] === '00' && m[3] === '00' && m[4] === '00') return v;
  const t = Date.parse(v);
  if (isNaN(t)) return v;
  return wallFormat(zone()).format(new Date(t)).replace(' ', 'T');
}

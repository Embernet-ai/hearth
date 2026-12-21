// The calendar's week and day views: where an event sits in the day, and how events that overlap share the width.
// Times arrive as the RFC 3339 text Go sends, in the server's zone, and are read from the text, never through the browser's zone
// (lib/gofuncs.ts says why).

export const DAY = 1440;
/** Pixels an hour takes on the grid. */
export const HOUR_PX = 48;

const clock = (v: string) => {
  const m = /T(\d{2}):(\d{2})/.exec(v ?? '');
  return m ? +m[1] * 60 + +m[2] : 0;
};
const day = (v: string) => (v ?? '').slice(0, 10);

export interface EntryLike { StartsAt: string; EndsAt: string; AllDay?: boolean; Kind?: string }

/** Whether an entry lives in the strip above the hours: an all-day event, a holiday, work that falls due, or anything that runs a day or more. */
export function isAllDay(e: EntryLike): boolean {
  if (e.AllDay || e.Kind === 'holiday' || e.Kind === 'due') return true;
  return day(e.EndsAt) > day(e.StartsAt) && clock(e.EndsAt) >= clock(e.StartsAt);
}

/** The minutes of the given day (2006-01-02) an entry covers: a day it began on earlier starts at midnight, one it ends on later ends at the close. */
export function span(e: EntryLike, date: string): { start: number; end: number } {
  const start = day(e.StartsAt) < date ? 0 : clock(e.StartsAt);
  let end = day(e.EndsAt) > date ? DAY : clock(e.EndsAt);
  if (end <= start) end = Math.min(DAY, start + 30);
  return { start, end };
}

export interface Placed<T> { e: T; start: number; end: number; col: number; cols: number }

/** Places the timed entries of one day: events that overlap sit side by side, each cluster of them sharing the width equally. */
export function place<T extends EntryLike>(entries: T[], date: string): Placed<T>[] {
  const items = entries
    .filter((e) => !isAllDay(e))
    .map((e) => ({ e, ...span(e, date), col: 0, cols: 1 }))
    .sort((a, b) => a.start - b.start || b.end - a.end);
  let cluster: typeof items = [];
  let clusterEnd = -1;
  const close = () => {
    const n = cluster.reduce((m, i) => Math.max(m, i.col + 1), 1);
    cluster.forEach((i) => (i.cols = n));
    cluster = [];
  };
  for (const it of items) {
    if (cluster.length && it.start >= clusterEnd) {
      close();
      clusterEnd = -1;
    }
    const taken = new Set(cluster.filter((c) => c.end > it.start).map((c) => c.col));
    let col = 0;
    while (taken.has(col)) col++;
    it.col = col;
    cluster.push(it);
    clusterEnd = Math.max(clusterEnd, it.end);
  }
  close();
  return items;
}

/** Top and height, in pixels, of a placed entry; nothing shorter than half an hour is drawn, so a short event still shows its title. */
export function box(p: { start: number; end: number }): { top: number; height: number } {
  return { top: (p.start / 60) * HOUR_PX, height: Math.max(((p.end - p.start) / 60) * HOUR_PX, HOUR_PX / 2) };
}

/** 7 to 21 style hour labels. */
export const hours = Array.from({ length: 24 }, (_, h) => (h === 0 ? '' : h < 12 ? `${h} AM` : h === 12 ? '12 PM' : `${h - 12} PM`));

export const monthNames = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

/** The entries that read as one line of the agenda: "All day" or the hours. */
export function when(e: EntryLike): string {
  if (isAllDay(e)) return 'All day';
  const t = (v: string) => (v ?? '').slice(11, 16);
  return `${t(e.StartsAt)} to ${t(e.EndsAt)}`;
}

// ---- What an event's description says. An event that came in from an invitation email carries the whole email as its description:
// the From, To, Cc and Subject lines, a body, and a wall of tracked links, all with its angle brackets escaped. Clicking the event
// used to show that wall as the event. Now it shows the event, and the email text waits one click away.

const entities: Record<string, string> = { '&lt;': '<', '&gt;': '>', '&amp;': '&', '&quot;': '"', '&#39;': "'", '&nbsp;': ' ' };
const unescapeText = (s: string) => (s ?? '').replace(/&(lt|gt|amp|quot|nbsp|#39);/g, (m) => entities[m] ?? m);

/** A tracking wrapper (Outlook's safelinks) gives the address it points at; anything else is returned as it is. */
export function unwrap(url: string): string {
  try {
    const u = new URL(url);
    if (/safelinks\.protection\.outlook\.com$/i.test(u.hostname)) {
      const real = u.searchParams.get('url');
      if (real && /^https?:\/\//i.test(real)) return real;
    }
  } catch {
    /* not an address */
  }
  return url;
}

const meeting = /^https?:\/\/(?:[\w-]+\.)*(?:teams\.microsoft\.com\/l\/meetup-join|teams\.live\.com\/meet|zoom\.us\/(?:j|my)|meet\.google\.com|[\w-]+\.webex\.com|gotomeet\.me|gotomeeting\.com|whereby\.com|meet\.jit\.si)\b/i;

export interface Described { summary: string; join: string; original: string; place: string }

/** Reads an event's description: the join link if there is one, the few lines that say what the event is, and the full text for the one click. */
export function describe(notes: string | null | undefined): Described {
  const full = unescapeText(notes ?? '').replace(/\r\n?/g, '\n').trim();
  if (!full) return { summary: '', join: '', original: '', place: '' };
  let join = '';
  for (const m of full.matchAll(/https?:\/\/[^\s<>"')]+/g)) {
    const real = unwrap(m[0]);
    if (meeting.test(real)) {
      join = real;
      break;
    }
  }
  const lines = full.split('\n');
  const isInvite = lines.some((l) => /^Subject:/i.test(l)) && lines.some((l) => /^(From|Sent|When|Where):/i.test(l));
  let place = '';
  let body = full;
  if (isInvite) {
    const at = lines.findIndex((l) => /^Where:/i.test(l));
    place = at >= 0 ? lines[at].replace(/^Where:\s*/i, '').trim() : '';
    const start = at >= 0 ? at + 1 : lines.findIndex((l) => /^Subject:/i.test(l)) + 1;
    body = lines.slice(start).join('\n');
  }
  // The body ends where the meeting platform's own footer begins.
  const cut = body.search(/\n\s*_{10,}|\n\s*-{20,}|\nMicrosoft Teams\b|\nJoin the meeting now|\nJoin Zoom Meeting|\nJoin with Google Meet/i);
  if (cut >= 0) body = body.slice(0, cut);
  const summary = body
    .replace(/<?https?:\/\/\S+>?/g, '')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
  const clipped = summary.length > 700 ? summary.slice(0, 700).replace(/\s+\S*$/, '') + '...' : summary;
  return { summary: clipped, join, original: clipped === full ? '' : full, place };
}

/** What the link out of an event is called: the page it goes to, never "the event". */
export function linkLabel(url: string): string {
  try {
    const h = new URL(url).hostname;
    if (/^calendar\.google\./.test(h)) return 'Open in Google Calendar';
    if (/^mail\.google\.|^outlook\./.test(h)) return 'Open the email it came from';
    return 'Open the original';
  } catch {
    return 'Open the original';
  }
}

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

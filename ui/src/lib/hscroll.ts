// A wide board or table that scrolls sideways for everybody: a trackpad and touch do it natively, and this is for the mouse, which has no
// sideways wheel. It keeps two buttons honest (shown only when there is more to see, disabled at either end), moves the scroller a
// column's width at a time, and turns a plain wheel turn over the column headers into a sideways move.

export interface HScrollState {
  more: boolean;
  atStart: boolean;
  atEnd: boolean;
}

export function scrollState(el: Pick<HTMLElement, 'scrollWidth' | 'clientWidth' | 'scrollLeft'>): HScrollState {
  const max = el.scrollWidth - el.clientWidth;
  return { more: max > 1, atStart: el.scrollLeft <= 1, atEnd: el.scrollLeft >= max - 1 };
}

/** How far one press moves: most of the visible width, so the column that was last shown is the first one after the move. */
export function stepOf(el: Pick<HTMLElement, 'clientWidth'>): number {
  return Math.max(120, Math.round(el.clientWidth * 0.8));
}

/** Svelte action for the scroller: reports its state to `onState` now, on resize, on scroll, and when its contents change. */
export function hscroll(el: HTMLElement, onState: (s: HScrollState) => void) {
  let cb = onState;
  const report = () => cb(scrollState(el));
  const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(report) : null;
  ro?.observe(el);
  for (const c of Array.from(el.children)) ro?.observe(c);
  el.addEventListener('scroll', report, { passive: true });
  const wheel = (e: WheelEvent) => {
    // Only over a column header strip, and only a plain vertical turn on a scroller that has somewhere to go sideways.
    const head = (e.target as HTMLElement | null)?.closest?.('[data-hscroll-head]');
    if (!head || e.ctrlKey || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
    if (!scrollState(el).more) return;
    el.scrollLeft += e.deltaY;
    e.preventDefault();
  };
  el.addEventListener('wheel', wheel, { passive: false });
  report();
  return {
    update(next: (s: HScrollState) => void) { cb = next; report(); },
    destroy() { ro?.disconnect(); el.removeEventListener('scroll', report); el.removeEventListener('wheel', wheel); },
  };
}

/** Move a scroller one step left (-1) or right (1). */
export function nudge(el: HTMLElement, dir: -1 | 1) {
  el.scrollBy({ left: dir * stepOf(el), behavior: 'smooth' });
}

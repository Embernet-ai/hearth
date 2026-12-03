import { describe, expect, test, vi } from 'vitest';
import { Window } from 'happy-dom';
import { draw } from './testing/draw';
import { hscroll, scrollState, stepOf } from '../lib/hscroll';
import { page } from './testing/draw';

describe('the sideways scroll of the deals pipeline and table', () => {
  test('says whether there is more to see, and which end it is at', () => {
    expect(scrollState({ scrollWidth: 2000, clientWidth: 1000, scrollLeft: 0 })).toEqual({ more: true, atStart: true, atEnd: false });
    expect(scrollState({ scrollWidth: 2000, clientWidth: 1000, scrollLeft: 500 })).toEqual({ more: true, atStart: false, atEnd: false });
    expect(scrollState({ scrollWidth: 2000, clientWidth: 1000, scrollLeft: 1000 })).toEqual({ more: true, atStart: false, atEnd: true });
    expect(scrollState({ scrollWidth: 1000, clientWidth: 1000, scrollLeft: 0 }).more).toBe(false);
    // a few pixels of rounding, as the stacked phone table has, is not something to scroll to
    expect(scrollState({ scrollWidth: 344, clientWidth: 341, scrollLeft: 0 }).more).toBe(false);
  });

  test('a button moves most of a screen, never less than a column', () => {
    expect(stepOf({ clientWidth: 1000 })).toBe(800);
    expect(stepOf({ clientWidth: 100 })).toBe(120);
  });

  const scroller = (sw: number, cw: number) => {
    const doc = new Window().document;
    const el = doc.createElement('div') as any;
    const head = doc.createElement('h3');
    head.setAttribute('data-hscroll-head', '');
    const body = doc.createElement('p');
    el.append(head, body);
    Object.defineProperty(el, 'scrollWidth', { value: sw });
    Object.defineProperty(el, 'clientWidth', { value: cw });
    el.scrollLeft = 0;
    return { el, head, body };
  };

  test('reports its state when it is set up and whenever it scrolls', () => {
    const { el } = scroller(2000, 1000);
    const seen: any[] = [];
    const a = hscroll(el, (s) => seen.push(s));
    expect(seen.at(-1)).toEqual({ more: true, atStart: true, atEnd: false });
    el.scrollLeft = 1000;
    el.dispatchEvent(new (el.ownerDocument.defaultView as any).Event('scroll'));
    expect(seen.at(-1)).toEqual({ more: true, atStart: false, atEnd: true });
    a.destroy();
  });

  test('a plain wheel turn over a column header moves it sideways, and over a card it does not', () => {
    const { el, head, body } = scroller(2000, 1000);
    const a = hscroll(el, () => {});
    const W = el.ownerDocument.defaultView as any;
    const over = (target: any, init: any) => { const e = new W.WheelEvent('wheel', { bubbles: true, cancelable: true, ...init }); target.dispatchEvent(e); return e; };
    const e1 = over(head, { deltaY: 120 });
    expect(el.scrollLeft).toBe(120);
    expect(e1.defaultPrevented).toBe(true);
    const e2 = over(body, { deltaY: 120 });
    expect(el.scrollLeft).toBe(120);
    expect(e2.defaultPrevented).toBe(false);
    over(head, { deltaX: 300, deltaY: 10 }); // a trackpad already goes sideways by itself
    expect(el.scrollLeft).toBe(120);
    a.destroy();
  });

  test('a board with nothing to scroll is left alone', () => {
    const { el, head } = scroller(900, 1000);
    const a = hscroll(el, () => {});
    const W = el.ownerDocument.defaultView as any;
    const e = new W.WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 120 });
    head.dispatchEvent(e);
    expect(e.defaultPrevented).toBe(false);
    a.destroy();
  });
});

describe('the deals page draws its scrollers', () => {
  const base = { SalesOn: true, SalesNav: true, Companies: [], Owners: [], DealStages: ['new', 'won'], SortLinks: {}, SearchText: '', OwnerSel: '', Filter: 'all' };
  const deal = { ID: 'd1', Name: 'Big', Stage: 'new', CompanyName: 'Acme', AmountCents: 100, Amount: '$1', OwnerName: 'Pat', CloseDate: '2026-12-01T00:00:00Z' };

  test('the pipeline is a labelled region a keyboard can scroll, with a header for each stage and a hint that waits until there is more', () => {
    const d = draw('deals', page({ ...base, ViewMode: 'board', DealCols: [{ Stage: 'new', Label: 'New', Count: 1, Total: 100, Probability: 10, Weighted: 10, Deals: [deal] }, { Stage: 'won', Label: 'Won', Count: 0, Total: 0, Probability: 100, Weighted: 0, Deals: [] }] }));
    const board = d.querySelector('[data-pipeline]')!;
    expect(board.getAttribute('tabindex')).toBe('0');
    expect(board.getAttribute('role')).toBe('region');
    expect(board.getAttribute('aria-label')).toContain('scroll sideways');
    expect(board.querySelectorAll('h3[data-hscroll-head]').length).toBe(2);
    const hint = d.querySelector('[data-scrollhint]')!;
    expect(hint.hasAttribute('hidden')).toBe(true);
    expect([...hint.querySelectorAll('button')].map((b) => b.textContent)).toEqual(['Earlier stages', 'Later stages']);
  });

  test('the table is inside its own scroller, every column and row still drawn', () => {
    const d = draw('deals', page({ ...base, ViewMode: 'table', Deals: [deal], Pager: null }));
    const wrap = d.querySelector('.tablescroll')!;
    expect(wrap.getAttribute('tabindex')).toBe('0');
    expect(wrap.querySelector('table[data-deal-table]')).not.toBeNull();
    expect([...wrap.querySelectorAll('thead th')].map((t) => t.textContent?.trim())).toEqual(['', 'Deal', 'Stage', 'Amount', 'Close date', 'Company', 'Contact', 'Owner']);
    expect(wrap.querySelectorAll('tbody tr[data-deal]').length).toBe(1);
    expect([...d.querySelectorAll('[data-scrollhint] button')].map((b) => b.textContent)).toEqual(['Earlier columns', 'Later columns']);
  });

  test('the search and filters are folded behind one button that is always in the page', () => {
    const d = draw('deals', page({ ...base, ViewMode: 'board', DealCols: [] }));
    const toggle = d.querySelector('.filtertoggle')!;
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    const box = d.querySelector('[data-deal-filters-box]')!;
    expect(box.classList.contains('folded')).toBe(false);
    expect(box.querySelector('form[data-deal-filters]')).not.toBeNull();
    expect(box.querySelectorAll('[data-deal-chips] [data-chip]').length).toBe(4);
  });
});
void vi;

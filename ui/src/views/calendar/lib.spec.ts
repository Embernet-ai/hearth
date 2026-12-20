import { describe, expect, it } from 'vitest';
import { box, isAllDay, place, span, when } from './lib';

const e = (s: string, t: string, extra: Record<string, unknown> = {}) => ({ StartsAt: `2026-12-21T${s}:00-05:00`, EndsAt: `2026-12-21T${t}:00-05:00`, ...extra });

describe('where an event sits in a day', () => {
  it('reads minutes from the text, not the browser zone', () => {
    expect(span(e('09:30', '10:45'), '2026-12-21')).toEqual({ start: 570, end: 645 });
  });
  it('clips an event that began the day before and one that runs past midnight', () => {
    const long = { StartsAt: '2026-12-20T22:00:00-05:00', EndsAt: '2026-12-22T02:00:00-05:00' };
    expect(span(long, '2026-12-21')).toEqual({ start: 0, end: 1440 });
    expect(span(long, '2026-12-20').start).toBe(1320);
  });
  it('gives a zero-length event half an hour', () => {
    expect(span(e('09:00', '09:00'), '2026-12-21')).toEqual({ start: 540, end: 570 });
  });
  it('puts all-day events, holidays, due work and day-long runs in the strip', () => {
    expect(isAllDay(e('00:00', '00:00', { AllDay: true }))).toBe(true);
    expect(isAllDay(e('00:00', '00:00', { Kind: 'holiday' }))).toBe(true);
    expect(isAllDay(e('09:00', '10:00', { Kind: 'due' }))).toBe(true);
    expect(isAllDay({ StartsAt: '2026-12-20T09:00:00-05:00', EndsAt: '2026-12-22T09:00:00-05:00' })).toBe(true);
    expect(isAllDay(e('09:00', '10:00'))).toBe(false);
  });
  it('says all day or the hours', () => {
    expect(when(e('09:00', '10:30'))).toBe('09:00 to 10:30');
    expect(when(e('00:00', '00:00', { AllDay: true }))).toBe('All day');
  });
});

describe('events that overlap share the width', () => {
  it('leaves a lone event the whole width', () => {
    const p = place([e('09:00', '10:00')], '2026-12-21');
    expect([p[0].col, p[0].cols]).toEqual([0, 1]);
  });
  it('splits two that overlap and gives the later one the next column', () => {
    const p = place([e('09:00', '11:00', { id: 1 }), e('10:00', '12:00', { id: 2 })], '2026-12-21');
    expect(p.map((x) => [x.col, x.cols])).toEqual([[0, 2], [1, 2]]);
  });
  it('reuses a column once its event is over, and does not narrow events outside the cluster', () => {
    const p = place([e('09:00', '10:00'), e('09:30', '10:30'), e('11:00', '12:00')], '2026-12-21');
    expect(p.map((x) => [x.col, x.cols])).toEqual([[0, 2], [1, 2], [0, 1]]);
  });
  it('keeps the strip out of the hours', () => {
    expect(place([e('00:00', '00:00', { AllDay: true })], '2026-12-21')).toEqual([]);
  });
  it('sizes a box by the hour and never thinner than a quarter hour', () => {
    expect(box({ start: 60, end: 120 })).toEqual({ top: 48, height: 48 });
    expect(box({ start: 60, end: 61 }).height).toBe(12);
  });
});

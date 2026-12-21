import { describe, expect, it } from 'vitest';
import { clock, dayKey, stamp } from './companytime';

describe('company time', () => {
  it('reads Eastern with daylight saving, not UTC and not a fixed offset', () => {
    expect(clock('2026-12-21T15:00:00Z')).toBe('10:00');
    expect(clock('2026-07-21T15:00:00Z')).toBe('11:00');
  });
  it('counts the company day, so 02:00 UTC is still the evening before', () => {
    expect(dayKey('2026-12-22T02:00:00Z')).toBe('2026-12-21');
  });
  it('stamps date and 24-hour time', () => {
    expect(stamp('2026-12-21T15:30:00Z')).toContain('10:30');
  });
});

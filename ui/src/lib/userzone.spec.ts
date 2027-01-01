import { afterEach, describe, expect, it } from 'vitest';
import { clock, dayKey, stamp, toLocalInput, fromLocalInput } from './companytime';
import { inPersonZone, setZone, zone, COMPANY_ZONE } from './userzone';

afterEach(() => setZone(''));

describe("the person's own zone", () => {
  it('is the company zone until a page names one, and a bad name changes nothing', () => {
    expect(zone()).toBe(COMPANY_ZONE);
    setZone('Mars/Olympus');
    expect(zone()).toBe(COMPANY_ZONE);
  });
  it('reads one instant on each clock, with daylight saving from the zone on that day', () => {
    setZone('America/New_York');
    expect(clock('2027-03-13T14:00:00Z')).toBe('09:00');
    expect(clock('2027-03-14T14:00:00Z')).toBe('10:00');
    setZone('America/Mexico_City');
    expect(clock('2027-03-13T14:00:00Z')).toBe('08:00');
    expect(clock('2027-03-14T14:00:00Z')).toBe('08:00');
    setZone('America/Argentina/Buenos_Aires');
    expect(clock('2027-03-14T14:00:00Z')).toBe('11:00');
  });
  it("counts the person's day, not the company's", () => {
    setZone('America/Mexico_City');
    expect(dayKey('2027-01-05T05:30:00Z')).toBe('2027-01-04');
    setZone('America/Argentina/Buenos_Aires');
    expect(dayKey('2027-01-05T05:30:00Z')).toBe('2027-01-05');
    expect(stamp('2026-12-21T15:30:00Z')).toContain('12:30');
  });
  it('reads a datetime box on the typing person\'s clock and back again', () => {
    setZone('America/Mexico_City');
    expect(fromLocalInput('2027-03-14T09:00')).toBe('2027-03-14T15:00:00.000Z');
    expect(toLocalInput('2027-03-14T15:00:00Z')).toBe('2027-03-14T09:00');
    setZone('America/New_York');
    expect(fromLocalInput('2027-03-14T09:00')).toBe('2027-03-14T13:00:00.000Z');
  });
  it('moves every instant to the person\'s clock, midnight included', () => {
    setZone('America/Mexico_City');
    expect(inPersonZone('2027-03-14T10:00:00-04:00')).toBe('2027-03-14T08:00:00');
    expect(inPersonZone('2027-01-05T00:00:00-05:00')).toBe('2027-01-04T23:00:00'); // an event at 00:00 in Cleveland is 23:00 the evening before in Mexico City
    expect(inPersonZone('2027-01-05T00:00:00-06:00')).toBe('2027-01-05T00:00:00'); // and the same instant is just midnight where it was written
    expect(inPersonZone('2027-01-05T09:00:00')).toBe('2027-01-05T09:00:00'); // no offset: as written
  });
});

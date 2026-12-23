import { describe, expect, test } from 'vitest';
import { circle, clampRadius, distanceM, eastOf, parsePin } from './geo';

describe('the fence numbers', () => {
  test('a radius is held to 25 to 1000 meters in steps of 5', () => {
    expect(clampRadius(3)).toBe(25);
    expect(clampRadius(5000)).toBe(1000);
    expect(clampRadius(152)).toBe(150);
    expect(clampRadius(NaN)).toBe(150);
  });
  test('the handle sits the radius away from the pin', () => {
    const c: [number, number] = [-81.6944, 41.4993];
    expect(Math.round(distanceM(c, eastOf(c, 150)))).toBe(150);
  });
  test('the polygon is closed and every point is on the circle', () => {
    const c: [number, number] = [-81.6944, 41.4993];
    const ring = circle(c, 300).geometry.coordinates[0];
    expect(ring[0]).toEqual(ring[ring.length - 1]);
    for (const p of ring) expect(Math.abs(distanceM(c, p) - 300)).toBeLessThan(1);
  });
  test('a pin needs both numbers in range', () => {
    expect(parsePin('41.5', '-81.7')).toEqual([-81.7, 41.5]);
    expect(parsePin('', '-81.7')).toBeNull();
    expect(parsePin('95', '10')).toBeNull();
    expect(parsePin('x', '10')).toBeNull();
  });
});

// @ts-nocheck
// The numbers behind the location map: a fence as a polygon, the distance from the pin to a dragged handle, and the
// limits the server holds a fence to (25 to 1000 meters).

export const MIN_RADIUS = 25;
export const MAX_RADIUS = 1000;
export const DEFAULT_RADIUS = 150;
const R = 6371008.8;
const rad = (d: number) => (d * Math.PI) / 180;
const deg = (r: number) => (r * 180) / Math.PI;

/** The fence radius a person can type or drag to: a whole 5 meters between the server's limits. */
export function clampRadius(v: number): number {
  if (!Number.isFinite(v)) return DEFAULT_RADIUS;
  return Math.min(MAX_RADIUS, Math.max(MIN_RADIUS, Math.round(v / 5) * 5));
}

/** Meters along the ground between two points. */
export function distanceM(a: [number, number], b: [number, number]): number {
  const [lng1, lat1] = a;
  const [lng2, lat2] = b;
  const dLat = rad(lat2 - lat1);
  const dLng = rad(lng2 - lng1);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(lat1)) * Math.cos(rad(lat2)) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.min(1, Math.sqrt(h)));
}

/** The point `m` meters east of a point, which is where the radius handle sits. */
export function eastOf(c: [number, number], m: number): [number, number] {
  const [lng, lat] = c;
  return [lng + deg(m / (R * Math.cos(rad(lat)))), lat];
}

/** A GeoJSON polygon of the fence: `steps` points on a circle of `m` meters around the pin. */
export function circle(c: [number, number], m: number, steps = 64) {
  const [lng, lat] = c;
  const ring: [number, number][] = [];
  for (let i = 0; i <= steps; i++) {
    const t = (i / steps) * 2 * Math.PI;
    const dy = (m * Math.sin(t)) / R;
    const dx = (m * Math.cos(t)) / (R * Math.cos(rad(lat)));
    ring.push([lng + deg(dx), lat + deg(dy)]);
  }
  return { type: 'Feature', properties: {}, geometry: { type: 'Polygon', coordinates: [ring] } };
}

/** The pin as the form holds it, or null when either half is not a number in range. */
export function parsePin(lat: unknown, lng: unknown): [number, number] | null {
  const a = Number(String(lat ?? '').trim());
  const o = Number(String(lng ?? '').trim());
  if (String(lat ?? '').trim() === '' || String(lng ?? '').trim() === '') return null;
  if (!Number.isFinite(a) || !Number.isFinite(o) || Math.abs(a) > 90 || Math.abs(o) > 180) return null;
  return [o, a];
}

/** Six decimals is about 11 centimeters, more than a fence needs. */
export const fixed = (n: number) => Number(n.toFixed(6));

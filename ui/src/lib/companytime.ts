// The person's clock. Any time the browser formats itself is read in the person's own zone (lib/userzone.ts: taken from their device the
// first time, changed in Settings, the company's Eastern zone until a page names one), daylight saving read from the zone, and never a
// fixed offset. Times from the server already arrive
// in this zone as text (gofuncs.ts); this is for the few places the browser turns an instant into words.

import { COMPANY_ZONE, zone } from './userzone';
export { COMPANY_ZONE };

/** 24-hour clock, 19:30. */
export const clock = (iso: string | number | Date) =>
  new Date(iso).toLocaleTimeString('en-GB', { timeZone: zone(), hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

/** The company date of an instant as 2026-12-21, which is what "same day" means for the company. */
export const dayKey = (iso: string | number | Date) =>
  new Intl.DateTimeFormat('en-CA', { timeZone: zone(), year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso));

/** Date and 24-hour time, 21 Dec 2026, 10:00. */
export const stamp = (iso: string | number | Date) =>
  new Date(iso).toLocaleString('en-GB', { timeZone: zone(), day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

/** A date with no time, in the person's zone. */
export const dateOnly = (iso: string | number | Date, o: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric' }) =>
  new Date(iso).toLocaleDateString('en-US', { timeZone: zone(), ...o });

/** An instant as the text a datetime-local box wants, 2026-12-21T09:30, read in the company zone. */
export const toLocalInput = (iso: string | number | Date) =>
  new Intl.DateTimeFormat('sv-SE', { timeZone: zone(), year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(iso)).replace(' ', 'T');

/** What a datetime-local box holds (2026-12-21T09:30), read as company time, as an instant in ISO form. Daylight saving comes from the zone. */
export function fromLocalInput(local: string): string {
  const asUTC = new Date(local + ':00Z').getTime();
  if (isNaN(asUTC)) return '';
  let guess = asUTC;
  for (let i = 0; i < 2; i++) {
    const shown = new Date(toLocalInput(guess) + ':00Z').getTime();
    guess += asUTC - shown;
  }
  return new Date(guess).toISOString();
}

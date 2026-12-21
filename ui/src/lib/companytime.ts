// The company's clock. Fireball is in Cleveland, so any time the browser formats itself is Eastern (America/New_York, daylight
// saving read from the zone) and never the zone the laptop or the phone happens to be set to. Times from the server already arrive
// in this zone as text (gofuncs.ts); this is for the few places the browser turns an instant into words.

export const COMPANY_ZONE = 'America/New_York';

/** 24-hour clock, 19:30. */
export const clock = (iso: string | number | Date) =>
  new Date(iso).toLocaleTimeString('en-GB', { timeZone: COMPANY_ZONE, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

/** The company date of an instant as 2026-12-21, which is what "same day" means for the company. */
export const dayKey = (iso: string | number | Date) =>
  new Intl.DateTimeFormat('en-CA', { timeZone: COMPANY_ZONE, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso));

/** Date and 24-hour time, 21 Dec 2026, 10:00. */
export const stamp = (iso: string | number | Date) =>
  new Date(iso).toLocaleString('en-GB', { timeZone: COMPANY_ZONE, day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

/** A date with no time, in the company zone. */
export const dateOnly = (iso: string | number | Date, o: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric' }) =>
  new Date(iso).toLocaleDateString('en-US', { timeZone: COMPANY_ZONE, ...o });

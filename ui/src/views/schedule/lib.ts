// @ts-nocheck
// The subscreens of Schedule & Time and how an address for one is written. Every link and every form in the tool carries
// the same few values (the location, the view, the date and whose schedule it is) so a click never loses where you were.

export interface Section {
  key: string;
  label: string;
  path: string;
  /** Who may open it: everybody, managers, or admins. */
  who: 'all' | 'manage' | 'admin';
  /** A page of its own outside the tool (My time, Time off): the link is the plain address. */
  plain?: boolean;
}

export const sections: Section[] = [
  { key: 'schedule', label: 'Schedule', path: '/schedule', who: 'all' },
  { key: 'shifts', label: 'Shifts and open shifts', path: '/schedule/shifts', who: 'all' },
  { key: 'requests', label: 'Swaps and drops', path: '/schedule/requests', who: 'all' },
  { key: 'availability', label: 'Availability', path: '/schedule/availability', who: 'all' },
  { key: 'timeoff', label: 'Time off', path: '/time-off', who: 'all', plain: true },
  { key: 'clock', label: 'Time clock and punches', path: '/schedule/clock', who: 'all' },
  { key: 'mytime', label: 'My time', path: '/time', who: 'all', plain: true },
  { key: 'approvals', label: 'Approvals', path: '/schedule/approvals', who: 'all' },
  { key: 'positions', label: 'Positions', path: '/schedule/positions', who: 'manage' },
  { key: 'locations', label: 'Locations and geofence', path: '/schedule/locations', who: 'manage' },
  { key: 'settings', label: 'Rules and settings', path: '/schedule/settings', who: 'admin' },
  { key: 'payroll', label: 'Payroll export', path: '/schedule/payroll', who: 'admin' },
];

export function visibleSections(s: any): Section[] {
  return sections.filter((x) => x.who === 'all' || (x.who === 'manage' && s?.Caps?.Manage) || (x.who === 'admin' && s?.Caps?.Admin));
}

/**
 * The pages of the time side that are their own addresses and are offered by what the reader holds: timesheets waiting on them to
 * approve, the time report (finance) and workload (time_all). They sat in Admin; a person who is not an admin finds them here.
 * A super admin holds every capability (authz.Held.Has).
 */
export function extraTabs(pg: any): { label: string; href: string }[] {
  const can = (cap: string) => !!(pg?.Can?.super_admin || pg?.Can?.[cap]);
  const out: { label: string; href: string }[] = [];
  if (pg?.ApprovalsWaiting || pg?.Path === '/time/approvals') out.push({ label: 'Timesheets to approve', href: '/time/approvals' });
  if (can('finance')) out.push({ label: 'Time report', href: '/reports/time' });
  if (can('time_all')) out.push({ label: 'Workload', href: '/workload' });
  return out;
}

/** The values a subscreen keeps from one click to the next. The person is only written when it is not the signed-in one. */
export function keepOf(s: any) {
  const person = s?.Everyone ? 'all' : s?.PersonID && s?.PersonID !== s?.Me ? s.PersonID : '';
  return { site: s?.SiteID ?? '', view: s?.View ?? 'week', group: s?.Group ?? 'employee', d: s?.Anchor ?? '', filter: s?.Filter ?? '', person };
}

/** An address inside the tool: a subscreen's path with what to keep, and anything the click changes. */
export function href(s: any, path: string, over: Record<string, string> = {}): string {
  const q = new URLSearchParams();
  const m: Record<string, string> = { ...keepOf(s), ...over };
  for (const key of Object.keys(m)) if (m[key]) q.set(key, m[key]);
  const qs = q.toString();
  return qs ? path + '?' + qs : path;
}

export const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

/** Every shift in the grid's rows, once, in date order. */
export function gridShifts(s: any) {
  const all = (s?.Rows ?? []).flatMap((r) => (r.Cells ?? []).flatMap((c) => c.Shifts ?? []));
  return all.sort((a, b) => (a.Date + a.Start).localeCompare(b.Date + b.Start));
}

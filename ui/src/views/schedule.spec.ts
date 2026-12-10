import { describe, expect, test } from 'vitest';
import { draw, page, text } from './testing/draw';
import { groups, visibleItems } from '../lib/rail';

const shift = (over: Record<string, unknown> = {}) => ({
  ID: 's1', SiteID: 'site1', SiteName: 'Plant One', PositionID: 'p1', PositionName: 'Operator', PositionColor: '#2563eb', PersonID: 'u1', PersonName: 'Ana Alvarez',
  Notes: '', BreakMinutes: 30, Status: 'scheduled', Open: false, Label: '8am to 4pm', Date: '2026-12-08', Start: '08:00', End: '16:00', DayLabel: 'Tue 8 Dec',
  Mine: false, Draft: false, HoursText: '7.5 h', ...over,
});

const schedule = (over: Record<string, unknown> = {}) => ({
  Caps: { Manage: true, Admin: true }, Settings: { WeekStarts: 1, OvertimeHours: 40, ShiftAcceptance: false, AllowDrops: true, AllowSwaps: true },
  Sites: [{ ID: 'site1', Name: 'Plant One', Schedulable: true, Timezone: 'America/New_York', Location: 'Warren, OH',
    Rules: { GeofenceOn: true, RadiusM: 150, PassRule: 'or', AppliesTo: 'in', OutsideAction: 'flag', EarlyMinutes: 15, AutoOutMins: 60, AllowedIPs: ['203.0.113.0/24'], Lat: 41.2, Lng: -80.8 } }],
  SiteID: 'site1', Site: null, Positions: [{ ID: 'p1', Name: 'Operator', Color: '#2563eb', RequiresDocument: 'CPR' }],
  People: [{ ID: 'u1', Name: 'Ana Alvarez' }, { ID: 'u2', Name: 'Colin Cole' }], View: 'week', Group: 'employee', Filter: '', Anchor: '2026-12-08',
  Prev: '2026-12-01', Next: '2026-12-15', RangeLabel: '7 Dec to 13 Dec 2026', WeekISO: '2026-12-07', RangeFrom: '2026-12-07', RangeTo: '2026-12-14',
  PayFrom: '2026-12-07', PayTo: '2026-12-13', SelectedDay: '2026-12-08',
  Days: [{ Date: '2026-12-07', Label: 'Mon 7', Short: 'Mon', Today: false, Selected: false }, { Date: '2026-12-08', Label: 'Tue 8', Short: 'Tue', Today: true, Selected: true }],
  Rows: [
    { Key: 'open', Name: 'Open shifts', Hours: '0.0', Open: true, Cells: [{ Date: '2026-12-07', Shifts: [] }, { Date: '2026-12-08', Shifts: [shift({ ID: 's9', PersonID: '', PersonName: '', Open: true })] }] },
    { Key: 'e:u1', Name: 'Ana Alvarez', Hours: '7.5', Open: false, Cells: [{ Date: '2026-12-07', Shifts: [] }, { Date: '2026-12-08', Shifts: [shift(), shift({ ID: 's2', Draft: true })] }] },
  ],
  Foot: [{ Date: '2026-12-07', Hours: '0.0', Heads: 0 }, { Date: '2026-12-08', Hours: '15.0', Heads: 1 }],
  KPI: { Shifts: 3, OpenShifts: 1, PendingReqs: 1, ClockedIn: 1, Unpublished: 1, LaborUnknown: false }, KPIHours: '15.0', KPIOvertime: '0.0', KPILabor: '300.00', Unpublished: 1,
  Templates: ['Usual week'], TimeOffToDecide: [], Requests: [], Availability: [], NowIn: [], NowLate: [], Flagged: [], Mine: [], Open: [], MyRequest: [], ...over,
});

const pageOf = (s: Record<string, unknown>) => page({ Schedule: s });

describe('the schedule panel for a manager', () => {
  const d = draw('schedule', pageOf(schedule()));
  test('has the toolbar, the KPI strip, the grid and the rail', () => {
    const t = text(d);
    for (const want of ['Schedule & Time', 'Templates', 'Copy week', 'Publish 1 change', 'Scheduled hours', 'Est. labor', 'Open shifts', 'Unpublished', 'Needs approval', 'Time clock', 'Day', 'Week', 'Month']) {
      expect(t, want).toContain(want);
    }
    expect(d.querySelector('select[name=group] option[value=position]')).not.toBeNull();
  });
  test('draws a draft shift dashed and colors the chip by its position', () => {
    const chips = [...d.querySelectorAll('details.sched-chip')];
    expect(chips.some((c) => c.className.includes('draft'))).toBe(true);
    expect(chips[0].getAttribute('style')).toContain('#2563eb');
  });
  test('a chip edits and removes its shift, and a cell adds one', () => {
    expect(d.querySelector('form[action="/schedule/shifts/s1/change"] input[name=date]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/shifts/s1/archive"]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/shifts"] input[name=repeat_until]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/shifts"] select[name=person_id][multiple]')).not.toBeNull();
  });
  test('shows the daily hours and headcount footer', () => {
    expect(text(d)).toContain('15.0 h · 1 person');
  });
  test('an admin sees labor and the payroll download', () => {
    expect(text(d)).toContain('$300.00');
    expect(d.querySelector('form[action="/schedule/gusto.csv"]')).not.toBeNull();
  });
  test('the day tabs give a phone one day at a time', () => {
    expect(d.querySelectorAll('.sched-daytabs a').length).toBe(2);
    expect(d.querySelectorAll('.sched-cell.sel').length).toBeGreaterThan(0);
  });
});

describe('the schedule panel for an employee', () => {
  const d = draw('schedule', pageOf(schedule({
    Caps: { Manage: false, Admin: false }, KPI: null, People: [], Templates: [],
    Rows: [{ Key: 'e:u1', Name: 'Ana Alvarez', Hours: '7.5', Open: false, Cells: [{ Date: '2026-12-08', Shifts: [shift({ Mine: true })] }] },
      { Key: 'open', Name: 'Open shifts', Hours: '0', Open: true, Cells: [{ Date: '2026-12-08', Shifts: [shift({ ID: 's9', PersonID: '', Open: true, PersonName: '' })] }] }],
    Mine: [shift({ Mine: true })],
  })));
  test('cannot build the schedule or reach wages and settings', () => {
    expect(d.querySelector('form[action="/schedule/shifts"]')).toBeNull();
    expect(d.querySelector('form[action="/schedule/publish"]')).toBeNull();
    expect(d.querySelector('form[action="/schedule/settings"]')).toBeNull();
    expect(d.querySelector('form[action="/schedule/gusto.csv"]')).toBeNull();
    expect(text(d)).not.toContain('Est. labor');
  });
  test('can give away their own shift, ask for an open one, swap, and set availability', () => {
    expect(d.querySelector('form[action="/schedule/requests"] input[name=kind][value=drop]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/requests"] input[name=kind][value=claim]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/requests"] input[name=kind][value=swap]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/availability"]')).not.toBeNull();
    expect(text(d)).toContain('Your manager decides every swap, give-away and claim.');
  });
  test('clocks in with the phone location fields', () => {
    const f = d.querySelector('form[action="/schedule/clock"]')!;
    expect(f.getAttribute('data-geo')).toBe('1');
    // A field named action would shadow the form's own action property and break the interface's submit.
    expect(f.querySelector('[name=action]')).toBeNull();
    for (const n of ['lat', 'lng', 'accuracy_m']) expect(f.querySelector(`input[name=${n}]`)).not.toBeNull();
    expect(f.querySelector('button')?.textContent).toContain('Clock in');
  });
});

describe('the approvals rail', () => {
  const d = draw('schedule', pageOf(schedule({
    Requests: [{ ID: 'q1', Kind: 'swap', KindLabel: 'Swap', Requester: 'Ana Alvarez', Status: 'pending', Summary: 'Tue 8 Dec, 8am to 4pm at Plant One', Other: 'Colin Cole: Wed 9 Dec', WarnText: ['Colin Cole would be scheduled 44.0 hours this week, 4.0 over 40.'] }],
    Availability: [{ ID: 'a1', Person: 'Colin Cole', Text: 'Every Tuesday: Not available, all day', Status: 'pending', Pending: true }],
    Flagged: [{ EntryID: 'e1', Person: 'Ana Alvarez', InLabel: 'Tue 8 Dec, 8:02am', FlagReason: 'outside the location\'s geofence', Distance: '1850 m from the center' }],
  })));
  test('lists a swap with its automatic check and Approve and Deny', () => {
    const f = d.querySelector('form[action="/schedule/requests/q1/decide"]')!;
    expect(f.querySelector('button[name=approve][value="1"]')).not.toBeNull();
    expect(f.querySelector('button[name=approve][value="0"]')).not.toBeNull();
    expect(text(d)).toContain('would be scheduled 44.0 hours this week');
  });
  test('lists an availability change and a flagged punch to review', () => {
    expect(d.querySelector('form[action="/schedule/availability/a1"] button[name=approve]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/punches/e1/review"]')).not.toBeNull();
    expect(text(d)).toContain('1850 m from the center');
  });
});

describe('the rail', () => {
  test('offers Schedule & Time next to Time off', () => {
    const items = groups.flatMap((g) => g.items);
    const i = items.findIndex((x) => x.href === '/schedule');
    expect(i).toBeGreaterThan(0);
    expect(items[i - 1].href).toBe('/time-off');
    expect(visibleItems([items[i]], page({ SchedulePending: 3 })).length).toBe(1);
  });
});

describe('a person\'s Scheduling & time tab', () => {
  const sp = (over: Record<string, unknown> = {}) => ({
    Profile: { PersonID: 'u1', PersonName: 'Ana Alvarez', PayType: 'hourly', MinutesPerWeek: 2400, ShiftAlarmMinutes: 60, ShiftAlarmChannel: 'email', EmployeeNumber: 'E-17',
      HasKioskPIN: true, Attendance: { Late: 1, NoShow: 0, SickCallouts: 2, Flagged: 1 }, Notes: '' },
    Caps: { Manage: true, Admin: true }, Self: false, Sites: [{ ID: 'site1', Name: 'Plant One', Schedulable: true }], Positions: [{ ID: 'p1', Name: 'Operator' }],
    Managers: [{ ID: 'm1', Name: 'Mara Moss' }], HeldPos: { p1: true }, HeldSite: {}, HeldNotify: {}, Weekdays: ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'],
    HireDate: '2024-05-01', RatePerHour: '22.50', Pay: [{ ID: 'w1', PositionName: 'Operator', Rate: '24.00', From: '1 Jan 2026' }],
    Docs: [{ ID: 'd1', Name: 'CPR', Expires: '1 Feb 2026', Expired: true }], Avail: [{ ID: 'a1', Text: 'Every Tuesday: Not available, all day', Status: 'approved', Pending: false }], ...over,
  });
  test('shows every field the spec lists, for an admin', () => {
    const d = draw('scheduling', page({ Scheduling: sp() }));
    const t = text(d);
    for (const want of ['Positions', 'Locations', 'Managers to notify', 'Pay type', 'Hire date', 'Employee ID', 'Hide from the schedule', 'Exempt from the geofence', 'Wages by position',
      'Kiosk PIN', 'Availability', 'Time off', 'Preferred hours a week', 'Shift alarm', 'Documents', 'Private notes', 'Late', 'No-show', 'Sick callouts']) {
      expect(t, want).toContain(want);
    }
    expect(t).toContain('Expired 1 Feb 2026');
    expect(d.querySelector('input[name=pin]')?.getAttribute('pattern')).toBe('[0-9]{4,8}');
  });
  test('a person sees their own wages and alarm but never the private notes, and cannot change pay', () => {
    const d = draw('scheduling', page({ Scheduling: sp({ Caps: { Manage: false, Admin: false }, Self: true }) }));
    expect(text(d)).toContain('$24.00 an hour');
    expect(text(d)).not.toContain('Private notes');
    expect(d.querySelector('form input[name=section][value=pay]')!.closest('form')!.querySelector('fieldset')!.hasAttribute('disabled')).toBe(true);
    expect(d.querySelector('input[name=shift_alarm_minutes]')).not.toBeNull();
  });
});

describe('the kiosk', () => {
  test('takes a name, a PIN and a location', () => {
    const d = draw('kiosk', page({ Schedule: { Caps: { Manage: true }, Sites: [{ ID: 'site1', Name: 'Plant One', Schedulable: true }], SiteID: 'site1', People: [{ ID: 'u1', Name: 'Ana Alvarez' }] } }));
    const f = d.querySelector('form[action="/schedule/kiosk"]')!;
    expect(f.querySelector('input[name=pin][type=password]')).not.toBeNull();
    expect(f.querySelector('select[name=person_id] option[value=u1]')).not.toBeNull();
  });
});

describe('flagged punches on Approvals', () => {
  test('sit above the hours with the distance and a way to mark them reviewed', () => {
    const d = draw('approvals', page({ FlaggedPunches: [{ EntryID: 'e1', Person: 'Ana Alvarez', InLabel: 'Tue 8 Dec, 08:02', Site: 'Plant One', FlagReason: 'outside the location\'s geofence', Distance: '1850 m from the center' }] }));
    expect(text(d)).toContain('Flagged punches');
    expect(text(d)).toContain('1850 m from the center');
    expect(d.querySelector('form[action="/schedule/punches/e1/review"] input[name=back]')?.getAttribute('value')).toBe('/time/approvals');
  });
});

describe('the daily report', () => {
  test('carries the day\'s coverage for the people who build the schedule', () => {
    const d = draw('dailyreports', page({ CoverageDay: '5 March 2030', Coverage: [{ Site: 'Plant One', Scheduled: 2, Open: 1, ClockedIn: 1, Late: 1, Flagged: 0, Hours: 14 }] }));
    const t = text(d);
    expect(t).toContain('Schedule coverage, 5 March 2030');
    expect(t).toContain('Plant One');
    expect(t).toContain('14.0');
  });
  test('has no coverage section for anybody else', () => {
    expect(text(draw('dailyreports', page({})))).not.toContain('Schedule coverage');
  });
});

describe('the schedule as the server sends it when nothing is scheduled', () => {
  // Go sends an empty list as null. The first release drew a blank page for everybody because a swap list read a null cell.
  const nulls = (over: Record<string, unknown> = {}) => schedule({
    Sites: null, Positions: null, People: null, Templates: null, TimeOffToDecide: null, Requests: null, Availability: null, NowIn: null, NowLate: null,
    Flagged: null, Mine: null, Open: null, MyRequest: null, Foot: null,
    Rows: [{ Key: 'open', Name: 'Open shifts', Hours: '0.0', Open: true, Cells: [{ Date: '2026-12-08', Hours: 0, Shifts: null }] }, { Key: 'e:u1', Name: 'Ana', Hours: '0.0', Open: false, Cells: null }],
    ...over,
  });
  test('draws the page instead of failing on a null list, for a manager and an employee', () => {
    for (const caps of [{ Manage: true, Admin: true }, { Manage: false, Admin: false }]) {
      const d = draw('schedule', pageOf(nulls({ Caps: caps })));
      expect(text(d)).toContain('Schedule & Time');
      expect(text(d)).toContain('Nothing is waiting on you.');
    }
  });
});

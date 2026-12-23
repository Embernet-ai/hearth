import { describe, expect, test } from 'vitest';
import { draw, page, text } from './testing/draw';
import { groups, mine, visibleItems, isOn } from '../lib/rail';

const shift = (over: Record<string, unknown> = {}) => ({
  ID: 's1', SiteID: 'site1', SiteName: 'Plant One', PositionID: 'p1', PositionName: 'Operator', PositionColor: '#2563eb', PersonID: 'u1', PersonName: 'Ana Alvarez',
  Notes: '', BreakMinutes: 30, Status: 'scheduled', Open: false, Label: '8am to 4pm', Date: '2026-12-08', Start: '08:00', End: '16:00', DayLabel: 'Tue 8 Dec',
  Mine: false, Draft: false, HoursText: '7.5 h', ...over,
});

const schedule = (over: Record<string, unknown> = {}) => ({
  Section: 'schedule', Me: 'me', PersonID: 'me', PersonName: 'Yessid', Everyone: false, Narrowed: false,
  Picker: [{ ID: 'me', Name: 'Yessid' }, { ID: 'u1', Name: 'Ana Alvarez' }, { ID: 'u2', Name: 'Colin Cole' }],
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
  Templates: ['Usual week'], TimeOffToDecide: [], Requests: [], Availability: [], NowIn: [], NowLate: [], Flagged: [], Mine: [], Open: [], MyRequest: [], Upcoming: [], Swappable: [], PersonAvail: [], ...over,
});

const pageOf = (s: Record<string, unknown>) => page({ Schedule: s, Identity: { PrincipalID: 'me', OrgID: 'o', DisplayName: 'Yessid', Subjects: [], MustChangePassword: false } });
const on = (section: string, over: Record<string, unknown> = {}) => draw('schedule', pageOf(schedule({ Section: section, ...over })));
const employee = { Caps: { Manage: false, Admin: false }, KPI: null, People: [], Picker: [], Templates: [] };

describe('the schedule screen for a manager', () => {
  const d = on('schedule');
  test('has the toolbar, the KPI strip and the grid', () => {
    const t = text(d);
    for (const want of ['Schedule & Time', 'Templates', 'Copy week', 'Publish 1 change', 'Scheduled hours', 'Est. labor', 'Open shifts', 'Unpublished', 'Day', 'Week', 'Month']) {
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
    expect(d.querySelector('form[method=post][action="/schedule/shifts"] input[name=repeat_until]')).not.toBeNull();
    expect(d.querySelector('form[method=post][action="/schedule/shifts"] select[name=person_id][multiple]')).not.toBeNull();
  });
  test('a one-off shift keeps the single Remove button with its confirm', () => {
    const f = d.querySelector('form[action="/schedule/shifts/s1/archive"]')!;
    expect(f.getAttribute('data-confirm')).toContain('Take this shift off the schedule');
    expect(f.querySelector('input[name=scope]')).toBeNull();
  });
  test('a long-term shift offers this day, this and following, the whole shift and a date range', () => {
    const lt = on('schedule', { Rows: [{ Key: 'e:u1', Name: 'Ana Alvarez', Hours: '7.5', Open: false, Cells: [{ Date: '2026-12-08', Shifts: [shift({ Series: true, Repeats: 'Every weekday until 2 Apr 2027' })] }] }] });
    const f = lt.querySelector('details.sched-remove form[action="/schedule/shifts/s1/archive"]')!;
    expect(f).not.toBeNull();
    const radios = [...f.querySelectorAll('input[type=radio][name=scope]')] as HTMLInputElement[];
    expect(radios.map((r) => r.value)).toEqual(['one', 'following', 'all', 'range']);
    expect(radios[0].hasAttribute('checked')).toBe(true);
    expect(f.querySelector('input[type=date][name=from]')?.getAttribute('value')).toBe('2026-12-08');
    expect(f.querySelector('input[type=date][name=to]')).not.toBeNull();
    const t = (f.textContent ?? '').replace(/\s+/g, ' ');
    for (const want of ['This day only (Tue 8 Dec)', 'This and following days', 'The whole shift', 'A date range', 'Every weekday until 2 Apr 2027', 'Remove from schedule']) expect(t, want).toContain(want);
  });
  test('an employee sees no remove choices', () => {
    const e = draw('schedule', pageOf(schedule({ Caps: { Manage: false, Admin: false }, Rows: [{ Key: 'e:u1', Name: 'Ana', Hours: '7.5', Open: false, Cells: [{ Date: '2026-12-08', Shifts: [shift({ Series: true })] }] }] })));
    expect(e.querySelector('.sched-remove')).toBeNull();
  });
  test('shows the daily hours and headcount footer', () => {
    expect(text(d)).toContain('15.0 h · 1 person');
  });
  test('the day tabs give a phone one day at a time', () => {
    expect(d.querySelectorAll('.sched-daytabs a').length).toBe(2);
    expect(d.querySelectorAll('.sched-cell.sel').length).toBeGreaterThan(0);
  });
  test('every form on it comes back to the same screen and person', () => {
    const f = d.querySelector('form[action="/schedule/shifts/s1/change"]')!;
    expect(f.querySelector('input[name=keep_section]')?.getAttribute('value')).toBe('schedule');
    expect(f.querySelector('input[name=keep_person]')?.getAttribute('value')).toBe('');
  });
});

describe('the sub-navigation', () => {
  test('gives every part its own address, and an admin all of them', () => {
    const d = on('shifts');
    const hrefs = [...d.querySelectorAll('.sched-subnav a')].map((a) => (a.getAttribute('href') ?? '').split('?')[0]);
    expect(hrefs).toEqual(['/schedule', '/schedule/shifts', '/schedule/requests', '/schedule/availability', '/time-off', '/schedule/clock', '/time', '/schedule/approvals',
      '/schedule/positions', '/schedule/locations', '/schedule/settings', '/schedule/payroll']);
    expect(d.querySelector('.sched-subnav a.on')?.getAttribute('href')).toContain('/schedule/shifts');
  });
  test('keeps the picked person on every link', () => {
    const d = on('clock', { PersonID: 'u1' });
    for (const a of d.querySelectorAll('.sched-subnav a:not([href^="/time"])')) expect(a.getAttribute('href')).toContain('person=u1');
  });
  test('an employee gets the parts they can use and no manager or admin screens', () => {
    const hrefs = [...on('schedule', employee).querySelectorAll('.sched-subnav a')].map((a) => (a.getAttribute('href') ?? '').split('?')[0]);
    expect(hrefs).toEqual(['/schedule', '/schedule/shifts', '/schedule/requests', '/schedule/availability', '/time-off', '/schedule/clock', '/time', '/schedule/approvals']);
  });
  test('a manager who is not an admin gets positions and locations but not settings or payroll', () => {
    const hrefs = [...on('schedule', { Caps: { Manage: true, Admin: false } }).querySelectorAll('.sched-subnav a')].map((a) => (a.getAttribute('href') ?? '').split('?')[0]);
    expect(hrefs).toContain('/schedule/positions');
    expect(hrefs).not.toContain('/schedule/settings');
    expect(hrefs).not.toContain('/schedule/payroll');
  });
});

describe('the time pages that left Admin (Patrick 2026-12-21)', () => {
  test('a person who has approvals waiting, finance or time_all finds them in Schedule & Time', () => {
    const d = draw('schedule', page({ Schedule: schedule({ Section: 'schedule', ...employee }), Can: { finance: true, time_all: true }, ApprovalsWaiting: 2, Identity: { PrincipalID: 'me', OrgID: 'o', DisplayName: 'Yessid', Subjects: [], MustChangePassword: false } }));
    const hrefs = [...d.querySelectorAll('.sched-subnav a')].map((a) => (a.getAttribute('href') ?? '').split('?')[0]);
    expect(hrefs.slice(-3)).toEqual(['/time/approvals', '/reports/time', '/workload']);
  });
  test('an employee holding none of them is offered none', () => {
    const hrefs = [...on('schedule', employee).querySelectorAll('.sched-subnav a')].map((a) => (a.getAttribute('href') ?? '').split('?')[0]);
    for (const gone of ['/time/approvals', '/reports/time', '/workload']) expect(hrefs).not.toContain(gone);
  });
});

describe('the person picker', () => {
  test('lets a manager pick anybody they manage or the whole team, starting on themselves', () => {
    const d = on('schedule');
    const sel = d.querySelector('form[data-picker] select[name=person]')!;
    expect([...sel.querySelectorAll('option')].map((o) => o.getAttribute('value'))).toEqual(['me', 'u1', 'u2', 'all']);
    expect(sel.querySelector('option[selected]')?.getAttribute('value')).toBe('me');
    expect(sel.querySelector('option[value=me]')?.textContent).toContain('(me)');
  });
  test('sits at the top of the screen, beside the heading and under the one tab strip', () => {
    const d = on('schedule');
    const picker = d.querySelector('[data-picker]')!;
    const nav = d.querySelector('.sched-subnav')!;
    expect(nav.compareDocumentPosition(picker) & 4).toBeTruthy();
    expect(picker.closest('header.schedhead')?.querySelector('h1')).not.toBeNull();
  });
  test('shows the picked person on a screen and keeps them in the links', () => {
    const d = on('availability', { PersonID: 'u1', PersonName: 'Ana Alvarez', PersonAvail: [{ ID: 'a2', Person: 'Ana Alvarez', Text: 'Every Monday: Available, all day', Status: 'approved' }] });
    expect(d.querySelector('form[data-picker] option[selected]')?.getAttribute('value')).toBe('u1');
    expect(text(d)).toContain('Every Monday');
    expect(d.querySelector('form[action="/schedule/availability"] input[name=person_id]')?.getAttribute('value')).toBe('u1');
    expect(d.querySelector('form[action="/schedule/availability"] input[name=keep_person]')?.getAttribute('value')).toBe('u1');
  });
  test('the whole team is one choice away', () => {
    const d = on('schedule', { Everyone: true, PersonID: '' });
    expect(d.querySelector('form[data-picker] option[selected]')?.getAttribute('value')).toBe('all');
    expect(d.querySelector('input[name=keep_person]')?.getAttribute('value')).toBe('all');
  });
  test('somebody who is not a manager gets no choice, only themselves', () => {
    const d = on('schedule', employee);
    expect(d.querySelector('select[name=person]')).toBeNull();
    expect(text(d)).toContain('Showing: Yessid');
  });
});

describe('shifts and open shifts', () => {
  const d = on('shifts', { Open: [shift({ ID: 's9', PersonID: '', PersonName: '', Open: true, Mine: false })], Upcoming: [shift()] });
  test('lists the range and the open shifts, and a manager adds one with every field', () => {
    const t = text(d);
    for (const want of ['Add a shift', 'Shifts, 7 Dec to 13 Dec 2026', 'Open shifts', 'The next three weeks', 'Templates', 'Copy week']) expect(t, want).toContain(want);
    const f = d.querySelector('form[method=post][action="/schedule/shifts"]')!;
    expect(f.querySelector('input[name=date][type=date]')).not.toBeNull();
    expect(f.querySelector('input[name=repeat_until]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/shifts/s9/change"] select[name=person_id]')).not.toBeNull();
  });
  test('an employee asks to take an open shift and cannot build the schedule', () => {
    const e = on('shifts', { ...employee, Open: [shift({ ID: 's9', PersonID: '', PersonName: '', Open: true, Mine: false })] });
    expect(e.querySelector('form[action="/schedule/requests"] input[name=kind][value=claim]')).not.toBeNull();
    expect(e.querySelector('form[method=post][action="/schedule/shifts"]')).toBeNull();
    expect(e.querySelector('form[method=post][action="/schedule/publish"]')).toBeNull();
  });
});

describe('the add-a-shift form and its assignee', () => {
  const picked = (d: Document) => [...d.querySelectorAll('form[method=post][action="/schedule/shifts"] select[name=person_id] option')].filter((o) => o.hasAttribute('selected')).map((o) => o.getAttribute('value'));
  test('starts on the person picked at the top', () => {
    expect(picked(on('shifts', { PersonID: 'u1' }))).toEqual(['u1']);
  });
  test('starts on nobody for the whole team, and on the signed-in manager by default', () => {
    expect(picked(on('shifts', { Everyone: true, PersonID: '' }))).toEqual([]);
    expect(picked(on('shifts', { People: [{ ID: 'me', Name: 'Yessid' }, { ID: 'u1', Name: 'Ana Alvarez' }] }))).toEqual(['me']);
  });
  test('in the grid, the open row and a position row still start on the picked person', () => {
    const d = on('schedule', { PersonID: 'u1' });
    const opts = [...d.querySelectorAll('details.sched-add select[name=person_id] option[selected]')].map((o) => o.getAttribute('value'));
    expect(opts.length).toBeGreaterThan(0);
    expect(new Set(opts)).toEqual(new Set(['u1']));
  });
  test('a refused form comes back with the reason and everything in it, assignee included', () => {
    const d = on('shifts', { PersonID: 'me', Add: { Error: 'a repeating shift needs an end date after its first day', Date: '2026-12-14', Start: '09:00', End: '17:30', Break: '30',
      Site: 'site1', Position: 'p1', Repeat: 'weekdays', Every: '1', Until: '', Notes: 'cover', People: ['u1', 'u2'], Publish: true, Override: false } });
    expect(d.querySelector('[data-add-error]')?.textContent).toContain('needs an end date');
    const f = d.querySelector('form[method=post][action="/schedule/shifts"]')!;
    expect(picked(d)).toEqual(['u1', 'u2']);
    expect(f.querySelector('input[name=start]')?.getAttribute('value')).toBe('09:00');
    expect(f.querySelector('input[name=date]')?.getAttribute('value')).toBe('2026-12-14');
    expect(f.querySelector('select[name=break_minutes] option[selected]')?.getAttribute('value')).toBe('30');
    expect(f.querySelector('select[name=position_id] option[selected]')?.getAttribute('value')).toBe('p1');
    expect(f.querySelector('textarea[name=notes]')?.textContent).toBe('cover');
    expect(f.querySelector('input[name=publish]')?.hasAttribute('checked')).toBe(true);
  });
});

describe('positions, locations, settings and payroll', () => {
  test('positions edit, archive and add', () => {
    const d = on('positions');
    expect(d.querySelector('form[action="/schedule/positions/p1"] button[name=archive]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/positions"] input[name=requires_document]')).not.toBeNull();
  });
  test('locations carry the whole geofence form', () => {
    const site = schedule().Sites[0];
    const d = on('locations', { Site: site, SiteID: 'site1' });
    const f = d.querySelector('form[action="/schedule/sites/site1"]')!;
    for (const n of ['schedulable', 'geofence_on', 'lat', 'lng', 'radius_m', 'timezone', 'allowed_ips', 'pass_rule', 'applies_to', 'outside_action', 'early_minutes', 'auto_out_minutes']) {
      expect(f.querySelector(`[name=${n}]`), n).not.toBeNull();
    }
    expect(d.querySelector('svg.sched-fence')).not.toBeNull();
  });
  test('every location is one row in a compact list, and the panel opens only for the one picked', () => {
    const d = on('locations', { Site: schedule().Sites[0], SiteID: '' });
    expect(d.querySelectorAll('.loc-rows a.loc-row').length).toBe(schedule().Sites.length);
    expect(d.querySelector('.loc-panel')).toBeNull();
    expect(on('locations', { Site: schedule().Sites[0], SiteID: 'site1' }).querySelector('.loc-panel form[action="/schedule/sites/site1"]')).not.toBeNull();
  });
  test('a manager adds a location from the page, and the company is always picked', () => {
    const closed = on('locations', { Site: schedule().Sites[0], SiteID: '', Companies: [{ ID: 'c1', Name: 'Steel Co' }] });
    expect([...closed.querySelectorAll('button')].some((b) => b.textContent?.trim() === 'New location')).toBe(true);
    expect(closed.querySelector('form[action="/schedule/sites"]')).toBeNull();
    const d = on('locations', { Site: schedule().Sites[0], AddOpen: true, Companies: [{ ID: 'c1', Name: 'Steel Co' }, { ID: 'c2', Name: 'Acme' }] });
    {
      const f = d.querySelector('form[action="/schedule/sites"]')!;
      expect(f).not.toBeNull();
      const company = f.querySelector('select[name=company_id]')!;
      expect(company.hasAttribute('required')).toBe(true);
      expect([...company.querySelectorAll('option')].map((o) => o.textContent)).toEqual(['Choose a company', 'Steel Co', 'Acme']);
      expect(company.querySelector('option[selected]')).toBeNull();
      for (const n of ['name', 'location', 'lat', 'lng', 'radius_m', 'timezone', 'schedulable', 'geofence_on']) expect(f.querySelector(`[name=${n}]`), n).not.toBeNull();
      expect(f.querySelector('input[name=radius_m]')?.getAttribute('value') ?? (f.querySelector('input[name=radius_m]') as HTMLInputElement).value).toBe('150');
      expect(f.querySelector('input[name=schedulable]')?.hasAttribute('checked')).toBe(true);
    }
  });
  test('editing a location offers the name, the address and the same map picker', () => {
    const f = on('locations', { Site: { ...schedule().Sites[0], Company: 'Steel Co' }, SiteID: 'site1' }).querySelector('form[action="/schedule/sites/site1"]')!;
    for (const n of ['name', 'location']) expect(f.querySelector(`[name=${n}]`), n).not.toBeNull();
    expect(f.querySelector('input[name=name]')?.getAttribute('value') ?? (f.querySelector('input[name=name]') as HTMLInputElement).value).toBe('Plant One');
  });
  test('settings and the payroll file are for an admin', () => {
    expect(on('settings').querySelector('form[action="/schedule/settings"] input[name=allow_swaps]')).not.toBeNull();
    expect(on('payroll').querySelector('form[action="/schedule/gusto.csv"] input[name=from]')).not.toBeNull();
    expect(on('schedule').querySelector('form[action="/schedule/gusto.csv"]')).toBeNull();
  });
  test('an admin sees labor on the schedule and an employee does not', () => {
    expect(text(on('schedule'))).toContain('$300.00');
    expect(text(on('schedule', employee))).not.toContain('Est. labor');
  });
});

describe('swaps and drops, and availability, for an employee', () => {
  const e = (section: string, over: Record<string, unknown> = {}) => on(section, { ...employee, Mine: [shift({ Mine: true })], Swappable: [shift({ ID: 'o1', Mine: false })], ...over });
  test('can give away their own shift, ask for an open one and swap', () => {
    const d = e('requests', { Open: [shift({ ID: 's9', PersonID: '', Open: true, PersonName: '', Mine: false })] });
    expect(d.querySelector('form[action="/schedule/requests"] input[name=kind][value=drop]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/requests"] input[name=kind][value=claim]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/requests"] input[name=kind][value=swap]')).not.toBeNull();
    expect(text(d)).toContain('Your manager decides every swap, give-away and claim.');
  });
  test('sets availability', () => {
    expect(e('availability').querySelector('form[action="/schedule/availability"] select[name=weekday]')).not.toBeNull();
  });
  test('withdraws a pending request of their own', () => {
    const d = e('requests', { MyRequest: [{ ID: 'q9', Kind: 'swap', KindLabel: 'Swap', Requester: 'Yessid', Status: 'pending', Summary: 'x', Mine: true, WarnText: [] }] });
    expect(d.querySelector('form[action="/schedule/requests/q9/cancel"]')).not.toBeNull();
  });
  test('a manager looking at somebody else does not get forms that act as themselves', () => {
    const d = on('requests', { PersonID: 'u1', Mine: [shift()] });
    expect(d.querySelector('form[method=post][action="/schedule/requests"]')).toBeNull();
    expect(text(d)).toContain('asked for by the person themselves');
  });
});

describe('the time clock', () => {
  test('clocks in with the phone location fields', () => {
    const d = on('clock', employee);
    const f = d.querySelector('form[action="/schedule/clock"]')!;
    expect(f.getAttribute('data-geo')).toBe('1');
    // A field named action would shadow the form's own action property and break the interface's submit.
    expect(f.querySelector('[name=action]')).toBeNull();
    for (const n of ['lat', 'lng', 'accuracy_m']) expect(f.querySelector(`input[name=${n}]`)).not.toBeNull();
    expect(f.querySelector('button')?.textContent).toContain('Clock in');
  });
  test('lists who is in, who is late, the flagged punches and the kiosk', () => {
    const d = on('clock', {
      NowIn: [{ EntryID: 'e0', Person: 'Ana Alvarez', Site: 'Plant One', InLabel: 'Tue 8 Dec, 8:02am', Flagged: false }],
      NowLate: [{ ID: 'l1', PersonName: 'Colin Cole', Label: '8am', SiteName: 'Plant One' }],
      Flagged: [{ EntryID: 'e1', Person: 'Ana Alvarez', InLabel: 'Tue 8 Dec, 8:02am', FlagReason: 'outside the location\'s geofence', Distance: '1850 m from the center' }],
    });
    const t = text(d);
    for (const want of ['Clocked in now', 'Ana Alvarez', 'Late', 'Colin Cole was due', 'Flagged punches', '1850 m from the center']) expect(t, want).toContain(want);
    expect(d.querySelector('form[action="/schedule/punches/e1/review"]')).not.toBeNull();
    expect(d.querySelector('a[href="/schedule/kiosk"]')).not.toBeNull();
  });
});

describe('approvals', () => {
  const d = on('approvals', {
    Requests: [{ ID: 'q1', Kind: 'swap', KindLabel: 'Swap', Requester: 'Ana Alvarez', Status: 'pending', Summary: 'Tue 8 Dec, 8am to 4pm at Plant One', Other: 'Colin Cole: Wed 9 Dec', WarnText: ['Colin Cole would be scheduled 44.0 hours this week, 4.0 over 40.'], Decide: true }],
    Availability: [{ ID: 'a1', Person: 'Colin Cole', Text: 'Every Tuesday: Not available, all day', Status: 'pending', Pending: true, Decide: true }],
    Flagged: [{ EntryID: 'e1', Person: 'Ana Alvarez', InLabel: 'Tue 8 Dec, 8:02am', FlagReason: 'outside the location\'s geofence', Distance: '1850 m from the center' }],
    TimeOffToDecide: [{ ID: 't1', RequesterName: 'Ana Alvarez', Days: 2, StartsOn: '2026-12-10T00:00:00Z', EndsOn: '2026-12-11T00:00:00Z' }],
  });
  test('lists a swap with its automatic check and Approve and Deny', () => {
    const f = d.querySelector('form[action="/schedule/requests/q1/decide"]')!;
    expect(f.querySelector('button[name=approve][value="1"]')).not.toBeNull();
    expect(f.querySelector('button[name=approve][value="0"]')).not.toBeNull();
    expect(text(d)).toContain('would be scheduled 44.0 hours this week');
  });
  test('lists time off, an availability change and a flagged punch to review', () => {
    expect(d.querySelector('a[href="/time-off#r-t1"]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/availability/a1"] button[name=approve]')).not.toBeNull();
    expect(d.querySelector('form[action="/schedule/punches/e1/review"]')).not.toBeNull();
    expect(text(d)).toContain('1850 m from the center');
  });
  test('says so when it is narrowed to one person, and when nothing waits', () => {
    expect(text(on('approvals', { Narrowed: true, PersonID: 'u1', PersonName: 'Ana Alvarez' }))).toContain('Only what Ana Alvarez asked for');
    expect(text(on('approvals'))).toContain('Nothing is waiting on you.');
  });
});

describe('the rail', () => {
  test('offers Schedule & Time directly below Tools', () => {
    const items = groups.flatMap((g) => g.items).concat(mine.items);
    const hrefs = mine.items.map((x) => x.href);
    expect(hrefs.slice(0, 5)).toEqual(['/', '/calendar', '/chat', '/tools', '/schedule']);
    expect(items.filter((x) => x.href === '/schedule').length).toBe(1);
    expect(visibleItems([mine.items[hrefs.indexOf('/schedule')]], page({ SchedulePending: 3 })).length).toBe(1);
  });
  test('stays lit on every subscreen', () => {
    const item = mine.items.find((x) => x.href === '/schedule')!;
    for (const p of ['/schedule', '/schedule/shifts', '/schedule/payroll']) expect(isOn(item, p)).toBe(true);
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
  test('draws every screen instead of failing on a null list, for a manager and an employee', () => {
    for (const caps of [{ Manage: true, Admin: true }, { Manage: false, Admin: false }]) {
      for (const section of ['schedule', 'shifts', 'positions', 'requests', 'availability', 'clock', 'approvals', 'locations', 'settings', 'payroll']) {
        const d = draw('schedule', pageOf(nulls({ Caps: caps, Section: section, Upcoming: null, Swappable: null, PersonAvail: null, Picker: null })));
        expect(d.querySelector('h1')?.textContent, section).toBeTruthy();
        expect(d.querySelector('nav[aria-label="Schedule and Time"]'), section).not.toBeNull();
      }
      expect(text(draw('schedule', pageOf(nulls({ Caps: caps, Section: 'approvals' }))))).toContain('Nothing is waiting on you.');
    }
  });
});

import { describe, expect, it } from 'vitest';
import { draw, page } from './testing/draw';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();
const month = '2026-12-01T00:00:00Z';
const cal = (extra: Record<string, unknown> = {}) => ({
  View: 'month', Date: '2026-12-21', Heading: 'December 2026', Prev: '/calendar?v=month&date=2026-11-01', Next: '/calendar?v=month&date=2027-01-01', Today: '/calendar?v=month&date=2026-12-21',
  Month: 12, Year: 2026, Years: [2025, 2026, 2027], Views: { month: '/calendar?v=month&date=2026-12-21', week: '/calendar?v=week&date=2026-12-21', day: '/calendar?v=day&date=2026-12-21' },
  Cols: [], Mini: [[{ Date: '2026-12-20T00:00:00-05:00', Href: '/calendar?v=month&date=2026-12-20', InMonth: true, Today: false, Selected: false, InFocus: false }]], MiniHeading: 'December 2026', MiniPrev: '/m', MiniNext: '/n',
  Agenda: [], Lists: [{ Title: 'My calendars', Items: [{ Key: 'me', Name: 'My calendar', Color: '#1a73e8', On: true }] }, { Title: 'Holidays', Items: [{ Key: 'hol:us', Name: 'US federal holidays', Color: '#0b8043', On: false }, { Key: 'hol:mx', Name: 'Mexico federal holidays', Color: '#d93025', On: false }, { Key: 'hol:ar', Name: 'Argentina national holidays', Color: '#00acc1', On: false }, { Key: 'hol:cl', Name: 'Chile national holidays', Color: '#b5179e', On: false }, { Key: 'hol:bo', Name: 'Bolivia national holidays', Color: '#9e9d24', On: false }] }],
  Colors: { me: '#1a73e8', p1: '#8e24aa' }, Guests: [{ ID: 'g1', Name: 'Dana Floor' }, { ID: 'g2', Name: 'Lee Chen' }], Me: 'me', Here: '/calendar', ...extra,
});
const base = { Month: month, PrevMonth: '2026-11', NextMonth: '2027-01', Days: [], Departments: [], Cal: cal(), Sharing: { With: [], Others: [], Mine: [], People: [], Teams: [] }, Meet: { On: false } };

describe('the calendar page for the Executive team (Patrick 2026-12-20)', () => {
  it('shows an ordinary employee the calendar they always had, with no Executive tabs and no picker', () => {
    const d = draw('calendar', page({ ...base, Exec: { On: false, PrivateOn: true } }));
    expect(d.querySelector('[data-exec-tabs]')).toBeNull();
    expect(d.querySelector('[data-person-picker]')).toBeNull();
    expect(words(d.querySelector('h1')!)).toBe('Calendar');
    // the page they had is all still there: sharing, the add form, the phone sections
    expect(d.querySelector('[data-sharing]')).not.toBeNull();
    expect(d.querySelector('form[action="/calendar"] input[name=title]')).not.toBeNull();
    expect(d.querySelector('[data-phone]')).not.toBeNull();
    expect(d.querySelector('input[name=private]')).not.toBeNull();
  });

  it('gives the Executive team the Executive Calendar, the company view and the employee picker', () => {
    const d = draw('calendar', page({ ...base, Exec: { On: true, SpaceID: 's1', SpaceName: 'Executive', People: [{ ID: 'p1', Name: 'Casey Crew' }, { ID: 'p2', Name: 'Dana Floor' }], PrivateOn: true } }));
    expect(d.querySelector('[data-tab-exec][href*="view=exec"]')).not.toBeNull();
    expect(d.querySelector('[data-tab-all][href*="view=all"]')).not.toBeNull();
    const options = [...d.querySelectorAll('[data-person-picker] option')].map((o) => words(o));
    expect(options).toEqual(["An employee's calendar", 'Casey Crew', 'Dana Floor']);
  });

  it('titles the company view and colours each person, keeping the month links on the same view', () => {
    const d = draw('calendar', page({
      ...base,
      Exec: { On: true, View: 'all', Q: '&view=all', SpaceID: 's1', People: [], Legend: [{ ID: 'p1', Name: 'Casey Crew' }, { ID: 'p2', Name: 'Dana Floor' }] },
    }));
    expect(words(d.querySelector('h1')!)).toBe("Everyone's calendar");
    expect(words(d.querySelector('[data-people-legend]')!)).toContain('Casey Crew');
    expect(words(d.querySelector('[data-people-legend]')!)).toContain('Dana Floor');
    expect(d.querySelector('[data-tab-all][href*="view=all"]')).not.toBeNull();
    expect(d.querySelector('a[data-cal-next]')).not.toBeNull();
    // the Mine / shared-calendars legend belongs to the ordinary view only
    expect(d.querySelector('[data-calendars]')).toBeNull();
  });

  it('shows a private event as a busy block with no actions on it', () => {
    const d = draw('calendar', page({
      ...base,
      Days: [[{ Date: month, InMonth: true, Today: false, Entries: [{ ID: 'e1', Key: 'p1', Kind: 'event', Title: 'Busy', OwnerName: 'Casey Crew', Masked: true, Private: true, Shared: true, Editable: false, StartsAt: month, EndsAt: month }] }]],
      Exec: { On: true, View: 'all', Legend: [{ ID: 'p1', Name: 'Casey Crew' }] },
    }));
    const chip = d.querySelector('.evchip')!;
    expect(words(chip)).toBe('Casey Busy');
    expect(chip.classList.contains('busy')).toBe(true);
    expect(d.querySelector('[data-event-meeting]')).toBeNull();
    expect(d.querySelector('[data-event-delete]')).toBeNull();
    expect((d.querySelector('.evchip') as HTMLElement).getAttribute('style')).toContain('--c:#8e24aa');
  });
});

describe('the calendar as Google Calendar has it (Patrick 2026-12-20)', () => {
  it('replaces the Add an event box with a + that offers Add event and the phone and desktop apps', () => {
    const d = draw('calendar', page({ ...base, DAV: { On: true, CalURL: 'https://x/dav/cal/', CardURL: 'https://x/dav/card/', Passwords: [] }, HasFeed: false }));
    expect(words(d.body)).not.toContain('Add an event');
    const plus = d.querySelector('[data-plus]')!;
    expect(words(plus.querySelector('summary')!)).toBe('+');
    expect(words(plus.querySelector('[data-add-event]')!)).toBe('Add event');
    expect(words(plus.querySelector('[data-add-phone]')!)).toBe('Add to your phone or desktop calendar');
    // the phone box carries the CalDAV address and the app password form
    const phone = d.querySelector('[data-phone]')!;
    expect(words(phone)).toContain('https://x/dav/cal/');
    expect(phone.querySelector('form[action="/calendar/dav"]')).not.toBeNull();
  });

  it('offers people from the office as guests on the add form', () => {
    const d = draw('calendar', page(base));
    const guests = [...d.querySelectorAll('[data-add-form] input[name=guests]')].map((i) => i.getAttribute('value'));
    expect(guests).toEqual(['g1', 'g2']);
    expect(d.querySelector('[data-add-form] [data-repeat]')).not.toBeNull();
  });

  it('has Today, step buttons, a month and year picker and Month, Week and Day switches', () => {
    const d = draw('calendar', page(base));
    expect(d.querySelector('[data-cal-today]')).not.toBeNull();
    expect(d.querySelector('[data-cal-prev]')!.getAttribute('href')).toContain('2026-11-01');
    const pick = d.querySelector('[data-month-year]')!;
    expect(pick.querySelectorAll('select[name=m] option').length).toBe(12);
    expect([...pick.querySelectorAll('select[name=y] option')].map((o) => words(o))).toEqual(['2025', '2026', '2027']);
    expect(pick.querySelector('select[name=m] option[selected]')!.getAttribute('value')).toBe('12');
    expect(['[data-view-month]', '[data-view-week]', '[data-view-day]'].map((s) => words(d.querySelector(s)!))).toEqual(['Month', 'Week', 'Day']);
    expect(d.querySelector('[data-view-month]')!.classList.contains('on')).toBe(true);
  });

  it('lists the calendars with a checkbox and a colour each, the holiday calendars among them', () => {
    const d = draw('calendar', page(base));
    const form = d.querySelector('[data-calendars]')!;
    expect(form.querySelector('input[name=set][value="1"]')).not.toBeNull();
    const boxes = [...form.querySelectorAll('input[name=cal]')].map((i) => i.getAttribute('value'));
    expect(boxes).toEqual(['me', 'hol:us', 'hol:mx', 'hol:ar', 'hol:cl', 'hol:bo']);
    expect(words(form)).toContain('US federal holidays');
    expect(words(form)).toContain('Mexico federal holidays');
    for (const n of ['Argentina national holidays', 'Chile national holidays', 'Bolivia national holidays']) expect(words(form)).toContain(n);
    expect(form.querySelectorAll('input[type=color]').length).toBe(6);
    expect(d.querySelector('[data-mini] .mday')).not.toBeNull();
  });

  it('puts the team, shared, company and holiday calendars in one Other calendars list, with the team in a tooltip and the colour before the name', () => {
    const lists = [{ Title: 'My calendars', Items: [{ Key: 'me', Name: 'My calendar', Color: '#1a73e8', On: true }] }, { Title: 'My team', Items: [{ Key: 'p1', Name: 'Casey Crew', Group: 'Red Team', Color: '#8e24aa', On: false }] }];
    const d = draw('calendar', page({ ...base, Cal: cal({ Lists: lists }) }));
    const team = d.querySelector('[data-list="Other calendars"]')!;
    expect(words(team)).toContain('Casey Crew');
    expect(words(team)).not.toContain('Red Team');
    expect(team.querySelector('label')?.getAttribute('title')).toContain('Red Team');
    expect(team.querySelector('li > input.swatch')).not.toBeNull();
  });

  it('draws a week as columns with the hours, an all-day strip and overlapping events side by side', () => {
    const ev = (id: string, s: string, e: string, extra = {}) => ({ ID: id, Key: 'me', Kind: 'event', Title: id, StartsAt: `2026-12-21T${s}:00-05:00`, EndsAt: `2026-12-21T${e}:00-05:00`, ...extra });
    const cols = [0, 1, 2, 3, 4, 5, 6].map((i) => ({ Date: `2026-12-${20 + i}T00:00:00-05:00`, InMonth: true, Today: i === 1, Entries: i === 1 ? [ev('standup', '09:00', '10:00'), ev('review', '09:30', '11:00'), { ID: 'hol', Key: 'hol:us', Kind: 'holiday', Title: 'Holiday', AllDay: true, StartsAt: '2026-12-21T00:00:00-05:00', EndsAt: '2026-12-21T00:00:00-05:00' }] : [] }));
    const d = draw('calendar', page({ ...base, Cal: cal({ View: 'week', Cols: cols, Colors: { me: '#1a73e8', 'hol:us': '#0b8043' } }) }));
    expect(d.querySelector('[data-grid=week]')).not.toBeNull();
    expect(d.querySelectorAll('.tcol').length).toBe(7);
    const evs = [...d.querySelectorAll('.tcol .tev')].map((e) => (e as HTMLElement).getAttribute('style')!);
    expect(evs.length).toBe(2);
    expect(evs[0]).toContain('left:0%');
    expect(evs[1]).toContain('left:50%');
    // 09:00 is nine hours down at 48px an hour
    expect(evs[0]).toContain('top:432px');
    expect(words(d.querySelector('.tallday:nth-of-type(2)') ?? d.querySelector('.tallday')!)).toBeDefined();
    expect([...d.querySelectorAll('.tallday .evchip')].map((e) => words(e))).toEqual(['Holiday']);
  });

  it('draws a day as one column and the right panel lists that day', () => {
    const e1 = { ID: 'a1', Key: 'me', Kind: 'event', Title: 'Plant walk', StartsAt: '2026-12-21T13:00:00-05:00', EndsAt: '2026-12-21T14:00:00-05:00', OwnerName: 'Me' };
    const cols = [{ Date: '2026-12-21T00:00:00-05:00', InMonth: true, Today: true, Entries: [e1] }];
    const d = draw('calendar', page({ ...base, Cal: cal({ View: 'day', Cols: cols, Agenda: [e1] }) }));
    expect(d.querySelectorAll('.tcol').length).toBe(1);
    const agenda = d.querySelector('[data-agenda]')!;
    expect(words(agenda)).toContain('21 Dec 2026');
    expect(words(agenda)).toContain('13:00 to 14:00');
    expect(words(agenda)).toContain('Plant walk');
  });

  it('writes a month chip on one line with its time, and says how many more a busy day has', () => {
    const e = (i: number, h: number) => ({ ID: 'e' + i, Key: 'me', Kind: 'event', Title: 'Item ' + i, StartsAt: `2026-12-21T0${h}:30:00-05:00`, EndsAt: `2026-12-21T0${h}:45:00-05:00` });
    const d = draw('calendar', page({ ...base, Days: [[{ Date: month, InMonth: true, Today: false, Entries: [e(1, 8), e(2, 9), e(3, 7), e(4, 6), e(5, 5)] }]] }));
    const chips = [...d.querySelectorAll('td .evchip')].map((c) => words(c));
    expect(chips).toEqual(['8:30a Item 1', '9:30a Item 2', '7:30a Item 3']);
    expect(words(d.querySelector('[data-more]')!)).toBe('+2 more');
  });

  it('lets the day list fold away like the calendar list', () => {
    const d = draw('calendar', page(base));
    expect(d.querySelector('[data-agenda-toggle]')).not.toBeNull();
    expect(d.querySelector('[data-side-toggle]')).not.toBeNull();
  });

  it('says so when the day is empty', () => {
    expect(words(draw('calendar', page(base)).querySelector('[data-agenda]')!)).toContain('Nothing on this day.');
  });
});

describe('the left panel', () => {
  it('has one My calendars list and one Other calendars list, flat rows and no big pill buttons', () => {
    const lists = [{ Title: 'My calendars', Items: [{ Key: 'me', Name: 'My calendar', Color: '#1a73e8', On: true }] }, { Title: 'My team', Items: [{ Key: 'p1', Name: 'Casey Crew', Group: 'Red Team', Color: '#8e24aa', On: false }] }, { Title: 'Holidays', Items: [{ Key: 'hol:us', Name: 'US federal holidays', Color: '#0b8043', On: false }] }];
    const d = draw('calendar', page({ ...base, Cal: cal({ Lists: lists }) }));
    expect([...d.querySelectorAll('[data-list]')].map((l) => l.getAttribute('data-list'))).toEqual(['My calendars', 'Other calendars']);
    expect(d.querySelectorAll('[data-list="Other calendars"] input[name=cal]').length).toBe(2);
    expect(d.querySelector('[data-people-legend]')).toBeNull();
    expect(d.querySelector('.legend')).toBeNull();
  });
});

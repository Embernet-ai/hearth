import { describe, expect, it } from 'vitest';
import { draw, page } from './testing/draw';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();
const month = '2026-12-01T00:00:00Z';
const base = { Month: month, PrevMonth: '2026-11', NextMonth: '2027-01', Days: [], Departments: [], Sharing: { With: [], Others: [], Mine: [], People: [], Teams: [] }, Meet: { On: false } };

describe('the calendar page for the Executive team (Patrick 2026-12-20)', () => {
  it('shows an ordinary employee the calendar they always had, with no Executive tabs and no picker', () => {
    const d = draw('calendar', page({ ...base, Exec: { On: false, PrivateOn: true } }));
    expect(d.querySelector('[data-exec-tabs]')).toBeNull();
    expect(d.querySelector('[data-person-picker]')).toBeNull();
    expect(words(d.querySelector('h1')!)).toBe('Calendar');
    // the page they had is all still there: sharing, the add form, the phone sections
    expect(d.querySelector('[data-sharing]')).not.toBeNull();
    expect(d.querySelector('form[action="/calendar"] input[name=title]')).not.toBeNull();
    expect(d.querySelector('input[name=private]')).not.toBeNull();
  });

  it('gives the Executive team the Executive Calendar, the company view and the employee picker', () => {
    const d = draw('calendar', page({ ...base, Exec: { On: true, SpaceID: 's1', SpaceName: 'Executive', People: [{ ID: 'p1', Name: 'Casey Crew' }, { ID: 'p2', Name: 'Dana Floor' }], PrivateOn: true } }));
    expect(d.querySelector('[data-tab-exec][href^="/calendar?view=exec"]')).not.toBeNull();
    expect(d.querySelector('[data-tab-all][href^="/calendar?view=all"]')).not.toBeNull();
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
    expect(d.querySelector('a.chip[href*="view=all"]')).not.toBeNull();
    // the Mine / shared-calendars legend belongs to the ordinary view only
    expect(d.querySelector('[data-calendars]')).toBeNull();
  });

  it('shows a private event as a busy block with no actions on it', () => {
    const d = draw('calendar', page({
      ...base,
      Days: [[{ Date: month, InMonth: true, Today: false, Entries: [{ ID: 'e1', Kind: 'event', Title: 'Busy', OwnerName: 'Casey Crew', Masked: true, Private: true, Shared: true, Editable: false, StartsAt: month, EndsAt: month }] }]],
      Exec: { On: true, View: 'all', Legend: [{ ID: 'p1', Name: 'Casey Crew' }] },
    }));
    const chip = d.querySelector('.evchip')!;
    expect(words(chip)).toBe('Casey Busy');
    expect(chip.classList.contains('busy')).toBe(true);
    expect(d.querySelector('[data-event-meeting]')).toBeNull();
    expect(d.querySelector('[data-event-delete]')).toBeNull();
  });
});

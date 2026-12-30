import { describe, expect, test } from 'vitest';
import { draw, page, text } from './testing/draw';
import { fixture } from './testing/fixture';

// Marketing, Forms, Social and Tools each say plainly when they are not set up, and otherwise show the app's records
// with the controls to change them.
describe('marketing', () => {
  test('says it is not connected and offers nothing when the app is not set up', () => {
    const d = draw('marketing', fixture('marketing-off'));
    expect(d.querySelector('[data-not-set-up]')).not.toBeNull();
    expect(d.querySelector('form')).toBeNull();
  });
  test('lists emails with publish, send and delete', () => {
    const d = draw('marketing', fixture('marketing-emails'));
    expect(d.querySelectorAll('[data-email]').length).toBe(2);
    expect(d.querySelector('form[action="/marketing/email/1/send"]')).not.toBeNull();
    expect(d.querySelector('form[action="/marketing/email/2/send"]')).toBeNull();
    expect(d.querySelector('form[action="/marketing/email/1/delete"]')).not.toBeNull();
  });
  test('edits an email, a campaign and a segment', () => {
    expect(draw('marketing', fixture('marketing-email-edit')).querySelector('form[action="/marketing/email"] input[name="id"]')).not.toBeNull();
    expect(draw('marketing', fixture('marketing-campaign-new')).querySelector('form[action="/marketing/campaign"] select[name="email"]')).not.toBeNull();
    expect(draw('marketing', fixture('marketing-campaigns')).querySelector('form[action="/marketing/campaign/5/publish"]')).not.toBeNull();
    expect(draw('marketing', fixture('marketing-segments')).querySelector('form[action="/marketing/segment/3/delete"]')).not.toBeNull();
  });
});

describe('forms', () => {
  test('says it is not connected when the app is not set up', () => {
    expect(draw('forms', fixture('forms-off')).querySelector('[data-not-set-up]')).not.toBeNull();
  });
  test('lists forms and shows a scheduled one as scheduled', () => {
    const d = draw('forms', fixture('forms-list'));
    expect(d.querySelectorAll('[data-form]').length).toBe(2);
    expect(text(d)).toContain('Scheduled');
    expect(text(d)).toContain('2026-12-01');
  });
  test('edits a form: status, schedule, answers and delete', () => {
    const d = draw('forms', fixture('forms-edit'));
    expect(d.querySelector('form[action="/forms/f1/status"]')).not.toBeNull();
    expect(d.querySelector('form[action="/forms/f1/schedule"] input[name="publish_on"]')).not.toBeNull();
    expect(d.querySelector('form[action="/forms/f1/delete"]')).not.toBeNull();
  });
  test('shows the answers under the question they answer', () => {
    const d = draw('forms', fixture('forms-results'));
    expect(text(d)).toContain('Anything else?');
    expect(text(d)).toContain('Great');
  });
});

describe('social', () => {
  test('says it is not connected, and says when no channel is', () => {
    expect(draw('social', fixture('social-off')).querySelector('[data-not-set-up]')).not.toBeNull();
    expect(draw('social', fixture('social-none')).querySelector('[data-no-channels]')).not.toBeNull();
  });
  test('composes to a channel and lists the posts', () => {
    const d = draw('social', fixture('social-posts'));
    expect(d.querySelector('form[action="/social/post"] input[name="channel"]')).not.toBeNull();
    expect(d.querySelector('form[action="/social/post/p1/delete"]')).not.toBeNull();
    expect(text(d)).toContain('Scheduled');
  });
  test('tells the writer every post links one of our four sites, and offers the matching pages', () => {
    const d = draw('social', fixture('social-posts'));
    expect(d.querySelector('[data-link-rule]')?.textContent).toContain('embernet.ai, fireballindustries.com, hotloop.io or stablewerx.com');
    const offered = Array.from(d.querySelectorAll('select[data-link-pick] option')).map((o: any) => o.value);
    expect(offered).toContain('https://hotloop.io/cascade/');
    expect(offered).toContain('https://embernet.ai/pricing.html');
  });
  test('says on the media tab that a picture or video goes out inside a post with a link', () => {
    expect(draw('social', fixture('social-media')).querySelector('[data-media-link-rule]')).not.toBeNull();
  });
});

describe('tools', () => {
  test('a card for each tool, opening in a new tab', () => {
    const d = draw('tools', fixture('tools-list'));
    expect(d.querySelectorAll('[data-tool]').length).toBe(2);
    expect(d.querySelector('[data-tool="Ops"] a')!.getAttribute('href')).toBe('https://ops.example');
    expect(text(d)).toContain('Sign in with Vord');
  });
  test('says so when none are set up', () => {
    expect(draw('tools', fixture('tools-none')).querySelector('[data-not-set-up]')).not.toBeNull();
  });
});

// The Calendar page deletes an event a person made. Work that falls due, a time off Out and an entry from Google carry no delete.
describe('calendar delete', () => {
  const day = (entries: any[]) => ({ Date: '2026-11-24T00:00:00Z', InMonth: true, Today: false, Entries: entries });
  const cal = (entries: any[]) => page({ Month: '2026-11-01T00:00:00Z', PrevMonth: '2026-10', NextMonth: '2026-12', Days: [[day(entries)]], Departments: [] });
  test('an event gets a Delete button that posts to its delete route and asks first', () => {
    const d = draw('calendar', cal([{ ID: 'e1', Kind: 'event', Title: 'Standup' }]));
    const f = d.querySelector('form[action="/calendar/e1/delete"]');
    expect(f).not.toBeNull();
    expect(f!.getAttribute('data-confirm')).toBe('Delete this event?');
    expect(f!.querySelector('button')!.textContent).toBe('Delete');
  });
  test('work that falls due, a time off Out and a Google entry have none', () => {
    const d = draw('calendar', cal([
      { ID: 'w1', Kind: 'due', Title: 'Fix press', DocumentID: 'doc1' },
      { ID: 'o1', Kind: 'event', Title: 'Out: Ann' },
      { ID: 'g1', Kind: 'google', Title: 'From Google', Link: 'https://calendar.example/g1' },
    ]));
    expect(d.querySelector('[data-event-delete]')).toBeNull();
  });
});

describe('social, the rest of what the publishing app does', () => {
  test('a scheduled post can go back to a draft, a draft can be scheduled, a published one shows its numbers', () => {
    const d = draw('social', fixture('social-posts'));
    expect(d.querySelector('[data-post="p1"] form[action="/social/post/p1/status"] input[value="draft"]')).not.toBeNull();
    expect(d.querySelector('[data-post="p2"] form[action="/social/post/p2/status"] input[value="schedule"]')).not.toBeNull();
    expect(d.querySelector('[data-post="p3"] a[href="/social?post=p3"]')).not.toBeNull();
    expect(d.querySelector('[data-post="p3"] form[action$="/status"]')).toBeNull();
  });
  test('the activity tab lists what the app said, and the media tab lists the files and adds one from an address', () => {
    expect(text(draw('social', fixture('social-activity')))).toContain('published successfully');
    const m = draw('social', fixture('social-media'));
    expect(m.querySelector('[data-media] a[href="https://u.example/banner.png"]')).not.toBeNull();
    expect(m.querySelector('form[action="/social/media"] input[name=url]')).not.toBeNull();
  });
  test('a publishing app with no media library gets a plain line and no upload form', () => {
    const base = fixture('social-media') as any;
    const off = draw('social', { ...base, SocialArea: { ...base.SocialArea, Media: null, MediaOff: true } });
    expect(off.querySelector('[data-media-off]')).not.toBeNull();
    expect(off.querySelector('form[action="/social/media"]')).toBeNull();
    expect(text(off)).not.toContain('Cannot GET');
  });
});

describe('calendar sharing', () => {
  const day = (entries: any[]) => ({ Date: '2026-11-24T00:00:00Z', InMonth: true, Today: false, Entries: entries });
  const cal = (entries: any[]) => page({ Month: '2026-11-01T00:00:00Z', PrevMonth: '2026-10', NextMonth: '2026-12', Days: [[day(entries)]], Departments: [] });
  const shared = {
    Sharing: {
      With: ['o1'],
      Others: [{ OwnerID: 'o1', OwnerName: 'Dana', CanEdit: true }, { OwnerID: 'o2', OwnerName: 'Lee', CanEdit: false }],
      Mine: [{ ID: 's1', Kind: 'person', GranteeID: 'p9', GranteeName: 'Ravi', CanEdit: false }],
      People: [{ ID: 'p9', Name: 'Ravi' }], Teams: [{ ID: 't1', Name: 'Sales' }],
    },
  };
  test('shows the calendars shared with me, ticked, and who sees mine', () => {
    const lists = [{ Title: 'Shared with me', Items: [{ Key: 'o1', Name: 'Dana', Color: '#8e24aa', On: true }, { Key: 'o2', Name: 'Lee', Color: '#d81b60', On: false }] }];
    const d = draw('calendar', { ...cal([]), ...shared, Cal: { View: 'month', Date: '2026-11-24', Years: [2026], Views: {}, Cols: [], Mini: [], Agenda: [], Lists: lists, Colors: {}, Guests: [] } });
    expect((d.querySelector('input[name=cal][value=o1]') as HTMLInputElement).checked).toBe(true);
    expect((d.querySelector('input[name=cal][value=o2]') as HTMLInputElement).checked).toBe(false);
    expect(d.querySelector('form[action="/calendar/share/s1/remove"]')).not.toBeNull();
    expect(d.querySelector('form[data-share] select[name=team] option[value=t1]')).not.toBeNull();
  });
  test('offers an event on a colleague calendar only where I may edit, and no Delete on one I may not', () => {
    const d = draw('calendar', {
      ...cal([{ ID: 'e1', Kind: 'event', Title: 'Theirs', Shared: true, Editable: false }, { ID: 'e2', Kind: 'event', Title: 'Editable', Shared: true, Editable: true }]),
      ...shared,
    });
    expect(d.querySelector('select[name=calendar] option[value=o1]')).not.toBeNull();
    expect(d.querySelector('select[name=calendar] option[value=o2]')).toBeNull();
    expect(d.querySelector('form[action="/calendar/e1/delete"]')).toBeNull();
    expect(d.querySelector('form[action="/calendar/e2/delete"]')).not.toBeNull();
  });
});

// A phone or desktop calendar app signs in with an app password made on the calendar page. The secret shows once, on the page that made it.
describe('calendar apps', () => {
  const cal = (DAV: any) => page({ Month: '2026-11-01T00:00:00Z', PrevMonth: '2026-10', NextMonth: '2026-12', Days: [[]], Departments: [], DAV });
  test('shows both addresses, the passwords made, and a form to make another', () => {
    const d = draw('calendar', cal({ On: true, CalURL: 'https://h.example/dav/cal/', CardURL: 'https://h.example/dav/card/',
      Passwords: [{ ID: 'p1', Label: 'My phone', Username: 'hearth-abc', LastUsed: null }] }));
    expect(text(d)).toContain('https://h.example/dav/cal/');
    expect(text(d)).toContain('https://h.example/dav/card/');
    expect(d.querySelector('form[action="/calendar/dav/p1/remove"]')).not.toBeNull();
    expect(d.querySelector('form[action="/calendar/dav"] input[name="label"]')).not.toBeNull();
    expect(text(d)).not.toContain('only time');
  });
  test('a new secret is shown once with its user name', () => {
    const d = draw('calendar', cal({ On: true, CalURL: 'c', CardURL: 'k', Passwords: [], New: { Label: 'My phone', Username: 'hearth-xyz', Secret: 'abcdefgh' } }));
    expect(text(d)).toContain('only time');
    expect(text(d)).toContain('hearth-xyz');
    expect(text(d)).toContain('abcdefgh');
  });
  test('a deployment with no CalDAV shows no section', () => {
    expect(text(draw('calendar', cal({ On: false })))).not.toContain('app password');
  });
});

// A repeating event says how it repeats, and changing or deleting one asks which events: this one, this and the following, or all.
describe('calendar repeats', () => {
  const day = (entries: any[]) => ({ Date: '2026-11-24T00:00:00Z', InMonth: true, Today: false, Entries: entries });
  const cal = (entries: any[]) => page({ Month: '2026-11-01T00:00:00Z', PrevMonth: '2026-10', NextMonth: '2026-12', Days: [[day(entries)]], Departments: [] });
  const occ = { ID: 'ser:abc:1790000000', SeriesID: 'abc', Kind: 'event', Title: 'Standup', Repeats: 'Every week on Mon', StartsAt: '2026-11-24T09:00:00Z', EndsAt: '2026-11-24T09:30:00Z' };
  test('an occurrence shows how it repeats and offers the three scopes to change and to delete', () => {
    const d = draw('calendar', cal([occ]));
    expect(d.querySelector('[data-repeats]')!.textContent).toContain('Every week on Mon');
    for (const sel of ['[data-series-edit] form[action="/calendar/ser:abc:1790000000/edit"]', '[data-series-delete] form[action="/calendar/ser:abc:1790000000/delete"]']) {
      const f = d.querySelector(sel)!;
      expect(f).not.toBeNull();
      expect([...f.querySelectorAll('input[name="scope"]')].map((i: any) => i.value)).toEqual(['this', 'following', 'all']);
    }
  });
  test('a single event keeps its one Delete button', () => {
    const d = draw('calendar', cal([{ ID: 'e1', Kind: 'event', Title: 'Lunch' }]));
    expect(d.querySelector('form[action="/calendar/e1/delete"]')).not.toBeNull();
    expect(d.querySelector('[data-series-delete]')).toBeNull();
  });
  test('the add form can repeat daily, weekly, monthly and yearly, and end on a day or after a count', () => {
    const d = draw('calendar', cal([]));
    const opts = [...d.querySelectorAll('select[name="repeat"] option')].map((o: any) => o.value);
    expect(opts).toEqual(['none', 'daily', 'weekdays', 'weekly', 'monthly', 'yearly']);
    expect([...d.querySelectorAll('select[name="end"] option')].map((o: any) => o.value)).toEqual(['never', 'on', 'after']);
    expect(d.querySelectorAll('input[name="days"]').length).toBe(7);
  });
});

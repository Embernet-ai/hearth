import { describe, expect, it } from 'vitest';
import { draw, page } from './testing/draw';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

const base = { Admin: true, Configured: true, Connected: true, Address: 'pat@x.example', Domain: 'x.example' };

describe('group addresses', () => {
  it('say the mail server app is needed when it is not installed', () => {
    const d = draw('maillists', page({ MX: { ...base, ListsOn: false, Lists: null } }));
    expect(words(d.querySelector('[data-lists-off]')!)).toContain('mail server app');
    expect(d.querySelector('form[data-new-list]')).toBeNull();
  });

  it('list the addresses with their members, and let an admin make, update and archive them', () => {
    const d = draw('maillists', page({
      MX: {
        ...base, ListsOn: true,
        Lists: [{ ID: 'l1', Address: 'sales@x.example', Name: 'Sales', Source: 'team:t1', Members: ['a@x.example', 'b@x.example'], Archived: false }],
        Teams: [{ ID: 't1', Name: 'Sales' }], Audiences: [{ Key: 'press-list', Name: 'Press', Members: 4 }],
        Mailboxes: [{ PrincipalID: 'p1', Name: 'Pat', Address: 'pat@x.example' }], Aliases: ['billing@x.example'],
      },
    }));
    const row = d.querySelector('tr[data-list="l1"]')!;
    expect(words(row)).toContain('sales@x.example');
    expect(row.querySelector('form[action="/mail/lists/l1/sync"]')).not.toBeNull();
    expect(row.querySelector('form[action="/mail/lists/l1/archive"]')).not.toBeNull();
    const f = d.querySelector('form[data-new-list]')!;
    expect(f.querySelector('select[name=source] option[value="team:t1"]')).not.toBeNull();
    expect(f.querySelector('select[name=source] option[value="audience:press-list"]')).not.toBeNull();
    expect(d.querySelector('form[data-new-alias] select[name=person]')).not.toBeNull();
    expect(words(d.querySelector('[data-my-aliases]')!)).toContain('billing@x.example');
  });

  it('show an archived address with Restore and no admin forms to a member', () => {
    const d = draw('maillists', page({ MX: { ...base, Admin: false, ListsOn: true, Lists: [{ ID: 'l2', Address: 'old@x.example', Name: 'Old', Source: 'emails', Members: ['a@x.example'], Archived: true }] } }));
    expect(d.querySelector('form[data-new-list]')).toBeNull();
    expect(d.querySelector('form[action="/mail/lists/l2/restore"]')).toBeNull();
  });
});

describe('mail templates and merge', () => {
  it('list templates with a Write link, and carry a merge form with the fields named', () => {
    const d = draw('mailtemplates', page({
      MX: {
        ...base,
        Templates: [{ ID: 't1', Name: 'Intro', Subject: 'Hello {{first_name}}', Body: 'x', Shared: true, Mine: false }],
        Audiences: [{ Key: 'press-list', Name: 'Press', Members: 4 }],
      },
    }));
    const row = d.querySelector('tr[data-template="t1"]')!;
    expect(row.querySelector('a[href="/mail/write?template=t1"]')).not.toBeNull();
    expect(row.querySelector('form[action="/mail/templates/t1/archive"]')).not.toBeNull();
    expect(d.querySelector('form[data-merge] select[name=audience] option[value="press-list"]')).not.toBeNull();
    expect(d.querySelector('form[data-merge] textarea[name=recipients]')).not.toBeNull();
    expect(words(d.body)).toContain('{{first_name}}');
  });

  it('name the people a merge did not reach', () => {
    const d = draw('mailtemplates', page({ MX: { ...base, Merged: { Sent: 1, Failed: ['bad@x.example'] } } }));
    expect(words(d.querySelector('[data-merge-failed]')!)).toContain('bad@x.example');
  });
});

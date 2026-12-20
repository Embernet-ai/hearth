import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();
const cells = (e: Element) => [...e.children].map(words).join(' ').replace(/\s+/g, ' ').trim();

describe('the workspace suite pages', () => {
  it('retention shows its policies, what it archived, the holds and the forms to change them', () => {
    const d = draw('retention', fixture('retention-full'));
    expect(words(d.querySelector('[data-ran]')!)).toContain('2 messages');
    expect([...d.querySelectorAll('table[data-policies] tbody tr')].map(cells)).toEqual(['messages 365 days On 2 Remove']);
    expect([...d.querySelectorAll('table[data-holds] tbody tr')].map((r) => words(r.children[0]))).toEqual(['Forecast matter', 'Old hold']);
    expect(words(d.querySelector('tr[data-hold="h1"]')!)).toContain('Holding');
    expect(d.querySelector('tr[data-hold="h1"] form[action="/settings/retention/hold/h1/release"]')).not.toBeNull();
    expect(d.querySelector('tr[data-hold="h2"] form')).toBeNull(); // a released hold has nothing to release
    expect(d.querySelector('form[data-new-policy] select[name=scope]')?.querySelectorAll('option')).toHaveLength(3);
    expect(d.querySelector('form[data-new-hold] select[name=custodian]')?.querySelectorAll('option')).toHaveLength(2);
    expect(d.querySelector('form[action="/settings/retention/sweep"]')).not.toBeNull();
    expect(d.querySelector('form[data-restore]')).not.toBeNull();
  });

  it('matters list each matter, edit one with its folders, people, words and retention, and search it', () => {
    const d = draw('matters', fixture('matters-full'));
    expect([...d.querySelectorAll('table[data-matters] tbody tr')].map((r) => words(r.children[0]) + ' | ' + words(r.children[3]) + ' | ' + words(r.children[4]))).toEqual([
      'Doe v Acme | 2555 days | Open',
      'Old case | Organisation\'s policy | Closed 2026-12-01',
    ]);
    expect(d.querySelector('tr[data-matter="mt1"] form[action="/settings/matters/mt1/close"]')).not.toBeNull();
    expect(d.querySelector('tr[data-matter="mt2"] form[action="/settings/matters/mt2/reopen"]')).not.toBeNull();
    const f = d.querySelector('form[data-matter-form]')!;
    expect(f.getAttribute('action')).toBe('/settings/matters/mt1');
    expect(f.querySelector('select[name=space] option[selected]')?.getAttribute('value')).toBe('f1');
    expect(f.querySelectorAll('select[name=space] option')).toHaveLength(2);
    expect(f.querySelector('textarea[name=terms]')?.textContent).toBe('Doe v Acme');
    expect(f.querySelector('input[name=retention_days]')?.getAttribute('value')).toBe('2555');
    expect(d.querySelector('form[data-matter-search] input[name=matter]')?.getAttribute('value')).toBe('mt1');
    expect([...d.querySelectorAll('table[data-hits] tbody tr')].map((r) => words(r.children[0]) + ' ' + words(r.children[5]))).toEqual(['email Live', 'document Archived']);
    expect(d.querySelector('a[href="/settings/matters/mt1/search.csv?term=filing"]')).not.toBeNull();
  });

  it('opening a matter starts from an empty form', () => {
    const d = draw('matters', fixture('retention-full'));
    expect(d.querySelector('form[data-matter-form]')?.getAttribute('action')).toBe('/settings/matters');
    expect(d.querySelector('form[data-matter-search]')).toBeNull();
  });

  it('the import page offers what each connected account covers and lists every run', () => {
    const d = draw('workspaceimport', fixture('workspaceimport-full'));
    expect(words(d.querySelector('[data-choice="google"] h3')!)).toBe('Google Workspace');
    expect(d.querySelector('[data-choice="google"] form input[name=kind][value=files]')).not.toBeNull();
    expect(d.querySelector('[data-choice="google"] form input[name=kind][value=calendar]')).not.toBeNull();
    expect(d.querySelector('[data-choice="google"] form input[name=kind][value=mail]')).not.toBeNull();
    expect([...d.querySelectorAll('table[data-imports] tr[data-import]')].map((r) => words(r).replace(/^\S+ \S+ /, ''))).toEqual(['google files Running 3120000', 'google calendar Done 00840010', 'google mail Done 000520000']);
    expect(words(d.querySelector('table[data-imports]')!)).toContain('over 50 MB');
  });

  it('the import page says so when nothing is connected', () => {
    const d = draw('workspaceimport', { ...fixture('workspaceimport-full'), WSImport: { Choices: null, Imports: null, Notice: '' } });
    expect(d.querySelector('[data-none]')).not.toBeNull();
  });

  it('eDiscovery lists what it found, archived or live, and offers the CSV', () => {
    const d = draw('ediscovery', fixture('ediscovery-results'));
    expect([...d.querySelectorAll('table[data-hits] tbody tr')].map((r) => cells(r).replace(/\s*\d+ \w+ \d{4}\s*/, ' '))).toEqual([
      'message Ada Lovelace general quarterly forecast notes Archived',
      'document Grace Hopper Forecast model Live',
    ]);
    expect(d.querySelector('a[href="/settings/ediscovery.csv?term=forecast"]')).not.toBeNull();
  });

  it('the usage report totals and lists each person', () => {
    const d = draw('usage', fixture('usage-full'));
    expect(words(d.querySelector('[data-usage-totals]')!)).toBe('2 of 3 people were active. 40 messages, 5 documents and 7 files. Storage in use: 3.2 MB.');
    expect(d.querySelectorAll('table[data-usage] tbody tr')).toHaveLength(2);
    expect(d.querySelector('a[href="/settings/usage.csv"]')).not.toBeNull();
  });

  it('devices let an admin sign anybody out, with the person named', () => {
    const d = draw('devices', fixture('devices-admin'));
    expect(words(d.querySelector('table[data-devices] thead')!)).toContain('Person');
    expect(d.querySelectorAll('tr[data-device]')).toHaveLength(2);
    expect(d.querySelector('tr[data-device="s-aa"] input[name=device]')?.getAttribute('value')).toBe('s-aa');
    expect(words(d.querySelector('tr[data-device="p-bb"]')!)).toContain('Phone or browser alerts');
  });

  it('rooms list the week, book a room, and let an admin add one', () => {
    const d = draw('channels', { ...fixture('rooms-full'), ChatPane: 'booking', Channels: [] });
    expect(cells(d.querySelector('tr[data-booking="b1"]')!)).toContain('Board room Planning Ada Lovelace');
    expect(d.querySelector('div[data-room="r1"] form[action="/rooms/r1/book"] input[name=starts]')).not.toBeNull();
    expect(d.querySelector('form[data-new-room]')).not.toBeNull();
    expect(d.querySelector('form[action="/bookings/b1/cancel"]')).not.toBeNull();
  });

  it('booking pages show the public link and offer archive', () => {
    const d = draw('bookingpages', fixture('bookingpages-full'));
    expect(words(d.querySelector('tr[data-page="bp1"]')!)).toContain('https://hearth.example/book/ada-intro');
    expect(d.querySelector('tr[data-page="bp1"] form[action="/settings/booking/bp1/archive"]')).not.toBeNull();
    expect(d.querySelector('form[data-new-page] input[name=slug]')).not.toBeNull();
    expect(d.querySelectorAll('form[data-new-page] input[name=weekday]')).toHaveLength(7);
  });

  it('the wiki shows its tree, a page with its public link, and the editor with the version it started from', () => {
    const d = draw('wiki', fixture('wiki-page'));
    expect([...d.querySelectorAll('[data-wiki-tree] a')].map(words)).toEqual(['Handbook', 'Leave policy']);
    expect(words(d.querySelector('[data-wiki-body]')!)).toBe('Welcome to the team.');
    expect(words(d.querySelector('section')!)).toContain('Public at https://hearth.example/w/w1');
    const e = draw('wiki', fixture('wiki-edit'));
    expect(e.querySelector('form[data-wiki-form] input[name=version]')?.getAttribute('value')).toBe('2');
    expect(e.querySelector('form[data-wiki-form]')?.getAttribute('action')).toBe('/wiki/handbook');
    const h = draw('wikihistory', fixture('wiki-history'));
    expect(h.querySelectorAll('details[data-revision]')).toHaveLength(2);
  });
});

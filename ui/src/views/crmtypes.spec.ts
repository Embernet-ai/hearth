import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('CRM lists: relationship types', () => {
  const d = draw('contacts', fixture('contacts-typed'));

  it('has one click per type right under the title, with the chosen one marked, and keeps Customer and Vendor visible', () => {
    const chips = [...d.querySelectorAll('[data-type-chips] > a.chip')].map((a) => [a.getAttribute('data-type-chip'), a.getAttribute('href'), words(a), a.classList.contains('on')]);
    expect(chips).toEqual([
      ['', '/contacts', 'All', false],
      ['client', '/contacts?type=client', 'Customer 120', false],
      ['vendor', '/contacts?type=vendor', 'Vendor 41', true],
      ['reseller', '/contacts?type=reseller', 'Reseller or channel 3', false],
    ]);
    // the types nobody carries, and "no type yet", sit behind one chip
    const more = [...d.querySelectorAll('[data-more-types] .menu a')].map((a) => a.getAttribute('data-type-chip'));
    expect(more).toEqual(['none']);
    const h1 = d.querySelector('h1')!;
    expect(h1.nextElementSibling?.hasAttribute('data-type-chips')).toBe(true);
  });

  it('has no second type filter: the chips are the only one', () => {
    expect(d.querySelector('select[name=type]')).toBeNull();
  });

  it('is one row: search, owner, tag, group by and a More menu that holds the rest', () => {
    const bar = d.querySelector('.crmtoolbar')!;
    expect([...bar.children].map((e) => e.tagName.toLowerCase())).toEqual(['form', 'input', 'select', 'input', 'datalist', 'details']);
    expect(bar.querySelector('button[type=submit]')).toBeNull();
    for (const s of bar.querySelectorAll('select')) expect(s.hasAttribute('data-autosubmit')).toBe(true);
    expect([...bar.querySelectorAll('.moremenu a')].map(words)).toEqual(['Export CSV', 'Import CSV', 'Favorites']);
  });

  it('shows a person\'s own types as badges and their company\'s in a quieter style', () => {
    const rows = [...d.querySelectorAll('tr[data-contact]')];
    expect([...rows[0].querySelectorAll('[data-type-badge-inherited]')].map(words)).toEqual(['Vendor']);
    expect(rows[0].querySelectorAll('[data-type-badge]').length).toBe(0);
    expect([...rows[1].querySelectorAll('[data-type-badge]')].map(words)).toEqual(['Vendor', 'Reseller or channel']);
  });

  it('lets the ticked rows get a type added or taken off', () => {
    const bulk = d.querySelector('#bulkform')!;
    expect([...bulk.querySelectorAll('select[name=add_type] option')].map((o) => o.getAttribute('value'))).toEqual(['', 'client', 'vendor', 'reseller']);
    expect([...bulk.querySelectorAll('select[name=remove_type] option')].map((o) => o.getAttribute('value'))).toEqual(['', 'client', 'vendor', 'reseller']);
  });

  it('is the same bar on the follow-ups', () => {
    const f = draw('followups', fixture('followups-typed'));
    const hrefs = [...f.querySelectorAll('[data-type-chips] a.chip')].map((a) => a.getAttribute('href'));
    expect(hrefs).toEqual(['/crm/followups', '/crm/followups?type=client', '/crm/followups?type=vendor', '/crm/followups?type=none']);
  });
});

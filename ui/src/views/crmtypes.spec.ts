import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('CRM lists: relationship types', () => {
  const d = draw('contacts', fixture('contacts-typed'));

  it('has one click per type above the list, with the chosen one marked and the counts of people', () => {
    const chips = [...d.querySelectorAll('[data-type-chips] a.chip')].map((a) => [a.getAttribute('data-type-chip'), a.getAttribute('href'), words(a), a.classList.contains('on')]);
    expect(chips).toEqual([
      ['', '/contacts', 'All', false],
      ['client', '/contacts?type=client', 'Customer 120', false],
      ['vendor', '/contacts?type=vendor', 'Vendor 41', true],
      ['reseller', '/contacts?type=reseller', 'Reseller or channel 3', false],
      ['none', '/contacts?type=none', 'No type yet', false],
    ]);
  });

  it('filters by type from a select, with the chosen one selected', () => {
    const sel = d.querySelector('select[name=type]') as HTMLSelectElement;
    expect([...sel.querySelectorAll('option')].map((o) => o.getAttribute('value'))).toEqual(['', 'none', 'client', 'vendor', 'reseller']);
    expect(sel.querySelector('option[selected]')?.getAttribute('value')).toBe('vendor');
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

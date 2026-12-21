import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

// Social, Forms, Marketing and the CRM windows use the whole work area (lib/fill.ts names them, styles/wide.css lays them out).
// These checks hold the markup that layout stands on: a record's fields sit in a side panel and everything else beside it, with a button that folds the panel away.
describe('wide layout markup', () => {
  it('a company keeps its fields in the side panel and its sections in the panes, with a toggle', () => {
    const d = draw('company', fixture('company-with-sites'));
    expect(d.querySelector('article.rec .recgrid > aside.recside form[action$="/companies/c1"], article.rec .recgrid > aside.recside form.fields')).toBeTruthy();
    expect(d.querySelector('.recside form[data-sales-details]')).toBeTruthy();
    const panes = d.querySelector('.recgrid > .recpanes')!;
    for (const h of ['Deals', 'Sites', 'Timeline', 'People', 'Work and assets']) expect([...panes.querySelectorAll('h3')].map((x) => x.textContent?.trim())).toContain(h);
    expect(d.querySelector('button[data-recside-toggle]')?.getAttribute('aria-expanded')).toBe('true');
    expect(d.querySelector('.recgrid.sidehidden')).toBeNull();
  });

  it('a contact and a deal are laid out the same way', () => {
    const c = draw('contact', fixture('contact-blocked'));
    expect(c.querySelector('.recgrid > aside.recside form.fields')).toBeTruthy();
    expect(c.querySelector('.recgrid > .recpanes .rectimeline')).toBeTruthy();
    expect(c.querySelector('button[data-recside-toggle]')).toBeTruthy();
    const dl = draw('deal', fixture('deal-blocked'));
    expect(dl.querySelector('.recgrid > aside.recside form[data-deal-form]')).toBeTruthy();
    expect(dl.querySelector('.recgrid > .recpanes form[action$="/delete"]')).toBeTruthy();
  });

  it('contacts and companies keep the add form beside the list, folded behind one button', () => {
    for (const [t, f] of [['contacts', 'contacts-full'], ['companies', 'companies-grouped']] as const) {
      const d = draw(t, fixture(f));
      expect(d.querySelector('.cpage > .clist')).toBeTruthy();
      expect(d.querySelector('.cpage > aside.cadd form[action="/' + t + '"]')).toBeTruthy();
      expect(d.querySelector('button[data-cadd-toggle]')).toBeTruthy();
      expect(d.querySelector('.cpage.addhidden')).toBeTruthy(); // the add form starts folded behind its button
    }
  });

  it('Social keeps the channels, the new post form and the posts in one grid, in the old order', () => {
    const d = draw('social', fixture('social-posts'));
    const grid = d.querySelector('.socgrid')!;
    const order = [...grid.children].map((e) => e.matches('aside.socside') ? 'compose' : e.tagName.toLowerCase() + (e.getAttribute('data-posts') !== null ? '#posts' : ''));
    expect(order.indexOf('compose')).toBeGreaterThan(order.indexOf('ul'));
    expect(order.indexOf('compose')).toBeLessThan(order.indexOf('table#posts'));
    expect(grid.querySelector('aside.socside form[data-compose]')).toBeTruthy();
    expect(d.querySelector('button[data-recside-toggle]')).toBeTruthy();
  });
});

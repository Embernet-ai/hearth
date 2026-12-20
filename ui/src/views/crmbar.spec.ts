import { describe, expect, test, vi } from 'vitest';
import { render } from 'svelte/server';
import { Window } from 'happy-dom';
import { crmBarItems, crmBarOn, salesDepartment } from '../lib/crmbar';
import { groups, visibleItems } from '../lib/rail';
import { page, draw, text } from './testing/draw';

// The shell reads the address bar when it is loaded; there is none here.
vi.hoisted(() => { Object.assign(globalThis, { location: { pathname: '/', search: '', hash: '' }, addEventListener: () => {}, removeEventListener: () => {} }); });
const { default: Shell } = await import('../components/Shell.svelte');

const org = (selected: string | null) => [
  { ID: 'dr', Name: 'Daily reports', Children: null },
  { ID: 'sales', Name: 'Sales', Selected: selected === 'sales', Children: [
    { ID: 'crm', Name: 'CRM', Selected: selected === 'crm', Children: null },
    { ID: 'pd', Name: 'Pipeline & Deals', Selected: selected === 'pd', Children: null },
  ] },
  { ID: 'eng', Name: 'Engineering', Selected: selected === 'eng', Children: null },
];

describe('the CRM tools bar', () => {
  test('is on every CRM page, for everybody who is offered them', () => {
    for (const p of ['/contacts', '/contacts/c1', '/companies', '/companies/x', '/deals', '/deals/d1', '/crm/followups', '/crm/forecast', '/crm/reports', '/crm/unassigned', '/crm/duplicates', '/crm/properties', '/crm/import', '/crm/favorites']) {
      expect(crmBarOn(page({ Path: p }) as any), p).toBe(true);
    }
    for (const p of ['/', '/inbox', '/tasks', '/channels', '/settings', '/time']) expect(crmBarOn(page({ Path: p }) as any), p).toBe(false);
  });

  test('leads the Sales department, and every folder in it, for somebody who works sales', () => {
    for (const sel of ['sales', 'crm', 'pd']) expect(crmBarOn(page({ Path: '/documents', SalesNav: true, Org: org(sel) }) as any), sel).toBe(true);
  });

  test('is not in another department, not on the plain documents list, and not for somebody outside sales', () => {
    expect(crmBarOn(page({ Path: '/documents', SalesNav: true, Org: org('eng') }) as any)).toBe(false);
    expect(crmBarOn(page({ Path: '/documents', SalesNav: true, Org: org(null) }) as any)).toBe(false);
    expect(crmBarOn(page({ Path: '/documents', SalesNav: false, Org: org('sales') }) as any)).toBe(false);
    expect(crmBarOn(page({ Path: '/documents', SalesNav: true, Org: null }) as any)).toBe(false);
  });

  test('is never offered to a contractor account', () => {
    expect(crmBarOn(page({ Path: '/deals', Identity: { PrincipalID: 'c', DisplayName: 'C', Contractor: true } }) as any)).toBe(false);
  });

  test('finds the Sales department by its name', () => {
    expect(salesDepartment(org(null) as any)?.ID).toBe('sales');
    expect(salesDepartment([{ ID: 'x', Name: ' SALES ', Children: null }] as any)?.ID).toBe('x');
    expect(salesDepartment(null)).toBeUndefined();
  });

  // The bar is the rail's CRM group plus Sales reports and Custom fields, which moved to Admin in the rail and stay one click away here.
  test('is the rail CRM group item for item, with those two, and this page lit', () => {
    for (const sales of [true, false]) {
      const here = sales ? '/crm/forecast' : '/contacts';
      const pg: any = page({ Path: here, SalesNav: sales });
      const rail = visibleItems(groups.find((g) => g.key === 'g-crm')!.items, pg).map((i) => i.href);
      const bar = crmBarItems(pg);
      const withAdmin = [...rail];
      if (sales) { withAdmin.splice(5, 0, '/crm/reports'); withAdmin.push('/crm/properties'); }
      expect(bar.map((i) => i.href)).toEqual(withAdmin);
      expect(bar.filter((i) => i.on).map((i) => i.href)).toEqual([here]);
    }
    expect(crmBarItems(page({ Path: '/deals/d9', SalesNav: true }) as any).filter((i) => i.on).map((i) => i.label)).toEqual(['Deals']);
  });

  const shell = (template: string, pg: Record<string, unknown>) => {
    const { body } = render(Shell as any, { props: { env: { template, page: pg, assets: { css: [], scripts: [] } }, epoch: 0, onEnv: () => {}, onSignOut: () => {} } });
    const win = new Window();
    win.document.body.innerHTML = body;
    return win.document as unknown as Document;
  };

  test('is drawn across the top of the Sales department page, with every tool a link', () => {
    const d = shell('deals', page({ Path: '/deals', DealCols: [], DealStages: [], Owners: [], Companies: [], SortLinks: {}, ViewMode: 'board', Filter: 'all' }) as any);
    const bar = d.querySelector('[data-crmbar]')!;
    expect(bar).not.toBeNull();
    expect([...bar.querySelectorAll('a')].map((a) => a.getAttribute('href'))).toEqual(['/contacts', '/companies', '/deals', '/crm/followups', '/crm/forecast', '/crm/reports', '/crm/unassigned', '/crm/duplicates', '/crm/properties']);
    expect(bar.querySelector('a.on')?.textContent).toBe('Deals');
    expect(bar.textContent).toContain('CRM tools');
    // one bar, above the page's own heading
    expect(d.querySelectorAll('[data-crmbar]').length).toBe(1);
    expect(d.querySelector('main')!.firstElementChild).toBe(bar);
  });

  test('is not drawn on a page that is not the CRM', () => {
    const d = shell('dashboard', page({ Path: '/' }) as any);
    expect(d.querySelector('[data-crmbar]')).toBeNull();
  });
});

// A salesperson sees every deal and every owner until they narrow it themselves (memory hearth-sales-sees-all).
describe('the deals page defaults to everything', () => {
  const base = { SalesOn: true, SalesNav: true, Companies: [], Owners: [{ PrincipalID: 'p1', DisplayName: 'Pat' }], DealStages: ['new'], SortLinks: {}, SearchText: '', OwnerSel: '', Filter: 'all' };
  test('on the board and the table: all deals lit, any owner selected, no hidden filter', () => {
    for (const mode of ['board', 'table']) {
      const d = draw('deals', page({ ...base, ViewMode: mode, DealCols: [], Deals: [{ ID: 'd1', Name: 'Big', Stage: 'new' }] }));
      expect(d.querySelector('[data-chip="all"].on'), mode).not.toBeNull();
      expect((d.querySelector('select[name="owner"]') as HTMLSelectElement).querySelector('option[selected]'), mode).toBeNull();
      expect(text(d)).toContain('Owner: anyone');
    }
  });
});

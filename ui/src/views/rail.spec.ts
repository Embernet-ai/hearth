import { describe, expect, test } from 'vitest';
import { adminItems, groups, isAdmin, mine, projectsUnderEngineering, tail, visibleItems } from '../lib/rail';
import { page } from './testing/draw';

const hrefs = (pg: any) => [...mine.items, ...groups.flatMap((g) => g.items), ...tail].filter((i) => visibleItems([i], pg).length).map((i) => i.href);

describe('the rail', () => {
  // A contractor account is offered the work in its folder and nothing about the company: no contacts, deals, channels,
  // calendar, people, time, plant or settings.
  // Notifications are the bell in the top bar for everybody, a contractor included, so the rail no longer lists the Inbox.
  test('offers a contractor account only the work', () => {
    const pg: any = page({ Identity: { PrincipalID: 'c1', DisplayName: 'Carol', Contractor: true }, SalesNav: true, Can: { super_admin: false } });
    expect(hrefs(pg).sort()).toEqual(['/files', '/projects', '/tasks', '/views']);
    for (const gone of ['/contacts', '/deals', '/crm/unassigned', '/channels', '/calendar', '/reports/daily', '/reports/service', '/time', '/time-off', '/assets', '/settings', '/import']) {
      expect(hrefs(pg), `${gone} is offered to a contractor`).not.toContain(gone);
    }
  });

  // Anybody else is offered exactly what they always were: the same rail, item for item.
  test('is unchanged for everybody else', () => {
    const ordinary: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true });
    const all = [...mine.items, ...groups.flatMap((g) => g.items), ...tail].filter((i) => !i.show || i.show(ordinary)).map((i) => i.href);
    expect(hrefs(ordinary)).toEqual(all);
    for (const kept of ['/contacts', '/deals', '/chat', '/calendar', '/files', '/schedule', '/settings']) {
      expect(hrefs(ordinary), `${kept} went missing for an ordinary account`).toContain(kept);
    }
    expect(hrefs(ordinary), 'Admin is offered to a non-admin').not.toContain('/admin');
  });

  // The plant is EmberOps' work, on every install: no plant entry, no work orders, no scan, no service history.
  test('leaves the plant to EmberOps', () => {
    for (const pg of [page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true, KBURL: 'https://ops.example' }),
      page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true })] as any[]) {
      for (const gone of ['/assets', '/maintenance', '/plant', '/parts', '/canvas', '/work-orders', '/reports/service', '/scan']) {
        expect(hrefs(pg), `${gone} is still offered`).not.toContain(gone);
      }
      for (const kept of ['/tasks', '/files', '/projects', '/views', '/calendar', '/chat', '/contacts', '/settings']) {
        expect(hrefs(pg), `${kept} went missing`).toContain(kept);
      }
    }
    expect(groups.map((g) => g.key)).not.toContain('g-plant');
  });
});

describe('the reshaped rail (Patrick 2026-12-20)', () => {
  const ordinary: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true, Can: { finance: true, time_all: true }, ApprovalsWaiting: 2 });
  const admin: any = page({ Identity: { PrincipalID: 'a1', DisplayName: 'Ada' }, SalesNav: true, IsAdmin: true, Can: { super_admin: true }, ApprovalsWaiting: 2 });

  test('puts Calendar directly under Dashboard', () => {
    const top = visibleItems(mine.items, ordinary).map((i) => i.label);
    expect(top.slice(0, 3)).toEqual(['Dashboard', 'Calendar', 'Chat']);
  });

  test('has no entry of its own for what moved: documents, sheets, slides, import, rooms, meetings, wiki, mail, my time', () => {
    const all = [...mine.items, ...groups.flatMap((g) => g.items), ...tail].filter((i) => !i.show || i.show({ ...ordinary, KBURL: 'https://ops.example' })).map((i) => i.href);
    for (const gone of ['/documents', '/sheets', '/slides', '/import', '/rooms', '/meetings', '/wiki', '/mail', '/time', '/time-off', '/spaces', '/templates', '/tags', '/github', '/workload', '/reports/time', '/time/approvals']) {
      expect(all, `${gone} is still a rail entry`).not.toContain(gone);
    }
    expect(all).toContain('/files');
    expect(all).not.toContain('/admin');
  });

  test('the wiki is the EmberOps knowledge base where there is an EmberOps, and Hearth keeps its own wiki where there is not', () => {
    const withOps: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, KBURL: 'https://ops.example' });
    const without: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' } });
    expect(hrefs(withOps)).toContain('/kb');
    expect(hrefs(withOps)).not.toContain('/wiki');
    expect(hrefs(without)).toContain('/wiki');
    expect(hrefs(without)).not.toContain('/kb');
  });

  test('the Knowledge base entry opens EmberOps and sits directly above University (Patrick 2026-12-21)', () => {
    const withOps: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true, KBURL: 'https://ops.example', UniversityOn: true });
    const top = visibleItems(mine.items, withOps);
    const labels = top.map((i) => i.label);
    expect(labels[labels.indexOf('University') - 1]).toBe('Knowledge base');
    expect(top.find((i) => i.label === 'Knowledge base')?.external?.(withOps)).toBe('https://ops.example/api/method/emberops_vord.sso.start?redirect_to=%2Fknowledge-base');
    expect(visibleItems(tail, withOps).map((i) => i.label)).not.toContain('Knowledge base');
    expect(groups.flatMap((g) => g.items).map((i) => i.label)).not.toContain('Knowledge base');
    expect(visibleItems(mine.items, page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, UniversityOn: true }) as any).map((i) => i.label)).not.toContain('Knowledge base');
  });

  test('Assistant, Notes and Outbox are off the rail: the top bar and Settings hold them (Patrick 2026-12-21)', () => {
    const withOps: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true, KBURL: 'https://ops.example', UniversityOn: true, ToolsOn: true });
    for (const gone of ['/assistant', '/notes', '/outbox']) expect(hrefs(withOps), `${gone} is still a rail entry`).not.toContain(gone);
    // the Outbox keeps its count: it rides on Settings
    const settings = tail.find((i) => i.label === 'Settings')!;
    expect(settings.badge?.({ ...withOps, Undecided: 3 })).toBe(3);
    expect(settings.on!('/outbox')).toBe(true);
  });


  test('Admin holds every page that left, behind the gate it had', () => {
    const at = (pg: any) => adminItems.filter((i) => !i.show || i.show(pg)).map((i) => i.href);
    expect(at(ordinary)).toEqual(['/reports/daily', '/reports/time', '/crm/reports', '/time/approvals', '/workload', '/templates', '/tags', '/crm/properties', '/github', '/import']);
    const plain: any = page({ Identity: { PrincipalID: 'p2', DisplayName: 'Sam' }, SalesNav: false });
    expect(at(plain)).toEqual(['/reports/daily', '/templates', '/tags', '/github', '/import']);
  });
});

describe('Admin is for admins only (Patrick 2026-12-21)', () => {
  const who = (extra: any) => page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, ...extra }) as any;
  const staff = who({ Can: {} });
  const salesManager = who({ SalesNav: true, Can: { people: true } });
  const owner = who({ IsAdmin: true, Can: {} });
  const superAdmin = who({ Can: { super_admin: true } });

  test('the rail offers the Admin entry to the owner and a super admin and to nobody else', () => {
    expect(hrefs(staff)).not.toContain('/admin');
    expect(hrefs(salesManager)).not.toContain('/admin');
    expect(hrefs(owner)).toContain('/admin');
    expect(hrefs(superAdmin)).toContain('/admin');
    expect(isAdmin(staff)).toBe(false);
  });

  test('a person with an approval waiting, a finance grant or time_all still has the pages, outside Admin', () => {
    const approver = who({ ApprovalsWaiting: 3, Can: {} });
    expect(visibleItems(mine.items, approver).find((i) => i.label === 'Schedule & Time')?.badge?.(approver)).toBe(3);
    expect(hrefs(who({ Can: {} }))).toContain('/reports/daily');
    expect(hrefs(who({ SalesNav: true, Can: {} }))).toEqual(expect.arrayContaining(['/crm/reports', '/crm/properties', '/reports/daily']));
  });
});

describe('Projects lives under Engineering (Patrick 2026-12-21)', () => {
  const org = [{ ID: 'e1', Name: 'Engineering' }, { ID: 's1', Name: 'Sales' }] as any;
  const base = { Identity: { PrincipalID: 'p1', DisplayName: 'Pat' } };
  test('leaves Work when Engineering is in the Departments list', () => {
    expect(hrefs(page({ ...base, Org: org }) as any)).not.toContain('/projects');
    expect(projectsUnderEngineering(page({ ...base, Org: org }) as any)).toBe(true);
  });
  test('stays in Work for somebody with no Engineering department, and for a contractor account', () => {
    expect(hrefs(page({ ...base, Org: [{ ID: 's1', Name: 'Sales' }] }) as any)).toContain('/projects');
    expect(hrefs(page({ ...base }) as any)).toContain('/projects');
    expect(hrefs(page({ Identity: { ...base.Identity, Contractor: true }, Org: org }) as any)).toContain('/projects');
  });
});

describe('Spaces & folders are gone from the rail (Patrick 2026-12-20)', () => {
  test('no entry, and Admin offers Departments to whoever manages one', () => {
    const mgr: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, CanManageSpaces: true });
    const none: any = page({ Identity: { PrincipalID: 'p2', DisplayName: 'Al' }, CanManageSpaces: false });
    expect(hrefs(mgr)).not.toContain('/spaces');
    expect([...mine.items, ...groups.flatMap((g) => g.items), ...tail].map((i) => i.label)).not.toContain('Spaces & folders');
    expect(adminItems.find((i) => i.href === '/admin/departments')?.show?.(mgr)).toBe(true);
    expect(adminItems.find((i) => i.href === '/admin/departments')?.show?.(none)).toBe(false);
  });
});

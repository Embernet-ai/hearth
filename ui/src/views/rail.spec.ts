import { describe, expect, test } from 'vitest';
import { groups, mine, tail, visibleItems } from '../lib/rail';
import { page } from './testing/draw';

const hrefs = (pg: any) => [...mine.items, ...groups.flatMap((g) => g.items), ...tail].filter((i) => visibleItems([i], pg).length).map((i) => i.href);

describe('the rail', () => {
  // A contractor account is offered the work in its folder and nothing about the company: no contacts, deals, channels,
  // calendar, people, time, plant or settings.
  test('offers a contractor account only the work', () => {
    const pg: any = page({ Identity: { PrincipalID: 'c1', DisplayName: 'Carol', Contractor: true }, SalesNav: true, Can: { super_admin: false } });
    expect(hrefs(pg).sort()).toEqual(['/documents', '/inbox', '/projects', '/spaces', '/tasks', '/views', '/work-orders']);
    for (const gone of ['/contacts', '/deals', '/crm/unassigned', '/channels', '/calendar', '/reports/daily', '/reports/service', '/time', '/time-off', '/assets', '/settings', '/import']) {
      expect(hrefs(pg), `${gone} is offered to a contractor`).not.toContain(gone);
    }
  });

  // Anybody else is offered exactly what they always were: the same rail, item for item.
  test('is unchanged for everybody else', () => {
    const ordinary: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true });
    const all = [...mine.items, ...groups.flatMap((g) => g.items), ...tail].filter((i) => !i.show || i.show(ordinary)).map((i) => i.href);
    expect(hrefs(ordinary)).toEqual(all);
    for (const kept of ['/contacts', '/deals', '/channels', '/calendar', '/reports/daily', '/time', '/assets', '/settings', '/import', '/documents']) {
      expect(hrefs(ordinary), `${kept} went missing for an ordinary account`).toContain(kept);
    }
  });

  // The plant is EmberOps' work: an install that has EmberOps does not offer it, and everything else stays.
  test('leaves the plant to EmberOps where EmberOps is', () => {
    const withOps: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true, KBURL: 'https://ops.example' });
    for (const gone of ['/assets', '/maintenance', '/plant', '/parts', '/canvas', '/work-orders', '/reports/service']) {
      expect(hrefs(withOps), `${gone} is still offered beside EmberOps`).not.toContain(gone);
    }
    for (const kept of ['/tasks', '/documents', '/projects', '/spaces', '/views', '/templates', '/time', '/time-off', '/reports/daily', '/calendar', '/rooms', '/wiki', '/channels', '/contacts', '/settings']) {
      expect(hrefs(withOps), `${kept} went missing`).toContain(kept);
    }
    const alone: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' }, SalesNav: true });
    for (const kept of ['/assets', '/maintenance', '/plant', '/parts', '/canvas', '/work-orders', '/reports/service']) {
      expect(hrefs(alone), `${kept} went missing on an install with no EmberOps`).toContain(kept);
    }
  });
});

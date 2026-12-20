import type { OrgNode, Page } from './types';
import { adminItems, groups, visibleItems, isOn } from './rail';

// One place to work the CRM from. The sales tools sit in the rail's CRM group; this is the same list, drawn across the top of every
// CRM page and of the Sales department's own pages, so a salesperson who opens the Sales department finds the CRM tools there instead
// of a pile of imported task lists, and one who is deep in a deal can move to another tool without opening the menu. It reads the
// rail's own items and gates, so the two can never disagree.

const crmGroup = () => groups.find((g) => g.key === 'g-crm')!;

/** The Sales department: the top-level department named Sales, the one the sales team works out of. */
export function salesDepartment(org: OrgNode[] | null | undefined): OrgNode | undefined {
  return (org ?? []).find((n) => n.Name.trim().toLowerCase() === 'sales');
}

const holds = (n: OrgNode): boolean => !!n.Selected || (n.Children ?? []).some(holds);

const crmPath = (p: string) => p.startsWith('/contacts') || p.startsWith('/companies') || p.startsWith('/deals') || p.startsWith('/crm/');

/** Whether this page gets the bar: a CRM page, or a page inside the Sales department for somebody who works sales. */
export function crmBarOn(pg: Page): boolean {
  if (pg.Identity?.Contractor) return false;
  if (crmPath(pg.Path)) return true;
  if (!pg.SalesNav || pg.Path !== '/documents') return false;
  const dept = salesDepartment(pg.Org);
  return !!dept && holds(dept);
}

/** The tools this reader is offered, in the rail's order, with the one this page belongs to marked. */
export function crmBarItems(pg: Page): { label: string; href: string; on: boolean }[] {
  // Sales reports and Custom fields moved to Admin in the rail; they stay in the CRM tools bar, where the CRM pages are worked from.
  const byHref = new Map([...crmGroup().items, ...adminItems].map((i) => [i.href, i]));
  const order = ['/contacts', '/companies', '/deals', '/crm/followups', '/crm/forecast', '/crm/reports', '/crm/unassigned', '/crm/duplicates', '/crm/properties'];
  const items = order.map((h) => byHref.get(h)!).filter(Boolean);
  return visibleItems(items, pg).map((i) => ({ label: i.label, href: i.href, on: isOn(i, pg.Path) }));
}

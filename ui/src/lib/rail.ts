import type { OrgNode, Page } from './types';

// The navigation, item for item and gate for gate what internal/web/templates/layout.html draws.
// Nothing is added and nothing is dropped: a person sees in the rebuilt rail exactly the
// destinations the rail has always shown them, because both read the same capabilities from the
// same page value.

export interface RailItem {
  label: string;
  href: string;
  /** Pages under this path keep the item lit. Defaults to the href itself. */
  on?: (p: string) => boolean;
  show?: (pg: Page) => boolean;
  /** An address outside Hearth (the EmberOps knowledge base); the item links there instead of its href. */
  external?: (pg: Page) => string;
  badge?: (pg: Page) => number | undefined;
}

export interface RailGroup {
  key: string;
  heading: string;
  dot: 'work' | 'plan' | 'talk' | 'know';
  items: RailItem[];
}

const eq = (...paths: string[]) => (p: string) => paths.includes(p);
const pre = (prefix: string) => (p: string) => p.startsWith(prefix);
// authz.Held.Has: super admin implies everything.
const can = (cap: string) => (pg: Page) => !!(pg.Can?.super_admin || pg.Can?.[cap]);
// The owner or a super admin: the server's own check (auth.Service.IsAdmin), carried on the page as IsAdmin.
export const isAdmin = (pg: Page) => !!(pg.IsAdmin || pg.Can?.super_admin);

/** The Engineering department, the one Projects belongs to (Patrick 2026-12-21): the top-level department named Engineering. */
export function engineeringDepartment(org: OrgNode[] | null | undefined): OrgNode | undefined {
  return (org ?? []).find((n) => n.Name.trim().toLowerCase() === 'engineering');
}

/**
 * Whether Projects is drawn under Engineering in the Departments list. Where the reader has no Engineering department in the list (or is a
 * contractor account, which gets no departments), Projects stays in Work so nobody who reaches it today loses it.
 */
export const projectsUnderEngineering = (pg: Page) => !pg.Identity?.Contractor && !!engineeringDepartment(pg.Org);

export const mine: RailGroup = {
  key: 'mine',
  heading: 'Mine',
  dot: 'work',
  items: [
    { label: 'Dashboard', href: '/' },
    // Calendar sits directly under Dashboard (Patrick 2026-12-20).
    { label: 'Calendar', href: '/calendar' },
    // Chat holds the rooms people talk in, Meetings (start, join, schedule) and Room booking: /chat/meetings and /chat/booking.
    { label: 'Chat', href: '/chat', badge: (pg) => pg.ChatUnread, on: (p) => p.startsWith('/chat') || p.startsWith('/channels') || p.startsWith('/meetings') },
    { label: 'Tools', href: '/tools', show: (pg) => !!pg.ToolsOn },
    // Schedule & Time holds My time (/time) and Time off (/time-off) as its own tabs.
    { label: 'Schedule & Time', href: '/schedule', badge: (pg) => (pg.SchedulePending ?? 0) + (pg.ApprovalsWaiting ?? 0) || undefined, on: (p) => p.startsWith('/schedule') || p === '/time' || p === '/time-off' || p === '/time/approvals' || p === '/reports/time' || p === '/workload' },
    { label: 'Assistant', href: '/assistant' },
    // Quick notes and checklists of your own, as Keep has them.
    { label: 'Notes', href: '/notes', on: pre('/notes') },
    { label: 'University', href: '/university', show: (pg) => !!pg.UniversityOn, on: pre('/university') },
    // Not mail: what was done away from a signal and what waits for a decision. It was listed under Mail, so it keeps its count here.
    { label: 'Outbox', href: '/outbox', badge: (pg) => pg.Undecided, on: eq('/outbox') },
  ],
};

export const groups: RailGroup[] = [
  {
    key: 'g-crm',
    heading: 'CRM',
    dot: 'talk',
    items: [
      { label: 'Contacts', href: '/contacts', on: pre('/contacts') },
      { label: 'Companies', href: '/companies', on: pre('/companies') },
      { label: 'Deals', href: '/deals', on: pre('/deals'), show: (pg) => !!pg.SalesNav },
      { label: 'Follow-ups', href: '/crm/followups', show: (pg) => !!pg.SalesNav },
      { label: 'Forecast', href: '/crm/forecast', show: (pg) => !!pg.SalesNav },
      // Sales reports used to sit in Admin; whoever works the CRM finds it here (Patrick 2026-12-21).
      { label: 'Sales reports', href: '/crm/reports', show: (pg) => !!pg.SalesNav },
      { label: 'Unassigned', href: '/crm/unassigned', show: (pg) => !!pg.SalesNav },
      { label: 'Duplicates', href: '/crm/duplicates', show: (pg) => !!pg.SalesNav },
      // Custom fields used to sit in Admin; whoever works the CRM finds it here (Patrick 2026-12-21).
      { label: 'Custom fields', href: '/crm/properties', show: (pg) => !!pg.SalesNav },
    ],
  },
  {
    key: 'g-work',
    heading: 'Work',
    dot: 'know',
    items: [
      { label: 'Tasks', href: '/tasks' },
      // One Files list for Documents, Sheets and Slides, with the New / import launcher on it.
      { label: 'Files', href: '/files', on: (p) => p.startsWith('/files') || p.startsWith('/sheets') || p.startsWith('/slides') || p.startsWith('/write') },
      // Projects lives under Engineering in the Departments list (components/Rail.svelte); it stays here only for someone with no Engineering department to see it under.
      { label: 'Projects', href: '/projects', on: pre('/projects'), show: (pg) => !projectsUnderEngineering(pg) },
      { label: 'Views', href: '/views' },
      // The roll-up of the reports everybody files each day. It sat in Admin with no gate, so it is here for everybody (Patrick 2026-12-21).
      { label: 'Daily reports', href: '/reports/daily', on: eq('/reports/daily', '/reports/daily/new') },
      // Small team websites built from blocks, as Google Sites does. Moved out of Mine into Work (Patrick 2026-12-21).
      { label: 'Sites', href: '/sites', on: pre('/sites') },
      // The wiki and the knowledge base are one thing, and it lives in EmberOps. An install with no EmberOps keeps its own wiki here.
      // Hearth's own wiki, only where there is no EmberOps. With EmberOps, the Knowledge base entry sits above Settings (tail).
      { label: 'Wiki', href: '/wiki', on: pre('/wiki'), show: (pg) => !pg.KBURL },
    ],
  },
  {
    key: 'g-apps',
    heading: 'Marketing',
    dot: 'talk',
    items: [
      { label: 'Marketing', href: '/marketing' },
      { label: 'Forms', href: '/forms' },
      { label: 'Social', href: '/social' },
    ],
  },
];

const settingsPaths = ['/settings', '/account', '/people', '/teams', '/rules', '/agents', '/settings/mail', '/integrations',
  '/audit', '/ops/jobs', '/settings/retention', '/settings/ediscovery', '/settings/matters', '/settings/usage', '/settings/devices', '/settings/assistant', '/settings/mailserver', '/settings/booking', '/time/imported', '/settings/tutorial', '/departments/request', '/archive', '/tags', '/github', '/import'];

/**
 * Admin: the management pages that used to sit in Work, CRM, Marketing and the foot of the rail. Every item keeps the gate it had.
 * The entry and the page are for admins only (isAdmin). What a non-admin uses from this list has a home of its own: Daily reports in
 * Work, Sales reports and Custom fields in CRM, timesheet approvals, the time report and workload in Schedule & Time (schedule/lib.ts
 * extraTabs), Templates on Files, Tags, GitHub and the ClickUp import in Settings.
 * The Admin page (/admin) draws this same list, so the rail and the page cannot disagree.
 */
export interface AdminItem extends RailItem {
  group: string;
  about: string;
  /** Where the entry lived before the rail was reshaped. */
  was: string;
}

export const adminItems: AdminItem[] = [
  { group: 'Reports', label: 'Daily reports', href: '/reports/daily', on: eq('/reports/daily', '/reports/daily/new'), about: 'The reports people file each working day.', was: 'Work > Daily reports' },
  { group: 'Reports', label: 'Time report', href: '/reports/time', show: can('finance'), about: 'Hours by person, job and day, with export.', was: 'Work > Time report' },
  { group: 'Reports', label: 'Sales reports', href: '/crm/reports', show: (pg) => !!pg.SalesNav, about: 'Pipeline, wins and activity.', was: 'CRM > Sales reports' },
  { group: 'Approvals and load', label: 'Approvals', href: '/time/approvals', show: (pg) => !!pg.ApprovalsWaiting || pg.Path === '/time/approvals', badge: (pg) => pg.ApprovalsWaiting, about: 'Timesheets waiting for a decision.', was: 'Work > Approvals' },
  { group: 'Approvals and load', label: 'Workload', href: '/workload', show: can('time_all'), about: 'Who has how much on their plate.', was: 'Work > Workload' },
  { group: 'Setup', label: 'Departments', href: '/admin/departments', show: (pg) => !!pg.CanManageSpaces, about: 'Make, rename, move and archive departments and their folders, and say who belongs to each.', was: 'Work > Spaces & folders' },
  { group: 'Setup', label: 'Templates', href: '/templates', about: 'Starting points for documents and tasks.', was: 'Work > Templates' },
  { group: 'Setup', label: 'Data loss rules', href: '/admin/dlp', show: (pg) => !!pg.Can?.super_admin || !!pg.IsAdmin, about: 'What a document may not carry out of the company.', was: 'new' },
  { group: 'Setup', label: 'Tags', href: '/tags', about: 'The labels items carry.', was: 'Work > Tags' },
  { group: 'Setup', label: 'Custom fields', href: '/crm/properties', show: (pg) => !!pg.SalesNav, about: 'Extra fields on contacts, companies and deals.', was: 'CRM > Custom fields' },
  { group: 'Setup', label: 'GitHub', href: '/github', about: 'Repositories and pull requests linked to work.', was: 'Work > GitHub' },
  { group: 'Setup', label: 'Import from ClickUp', href: '/import', about: 'Bring ClickUp tasks in as tasks or work orders.', was: 'the foot of the rail > Import' },
];

export const tail: RailItem[] = [
  { label: 'Admin', href: '/admin', on: (p) => p === '/admin' || adminItems.some((i) => isOn(i, p)), badge: (pg) => pg.ApprovalsWaiting, show: isAdmin },
  // The wiki and the knowledge base are one thing and it lives in EmberOps: this opens it, directly above Settings (Patrick 2026-12-20).
  { label: 'Knowledge base', href: '/kb', external: (pg) => (pg.KBURL ? pg.KBURL + '/desk/help-article' : ''), show: (pg) => !!pg.KBURL },
  { label: 'Settings', href: '/settings', on: (p) => settingsPaths.includes(p) },
];

export function isOn(item: RailItem, path: string): boolean {
  return item.on ? item.on(path) : path === item.href;
}

/**
 * What a contractor account's rail offers: the work in the folder it was given, and nothing about the company. The server
 * refuses every other address to such an account (internal/web/contractorgate.go), so this is only the rail not offering
 * what would answer "no such page".
 */
export const contractorHrefs = new Set(['/inbox', '/tasks', '/files', '/documents', '/write', '/sheets', '/slides', '/projects', '/views']);

/** The items of a group this page's reader is offered: a contractor account only the work, everybody else by their capabilities. */
export function visibleItems(items: RailItem[], pg: Page): RailItem[] {
  const contractor = !!pg.Identity?.Contractor;
  return items.filter((i) => (!contractor || contractorHrefs.has(i.href)) && (!i.show || i.show(pg)));
}

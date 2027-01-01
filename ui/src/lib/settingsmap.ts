// Where each page that Settings links to sits, so a page opened from Settings can say "Settings > Work tools > Tags" and go back to the tab it came
// from. The tabs and the links are the ones in views/pages/settings.svelte; settingsmap.spec.ts reads that file and fails when the two differ.

export const TAB_LABELS: Record<string, string> = {
  account: 'Account', connections: 'Connections', notifications: 'Notifications', timezone: 'Time zone', outbox: 'Outbox', phone: 'Phone app', blocklist: 'Block list',
  booking: 'Booking and devices', worktools: 'Work tools', archive: 'Archive', ai: 'Connect your AI', tutorial: 'Tutorial',
  people: 'People', automation: 'Automation', oversight: 'Oversight', compliance: 'Compliance and usage', billing: 'Billing',
};

export interface Entry {
  path: string;
  title: string;
  /** The tabs that link here, the first being the one a direct visit goes back to. */
  tabs: string[];
  /** Other addresses the same page answers on (a link that the server redirects). */
  alias?: string[];
}

export const ENTRIES: Entry[] = [
  { path: '/account', title: 'Password and sign-in', tabs: ['account'] },
  { path: '/departments/request', title: 'My departments', tabs: ['account'] },
  { path: '/settings/connectors', title: 'Microsoft 365 and Google Workspace', tabs: ['connections', 'automation'] },
  { path: '/mailbox', title: 'Mailbox', tabs: ['connections'] },
  { path: '/cloud', title: 'Cloud files', tabs: ['connections'] },
  { path: '/inbox', title: 'Email, digest and quiet hours', tabs: ['notifications', 'timezone'] },
  { path: '/outbox', title: 'Not sent yet, and waiting on you', tabs: ['outbox'] },
  { path: '/connect', title: 'Hearth server address', tabs: ['phone'] },
  { path: '/settings/blocklist', title: 'People and companies nobody contacts', tabs: ['blocklist'] },
  { path: '/settings/booking', title: 'Booking pages', tabs: ['booking'] },
  { path: '/settings/devices', title: 'Devices', tabs: ['booking'] },
  { path: '/tags', title: 'Tags', tabs: ['worktools'] },
  { path: '/github', title: 'GitHub', tabs: ['worktools'] },
  { path: '/import', title: 'Import from ClickUp', tabs: ['worktools'] },
  { path: '/admin/departments', title: 'Departments', tabs: ['worktools'] },
  { path: '/archive', title: 'Archived work and records', tabs: ['archive'] },
  { path: '/settings/ai', title: "Hearth's Assistant, Claude, ChatGPT and Grok", tabs: ['ai'] },
  { path: '/settings/tutorial', title: 'Learn Hearth in your own practice company', tabs: ['tutorial'] },
  { path: '/people', title: 'People', tabs: ['people'] },
  { path: '/teams', title: 'Teams', tabs: ['people'] },
  { path: '/rules', title: 'Rules', tabs: ['automation'] },
  { path: '/agents', title: 'Agents', tabs: ['automation'] },
  { path: '/settings/mail', title: 'Email', tabs: ['automation'] },
  { path: '/integrations', title: 'API', tabs: ['automation'] },
  { path: '/audit', title: 'Audit', tabs: ['oversight'] },
  { path: '/ops/jobs', title: 'Ops', tabs: ['oversight'] },
  { path: '/settings/mailserver', title: 'Mail server', tabs: ['compliance'] },
  { path: '/settings/assistant', title: 'Assistant model', tabs: ['compliance'] },
  { path: '/settings/retention', title: 'Retention and legal hold', tabs: ['compliance'] },
  { path: '/settings/ediscovery', title: 'eDiscovery', tabs: ['compliance'] },
  { path: '/settings/matters', title: 'Matters', tabs: ['compliance'] },
  { path: '/settings/usage', title: 'Usage report', tabs: ['compliance'] },
  { path: '/rooms', title: 'Rooms', tabs: ['compliance'], alias: ['/chat/booking'] },
  { path: '/reports/time', title: 'Time report', tabs: ['billing'] },
  { path: '/time/imported', title: 'Imported hours', tabs: ['billing'] },
];

const bare = (p: string) => (p.length > 1 ? p.replace(/\/+$/, '') : p);

/** The entry a path is: the page itself, or a page inside it (/settings/matters/42). */
export function entryFor(path: string): Entry | undefined {
  const p = bare(path.split(/[?#]/)[0]);
  let best: Entry | undefined;
  for (const e of ENTRIES) for (const a of [e.path, ...(e.alias ?? [])]) {
    if ((p === a || p.startsWith(a + '/')) && (!best || a.length > bare(best.path).length)) best = e;
  }
  return best;
}

export interface From { path: string; tab: string }
export interface Trail {
  tab: string;
  /** Where Back goes: the Settings tab the person came from. */
  back: string;
  items: { label: string; href?: string }[];
}

/**
 * The trail for a path, or null when the page is not one Settings opens. Pages under /settings/ are Settings pages whoever sends the person there.
 * The rest (Tags, People, Inbox) are everyday pages too, so they carry the trail only when the person came by a Settings link (from).
 */
export function trailFor(path: string, from: From | null, title: string): Trail | null {
  const e = entryFor(path);
  if (!e) return null;
  const inSettings = bare(path.split(/[?#]/)[0]).startsWith('/settings/');
  const came = !!from && entryFor(from.path) === e;
  if (!inSettings && !came) return null;
  const tab = came && e.tabs.includes(from!.tab) ? from!.tab : e.tabs[0];
  const back = '/settings?tab=' + tab;
  const items: Trail['items'] = [{ label: 'Settings', href: '/settings' }, { label: TAB_LABELS[tab], href: back }];
  const deeper = bare(path.split(/[?#]/)[0]) !== e.path && !(e.alias ?? []).includes(bare(path.split(/[?#]/)[0]));
  if (deeper) items.push({ label: e.title, href: e.path }, { label: title || '' });
  else items.push({ label: e.title });
  return { tab, back, items };
}

const KEY = 'hearth.settings.from';
export function readFrom(): From | null {
  try {
    const v = JSON.parse(sessionStorage.getItem(KEY) || 'null');
    return v && typeof v.path === 'string' && typeof v.tab === 'string' ? v : null;
  } catch { return null; }
}
export function writeFrom(f: From | null): void {
  try { if (f) sessionStorage.setItem(KEY, JSON.stringify(f)); else sessionStorage.removeItem(KEY); } catch { /* no storage: the trail shows for /settings/ pages only */ }
}

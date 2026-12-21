// Meetings, group addresses, templates and shared calendars at phone and desktop width: draws each new view with the real shell and
// stylesheets, fails on sideways scrolling, and saves the screens.
// usage: npm run build && npm run build:ssr && node layout/comms.mjs [--shots DIR]
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { chromium } from 'playwright';

const root = path.resolve(import.meta.dirname, '..');
const args = process.argv.slice(2);
const shots = args.includes('--shots') ? args[args.indexOf('--shots') + 1] : null;
const css = [fs.readFileSync(path.join(root, '..', 'internal/web/static/hearth.css'), 'utf8')];
for (const f of fs.readdirSync(path.join(root, 'dist/_astro')).filter((f) => f.endsWith('.css')).sort()) css.push(fs.readFileSync(path.join(root, 'dist/_astro', f), 'utf8'));
const style = css.join('\n').replace(/url\(\/_astro\/[^)]*\)/g, 'url()');
const base = { Title: '', Path: '/', Version: '2.56.22', Message: '', Today: '2026-12-19', Identity: { PrincipalID: 'me', OrgID: 'o', DisplayName: 'Pat Ryan', Subjects: [], MustChangePassword: false }, Build: { Revision: '8e5aa24c1f0b', Profile: 'release' }, Can: {}, IsAdmin: true, SalesNav: true, MeetingsOn: true };
const mx = { Admin: true, Configured: true, Connected: true, Address: 'pat@fireballz.ai', Domain: 'fireballz.ai', ListsOn: true, Folder: 'Inbox' };
const day = (d, entries) => ({ Date: `2026-12-${String(d).padStart(2, '0')}T00:00:00Z`, InMonth: true, Today: d === 19, Entries: entries });
const week = (n, f) => Array.from({ length: 7 }, (_, i) => day(n + i, f(n + i)));
const ev = (id, title, extra = {}) => ({ ID: id, Kind: 'event', Title: title, Place: 'Plant 2 conference room', StartsAt: '2026-12-19T15:00:00Z', EndsAt: '2026-12-19T16:00:00Z', ...extra });
const pages = {
  'meetings': ['meetings', '/meetings', { Meet: { On: true, DialIn: '+1 216 555 0142', Me: 'me', Open: [{ ID: 'm1', Title: 'Plant stand-up', StartedByName: 'Dana Ortiz', StartedAt: '2026-12-19T14:30:00Z', Recording: true }, { ID: 'm2', Title: 'Quote review', StartedByName: 'Pat Ryan', StartedAt: '2026-12-19T14:50:00Z' }], Recent: [{ ID: 'm0', Title: 'Weekly sales', StartedByName: 'Eric', StartedAt: '2026-12-18T15:00:00Z', RecordingFile: 'hearth/fireball/hearth-4f2a.mp4' }] } }],
  'meetings-off': ['meetings', '/meetings', { MeetingsOn: false, Meet: { On: false } }],
  'meeting-room': ['meeting', '/meetings/m2', { Title: 'Quote review', Meet: { On: true, Me: 'me', DialIn: '+1 216 555 0142', Join: { ID: 'm2', URL: 'wss://meet.invalid', Token: 'x', Room: 'r', Title: 'Quote review', Host: true, DialIn: '+1 216 555 0142', Pin: '482913', Recording: true }, Seed: [{ id: 'a', name: 'Pat Ryan', me: true, camOn: false, micOn: true, speaking: true, screen: false }, { id: 'b', name: 'Dana Ortiz', me: false, camOn: false, micOn: false, speaking: false, screen: false }, { id: 'c', name: 'Lee Chen', me: false, camOn: false, micOn: true, speaking: false, screen: false }, { id: 'd', name: 'Eric Voss', me: false, camOn: false, micOn: true, speaking: false, screen: false }] } }],
  'meeting-room-people': ['meeting', '/meetings/m2', { Title: 'Quote review', Meet: { On: true, Me: 'me', Join: { ID: 'm2', URL: 'wss://meet.invalid', Token: 'x', Room: 'r', Title: 'Quote review', Host: false, DialIn: '', Pin: '', Recording: false }, Seed: [{ id: 'a', name: 'Pat Ryan', me: true, camOn: false, micOn: true, speaking: false, screen: false }, { id: 'b', name: 'Dana Ortiz', me: false, camOn: false, micOn: false, speaking: true, screen: false }] } }],
  'meetings-empty': ['meetings', '/meetings', { Meet: { On: true, DialIn: '', Open: null, Recent: null } }],
  'group-addresses': ['maillists', '/mail/lists', { MX: { ...mx, Lists: [{ ID: 'l1', Address: 'sales@fireballz.ai', Name: 'Sales', Source: 'team:t1', Members: ['a@fireballz.ai', 'b@fireballz.ai', 'c@fireballz.ai'] }, { ID: 'l2', Address: 'press@fireballz.ai', Name: 'Press', Source: 'audience:press-list', Members: ['x@press.example'] }, { ID: 'l3', Address: 'old@fireballz.ai', Name: 'Old', Source: 'emails', Members: ['a@fireballz.ai'], Archived: true }], Teams: [{ ID: 't1', Name: 'Sales' }], Audiences: [{ Key: 'press-list', Name: 'Press list', Members: 12 }], Mailboxes: [{ PrincipalID: 'p1', Name: 'Pat Ryan', Address: 'pat@fireballz.ai' }], Aliases: ['billing@fireballz.ai'] } }],
  'templates-merge': ['mailtemplates', '/mail/templates', { MX: { ...mx, Templates: [{ ID: 't1', Name: 'Intro to a new lead', Subject: 'Hello {{first_name}}', Body: 'Dear {{name}},\n\nThanks for talking with us.', Shared: true }, { ID: 't2', Name: 'Follow up', Subject: 'Following up', Body: 'x', Mine: true }], Audiences: [{ Key: 'press-list', Name: 'Press list', Members: 12 }] } }],
  'write-template-picker': ['webmail', '/mail/write', { MX: { ...mx, Compose: true, TemplateID: 't1', Subject: 'Hello {{first_name}}', Body: 'Dear {{name}},', Templates: [{ ID: 't1', Name: 'Intro to a new lead' }, { ID: 't2', Name: 'Follow up' }] } }],
  'merge-sent': ['mailtemplates', '/mail/merge', { MX: { ...mx, Notice: 'Sent 2.', Merged: { Sent: 2, Failed: [] }, Templates: [{ ID: 't1', Name: 'Intro to a new lead', Subject: 'x', Body: 'y', Shared: true }], Audiences: [] } }],
  'shared-calendar': ['calendar', '/calendar', { Month: '2026-12-01T00:00:00Z', PrevMonth: '2026-11', NextMonth: '2027-01', Cal: { View: 'month', Date: '2026-12-21', Heading: 'December 2026', Prev: '/calendar?v=month&date=2026-11-01', Next: '/calendar?v=month&date=2027-01-01', Today: '/calendar?v=month&date=2026-12-21', Month: 12, Year: 2026, Years: [2025, 2026, 2027], Views: { month: '/calendar?v=month', week: '/calendar?v=week', day: '/calendar?v=day' }, Cols: [], Mini: [[{ Date: '2026-12-20T00:00:00Z', Href: '/calendar?date=2026-12-20', InMonth: true }]], MiniHeading: 'December 2026', MiniPrev: '/calendar', MiniNext: '/calendar', Agenda: [], Lists: [{ Title: 'My calendars', Items: [{ Key: 'me', Name: 'My calendar', Color: '#1a73e8', On: true }] }, { Title: 'My team', Items: [{ Key: 'o1', Name: 'Dana Ortiz', Group: 'Red Team', Color: '#8e24aa', On: true }] }, { Title: 'Holidays', Items: [{ Key: 'hol:us', Name: 'US federal holidays', Color: '#0b8043', On: false }] }], Colors: { me: '#1a73e8' }, Guests: [{ ID: 'p9', Name: 'Eric' }], Me: 'me', Here: '/calendar' }, Departments: [], Meet: { On: true }, Days: [week(13, (d) => (d === 16 ? [ev('e1', 'Quote review'), ev('e4', 'Press call', { Place: '' })] : d === 18 ? [ev('e5', 'Safety walk')] : [])), week(20, (d) => (d === 22 ? [ev('e2', "Dana: dentist", { Shared: true, Editable: true, OwnerName: 'Dana Ortiz' })] : d === 21 ? [ev('e3', 'Plant visit', { Shared: true, OwnerName: 'Lee Chen' })] : []))], Sharing: { With: ['o1', 'o2'], Others: [{ OwnerID: 'o1', OwnerName: 'Dana Ortiz', CanEdit: true }, { OwnerID: 'o2', OwnerName: 'Lee Chen', CanEdit: false }], Mine: [{ ID: 's1', Kind: 'team', GranteeName: 'Sales', CanEdit: false }, { ID: 's2', Kind: 'person', GranteeName: 'Eric', CanEdit: true }], People: [{ ID: 'p9', Name: 'Eric' }], Teams: [{ ID: 't1', Name: 'Sales' }] } }],
};
if (shots) fs.mkdirSync(shots, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined });
let bad = 0;
for (const [name, [template, pathName, data]] of Object.entries(pages)) {
  const page = { ...base, Path: pathName, ...data };
  const r = spawnSync('node', [path.join(root, 'dist-ssr/render.mjs')], { input: JSON.stringify({ template, page, assets: { css: [], scripts: [] } }), maxBuffer: 1 << 28 });
  if (r.status !== 0) throw new Error(name + ': render failed: ' + r.stderr.toString().slice(0, 300));
  const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>${style}</style></head><body>${r.stdout}</body></html>`;
  for (const [label, w, h] of [['desktop', 1440, 900], ['phone', 390, 844]]) {
    const ctx = await browser.newContext({ viewport: { width: w, height: h }, colorScheme: 'light' });
    const p = await ctx.newPage();
    await p.setContent(html, { waitUntil: 'load' });
    const sw = await p.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    if (sw > 1) { bad++; console.log(`FAIL ${name} ${label}: the page scrolls sideways by ${sw}px`); }
    if (shots) await p.screenshot({ path: path.join(shots, `${name}-${label}.png`), fullPage: true });
    await ctx.close();
  }
}
await browser.close();
console.log(bad ? `${bad} problems` : 'every new view fits at 1440 and 390');
process.exit(bad ? 1 : 0);

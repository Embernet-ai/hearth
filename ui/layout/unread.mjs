// Browser proof of chat unread handling and in-conversation search against the built app, with the chat API answered from fixtures:
//   a "jump to first unread" bar, "mark all read" on each section, the next-unread shortcut, search inside one conversation, and the "?" sheet.
//   npx astro build && node layout/unread.mjs     (SHOTS=dir saves screenshots; CHROME=/path uses another browser; SHOTS_ONLY=1 skips the checks)
import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const root = path.resolve(import.meta.dirname, '..');
const DIST = path.join(root, 'dist');
const STATIC = path.join(root, '..', 'internal/web/static');
const MIME = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.png': 'image/png', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' };
const server = http.createServer((req, res) => {
  const u = new URL(req.url, 'http://x');
  let file = u.pathname.startsWith('/static/') ? path.join(STATIC, u.pathname.slice(8)) : path.join(DIST, u.pathname);
  if (!fs.existsSync(file) || fs.statSync(file).isDirectory()) file = path.join(DIST, 'index.html');
  res.writeHead(200, { 'content-type': MIME[path.extname(file)] ?? 'application/octet-stream' });
  fs.createReadStream(file).pipe(res);
});
await new Promise((r) => server.listen(0, r));
const base = `http://127.0.0.1:${server.address().port}`;
const SHOTS_ONLY = !!process.env.SHOTS_ONLY;

const identity = { PrincipalID: 'me', OrgID: 'o', DisplayName: 'Me', Subjects: [], MustChangePassword: false };
const baseP = { Title: '', Path: '/', Version: '', Message: '', Today: '2026-12-24', Identity: identity, Build: { Revision: 'test', Profile: 'test' }, Can: {}, IsAdmin: false, SalesNav: true };
const env = (template, data) => ({ template, page: { ...baseP, ...data, Identity: identity, Build: baseP.Build, Can: {} }, assets: { css: ['/static/hearth.css'], scripts: [] } });

// The rail: company, departments, rooms and direct messages, each with something unread except where noted.
const mk = (id, name, extra) => ({ ID: id, Name: name, Topic: '', Visibility: 'public', Member: true, CanPost: true, Unread: 0, Kind: '', Slug: '', Room: false, System: false, Restricted: false, Peers: null, LastLine: '', LastAt: null, LastRead: null, ...extra });
const RAIL = [
  mk('ch-all', 'Everyone', { Slug: 'everyone', Kind: 'department', Unread: 4 }),
  mk('ch-ann', 'Announcements', { Slug: 'announcements', Restricted: true, CanPost: false, Unread: 1 }),
  mk('ch-maint', 'Maintenance', { Kind: 'department', Slug: 'maintenance', Unread: 7 }),
  mk('ch-sales', 'Sales', { Kind: 'department', Slug: 'sales', Unread: 0 }),
  mk('ch1', 'line-3-maintenance', { Room: true, Topic: 'Press 3 and the cell around it', Unread: 0 }),
  mk('ch-q', 'quality-alerts', { Room: true, Unread: 2 }),
  mk('ch-dana', 'dm', { Kind: 'dm', Peers: ['Dana Whitfield'], Unread: 3, LastLine: 'Can you approve the PO?', LastAt: '2026-12-24T14:30:00Z' }),
  mk('ch-marc', 'dm', { Kind: 'dm', Peers: ['Marcus Hale'], Unread: 0, LastLine: 'Thanks', LastAt: '2026-12-24T09:00:00Z' }),
];
const low = (c) => ({ id: c.ID, name: c.Name, topic: c.Topic, private: false, member: true, unread: c.Unread, kind: c.Kind, room: c.Room, system: c.System, restricted: c.Restricted, canPost: c.CanPost, peers: c.Peers ?? [], slug: c.Slug, lastLine: c.LastLine, lastAt: c.LastAt, lastRead: c.LastRead });
const LINES = ['Morning. Press 3 tripped the hydraulic temp alarm again.', 'Checked the cooler, the fan relay is chattering.', 'Ordered the part, same day ship.', 'Can you approve the PO for the relay?', 'Approved.', 'Part is in the cage, bay 4.', 'Swapped it, temp is holding at 52 C.', 'Watching it through second shift.', 'Closing the work order after sign off.', 'Second shift lead signed off the cooler.'];
const authors = [['d', 'Dana Whitfield'], ['m', 'Marcus Hale'], ['me', 'Me']];
const MSGS = Array.from({ length: 36 }, (_, i) => { const [aid, an] = authors[i % 3]; return { id: 'm' + i, authorId: aid, author: an, body: i === 7 ? 'The hydraulic cooler fan relay is the one to watch.' : i === 22 ? 'Hydraulic temp is back to normal after the swap.' : LINES[i % LINES.length] + ' (' + (i + 1) + ')', createdAt: new Date(Date.UTC(2026, 11, 24, 8, 0) + i * 17 * 60000).toISOString(), mine: aid === 'me', replies: 0, reactions: [], attachments: [], embeds: [], mentions: [] }; });
const LASTREAD = MSGS[23].createdAt; // 12 messages after it, 8 of them from other people
const state = () => ({ read: [], searches: [], rail: JSON.parse(JSON.stringify(RAIL)) });

const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined, args: ['--no-sandbox'] });
const results = [];
let failed = 0;
async function open(w, h, route, st, theme) {
  const ctx = await browser.newContext({ viewport: { width: w, height: h } });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e.stack)));
  await page.route('**/*', async (r) => {
    const req = r.request();
    const u = new URL(req.url());
    if (u.origin !== base) return r.continue();
    if (u.pathname.startsWith('/chat/api/')) {
      const p = u.pathname;
      if (req.method() === 'POST' && p === '/chat/api/read') {
        const ids = JSON.parse(req.postData() ?? '{}').channels ?? [];
        st.read.push(ids);
        for (const c of st.rail) if (ids.includes(c.ID)) c.Unread = 0;
        return r.fulfill({ json: { marked: ids } });
      }
      if (req.method() === 'POST') return r.fulfill({ json: { ok: true } });
      if (p === '/chat/api/search') {
        const q = (u.searchParams.get('q') ?? '').toLowerCase();
        const ch = u.searchParams.get('channel');
        st.searches.push({ q, ch });
        const hits = MSGS.filter((m) => m.body.toLowerCase().includes(q)).map((m) => ({ id: m.id, channel: ch ?? 'ch-maint', channelName: 'line-3-maintenance', author: m.author, authorId: m.authorId, excerpt: m.body, at: m.createdAt, archived: false }));
        return r.fulfill({ json: { hits: ch ? hits : hits.concat([{ id: 'x1', channel: 'ch-sales', channelName: 'Sales', author: 'Dana Whitfield', authorId: 'd', excerpt: 'hydraulic quote', at: MSGS[0].createdAt, archived: false }]) } });
      }
      if (p === '/chat/api/channels') return r.fulfill({ json: { channels: st.rail.map(low) } });
      if (p.endsWith('/replies')) return r.fulfill({ json: { messages: [] } });
      if (/\/channels\/[^/]+\/messages$/.test(p)) return r.fulfill({ json: { messages: MSGS, more: false, lastRead: LASTREAD } });
      if (p.endsWith('/settings')) return r.fulfill({ json: { maxImageMb: 25, maxVideoMb: 500, maxVoiceSecs: 600, gifRating: 'r', gifEnabled: true, admin: false } });
      if (p.endsWith('/people')) return r.fulfill({ json: { people: [] } });
      return r.fulfill({ json: {} });
    }
    if ((req.headers().accept ?? '').includes('application/json') && !u.pathname.startsWith('/static')) {
      const chm = /^\/(?:channels|chat)\/([^/]+)$/.exec(u.pathname);
      const chan = chm ? st.rail.find((c) => c.ID === chm[1]) : null;
      return r.fulfill({ json: env(chan ? 'channel' : 'channels', { Channels: st.rail, Channel: chan ?? undefined, Title: chan?.Name ?? 'Chat', ChatPane: '' }) });
    }
    return r.continue();
  });
  await page.addInitScript((t) => { localStorage.setItem('theme', t); }, theme);
  await page.goto(base + route);
  await page.waitForSelector('main', { timeout: 15000 });
  await page.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme);
  return { ctx, page, errors };
}
async function run(name, w, h, route, theme, fn) {
  const st = state();
  const { ctx, page, errors } = await open(w, h, route, st, theme);
  try {
    await fn(page, st);
    assert.equal(errors.length, 0, 'page errors: ' + errors.join(' | ').slice(0, 400));
    results.push(`ok   ${w} ${theme}  ${name}`);
  } catch (e) {
    failed++;
    if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await page.screenshot({ path: path.join(process.env.SHOTS, 'FAIL-' + w + '-' + theme + '-' + name.replace(/\W+/g, '_').slice(0, 40) + '.png') }).catch(() => {}); }
    results.push(`FAIL ${w} ${theme}  ${name}\n       ${String(e.stack).split('\n').slice(0, 3).join('\n       ')}`);
  }
  await ctx.close();
}
const shot = async (p, n) => { if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await p.screenshot({ path: path.join(process.env.SHOTS, n + '.png') }); } };
const ready = async (p) => { await p.waitForSelector('.msg'); await p.waitForTimeout(700); };
const check = (fn) => (SHOTS_ONLY ? Promise.resolve() : fn());

for (const theme of ['day', 'dark']) for (const [w, h, tag] of [[1440, 900, 'desktop'], [390, 844, 'phone']]) {
  await run('the open conversation: unread bar and the New line', w, h, '/channels/ch-maint', theme, async (p) => {
    await ready(p);
    await shot(p, `conversation-${tag}-${theme}`);
    await check(async () => {
      const bar = p.locator('.unreadbar');
      await bar.waitFor();
      assert.match(await bar.innerText(), /8 new messages/);
      await p.getByRole('button', { name: 'Jump to first unread' }).click();
      await p.waitForTimeout(500);
      await bar.waitFor({ state: 'detached' });
      const inView = await p.evaluate(() => { const l = document.querySelector('.newline'); const s = document.querySelector('.scroll'); const a = l.getBoundingClientRect(), b = s.getBoundingClientRect(); return a.top >= b.top - 1 && a.bottom <= b.bottom + 1; });
      assert.ok(inView, 'the New line is on screen after the jump');
      await shot(p, `jumped-${tag}-${theme}`);
    });
  });
  await run('the list: mark all read on a section', w, h, w === 390 ? '/channels' : '/channels/ch1', theme, async (p, st) => {
    await p.waitForSelector('.cllist .crow');
    await p.waitForTimeout(500);
    await shot(p, `list-${tag}-${theme}`);
    await check(async () => {
      const dep = p.locator('.cllist').locator('.sec', { hasText: 'Departments' });
      await dep.getByRole('button', { name: /Mark all read/ }).click();
      await p.waitForTimeout(300);
      assert.deepEqual(st.read[0], ['ch-maint']);
      assert.equal(await p.locator('a.crow[href="/chat/ch-maint"] .badge').count(), 0, 'the badge is gone');
      assert.equal(await p.locator('a.crow[href="/chat/ch-dana"] .badge').count(), 1, 'another section is untouched');
      assert.equal(await dep.getByRole('button', { name: /Mark all read/ }).count(), 0, 'a section with nothing unread offers nothing');
      await shot(p, `marked-${tag}-${theme}`);
    });
  });
  await run('search inside the conversation', w, h, '/channels/ch-maint', theme, async (p, st) => {
    await ready(p);
    await p.getByRole('button', { name: 'Search this conversation' }).click();
    const box = p.getByRole('searchbox', { name: 'Search this conversation' });
    await box.fill('hydraulic');
    await p.waitForSelector('.convhit');
    await shot(p, `convsearch-${tag}-${theme}`);
    await check(async () => {
      assert.deepEqual(st.searches.at(-1), { q: 'hydraulic', ch: 'ch-maint' }, 'the search is kept to this conversation');
      assert.equal(await p.locator('.convhit').count(), 6);
      await p.locator('.convhit', { hasText: 'back to normal' }).click();
      await p.waitForTimeout(400);
      const vis = await p.evaluate(() => { const e = document.querySelector('[data-message="m22"]'); const s = document.querySelector('.scroll'); const a = e.getBoundingClientRect(), b = s.getBoundingClientRect(); return a.bottom > b.top && a.top < b.bottom; });
      assert.ok(vis, 'the result is scrolled into view');
      await shot(p, `convhit-${tag}-${theme}`);
      await p.keyboard.press('Escape');
      assert.equal(await p.locator('.convsearch').count(), 0, 'Escape closes it');
    });
  });
}

// keys, once
await run('the next unread channel shortcut, and "?" lists it', 1440, 900, '/channels/ch1', 'day', async (p) => {
  await check(async () => {
    await p.waitForSelector('.cllist .crow');
    await p.locator('body').click({ position: { x: 5, y: 5 } });
    const order = ['ch-all', 'ch-ann', 'ch-maint', 'ch-q', 'ch-dana'];
    // ch1 is the open one: the next with unread after it in the rail order is quality-alerts, then the direct message, then it wraps to Everyone
    const hrefs = [];
    for (let i = 0; i < 3; i++) {
      await p.keyboard.press('Alt+Shift+ArrowDown');
      await p.waitForTimeout(500);
      hrefs.push(new URL(p.url()).pathname);
    }
    assert.deepEqual(hrefs, ['/chat/ch-q', '/chat/ch-dana', '/chat/ch-all'], order.join());
    await p.keyboard.press('?');
    await p.locator('dialog[open]').waitFor();
    assert.match(await p.locator('dialog[open]').innerText(), /next channel with unread/i);
    await p.keyboard.press('Escape');
    await p.locator('textarea[aria-label=Message]').focus().catch(() => {});
    await p.keyboard.type('what? really?');
    assert.equal(await p.locator('dialog[open]').count(), 0, '"?" typed in the composer does not open the sheet');
  });
});

await browser.close();
server.close();
console.log(results.join('\n'));
if (failed) { console.error(`${failed} failed`); process.exit(1); }

// Browser proof of the notification bell and the message menu: a click on the bell steps all, named, off and a right-click opens timed mutes; right-click (a long press on a phone) opens the message menu, whole in the window, light and dark, 1440x900 and 390x844.
//   npx astro build && node layout/chatmenus.mjs     (SHOTS=dir saves screenshots; CHROME=/path to use another browser; BEFORE=1 only shoots the default screen)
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

const fx = (n) => JSON.parse(fs.readFileSync(path.join(root, 'src/views/fixtures', n + '.json'), 'utf8'));
const identity = { PrincipalID: 'me', OrgID: 'o', DisplayName: 'Me', Subjects: [], MustChangePassword: false };
const baseP = { Title: '', Path: '/', Version: '', Message: '', Today: '2026-12-17', Identity: identity, Build: { Revision: 'test', Profile: 'test' }, Can: {}, IsAdmin: false, SalesNav: true };
const env = (template, data, scripts = []) => ({ template, page: { ...baseP, ...data, Identity: data.Identity ?? identity, Build: baseP.Build, Can: data.Can ?? {} }, assets: { css: ['/static/hearth.css'], scripts } });
const channels = fx('channels-full');
const MSGS = Array.from({ length: 24 }, (_, i) => ({ id: 'm' + i, author: i % 2 ? 'Me' : 'Dana', authorId: i % 2 ? 'me' : 'd', body: 'Message ' + i, createdAt: '2026-12-23T1' + (i % 10) + ':00:00Z', mine: i % 2 === 1, reactions: i === 5 ? [{ emoji: '👍', count: 1, mine: false, people: ['Dana'] }] : [], replies: 0, attachments: [] }));
const chan = { ...channels.Channels[0], Member: true, CanPost: true };
const machine = { ...channels.Channels[0], ID: 'ch1', Name: 'The Machine', Slug: 'machine', System: true, Member: true, CanPost: false };
const announce = { ...channels.Channels[0], ID: 'ch1', Name: 'Announcements', Slug: 'announcements', Restricted: true, Member: true, CanPost: false };
const pages = {
  '/channels/machine': env('channel', { ...channels, Channel: machine, Title: machine.Name }),
  '/channels/announcements': env('channel', { ...channels, Channel: announce, Title: announce.Name }),
  '/': env('dashboard', fx('dashboard-full')),
  '/cloud': env('cloud', fx('cloud-browse')),
  '/channels/ch1': env('channel', { ...channels, Channel: chan, Title: chan.Name }),
  '/documents/d1': env('document', fx('document-estimate-set'), ['/static/editor.js', '/static/ui.js']),
  '/search': env('search', { Title: 'Search' }),
};

const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined, args: ['--no-sandbox'] });
const results = [];
let failed = 0;
let savedNotify = 'all'; // what the server says the person saved for every conversation

async function open(width, height, route, posts) {
  const ctx = await browser.newContext({ viewport: { width, height }, hasTouch: width < 800, permissions: ['clipboard-read', 'clipboard-write'] });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  const errors = [];
  page.on('pageerror', (e) => { if (/kbd|ShortcutSheet|filepaste|searchhook/i.test(e.stack ?? '')) errors.push(String(e.stack)); });
  await page.route('**/*', (r) => {
    const req = r.request();
    const u = new URL(req.url());
    if (u.origin !== base) return r.continue();
    if (u.pathname.startsWith('/chat/api/')) {
      if (req.method() === 'POST') { posts.push({ path: u.pathname, body: req.postData() ?? '' }); return r.fulfill({ json: u.pathname.endsWith('/media') ? { id: 'm1', kind: 'image', name: 'pasted.png' } : { ok: true } }); }
      if (u.pathname.endsWith('/replies')) return r.fulfill({ json: { messages: [] } });
      if (u.pathname.endsWith('/channels')) return r.fulfill({ json: { channels: channels.Channels.map((c) => ({ id: c.ID, name: c.Name, topic: c.Topic, private: false, member: true, unread: 0, kind: c.Kind, room: false, system: false, restricted: false, canPost: true, peers: c.Peers ?? [], slug: c.Slug, notify: savedNotify })) } });
      if (u.pathname.endsWith('/messages')) return r.fulfill({ json: { messages: MSGS, more: false } });
      if (u.pathname.endsWith('/settings')) return r.fulfill({ json: { maxImageMb: 25, maxVideoMb: 500, maxVoiceSecs: 600, gifRating: 'r', gifEnabled: true, admin: false } });
      if (u.pathname.endsWith('/people')) return r.fulfill({ json: { people: [] } });
      return r.fulfill({ json: {} });
    }
    if (req.method() === 'POST') { posts.push({ path: u.pathname, body: req.postData() ?? '', headers: req.headers() }); return r.fulfill({ status: 200, contentType: 'application/json', json: env('dashboard', fx('dashboard-full')) }); }
    if ((req.headers().accept ?? '').includes('application/json') && !u.pathname.startsWith('/static')) {
      const e = pages[u.pathname] ?? pages['/'];
      return r.fulfill({ json: e });
    }
    return r.continue();
  });
  await page.goto(base + route);
  await page.waitForSelector('main', { timeout: 15000 });
  return { ctx, page, errors };
}
const active = (p) => p.evaluate(() => { const a = document.activeElement; return a ? a.tagName + (a.id ? '#' + a.id : '') + (a.className && typeof a.className === 'string' ? '.' + a.className.split(' ')[0] : '') : ''; });
const sheetOpen = (p) => p.locator('dialog.kbdsheet[open]').count();

async function run(name, w, h, route, fn) {
  const posts = [];
  const { ctx, page, errors } = await open(w, h, route, posts);
  try {
    await fn(page, posts);
    assert.equal(errors.length, 0, 'page errors: ' + errors.join(' | ').slice(0, 400));
    results.push(`ok   ${w}  ${name}`);
  } catch (e) {
    failed++;
    if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await page.screenshot({ path: path.join(process.env.SHOTS, 'FAIL-' + w + '-' + name.replace(/\W+/g, '_').slice(0, 40) + '.png') }).catch(() => {}); }
    results.push(`FAIL ${w}  ${name}\n       ${String(e.stack).split('\n').slice(0, 3).join('\n       ')}`);
  }
  await ctx.close();
}


for (const theme of ['day', 'dark']) for (const [w, h] of [[1440, 900], [390, 844]]) {
  const tag = `${w}-${theme}`;
  const fits = async (p, sel, what) => {
    const r = await p.evaluate((s) => { const e = document.querySelector(s); if (!e) return null; const b = e.getBoundingClientRect(); return { top: b.top, left: b.left, right: b.right, bottom: b.bottom, vw: innerWidth, vh: innerHeight }; }, sel);
    assert.ok(r, what + ' is drawn');
    assert.ok(r.top >= 0 && r.left >= 0 && r.right <= r.vw + 1 && r.bottom <= r.vh + 1, `${what} is whole in the window ${JSON.stringify(r)}`);
    return r;
  };
  const shot = async (p, n) => { if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await p.screenshot({ path: path.join(process.env.SHOTS, `${n}-${tag}.png`) }); } };
  const dark = (p) => p.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme);
  const openMenu = async (p, msg) => {
    await msg.scrollIntoViewIfNeeded();
    if (w > 800) await msg.locator('.text').click({ button: 'right' });
    else { const b = await msg.locator('.text').boundingBox(); await msg.dispatchEvent('pointerdown', { pointerType: 'touch', clientX: b.x + 20, clientY: b.y + 8, bubbles: true }); await p.waitForTimeout(700); }
    await p.waitForSelector('.ctxmenu');
    await p.waitForTimeout(150);
  };

  if (process.env.BEFORE) {
    await run(`Chat ${tag}: the screen as it was`, w, h, '/channels/ch1', async (p) => { await dark(p); await p.locator('.msg').last().waitFor(); await shot(p, 'before'); });
    continue;
  }

  await run(`Chat ${tag}: the notification box is a bell at the right end of the header; a click steps all, named, off, and a right-click opens the timed mutes`, w, h, '/channels/ch1', async (p, posts) => {
    await dark(p);
    assert.equal(await p.locator('select.notifysel').count(), 0, 'the old box is gone');
    const bell = () => p.getByRole('button', { name: /^Notifications for this conversation/ });
    await bell().waitFor();
    const bb = await bell().boundingBox();
    const others = await p.locator('.cvhead .toolmore summary').boundingBox();
    assert.ok(bb.x >= others.x, 'the bell sits at the right end, after the other controls');
    await shot(p, 'bell-all');
    await bell().click();
    await p.waitForTimeout(200);
    assert.ok(await p.locator('.ib.bell.mentions .bdot').count(), 'a dot shows on the bell for mentions only');
    assert.ok(await p.locator('.belltip').count(), 'a tooltip names the new state');
    assert.ok(posts.some((x) => x.path.endsWith('/notify') && x.body.includes('"mentions"')), 'mentions is sent');
    await shot(p, 'bell-mentions');
    await bell().click();
    await p.waitForTimeout(200);
    assert.ok(await p.locator('.ib.bell.off .slash').count(), 'a slash shows when off');
    assert.ok(posts.some((x) => x.path.endsWith('/notify') && x.body.includes('"off"')), 'off is sent');
    await shot(p, 'bell-off');
    await bell().click();
    await p.waitForTimeout(200);
    assert.ok(posts.filter((x) => x.path.endsWith('/notify') && x.body.includes('"all"')).length === 1, 'back to all');
    if (w > 800) await bell().click({ button: 'right' });
    else { const b = await bell().boundingBox(); await bell().dispatchEvent('pointerdown', { pointerType: 'touch', clientX: b.x + 10, clientY: b.y + 10, bubbles: true }); await p.waitForTimeout(700); }
    await p.waitForSelector('.bellmenu');
    await p.waitForTimeout(150);
    await fits(p, '.bellmenu', 'the bell menu');
    for (const t of ['Mute for 1 hour', 'Mute for 8 hours', 'Mute until tomorrow']) assert.ok(await p.locator('.bellmenu').getByText(t, { exact: true }).count(), t + ' is in the menu');
    await shot(p, 'bell-menu');
    await p.locator('.bellmenu').getByText('Mute for 8 hours', { exact: true }).click();
    await p.waitForTimeout(200);
    assert.ok(await p.locator('.ib.bell.off .slash').count(), 'muted shows the slash');
    const mute = posts.find((x) => x.path.endsWith('/notify') && x.body.includes('"mute"'));
    assert.ok(mute, 'the mute is sent');
    const until = new Date(JSON.parse(mute.body).until).getTime() - Date.now();
    assert.ok(until > 7.9 * 3600000 && until < 8.1 * 3600000, 'for eight hours');
  });

  savedNotify = 'mentions';
  await run(`Chat ${tag}: the bell shows what was saved after a reload, not all messages`, w, h, '/channels/ch1', async (p) => {
    await p.getByRole('button', { name: /^Notifications for this conversation: Only when I am named/ }).waitFor();
    assert.ok(await p.locator('.ib.bell.mentions .bdot').count(), 'the saved mentions-only state is on the bell');
  });
  savedNotify = 'all';

  await run(`Chat ${tag}: a message opens its menu whole in the window, with every action`, w, h, '/channels/ch1', async (p, posts) => {
    await dark(p);
    const msg = p.locator('.msg').nth(21);
    await msg.waitFor();
    await openMenu(p, msg);
    await fits(p, '.ctxmenu', 'the message menu');
    for (const t of ['React', 'Reply in thread', 'Copy text', 'Copy link to message', 'Pin to conversation', 'Mark unread from here', 'Forward', 'Make a task', 'Make a calendar event']) assert.ok(await p.locator('.ctxmenu').getByRole('menuitem', { name: t, exact: true }).count(), t + ' is in the menu');
    assert.equal(await p.locator('.ctxmenu').getByRole('menuitem', { name: 'Edit', exact: true }).count(), 1, 'my own message can be edited');
    assert.equal(await p.locator('.ctxmenu').getByRole('menuitem', { name: 'Delete', exact: true }).count(), 1, 'and deleted');
    await shot(p, 'message-menu');
    await p.locator('.ctxmenu').getByRole('menuitem', { name: 'Pin to conversation' }).click();
    await p.waitForTimeout(200);
    assert.ok(posts.some((x) => x.path.endsWith('/m21/pin') && x.body.includes('true')), 'pin is sent');
    await openMenu(p, p.locator('.msg').nth(20));
    await p.locator('.ctxmenu').getByRole('menuitem', { name: 'Mark unread from here' }).click();
    await p.waitForTimeout(200);
    assert.ok(posts.some((x) => x.path.endsWith('/m20/unread')), 'mark unread is sent');
    await openMenu(p, p.locator('.msg').nth(19));
    await p.locator('.ctxmenu').getByRole('menuitem', { name: 'Make a task' }).click();
    await p.waitForTimeout(200);
    assert.ok(posts.some((x) => x.path.endsWith('/m19/task')), 'make a task is sent');
  });

  await run(`Chat ${tag}: React in the menu opens the full picker, and a pick reacts`, w, h, '/channels/ch1', async (p, posts) => {
    await dark(p);
    const msg = p.locator('.msg').nth(20);
    await msg.waitFor();
    await openMenu(p, msg);
    await p.locator('.ctxmenu').getByRole('menuitem', { name: 'React', exact: true }).click();
    await p.waitForSelector('.emojipick');
    await p.waitForTimeout(400);
    await fits(p, '.emojipick', 'the reaction picker');
    assert.ok((await p.locator('.emojipick .epgrid button').count()) > 200, 'the whole set');
    await shot(p, 'message-react');
    await p.locator('.emojipick .epgrid button').first().click();
    await p.waitForTimeout(200);
    assert.ok(posts.some((x) => x.path.endsWith('/m20/reactions')), 'the pick reacts');
  });

  await run(`Chat ${tag}: Forward lists the conversations and sends the message to the one chosen`, w, h, '/channels/ch1', async (p, posts) => {
    await dark(p);
    await openMenu(p, p.locator('.msg').nth(21));
    await p.locator('.ctxmenu').getByRole('menuitem', { name: 'Forward', exact: true }).click();
    await p.waitForSelector('dialog.en-dialog[open]');
    await shot(p, 'forward');
    await p.locator('.fwdlist button').first().click();
    await p.waitForTimeout(200);
    assert.ok(posts.some((x) => x.path.endsWith('/m21/forward')), 'forward is sent');
  });

  await run(`Chat ${tag}: Escape closes the menu`, w, h, '/channels/ch1', async (p) => {
    await openMenu(p, p.locator('.msg').nth(21));
    await p.keyboard.press('Escape');
    await p.waitForTimeout(150);
    assert.equal(await p.locator('.ctxmenu').count(), 0);
  });
}

await browser.close();
server.close();
console.log(results.join('\n'));
console.log(failed ? `\n${failed} failed` : `\nall ${results.length} passed`);
process.exit(failed ? 1 : 0);

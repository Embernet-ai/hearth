// Browser proof of the call buttons: Meeting and Huddle as header buttons in a channel and a group conversation, one Call button in a one-on-one, and a framed chat opening them in a new tab. (old header: the notification bell and the message menu: a click on the bell steps all, named, off and a right-click opens timed mutes; right-click (a long press on a phone) opens the message menu, whole in the window, light and dark, 1440x900 and 390x844.
//   npx astro build && node layout/chatcalls.mjs     (SHOTS=dir saves screenshots; CHROME=/path to use another browser; BEFORE=1 only shoots the default screen)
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
const dm1 = { ...channels.Channels[0], ID: 'dm1', Name: 'Dana Whitfield', Slug: 'dm1', Kind: 'dm', Peers: ['Dana Whitfield'], Member: true, CanPost: true };
const gdm = { ...channels.Channels[0], ID: 'dm2', Name: 'Dana, Lee', Slug: 'dm2', Kind: 'dm', Peers: ['Dana Whitfield', 'Lee Park'], Member: true, CanPost: true };
const chan = { ...channels.Channels[0], Member: true, CanPost: true };
const machine = { ...channels.Channels[0], ID: 'ch1', Name: 'The Machine', Slug: 'machine', System: true, Member: true, CanPost: false };
const announce = { ...channels.Channels[0], ID: 'ch1', Name: 'Announcements', Slug: 'announcements', Restricted: true, Member: true, CanPost: false };
const pages = {
  '/channels/machine': env('channel', { ...channels, Channel: machine, Title: machine.Name }),
  '/channels/announcements': env('channel', { ...channels, Channel: announce, Title: announce.Name }),
  '/': env('dashboard', fx('dashboard-full')),
  '/cloud': env('cloud', fx('cloud-browse')),
  '/channels/dm1': env('channel', { ...channels, Channel: dm1, Title: dm1.Name }),
  '/channels/dm2': env('channel', { ...channels, Channel: gdm, Title: gdm.Name }),
  '/channels/ch1': env('channel', { ...channels, Channel: chan, Title: chan.Name }),
  '/documents/d1': env('document', fx('document-estimate-set'), ['/static/editor.js', '/static/ui.js']),
  '/search': env('search', { Title: 'Search' }),
};

const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined, args: ['--no-sandbox'] });
const results = [];
let failed = 0;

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
    if (u.pathname.startsWith('/meetings/channel/')) return r.fulfill({ json: { id: '' } });
    if (u.pathname.startsWith('/chat/api/')) {
      if (req.method() === 'POST') { posts.push({ path: u.pathname, body: req.postData() ?? '' }); return r.fulfill({ json: u.pathname.endsWith('/media') ? { id: 'm1', kind: 'image', name: 'pasted.png' } : { ok: true } }); }
      if (u.pathname.endsWith('/replies')) return r.fulfill({ json: { messages: [] } });
      if (u.pathname.endsWith('/channels')) return r.fulfill({ json: { channels: channels.Channels.map((c) => ({ id: c.ID, name: c.Name, topic: c.Topic, private: false, member: true, unread: 0, kind: c.Kind, room: false, system: false, restricted: false, canPost: true, peers: c.Peers ?? [], slug: c.Slug, notify: 'all' })) } });
      if (u.pathname.endsWith('/messages')) return r.fulfill({ json: { messages: MSGS, more: false } });
      if (u.pathname.endsWith('/settings')) return r.fulfill({ json: { maxImageMb: 25, maxVideoMb: 500, maxVoiceSecs: 600, gifRating: 'r', gifEnabled: true, admin: false, meetings: true } });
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
  const shot = async (p, n) => { if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await p.screenshot({ path: path.join(process.env.SHOTS, `${n}-${tag}.png`) }); } };
  const dark = (p) => p.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme);
  const head = (p) => p.locator('.cvhead');
  const btns = (p) => p.locator('.cvhead button.cbtn');

  await run(`Chat ${tag}: a channel header has Meeting and Huddle as buttons, no Call`, w, h, '/channels/ch1', async (p) => {
    await dark(p); await head(p).waitFor();
    assert.equal(await btns(p).count(), 2, 'two header buttons');
    assert.equal(await p.locator('.cvhead form[data-room-meeting] button.cbtn').count(), 1, 'Meeting is a button');
    assert.equal(await p.locator('.cvhead form[data-room-huddle] button.cbtn').count(), 1, 'Huddle is a button');
    assert.equal(await p.locator('.cvhead form[data-room-call]').count(), 0, 'no Call in a channel');
    for (const b of await btns(p).all()) { const r = await b.boundingBox(); assert.ok(r.height >= (w < 800 ? 40 : 36) - 1 && r.x + r.width <= w, 'a button is a full-size target inside the window ' + JSON.stringify(r)); assert.ok(await b.locator('svg').count(), 'an icon'); }
    const hd = await head(p).boundingBox(); assert.ok(hd.height < 90, 'the header stays one row ' + hd.height);
    assert.equal(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'no sideways scroll');
    await shot(p, 'header-channel');
  });
  await run(`Chat ${tag}: a one-on-one has one Call button and no Meeting or Huddle`, w, h, '/channels/dm1', async (p) => {
    await dark(p); await head(p).waitFor();
    assert.equal(await btns(p).count(), 1, 'one header button');
    assert.equal(await p.locator('.cvhead form[data-room-call] button.cbtn').count(), 1, 'Call is a button');
    assert.equal(await p.locator('.cvhead form[data-room-meeting], .cvhead form[data-room-huddle]').count(), 0, 'no Meeting or Huddle');
    assert.equal(await p.locator('.cvhead form[data-room-call] input[name=call]').getAttribute('value'), '1');
    await shot(p, 'header-dm');
  });
  await run(`Chat ${tag}: a group conversation keeps Meeting and Huddle`, w, h, '/channels/dm2', async (p) => {
    await dark(p); await head(p).waitFor();
    assert.equal(await p.locator('.cvhead form[data-room-meeting], .cvhead form[data-room-huddle]').count(), 2);
    assert.equal(await p.locator('.cvhead form[data-room-call]').count(), 0);
  });
}
// framed: the buttons open a new tab, because a frame carries no camera, microphone or screen share
await run('Chat framed: the call forms open in a new tab', 1440, 900, '/channels/dm1', async (p) => {
  await p.evaluate(() => { const f = document.createElement('iframe'); f.src = location.href; f.id = 'fr'; f.style.cssText = 'width:900px;height:600px'; document.body.append(f); });
  const fr = p.frameLocator('#fr');
  await fr.locator('.cvhead form[data-room-call]').waitFor();
  assert.equal(await fr.locator('.cvhead form[data-room-call]').getAttribute('target'), '_blank');
  assert.equal(await p.locator('.cvhead form[data-room-call]').first().getAttribute('target'), null, 'not framed, same tab');
});
await browser.close();
server.close();
console.log(results.join('\n'));
console.log(failed ? `\n${failed} failed` : `\nall ${results.length} passed`);
process.exit(failed ? 1 : 0);

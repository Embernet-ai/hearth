// Browser proof of the chat popovers and Enter: the emoji, GIF, reaction and member pickers open whole inside the window with no page scroll, from the bottom and the top of 1440x900 and 390x844, light and dark; Enter sends, Shift+Enter is a new line.
//   npx astro build && node layout/chatpicker.mjs     (SHOTS=dir saves screenshots; CHROME=/path to use another browser)
//   npx astro build && node layout/keys.mjs        (CHROME=/path/to/chrome to use another browser)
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

async function open(width, height, route, posts) {
  const ctx = await browser.newContext({ viewport: { width, height }, permissions: ['clipboard-read', 'clipboard-write'] });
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
      if (u.pathname.endsWith('/channels')) return r.fulfill({ json: { channels: channels.Channels } });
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
const sheetOpen = (p) => p.locator('dialog.en-shortcuts[open]').count();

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
    const r = await p.evaluate((s) => { const e = document.querySelector(s); if (!e) return null; const b = e.getBoundingClientRect(); const d = document.scrollingElement; return { top: b.top, left: b.left, right: b.right, bottom: b.bottom, vw: innerWidth, vh: innerHeight, scrolls: d.scrollHeight > (window.__h0 ?? innerHeight) + 1 || d.scrollWidth > (window.__w0 ?? innerWidth) + 1 }; }, sel);
    assert.ok(r, what + ' is drawn');
    assert.ok(r.top >= 0 && r.left >= 0 && r.right <= r.vw + 1 && r.bottom <= r.vh + 1, `${what} is whole in the window ${JSON.stringify(r)}`);
    assert.equal(r.scrolls, false, 'the page does not scroll');
    return r;
  };
  const shot = async (p, n) => { if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await p.screenshot({ path: path.join(process.env.SHOTS, `${n}-${tag}.png`) }); } };
  const dark = (p) => p.evaluate((t) => { document.documentElement.setAttribute('data-theme', t); window.__h0 = document.scrollingElement.scrollHeight; window.__w0 = document.scrollingElement.scrollWidth; }, theme);

  await run(`Chat ${tag}: the emoji picker opened from the composer is whole in the window`, w, h, '/channels/ch1', async (p) => {
    await dark(p);
    await p.locator('textarea[aria-label=Message]').waitFor();
    await p.getByRole('button', { name: 'Emoji', exact: true }).click();
    await p.waitForSelector('.emojipick');
    await p.waitForTimeout(300);
    await fits(p, '.emojipick', 'the emoji picker');
    await shot(p, 'emoji-composer');
  });

  await run(`Chat ${tag}: the GIF picker sits above the GIF button, whole in the window`, w, h, '/channels/ch1', async (p) => {
    await dark(p);
    await p.locator('textarea[aria-label=Message]').waitFor();
    const b = await p.getByRole('button', { name: 'Pick a GIF' }).boundingBox();
    await p.getByRole('button', { name: 'Pick a GIF' }).click();
    await p.waitForSelector('.gifpick');
    await p.waitForTimeout(300);
    const r = await fits(p, '.gifpick', 'the GIF picker');
    assert.ok(r.bottom <= b.y + 1, 'above the GIF button');
    if (w > 800) assert.ok(r.left - 2 <= b.x + b.width / 2 && b.x + b.width / 2 <= r.right + 2, 'over the GIF button, not pinned to the edge');
    await shot(p, 'gif-composer');
  });

  await run(`Chat ${tag}: the reaction picker on the last message is whole in the window`, w, h, '/channels/ch1', async (p) => {
    await dark(p);
    const last = p.locator('.msg').last();
    await last.waitFor();
    await last.scrollIntoViewIfNeeded();
    if (w > 800) await last.hover(); else await last.locator('.mb').click();
    await last.getByRole('button', { name: 'More reactions' }).click();
    await p.waitForSelector('.emojipick');
    await p.waitForTimeout(300);
    await fits(p, '.emojipick', 'the reaction picker');
    await shot(p, 'emoji-reaction');
  });

  for (const [cn, route] of [['The Machine', '/channels/machine'], ['Announcements', '/channels/announcements']]) {
    await run(`Chat ${tag}: ${cn} reaction picker is the full picker, whole in the window`, w, h, route, async (p) => {
      await dark(p);
      const msg = p.locator('.msg').nth(1);
      await msg.waitFor();
      await msg.scrollIntoViewIfNeeded();
      if (w > 800) await msg.hover(); else await msg.locator('.mb').click();
      await msg.getByRole('button', { name: 'More reactions' }).click();
      await p.waitForSelector('.emojipick');
      await p.waitForTimeout(300);
      await fits(p, '.emojipick', 'the reaction picker');
      assert.ok(await p.locator('.emojipick input[type=search]').count(), 'it has search');
      assert.ok(await p.locator('.emojipick .eptone').count(), 'it has skin tones');
      assert.ok((await p.locator('.emojipick .epgrid button').count()) > 200, 'it holds the whole set');
      await shot(p, 'emoji-' + cn.replace(/\W/g, ''));
    });
  }

  await run(`Chat ${tag}: the add-reaction button beside a message's reactions opens the full picker, and a pick reacts`, w, h, '/channels/ch1', async (p, posts) => {
    await dark(p);
    const msg = p.locator('.msg').nth(5);
    await msg.waitFor();
    await msg.scrollIntoViewIfNeeded();
    await msg.getByRole('button', { name: 'Add reaction' }).click();
    await p.waitForSelector('.emojipick');
    await p.waitForTimeout(300);
    await fits(p, '.emojipick', 'the add-reaction picker');
    assert.ok(await p.locator('.emojipick input[type=search]').count(), 'it has search');
    assert.ok(await p.locator('.emojipick .eptone').count(), 'it has skin tones');
    assert.ok((await p.locator('.emojipick .epgrid button').count()) > 200, 'it holds the whole set');
    await shot(p, 'emoji-addreaction');
    await p.locator('.emojipick .epgrid button').first().click();
    await p.waitForTimeout(200);
    assert.ok(posts.some((x) => x.path.endsWith('/m5/reactions')), 'the pick is sent as a reaction on that message');
  });

  await run(`Chat ${tag}: the thread reply box has the full emoji picker, whole in the window, and the pick lands in the reply`, w, h, '/channels/ch1', async (p) => {
    await dark(p);
    const msg = p.locator('.msg').nth(3);
    await msg.waitFor();
    await msg.scrollIntoViewIfNeeded();
    if (w > 800) await msg.hover(); else await msg.locator('.mb').click();
    await msg.getByRole('button', { name: 'Reply', exact: true }).click();
    await p.locator('textarea[aria-label=Reply]').waitFor();
    await p.getByRole('button', { name: 'Reply emoji' }).click();
    await p.waitForSelector('.emojipick');
    await p.waitForTimeout(300);
    await fits(p, '.emojipick', 'the reply emoji picker');
    assert.ok(await p.locator('.emojipick input[type=search]').count(), 'it has search');
    assert.ok(await p.locator('.emojipick .eptone').count(), 'it has skin tones');
    await shot(p, 'emoji-reply');
    await p.locator('.emojipick .epgrid button').first().click();
    const v = await p.locator('textarea[aria-label=Reply]').inputValue();
    assert.ok(v.length > 0, 'the emoji is in the reply box: ' + JSON.stringify(v));
    assert.equal(await p.locator('.emojipick').count(), 0, 'the picker closes after a pick');
  });

  await run(`Chat ${tag}: the members panel opens whole in the window`, w, h, '/channels/ch1', async (p) => {
    await dark(p);
    await p.getByRole('button', { name: /^Members/ }).click();
    await p.waitForTimeout(300);
    await fits(p, '.pop.members:not([hidden])', 'the members panel');
  });

  await run(`Chat ${tag}: Enter sends, Shift+Enter is a new line, a stale name list does not swallow Enter`, w, h, '/channels/ch1', async (p, posts) => {
    const ta = p.locator('textarea[aria-label=Message]');
    await ta.waitFor();
    await ta.focus();
    await p.keyboard.type('one');
    await p.keyboard.press('Shift+Enter');
    await p.keyboard.type('two');
    assert.equal(await ta.inputValue(), 'one\ntwo');
    assert.equal(posts.filter((x) => x.path.endsWith('/messages')).length, 0, 'Shift+Enter did not send');
    await p.keyboard.press('Enter');
    await p.waitForTimeout(300);
    assert.equal(posts.filter((x) => x.path.endsWith('/messages')).length, 1, 'Enter sent');
    await p.keyboard.type('second');
    await p.keyboard.press('Enter');
    await p.waitForTimeout(300);
    assert.equal(posts.filter((x) => x.path.endsWith('/messages')).length, 2, 'Enter sent again');
  });
}

await browser.close();
server.close();
console.log(results.join('\n'));
console.log(failed ? `\n${failed} failed` : `\nall ${results.length} passed`);
process.exit(failed ? 1 : 0);

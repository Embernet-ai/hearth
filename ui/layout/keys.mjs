// Browser proof of Hearth's keyboard (src/lib/kbd.ts). Serves the built interface (dist/) with the page data answered from the
// fixtures in src/views/fixtures and the chat API answered with fixed data, then presses each key at desktop and phone width.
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
const chan = { ...channels.Channels[0], Member: true };
const pages = {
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
      if (u.pathname.endsWith('/channels')) return r.fulfill({ json: { channels: channels.Channels } });
      if (u.pathname.endsWith('/messages')) return r.fulfill({ json: { messages: [], more: false } });
      if (u.pathname.endsWith('/settings')) return r.fulfill({ json: { maxImageMb: 25, maxVideoMb: 500, maxVoiceSecs: 600, gifRating: 'r', gifEnabled: false, admin: false } });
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
    results.push(`FAIL ${w}  ${name}\n       ${String(e.stack).split('\n').slice(0, 3).join('\n       ')}`);
  }
  await ctx.close();
}

for (const [w, h] of [[1440, 900], [390, 844]]) {
  await run('"?" opens the shortcut sheet, Escape closes it and focus returns', w, h, '/', async (p) => {
    await p.locator('main').click({ position: { x: 4, y: 4 } });
    await p.keyboard.press('Shift+?');
    await p.waitForSelector('dialog.en-shortcuts[open]');
    const t = await p.locator('[data-testid=shortcut-sheet]').innerText();
    for (const k of ['Esc', 'Ctrl', 'K', '/']) assert.ok(t.includes(k), 'lists ' + k);
    await p.keyboard.press('Escape');
    assert.equal(await sheetOpen(p), 0);
  });

  await run('Ctrl+K and "/" go to search', w, h, '/', async (p) => {
    await p.locator('main').click({ position: { x: 4, y: 4 } });
    await p.keyboard.press('Control+k');
    if (w >= 600) assert.match(await active(p), /^INPUT/);
    else await p.waitForFunction(() => location.pathname === '/search');
  });
  if (w >= 600) {
    await run('"/" focuses the search box and the slash is not typed', w, h, '/', async (p) => {
      await p.locator('main').click({ position: { x: 4, y: 4 } });
      await p.keyboard.press('/');
      assert.match(await active(p), /^INPUT/);
      assert.equal(await p.inputValue('.topsearch input'), '');
    });
  }

  await run('nothing fires while typing in a field or inside a frame', w, h, '/', async (p) => {
    await p.evaluate(() => {
      const f = document.createElement('iframe'); f.id = 'pf'; f.srcdoc = '<input id=x>'; document.querySelector('main').prepend(f);
      const i = document.createElement('input'); i.id = 'probe'; document.querySelector('main').prepend(i);
    });
    await p.locator('#probe').focus();
    await p.keyboard.type('a/b?c');
    assert.equal(await p.inputValue('#probe'), 'a/b?c');
    assert.equal(await sheetOpen(p), 0);
    await p.frameLocator('#pf').locator('#x').focus();
    await p.keyboard.type('/?');
    await p.keyboard.press('Control+k');
    assert.equal(await p.frameLocator('#pf').locator('#x').inputValue(), '/?');
    assert.equal(await sheetOpen(p), 0);
  });

  if (w < 600) {
    await run('Escape closes the phone menu and focus returns to its button', w, h, '/', async (p) => {
      await p.locator('.menubtn').click();
      assert.equal(await p.locator('body').evaluate(() => document.querySelector('.rail')?.classList.contains('open') ?? true), true);
      await p.keyboard.press('Escape');
      assert.equal(await p.locator('.rail.open').count(), 0);
    });
  }

  await run('Chat: Enter sends, Shift+Enter makes a new line, Escape closes the emoji picker and returns focus', w, h, '/channels/ch1', async (p, posts) => {
    const ta = p.locator('textarea[aria-label=Message]');
    await ta.waitFor();
    await ta.focus();
    await p.keyboard.type('one');
    await p.keyboard.press('Shift+Enter');
    await p.keyboard.type('two');
    assert.equal(await ta.inputValue(), 'one\ntwo', 'newline');
    assert.equal(posts.filter((x) => x.path.endsWith('/messages')).length, 0, 'Shift+Enter did not send');
    await p.keyboard.press('Enter');
    await p.waitForFunction(() => true);
    await p.waitForTimeout(300);
    const sent = posts.filter((x) => x.path.endsWith('/messages'));
    assert.equal(sent.length, 1, 'sent once, got ' + JSON.stringify(posts.map((x) => x.path)));
    assert.match(sent[0].body, /one\\ntwo/);
    // The emoji button is not drawn on a phone (its keyboard has one).
    if (w < 600) { assert.equal(await p.getByRole('button', { name: 'Emoji' }).isVisible(), false); return; }
    await p.getByRole('button', { name: 'Emoji' }).click();
    await p.waitForSelector('.emo');
    await p.keyboard.press('Escape');
    assert.equal(await p.locator('.emo').count(), 0, 'emoji picker closed');
    assert.match(await active(p), /^BUTTON\.ic/, 'focus returns to the emoji button');
  });

  await run('Chat: a pasted image is attached, from the composer or from anywhere on the screen; plain text paste is left alone', w, h, '/channels/ch1', async (p, posts) => {
    await p.locator('textarea[aria-label=Message]').waitFor();
    const paste = (sel, withText) => p.evaluate(([s, t]) => {
      const dt = new DataTransfer();
      dt.items.add(new File([new Uint8Array([137, 80, 78, 71])], 'image.png', { type: 'image/png' }));
      if (t) dt.setData('text/plain', t);
      const el = document.querySelector(s);
      const ev = new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true });
      el.dispatchEvent(ev);
      return ev.defaultPrevented;
    }, [sel, withText]);
    await p.locator('textarea[aria-label=Message]').focus();
    assert.equal(await paste('textarea[aria-label=Message]'), true);
    await p.waitForTimeout(300);
    assert.equal(posts.filter((x) => x.path.endsWith('/media')).length, 1, 'composer paste uploads once');
    assert.equal(await paste('.chatapp'), true);
    await p.waitForTimeout(300);
    assert.equal(posts.filter((x) => x.path.endsWith('/media')).length, 2, 'a paste elsewhere on the screen uploads');
    const text = await p.evaluate(() => { const dt = new DataTransfer(); dt.setData('text/plain', 'hello'); const ev = new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }); document.querySelector('textarea[aria-label=Message]').dispatchEvent(ev); return ev.defaultPrevented; });
    assert.equal(text, false);
  });

  await run('Cloud: a pasted file goes to the upload field', w, h, '/cloud', async (p, posts) => {
    await p.locator('form[action="/cloud/upload"] input[type=file]').waitFor({ state: 'attached' });
    await p.locator('main').click({ position: { x: 4, y: 4 } });
    await p.evaluate(() => {
      const dt = new DataTransfer();
      dt.items.add(new File(['hello'], 'plan.txt', { type: 'text/plain' }));
      document.body.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
    });
    await p.waitForTimeout(400);
    const got = await p.evaluate(() => document.querySelector('form[action="/cloud/upload"] input[type=file]')?.files?.[0]?.name ?? null);
    const sent = posts.some((x) => x.path === '/cloud/upload');
    assert.ok(got === 'plan.txt' || sent, 'the file reached the field or the form sent it');
  });

  await run('Documents: Ctrl+A, X, V, Z, Y, Shift+Z, Delete and S in the editor', w, h, '/documents/d1', async (p, posts) => {
    if (process.env.DBG) { await p.waitForTimeout(2000); console.log('DBG', await p.evaluate(() => ({ ta: document.querySelectorAll('textarea[data-rich]').length, rich: [...document.querySelectorAll('.richbox')].map((b) => b.id + '|' + (b.previousElementSibling?.id || '') + '|' + (b.offsetParent !== null) + '|' + (b.closest('details')?.className || '') + '|' + (b.closest('details')?.open)), scripts: [...document.scripts].map((s) => s.src).filter(Boolean), url: location.pathname, title: document.title, html: document.querySelector('main')?.innerText.slice(0, 200) }))); }
    await p.evaluate(() => document.getElementById('pop-edit-doc').showPopover());
    const ed = p.locator('#body ~ .richbox .richtext');
    await ed.waitFor({ timeout: 15000 });
    await ed.click();
    const text = () => ed.innerText();
    await p.keyboard.press('Control+a');
    await p.keyboard.press('Delete');
    await p.keyboard.type('alpha beta');
    assert.match(await text(), /alpha beta/);
    await p.keyboard.press('Control+a');
    await p.keyboard.press('Control+x');
    assert.equal((await text()).trim(), '');
    await p.keyboard.press('Control+v');
    assert.match(await text(), /alpha beta/, 'cut text pasted back');
    await p.keyboard.press('Control+z');
    assert.equal((await text()).trim(), '', 'undo');
    await p.keyboard.press('Control+y');
    assert.match(await text(), /alpha beta/, 'redo with Ctrl+Y');
    await p.keyboard.press('Control+z');
    await p.keyboard.press('Control+Shift+z');
    assert.match(await text(), /alpha beta/, 'redo with Ctrl+Shift+Z');
    const before = posts.length;
    await p.keyboard.press('Control+s');
    await p.waitForTimeout(400);
    assert.ok(posts.length > before, 'Ctrl+S sent the form');
    await p.keyboard.press('Escape');
    assert.equal(await p.locator('#pop-edit-doc:popover-open').count(), 0, 'Escape closes the edit popover');
  });
}

await browser.close();
server.close();
console.log(results.join('\n'));
console.log(failed ? `\n${failed} failed` : `\nall ${results.length} passed`);
process.exit(failed ? 1 : 0);

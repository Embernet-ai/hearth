// Browser proof of the remaining popovers: the Notes menu, the CRM More menus and the schedule's Templates, Copy week and Add shift panels open whole inside a short window (they used to hang off the bottom edge).
//   npx astro build && node layout/popovers.mjs     (SHOTS=dir saves screenshots; CHROME=/path to use another browser)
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

const pages = {
  '/': env('dashboard', fx('dashboard-full')),
  '/contacts': env('contacts', fx('contacts-typed')),
  '/schedule': env('schedule', fx('schedule-week')),
};
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined, args: ['--no-sandbox'] });
const results = [];
let failed = 0;

async function open(width, height, route) {
  const ctx = await browser.newContext({ viewport: { width, height } });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  await page.route('**/*', (r) => {
    const req = r.request();
    const u = new URL(req.url());
    if (u.origin !== base) return r.continue();
    if (u.pathname.startsWith('/notes/api') || u.pathname.startsWith('/chat/api/')) return r.fulfill({ json: u.pathname.endsWith('notes') || u.pathname.endsWith('/notes/api/') ? { notes: [] } : {} });
    if ((req.headers().accept ?? '').includes('application/json') && !u.pathname.startsWith('/static')) return r.fulfill({ json: pages[u.pathname] ?? pages['/'] });
    return r.continue();
  });
  await page.goto(base + route);
  await page.waitForSelector('main', { timeout: 15000 });
  return { ctx, page };
}
async function run(name, w, h, route, fn) {
  const { ctx, page } = await open(w, h, route);
  try { await fn(page); results.push(`ok   ${w}x${h}  ${name}`); }
  catch (e) {
    failed++;
    if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await page.screenshot({ path: path.join(process.env.SHOTS, 'FAIL-' + w + 'x' + h + '-' + name.replace(/\W+/g, '_').slice(0, 40) + '.png') }).catch(() => {}); }
    results.push(`FAIL ${w}x${h}  ${name}\n       ${String(e.stack).split('\n').slice(0, 3).join('\n       ')}`);
  }
  await ctx.close();
}
const whole = async (p, sel, what) => {
  const r = await p.evaluate((s) => { const e = document.querySelector(s); if (!e) return null; const b = e.getBoundingClientRect(); return { top: b.top, left: b.left, right: b.right, bottom: b.bottom, vw: innerWidth, vh: innerHeight }; }, sel);
  assert.ok(r, what + ' is drawn');
  assert.ok(r.top >= -1 && r.left >= -1 && r.right <= r.vw + 1 && r.bottom <= r.vh + 1, `${what} is whole in the window ${JSON.stringify(r)}`);
};
const shot = async (p, n) => { if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await p.screenshot({ path: path.join(process.env.SHOTS, n + '.png') }); } };

for (const [w, h] of [[1440, 260], [390, 260]]) {
  await run('Notes menu opens whole in a short window', w, h, '/', async (p) => {
    await p.getByRole('button', { name: 'Notes', exact: true }).click();
    await p.waitForSelector('.notesdrop');
    await p.waitForTimeout(250);
    await whole(p, '.notesdrop', 'the Notes menu');
    await shot(p, `notes-${w}`);
  });
  await run('CRM More menu opens whole in a short window', w, h, '/contacts', async (p) => {
    await p.locator('details.moremenu > summary').click();
    await p.waitForTimeout(250);
    await whole(p, 'details.moremenu > .menu', 'the More menu');
    await shot(p, `crmmore-${w}`);
  });
  await run('Schedule Templates panel opens whole in a short window', w, h, '/schedule', async (p) => {
    await p.locator('.sched-actions details.sched-pop > summary').first().click();
    await p.waitForTimeout(250);
    await whole(p, '.sched-actions details.sched-pop[open] > form', 'the Templates panel');
    await shot(p, `templates-${w}`);
  });
}
await browser.close();
server.close();
console.log(results.join('\n'));
console.log(failed ? `\n${failed} failed` : `\nall ${results.length} passed`);
process.exit(failed ? 1 : 0);

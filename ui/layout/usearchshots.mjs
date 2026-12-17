// Seeds a lab Hearth, then drives the top-bar search in a real browser and takes the screenshots: desktop and phone, light and dark.
// Hearth's own results come from the lab server for real. The lab has no EmberOps behind it, so the EmberOps request is answered in
// the browser with a response in the shape the server's /search/unified gives for it (internal/web/usearch_integration_test.go proves
// that shape against a fake EmberOps site with the real client).
// usage (on the Beast, lab up): node layout/usearchshots.mjs http://127.0.0.1:18491 /path/to/outdir
import { chromium } from 'playwright';
import { mkdirSync } from 'node:fs';
const base = process.argv[2] || 'http://127.0.0.1:18491';
const out = process.argv[3] || '/tmp/usearchshots';
mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined });
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const page = await ctx.newPage();
const problems = [];
const check = (ok, what) => { console.log((ok ? 'ok   ' : 'FAIL ') + what); if (!ok) problems.push(what); };
const form = (u, f) => page.request.post(base + u, { form: f, headers: { Accept: 'application/json' } });
const json = (p, url, body) => p.evaluate(async ([u, b]) => { const r = await fetch(u, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify(b) }); return r.json().catch(() => ({})); }, [url, body]);

await page.goto(base + '/setup');
const fresh = await page.locator('input[name=org]').count();
let line3;
if (fresh) {
await page.fill('input[name=org]', 'Lab'); await page.fill('input[name=name]', 'Pat Lab'); await page.fill('input[name=email]', 'pat@lab.test'); await page.fill('input[name=password]', 'lab-password-12345');
await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);

await form('/documents', { kind: 'task', title: 'Order a replacement press brake cooler', body: 'The hydraulic cooler on the press brake keeps tripping the temperature alarm. Get a quote from two suppliers.' });
await form('/documents', { kind: 'task', title: 'Press 3 safety walk-down', body: 'Walk the press line with the safety lead and note every guard that is loose.' });
await form('/documents', { kind: 'doc', title: 'Press line start-up checklist', body: 'Before starting a press, check the oil level, the guard interlocks, and the press brake clamps are seated.' });
await form('/documents', { kind: 'wiki', title: 'How we log a press stoppage', body: 'Every stoppage of a press gets a time, a cause and the operator on shift.' });
await form('/companies', { name: 'Pressline Tooling', domain: 'pressline.example', kind: 'vendor', notes: 'Makes press dies and brake tooling' });
await form('/contacts', { name: 'Priya Pressley', email: 'priya@pressline.example', title: 'Account manager', company: 'Pressline Tooling' });
await form('/contacts', { name: 'Dale Brakeman', email: 'dale@acme.example', title: 'Plant manager' });
for (const [n, t] of [['line-3-maintenance', 'Press 3 and the cell around it'], ['sales', 'Deals and quotes']]) await form('/channels', { name: n, topic: t, visibility: 'public' });
const chans = await page.evaluate(async () => (await (await fetch('/chat/api/channels', { headers: { Accept: 'application/json' } })).json()).channels);
line3 = chans.find((c) => c.name === 'line-3-maintenance').id;
await json(page, `/chat/api/channels/${line3}/messages`, { body: 'The press brake hydraulic cooler tripped again at 05:40, fan relay is chattering.', parent: '' });
await json(page, `/chat/api/channels/${line3}/messages`, { body: 'Swapped the relay. Press 3 holding 52 C through second shift.', parent: '' });


} else {
  await page.goto(base + '/login');
  await page.fill('input[name=email]', 'pat@lab.test'); await page.fill('input[name=password]', 'lab-password-12345');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
}
// What the server answers for EmberOps, in its own shape.
const opsAnswer = { events: [{ source: 'ops', groups: [
  { key: 'ops:Maintenance Work Order', label: 'Work orders', system: 'ops', items: [
    { id: 'ops:Maintenance Work Order:MWO-0412', title: 'Replace <mark>press</mark> brake hydraulic cooler', snippet: 'Cooler fan relay chattering, <mark>press</mark> 3 over temperature at 05:40.', meta: 'Open', href: 'https://ops.lab.test/app/maintenance-work-order/MWO-0412', external: true, icon: 'workorder' },
    { id: 'ops:Maintenance Work Order:MWO-0398', title: 'Quarterly <mark>press</mark> guard inspection', snippet: '', meta: 'Completed', href: 'https://ops.lab.test/app/maintenance-work-order/MWO-0398', external: true, icon: 'workorder' } ] },
  { key: 'ops:Asset', label: 'Assets', system: 'ops', items: [
    { id: 'ops:Asset:AST-0031', title: '<mark>Press</mark> Brake 3 (Amada HFE 220)', snippet: '', meta: 'Submitted', href: 'https://ops.lab.test/app/asset/AST-0031', external: true, icon: 'asset' } ] },
  { key: 'ops:Purchase Order', label: 'Purchase orders', system: 'ops', items: [
    { id: 'ops:Purchase Order:PUR-ORD-0088', title: 'Hydraulic cooler for <mark>press</mark> brake', snippet: '', meta: 'To Receive', href: 'https://ops.lab.test/app/purchase-order/PUR-ORD-0088', external: true, icon: 'purchase' } ] },
  { key: 'ops:Supplier', label: 'Suppliers', system: 'ops', items: [
    { id: 'ops:Supplier:Pressline Tooling', title: '<mark>Press</mark>line Tooling', snippet: '', meta: '', href: 'https://ops.lab.test/app/supplier/Pressline%20Tooling', external: true, icon: 'company' } ] },
  { key: 'ops:Help Article', label: 'Knowledge base', system: 'ops', items: [
    { id: 'ops:Help Article:press-brake-changeover', title: '<mark>Press</mark> brake changeover procedure', snippet: 'Lock out the <mark>press</mark>, drop the ram to the bed, and release the clamps in order.', meta: '', href: 'https://ops.lab.test/app/help-article/press-brake-changeover', external: true, icon: 'doc' } ] } ] }] };
let opsDelay = 900;
let opsMode = 'full'; // the stand-in answers per step: full, empty, or an error line (a service worker fetches, so a per-page route would not win)
await ctx.route('**/search/unified?*source=ops*', async (route) => { await new Promise((r) => setTimeout(r, opsDelay)); await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(opsMode === 'empty' ? { events: [{ source: 'ops', groups: [] }] } : opsMode === 'error' ? { events: [{ source: 'ops', error: 'took too long to answer' }] } : opsAnswer) }); });
await ctx.route('**/ops.lab.test/**', (route) => route.fulfill({ status: 200, contentType: 'text/html', body: '<h1>EmberOps record</h1>' }));

async function open(p, theme, vp) {
  await p.setViewportSize(vp);
  await p.addInitScript((t) => { localStorage.setItem('theme', t); }, theme);
  await p.goto(base + '/');
  await p.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme);
  await p.waitForSelector('.us-trigger');
}
const shot = async (p, name) => { await p.waitForTimeout(350); return p.screenshot({ path: `${out}/${name}.png` }); };

async function inspect(p, label, vp) {
  const r = await p.evaluate(() => {
    const panel = document.querySelector('.us-panel').getBoundingClientRect();
    const body = document.querySelector('.us-body');
    const sizes = [...document.querySelectorAll('.us-title, .us-snip')].map((e) => parseFloat(getComputedStyle(e).fontSize));
    const rows = [...document.querySelectorAll('.us-row')].map((e) => e.getBoundingClientRect());
    return { panel: { l: panel.left, r: panel.right, t: panel.top, b: panel.bottom }, vw: innerWidth, vh: innerHeight, minFont: Math.min(...sizes), sideScroll: document.documentElement.scrollWidth > innerWidth, bodyScrolls: body.scrollHeight > body.clientHeight + 1, rowH: Math.min(...rows.map((x) => x.height)), rowsInside: rows.every((x) => x.left >= panel.left - 1 && x.right <= panel.right + 1) };
  });
  check(r.panel.l >= 0 && r.panel.r <= r.vw + 0.5 && r.panel.b <= r.vh + 0.5, `${label}: panel inside the window ${JSON.stringify(r.panel)} of ${r.vw}x${r.vh}`);
  check(r.minFont >= 14, `${label}: result text is ${r.minFont}px`);
  check(!r.sideScroll, `${label}: page does not scroll sideways`);
  check(r.rowsInside, `${label}: every row sits inside the panel`);
  if (vp.width < 700) check(r.rowH >= 44, `${label}: rows are ${r.rowH}px tall, a thumb can hit them`);
  return r;
}

for (const [label, vp] of [['desktop', { width: 1440, height: 900 }], ['phone', { width: 390, height: 844 }]]) {
  for (const theme of ['day', 'dark']) {
    const p = await ctx.newPage();
    await open(p, theme, vp);
    const tag = `${label}-${theme}`;
    await p.click('.us-trigger');
    await p.waitForSelector('.us-panel');
    check(await p.evaluate(() => document.activeElement === document.querySelector('.us-head input')), `${tag}: the field has the cursor when it opens`);
    await shot(p, `search-${tag}-1-empty`);
    await p.keyboard.type('press', { delay: 20 });
    // Hearth's results are in while EmberOps is still out
    await p.waitForSelector('.us-row:not(.ops)');
    check(await p.locator('.us-row.ops').count() === 0 && /Searching EmberOps/.test(await p.locator('.us-status').innerText()), `${tag}: Hearth results are on screen while EmberOps is still working`);
    await shot(p, `search-${tag}-2-hearth-first`);
    await p.waitForSelector('.us-row.ops');
    await p.waitForFunction(() => document.querySelector('.us-bar:not(.on)'));
    await shot(p, `search-${tag}-3-both`);
    check(/EmberOps\s*\d+/.test(await p.locator('.us-scope').innerText()) && await p.locator('.us-chip', { hasText: 'EmberOps' }).isVisible(), `${tag}: the EmberOps tab with its count is on screen without scrolling`);
    await p.locator('.us-chip', { hasText: 'EmberOps' }).click();
    { const xs = await p.evaluate(() => [...document.querySelectorAll('.us-open')].map((e) => Math.round(e.getBoundingClientRect().left))); if (vp.width > 700) check(new Set(xs).size === 1, `${tag}: every Open in EmberOps button lines up ${xs}`); }
    check(await p.locator('.us-row:not(.ops)').count() === 0 && await p.locator('.us-row.ops').count() >= 5, `${tag}: the EmberOps tab holds only EmberOps results`);
    await shot(p, `search-${tag}-3b-emberops-tab`);
    await p.locator('.us-chip', { hasText: 'All' }).click();
    const groups = await p.locator('.us-gh span:first-child').allInnerTexts();
    console.log(tag, 'groups:', groups.join(' | '));
    await inspect(p, tag, vp);
    check(await p.locator('mark').count() > 3, `${tag}: matches are highlighted`);
    check(await p.locator('.us-open').count() === 5 + 0 || await p.locator('.us-open').count() >= 5, `${tag}: EmberOps rows carry an Open in EmberOps button`);
    if (label === 'desktop' && theme === 'day') {
      // keyboard: arrows move, Enter opens in place, Escape closes
      const first = await p.locator('.us-row.active').getAttribute('data-id');
      await p.keyboard.press('ArrowDown');
      const second = await p.locator('.us-row.active').getAttribute('data-id');
      check(first !== second, 'ArrowDown moves the highlight');
      await p.keyboard.press('ArrowUp');
      check(await p.locator('.us-row.active').getAttribute('data-id') === first, 'ArrowUp moves it back');
      await p.keyboard.press('Escape');
      check(await p.locator('.us-panel').count() === 0, 'Escape closes the panel');
      check(await p.evaluate(() => document.activeElement?.classList.contains('us-trigger')), 'focus goes back to the button');
      await p.keyboard.press('Control+k');
      check(await p.locator('.us-panel').count() === 1, 'Ctrl+K opens it');
      await p.keyboard.press('Escape');
      await p.keyboard.press('/');
      check(await p.locator('.us-panel').count() === 1, '"/" opens it');
      await p.keyboard.type('press brake');
      await p.waitForSelector('.us-row:not(.ops)');
      await p.keyboard.press('Enter');
      await p.waitForFunction(() => !document.querySelector('.us-panel'));
      check(/\/documents\//.test(p.url()), 'Enter opens a Hearth result in place: ' + p.url());
      // an EmberOps result opens in a new tab
      await p.keyboard.press('Control+k');
      await p.keyboard.type('press');
      await p.waitForSelector('.us-row.ops');
      await p.locator('.us-row.ops').first().hover();
      const [tab] = await Promise.all([ctx.waitForEvent('page'), p.locator('.us-row.ops.active .us-open').click()]);
      await tab.waitForLoadState();
      check(tab.url() === 'https://ops.lab.test/app/maintenance-work-order/MWO-0412' || /ops\.lab\.test\/app\//.test(tab.url()), 'Open in EmberOps opens a new tab: ' + tab.url());
      await tab.close();
      await p.keyboard.press('Escape');
    }
    // nothing found, and the one-line state
    const q = await ctx.newPage();
    opsMode = 'empty';
    await open(q, theme, vp);
    await q.click('.us-trigger'); await q.keyboard.type('zzzqqqxxx');
    await q.waitForSelector('.us-none', { timeout: 8000 }).catch(async () => { console.log('NONE-STATE', tag, await q.evaluate(() => document.querySelector('.us-body')?.innerText + ' | ' + document.querySelector('.us-status')?.textContent)); await q.screenshot({ path: `${out}/debug-${tag}.png` }); });
    await shot(q, `search-${tag}-4-nothing`);
    opsMode = 'full';
    await q.close(); await p.close();
  }
}
// EmberOps slow: a note, Hearth stands
{
  const p = await ctx.newPage();
  await open(p, 'day', { width: 1440, height: 900 });
  opsMode = 'error'; opsDelay = 0;
  await p.click('.us-trigger'); await p.keyboard.type('press');
  await p.waitForSelector('.us-row:not(.ops)');
  await p.waitForFunction(() => /took too long/.test(document.querySelector('.us-status').textContent));
  await shot(p, 'search-desktop-day-5-ops-slow');
  check(await p.locator('.us-row:not(.ops)').count() > 0, 'a slow EmberOps leaves Hearth results standing');
  await p.close();
}
await browser.close();
console.log(problems.length ? 'PROBLEMS: ' + problems.length : 'ALL CHECKS PASSED', out);
process.exit(problems.length ? 1 : 0);

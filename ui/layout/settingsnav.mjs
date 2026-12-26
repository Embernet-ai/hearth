// Opens every page the Settings tabs link to, checks the way back (arrow, breadcrumb, Escape, browser Back), and takes the screenshots.
// usage (on the Beast, lab up): node layout/settingsnav.mjs http://127.0.0.1:18492 /path/to/outdir
import { chromium } from 'playwright';
import { mkdirSync } from 'node:fs';
const base = process.argv[2] || 'http://127.0.0.1:18492';
const out = process.argv[3] || '/tmp/settingsnav';
mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined });
const ctx = await browser.newContext({ viewport: { width: 1300, height: 850 } });
const page = await ctx.newPage();
const problems = [];
const check = (ok, what) => { if (!ok) { problems.push(what); console.log('FAIL ' + what); } };
let ok = 0;
await page.goto(base + '/setup');
if (await page.locator('input[name=org]').count()) {
  await page.fill('input[name=org]', 'Lab'); await page.fill('input[name=name]', 'Pat Lab'); await page.fill('input[name=email]', 'pat@lab.test'); await page.fill('input[name=password]', 'lab-password-12345');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
} else { await page.goto(base + '/login'); await page.fill('input[name=email]', 'pat@lab.test'); await page.fill('input[name=password]', 'lab-password-12345'); await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]); }
const slug = (s) => s.replace(/[^a-z0-9]+/gi, '_').replace(/^_|_$/g, '');
await page.goto(base + '/settings'); await page.waitForSelector('.settingstabs', { timeout: 60000 });
const tabs = await page.locator('[role=tab]').evaluateAll((e) => e.map((x) => x.getAttribute('href')));
const links = [];
for (const t of tabs) {
  await page.goto(base + t); const id = t.split('=')[1];
  const ls = await page.locator(`#settab-${id} a.settinglink`).evaluateAll((e) => e.map((x) => [x.getAttribute('href'), x.querySelector('.sl-title')?.textContent]));
  for (const [h, ti] of ls) links.push([id, h, ti]);
}
check(links.length >= 30, 'the tabs link to the pages');
const only = process.env.ONLY; // a lab run of one page: ONLY=/rooms
for (const [sz, vp] of [['desktop', { width: 1300, height: 850 }], ['narrow', { width: 390, height: 800 }]]) {
  await page.setViewportSize(vp);
  for (const [id, h, ti] of links) {
    if (only && h !== only) continue;
    // /connect is a page of its own for the phone app, drawn outside the app shell with its own links, so it keeps its own Back to sign in link and is only checked to open
    const standalone = h === '/connect';
    for (const how of standalone ? ['shown'] : sz === 'desktop' ? ['arrow', 'crumb', 'escape', 'history'] : ['arrow']) {
      await page.goto(base + '/settings?tab=' + id); await page.waitForSelector('.settingstabs', { timeout: 60000 });
      await page.click(`#settab-${id} a.settinglink[href="${h}"]`);
      const path = new URL(h, base).pathname;
      if (!standalone) { try { await page.waitForSelector('.settrail', { timeout: 15000 }); } catch { check(false, `${sz} ${h}: no trail at ${page.url()}`); await page.screenshot({ path: `${out}/fail-${slug(h)}.png` }); continue; } }
      else { await page.waitForSelector('#server-form'); await page.screenshot({ path: `${out}/${sz}-page-${id}-${slug(h)}.png` }); ok++; continue; }
      await page.waitForTimeout(300);
      const crumbs = (await page.locator('.settrail .en-crumbs li').allInnerTexts()).map((x) => x.trim());
      if (how === 'arrow') {
        check(crumbs[0] === 'Settings' && crumbs.length >= 3, `${sz} ${h}: trail reads ${crumbs.join(' > ')}`);
        await page.screenshot({ path: `${out}/${sz}-page-${id}-${slug(h)}.png` });
        await page.click('.settrail-back');
      } else if (how === 'crumb') await page.click('.settrail .en-crumbs a >> nth=1');
      else if (how === 'escape') { await page.locator('body').click({ position: { x: 5, y: 5 } }).catch(() => {}); await page.keyboard.press('Escape'); }
      else await page.goBack();
      try { await page.waitForSelector('.settingstabs', { timeout: 15000 }); } catch { check(false, `${sz} ${h}: ${how} did not return to Settings`); continue; }
      const sel = await page.locator('[role=tab][aria-selected=true]').getAttribute('id');
      check(sel === 'settabl-' + id && new URL(page.url()).pathname === '/settings', `${sz} ${h}: ${how} lands on Settings, tab ${id} (got ${sel} at ${page.url()})`);
      ok++;
    }
  }
}
// pages that are not entered from Settings carry no trail
for (const p of ['/tags', '/people', '/archive']) { await page.goto(base + p); await page.waitForTimeout(500); check((await page.locator('.settrail').count()) === 0, `${p} from the side panel has no trail`); }
await browser.close();
console.log(problems.length ? `${problems.length} problems` : `ok, ${ok} round trips`);
process.exit(problems.length ? 1 : 0);

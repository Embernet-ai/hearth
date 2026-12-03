// Deals gate: the pipeline and the table scroll sideways where a person can find it. Draws the deals page with the real view and stylesheets
// in a browser, at desktop and phone width, from layout/data/deals-*.json (eight stages of cards; a table wider than the screen), and fails when
//   - the board or table has nothing to scroll sideways, or cannot be scrolled (scrollLeft does not move),
//   - its own sideways scrollbar is below the bottom of the screen (the board used to be thousands of pixels tall, so the bar was out of reach),
//   - column headers or table headers do not stay put when it scrolls down,
//   - the page itself scrolls sideways.
// usage: npm run build && npm run build:ssr && node layout/deals.mjs [--shots DIR]
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { chromium } from 'playwright';

const root = path.resolve(import.meta.dirname, '..');
const args = process.argv.slice(2);
const shotsDir = args.includes('--shots') ? args[args.indexOf('--shots') + 1] : null;
const css = [fs.readFileSync(path.join(root, '..', 'internal/web/static/hearth.css'), 'utf8')];
for (const f of fs.readdirSync(path.join(root, 'dist/_astro')).filter((f) => f.endsWith('.css')).sort()) css.push(fs.readFileSync(path.join(root, 'dist/_astro', f), 'utf8'));
const stress = process.env.FONT_STRESS === '1' ? `\nhtml{font-size:${process.env.STRESS_SIZE || '112.5%'}} *{letter-spacing:.02em}` : '';
const style = css.join('\n').replace(/url\(\/_astro\/[^)]*\)/g, 'url()') + stress;
const base = {
  Title: '', Path: '/deals', Version: '', Message: '', Today: '2026-11-21', Org: [{ ID: 's', Name: 'Sales', Children: [] }],
  Identity: { PrincipalID: 'me', OrgID: 'o', DisplayName: 'Me', Subjects: [], MustChangePassword: false },
  Build: { Revision: 'test', Profile: 'test' }, Can: {}, IsAdmin: false, SalesNav: true,
};
const draw = (env) => {
  const r = spawnSync('node', [path.join(root, 'dist-ssr/render.mjs')], { input: JSON.stringify(env), maxBuffer: 1 << 28 });
  if (r.status !== 0) throw new Error('render failed: ' + r.stderr.toString().slice(0, 400));
  return r.stdout.toString();
};
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined });
if (shotsDir) fs.mkdirSync(shotsDir, { recursive: true });
let bad = 0;
const fail = (m) => { console.log('FAIL ' + m); bad++; };
for (const [name, sel, headSel] of [['deals-board', '.board', '.boardcol h3'], ['deals-table', '.tablescroll', 'thead th']]) {
  const data = JSON.parse(fs.readFileSync(path.join(root, 'layout/data', name + '.json'), 'utf8'));
  const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>${style}</style></head><body>${draw({ template: 'deals', page: { ...base, ...data }, assets: { css: [], scripts: [] } })}</body></html>`;
  for (const [vw, vh] of name === 'deals-board' ? [[1440, 900], [1280, 720], [390, 844]] : [[1440, 900], [1280, 720], [1100, 800], [390, 844]]) {
    const tag = `${name} @${vw}x${vh}`;
    const ctx = await browser.newContext({ viewport: { width: vw, height: vh }, colorScheme: 'light' });
    const page = await ctx.newPage();
    await page.setContent(html, { waitUntil: 'load' });
    // On a phone the page folds the search and filters away once it is running (the script that does it is not loaded in this static drawing).
    if (vw < 641) await page.evaluate(() => document.querySelector('.dealfilters')?.classList.add('folded'));
    if (shotsDir) await page.screenshot({ path: path.join(shotsDir, `${name}-${vw}.png`) });
    const r = await page.evaluate(({ sel, headSel }) => {
      const el = document.querySelector(sel);
      if (!el) return { missing: true };
      const box = el.getBoundingClientRect();
      const out = { sw: el.scrollWidth, cw: el.clientWidth, bottom: box.bottom, top: box.top, bar: el.offsetHeight - el.clientHeight, page: document.documentElement.scrollWidth, vw: innerWidth, vh: innerHeight };
      el.scrollLeft = 200; out.moved = el.scrollLeft;
      el.scrollTop = 150; const head = el.querySelector(headSel); out.stuck = head ? Math.abs(head.getBoundingClientRect().top - el.getBoundingClientRect().top) < 24 : false; out.scrolledDown = el.scrollTop;
      out.crmbar = !!document.querySelector('[data-crmbar]');
      return out;
    }, { sel, headSel });
    if (r.missing) { fail(`${tag}: ${sel} is not drawn`); await ctx.close(); continue; }
    const phoneTable = name === 'deals-table' && vw < 641; // the table is stacked cards on a phone: nothing sideways to scroll
    const roomy = name === 'deals-table' && vw >= 1440; // the whole table fits beside the side panel on a wide screen
    if (!phoneTable && !roomy && r.sw <= r.cw + 1) fail(`${tag}: nothing to scroll sideways (${r.sw}px in ${r.cw}px)`);
    if (!phoneTable && !roomy && r.moved < Math.min(100, (r.sw - r.cw) / 2)) fail(`${tag}: scrollLeft did not move (${r.moved} of ${r.sw - r.cw})`);
    if (r.bottom > r.vh + 2) fail(`${tag}: the scroller ends at ${Math.round(r.bottom)}px, below the ${r.vh}px screen, so its own scrollbar is out of reach`);
    if (!phoneTable && r.scrolledDown > 0 && !r.stuck) fail(`${tag}: headers do not stay put when it scrolls down`);
    if (r.page > r.vw + 1) fail(`${tag}: the page scrolls sideways (${r.page}px in ${r.vw}px)`);
    if (!r.crmbar) fail(`${tag}: no CRM tools bar`);
    await ctx.close();
  }
}
await browser.close();
console.log(bad ? `${bad} deals scroll problems` : 'deals scroll ok: board and table at 1440, 1280 and 390');
process.exit(bad ? 1 : 0);

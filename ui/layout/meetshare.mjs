// Two-browser proof that screen, window and tab sharing work in a call and a meeting: the real MeetingRoom against a real LiveKit server, fake capture sources. (old text: call buttons: Meeting and Huddle as header buttons in a channel and a group conversation, one Call button in a one-on-one, and a framed chat opening them in a new tab. (old header: the notification bell and the message menu: a click on the bell steps all, named, off and a right-click opens timed mutes; right-click (a long press on a phone) opens the message menu, whole in the window, light and dark, 1440x900 and 390x844.
//   npx astro build && node layout/meetshare.mjs (needs LIVEKIT=ws://host:7880 and a LiveKit started with --dev; run under xvfb)     (SHOTS=dir saves screenshots; CHROME=/path to use another browser; BEFORE=1 only shoots the default screen)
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

import crypto from 'node:crypto';
const LK = process.env.LIVEKIT || 'ws://127.0.0.1:7880';
const b64 = (o) => Buffer.from(typeof o === 'string' ? o : JSON.stringify(o)).toString('base64url');
function token(identity, name, room) {
  const now = Math.floor(Date.now() / 1000);
  const h = b64({ alg: 'HS256', typ: 'JWT' });
  const p = b64({ iss: 'devkey', sub: identity, name, nbf: now - 10, exp: now + 3600, video: { room, roomJoin: true, canPublish: true, canSubscribe: true, canPublishData: true } });
  return `${h}.${p}.` + crypto.createHmac('sha256', 'secret').update(`${h}.${p}`).digest('base64url');
}
const room = 'proof-' + Date.now();
const env = (who, audio) => ({ template: 'meeting', page: { ...baseP, Title: 'Call', Identity: { ...identity, PrincipalID: who, DisplayName: who === 'ann' ? 'Ann' : 'Bo' }, Build: baseP.Build, Can: {}, Meet: { On: true, Me: who, Captions: false, AudioOnly: audio, Join: { Title: 'Call', Room: room, ID: 'm1', URL: LK, Token: token(who, who === 'ann' ? 'Ann' : 'Bo', room), Host: who === 'ann' } } }, assets: { css: ['/static/hearth.css'], scripts: [] } });

const results = [];
let failed = 0;
const CHROME = process.env.CHROME;
async function login(browser, who, audio, curTab) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, permissions: ['camera', 'microphone'] });
  const page = await ctx.newPage();
  page.setDefaultTimeout(20000);
  const errs = []; page.on('pageerror', (e) => errs.push(String(e.stack).slice(0, 200)));
  await page.route('**/*', (r) => {
    const req = r.request(); const u = new URL(req.url());
    if (u.origin !== base) return r.continue();
    if (u.pathname.startsWith('/meetings/') && (req.headers().accept ?? '').includes('application/json')) return r.fulfill({ json: env(who, audio) });
    if (u.pathname.startsWith('/meetings/') || u.pathname.startsWith('/chat/')) return r.continue();
    return r.continue();
  });
  await page.addInitScript((cur) => { window.__cur = cur; }, !!curTab);
  await page.addInitScript(() => { const g = navigator.mediaDevices.getDisplayMedia?.bind(navigator.mediaDevices); if (g) navigator.mediaDevices.getDisplayMedia = async (c) => { let st; try { st = await g(window.__cur ? { ...(c || {}), preferCurrentTab: true } : c); } catch (e) { console.log('getDisplayMedia failed: ' + e.name + ' ' + e.message); throw e; } window.__ds = st.getVideoTracks().map((t) => t.getSettings().displaySurface); return st; }; });
  await page.goto(base + '/meetings/x?' + who);
  await page.waitForSelector('.mr-bar', { timeout: 30000 });
  return { ctx, page, errs };
}
for (const [mode, audio, flag, label, surface] of ([
  ['screen', true, '--auto-select-desktop-capture-source=Entire screen', 'call, whole screen', 'monitor'],
  ['window', true, '--auto-select-desktop-capture-source=Share me', 'call, one window', 'window'],
  ['tab', true, '--auto-accept-this-tab-capture', 'call, a browser tab', 'browser'],
  ['meeting-screen', false, '--auto-select-desktop-capture-source=Entire screen', 'meeting (camera room), whole screen', 'monitor'],
]).filter((x) => !process.env.ONLY || x[0] === process.env.ONLY)) {
  const common = ['--no-sandbox', '--enable-usermedia-screen-capturing', '--autoplay-policy=no-user-gesture-required'];
  const bA = await chromium.launch({ executablePath: CHROME, headless: false, args: [...common, flag] });
  const bB = await chromium.launch({ executablePath: CHROME, headless: false, args: [...common, '--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream'] });
  try {
    const A = await login(bA, 'ann', audio, mode === 'tab'); const B = await login(bB, 'bo', audio);
    await A.page.evaluate(() => { document.title = 'Share me'; const d = document.createElement('div'); d.style.cssText = 'position:fixed;left:0;top:0;z-index:99;font:20px monospace;background:#fff;color:#000'; document.body.append(d); setInterval(() => (d.textContent = new Date().toISOString()), 100); });
    // both are in the room: each sees the other in the people list
    await B.page.waitForFunction(() => document.querySelectorAll('.mr-tile[data-tile]').length >= 2, null, { timeout: 30000 });
    const share = A.page.locator('button[aria-label="Share your screen"]');
    assert.ok(await share.count(), 'the share button is in ' + label);
    await share.click();
    await A.page.waitForSelector('button[aria-label="Stop sharing"]', { timeout: 20000 });
    // B receives a real screen-share track from A and it plays
    await B.page.waitForFunction(() => [...document.querySelectorAll('.mr-tile[data-tile$=":screen"] video')].some((v) => v.videoWidth > 0), null, { timeout: 30000 });
    const info = await B.page.evaluate(() => { const v = document.querySelector('.mr-tile[data-tile$=":screen"] video'); return { w: v.videoWidth, h: v.videoHeight, t0: v.currentTime }; });
    await B.page.waitForTimeout(1500);
    const t1 = await B.page.evaluate(() => { const v = document.querySelector('.mr-tile[data-tile$=":screen"] video'); return v.currentTime; });
    const ds = await A.page.evaluate(() => window.__ds);
    assert.deepEqual(ds, [surface], `the browser captured a ${surface} and gave back ${JSON.stringify(ds)}`);
    assert.ok(info.w > 0 && info.h > 0 && t1 > info.t0, `the shared ${mode} plays on the other side ${JSON.stringify(info)} t1=${t1}`);
    if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await B.page.screenshot({ path: path.join(process.env.SHOTS, `share-${mode}-viewer.png`) }); await A.page.screenshot({ path: path.join(process.env.SHOTS, `share-${mode}-sharer.png`) }); }
    await A.page.locator('button[aria-label="Stop sharing"]').click();
    await B.page.waitForFunction(() => !document.querySelector('.mr-tile[data-tile$=":screen"]'), null, { timeout: 20000 }).catch(async (e) => { console.log('STOP DEBUG B tiles', JSON.stringify(await B.page.evaluate(() => [...document.querySelectorAll('.mr-tile')].map((t) => t.dataset.tile + ' vids=' + t.querySelectorAll('video').length))), 'A btn', JSON.stringify(await A.page.evaluate(() => [...document.querySelectorAll('.mr-cb')].slice(2, 3).map((b) => b.getAttribute('aria-label')))), 'A tiles', JSON.stringify(await A.page.evaluate(() => [...document.querySelectorAll('.mr-tile')].map((t) => t.dataset.tile)))); throw e; });
    results.push(`ok   ${label}: displaySurface=${ds[0]}, ${info.w}x${info.h}, plays on the other side, and stops`);
  } catch (e) { failed++; results.push(`FAIL ${label}\n   ${String(e.stack).split('\n').slice(0, 3).join('\n   ')}`); if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); } }
  await bA.close(); await bB.close();
}
server.close();
console.log(results.join('\n'));
process.exit(failed ? 1 : 0);

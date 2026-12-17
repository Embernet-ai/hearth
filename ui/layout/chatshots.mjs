// Seeds a lab Hearth with a conversation and takes the chat screenshots: desktop and phone, light and dark.
// usage (on the Beast, lab up): node layout/chatshots.mjs http://127.0.0.1:18490 /path/to/outdir
import { chromium } from 'playwright';
import { mkdirSync } from 'node:fs';
const base = process.argv[2] || 'http://127.0.0.1:18490';
const out = process.argv[3] || '/tmp/chatshots';
mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined });
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, permissions: ['microphone'] });
const page = await ctx.newPage();
const post = (p, url, body) => p.evaluate(async ([u, b]) => { const r = await fetch(u, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify(b) }); return r.json().catch(() => ({})); }, [url, body]);

await page.goto(base + '/setup');
await page.fill('input[name=org]', 'Lab'); await page.fill('input[name=name]', 'Pat Lab'); await page.fill('input[name=email]', 'pat@lab.test'); await page.fill('input[name=password]', 'lab-password-12345');
await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
// channels
for (const [n, t] of [['general', 'Everything that is not somewhere else'], ['line-3-maintenance', 'Press 3 and the cell around it'], ['sales', 'Deals and quotes']]) {
  await page.goto(base + '/channels');
  await page.fill('#name', n); await page.fill('#topic', t); await page.selectOption('#visibility', 'public');
  await Promise.all([page.waitForNavigation(), page.click('form[action="/channels"] button[type=submit]')]);
}
await page.goto(base + '/channels/'); // list
const ids = await page.evaluate(async () => (await (await fetch('/chat/api/channels', { headers: { Accept: 'application/json' } })).json()).channels);
const line3 = ids.find((c) => c.name === 'line-3-maintenance').id;
const sales = ids.find((c) => c.name === 'sales').id;
const lines = [
  'Morning. Press 3 tripped the hydraulic temp alarm again at 05:40.',
  'Checked the cooler, the fan relay is chattering. I ordered the part, it is a **same day** ship.',
  '@pat can you approve the PO? https://example.com/',
  'Swapped it at 08:15. Temp is holding at 52 C, watching it through second shift.',
  'Nice. Closing the work order once the shift lead signs off.',
];
for (const l of lines) await post(page, `/chat/api/channels/${line3}/messages`, { body: l, parent: '' });
for (let i = 0; i < 4; i++) await post(page, `/chat/api/channels/${sales}/messages`, { body: 'Quote ' + (i + 1) + ' went out.' });
// an image through the real upload path
const png = await page.evaluate(async () => { const c = document.createElement('canvas'); c.width = 640; c.height = 360; const g = c.getContext('2d'); const gr = g.createLinearGradient(0, 0, 640, 360); gr.addColorStop(0, '#D92D20'); gr.addColorStop(1, '#0E7490'); g.fillStyle = gr; g.fillRect(0, 0, 640, 360); g.fillStyle = '#fff'; g.font = '40px sans-serif'; g.fillText('Press 3 cooler, after', 60, 190); return await new Promise((r) => c.toBlob(r, 'image/png')).then(async (b) => { const fd = new FormData(); fd.append('file', new File([b], 'cooler-after.png', { type: 'image/png' })); const r = await fetch('/chat/api/media', { method: 'POST', body: fd, credentials: 'same-origin' }); return r.json(); }); });
await post(page, `/chat/api/channels/${line3}/messages`, { body: 'Photo of the new cooler in place.', parent: '', attachments: [{ id: png.id, kind: 'image' }] });
await page.goto(base + '/channels/' + line3);
await page.waitForSelector('.msg');
const first = await page.evaluate(async (c) => (await (await fetch(`/chat/api/channels/${c}/messages`, { headers: { Accept: 'application/json' } })).json()).messages[1].id, line3);
await post(page, `/chat/api/messages/${first}/reactions`, { emoji: '👍' });
await post(page, `/chat/api/messages/${first}/reactions`, { emoji: '🔥' });
await post(page, `/chat/api/channels/${line3}/messages`, { body: 'Part is in the cage, bay 4.', parent: first });
await page.waitForTimeout(1500);
const shots = async (label, vp, theme) => {
  const p = await ctx.newPage(); await p.setViewportSize(vp);
  await p.addInitScript((t) => { localStorage.setItem('theme', t); }, theme);
  await p.goto(base + '/channels/' + line3); await p.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme);
  await p.waitForSelector('.msg'); await p.waitForTimeout(1200);
  await p.screenshot({ path: `${out}/chat-${label}-${theme}.png` });
  await p.close();
};
await shots('desktop', { width: 1440, height: 900 }, 'day'); await shots('desktop', { width: 1440, height: 900 }, 'dark');
await shots('phone', { width: 390, height: 844 }, 'day'); await shots('phone', { width: 390, height: 844 }, 'dark');
// the GIF picker, live: the server searches GIPHY, the browser only talks to Hearth
const gp = await ctx.newPage(); await gp.setViewportSize({ width: 1440, height: 900 });
await gp.goto(base + '/channels/' + line3); await gp.evaluate(() => document.documentElement.setAttribute('data-theme', 'day')); await gp.waitForSelector('.msg');
const trending = await gp.evaluate(async () => (await (await fetch('/chat/api/gifs', { headers: { Accept: 'application/json' } })).json()));
const searched = await gp.evaluate(async () => (await (await fetch('/chat/api/gifs?q=celebrate', { headers: { Accept: 'application/json' } })).json()));
console.log('gif trending', trending.enabled, trending.gifs?.length, 'search', searched.gifs?.length, 'key in response:', JSON.stringify(trending).includes('api_key'));
if (trending.enabled) {
  await gp.click('.gifb'); await gp.waitForSelector('.gifgrid img'); await gp.fill('.gifpick input', 'celebrate'); await gp.waitForTimeout(2500);
  await gp.screenshot({ path: `${out}/chat-gifs-desktop-day.png` });
  await gp.locator('.gifgrid button').first().click(); await gp.waitForTimeout(2500);
  await gp.screenshot({ path: `${out}/chat-gif-sent-desktop-day.png` });
}
console.log(JSON.stringify({ line3, sales, out }));
await browser.close();

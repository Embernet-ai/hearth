// Voice recording and video playback in a real Chromium with a fake microphone: record a voice note, send it, play it back;
// upload an MP4, send it, play it. usage: node layout/chatmedia.mjs <base> <outdir> <mp4 path> <channel id>
import { chromium } from 'playwright';
import { mkdirSync } from 'node:fs';
const [base, out, mp4, channel] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined,
  args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream', '--autoplay-policy=no-user-gesture-required'] });
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, permissions: ['microphone'] });
const page = await ctx.newPage();
await page.goto(base + '/login');
await page.fill('input[name=email]', 'pat@lab.test'); await page.fill('input[name=password]', 'lab-password-12345');
await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
await page.goto(base + '/channels/' + channel);
await page.waitForSelector('.msg');
const result = {};
// voice
await page.click('button[aria-label="Record a voice message"]');
await page.waitForSelector('.recbar');
await page.waitForTimeout(3500);
await page.screenshot({ path: out + '/chat-recording.png' });
await page.click('.recbar button');
await page.waitForSelector('.pchip', { timeout: 20000 });
result.voiceChip = await page.locator('.pchip').first().innerText();
await page.click('button[type=submit].primary');
await page.waitForSelector('.voice', { timeout: 20000 });
const v = page.locator('.voice').last();
await v.locator('.play').click();
await page.waitForTimeout(1500);
result.voice = await v.locator('audio').evaluate((a) => ({ type: a.src.includes('/chat/media/'), paused: a.paused, time: a.currentTime, duration: a.duration, error: a.error?.code ?? null }));
await page.screenshot({ path: out + '/chat-voice-played.png' });
// video
await page.setInputFiles('input[type=file]', mp4);
await page.waitForSelector('.pchip', { timeout: 30000 });
await page.waitForFunction(() => !document.querySelector('.pchip.muted'), null, { timeout: 60000 });
await page.click('button[type=submit].primary');
await page.waitForSelector('video.vid', { timeout: 30000 });
const vid = page.locator('video.vid').last();
await vid.evaluate(async (el) => { el.muted = true; await el.play(); });
await page.waitForTimeout(2000);
result.video = await vid.evaluate((el) => ({ paused: el.paused, time: el.currentTime, duration: el.duration, w: el.videoWidth, h: el.videoHeight, error: el.error?.code ?? null }));
await vid.evaluate((el) => { el.currentTime = el.duration / 2; });
await page.waitForTimeout(800);
result.seeked = await vid.evaluate((el) => el.currentTime);
await page.screenshot({ path: out + '/chat-video-played.png' });
// the composer after the padding change, light and dark, desktop and phone
for (const [label, vp, theme] of [['desktop-day', { width: 1440, height: 900 }, 'day'], ['desktop-dark', { width: 1440, height: 900 }, 'dark'], ['phone-day', { width: 390, height: 844 }, 'day'], ['phone-dark', { width: 390, height: 844 }, 'dark']]) {
  const p = await ctx.newPage(); await p.setViewportSize(vp); await p.goto(base + '/channels/' + channel);
  await p.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme); await p.waitForSelector('.composer'); await p.waitForTimeout(800);
  await p.screenshot({ path: `${out}/chat-composer-${label}.png` }); await p.close();
}
console.log(JSON.stringify(result));
await browser.close();

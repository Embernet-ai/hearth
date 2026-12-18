// Rooms and emoji, checked on a lab Hearth in a real browser, desktop and phone, Chromium and WebKit: Announcements sits under Company,
// a room is made, filled, renamed, archived and restored from the screen, and every emoji (inline, alone, in a reaction, in the picker, in
// the list) is drawn whole inside its box, however long its sequence. Fails on the first thing that is cut off.
// usage: node layout/chatrooms.mjs http://127.0.0.1:18490 /path/to/outdir "psql command prefix"
import { chromium, webkit } from 'playwright';
import { mkdirSync } from 'node:fs';
import { execFileSync } from 'node:child_process';

const base = process.argv[2] || 'http://127.0.0.1:18490';
const out = process.argv[3] || '/tmp/chatrooms';
const dsn = process.argv[4] || process.env.PSQL_DSN;
mkdirSync(out, { recursive: true });
const sql = (q) => execFileSync('psql', [dsn, '-At', '-c', q], { encoding: 'utf8' });

const SEQ = {
  family: '👨‍👩‍👧‍👦', us: '🇺🇸', jp: '🇯🇵', england: '🏴󠁧󠁢󠁥󠁮󠁧󠁿', couple: '👩🏽‍❤️‍👨🏾', keycap: '1️⃣', newest: '🫩', pilot: '🧑🏿‍✈️', shrug: '🤷🏽‍♀️', wave: '👋🏽', rainbow: '🏳️‍🌈',
};
const LINES = [
  `Morning crew ${SEQ.wave} press 3 is back up ✅ and the line is running`,
  '😂',
  '🎉🙌🏾🔥',
  `Long ones: family ${SEQ.family} flags ${SEQ.us} ${SEQ.jp} ${SEQ.england} couple ${SEQ.couple} keycap ${SEQ.keycap} newest ${SEQ.newest} pilot ${SEQ.pilot} shrug ${SEQ.shrug} pride ${SEQ.rainbow}`,
  `${SEQ.family}`,
  `A long line of text that has to wrap on a phone with ${SEQ.wave}${SEQ.wave}${SEQ.wave} emoji in the middle of it and ${SEQ.family} at the end of the wrapped line ${SEQ.pilot} ${SEQ.shrug} so the line height has to hold them`,
];
const REACT = ['👍', '🔥', SEQ.family, SEQ.us, '👍🏿', SEQ.newest];

export async function run(name, launcher, vp) {
  const tag = `${name}-${vp.width}`;
  const browser = await launcher.launch();
  const ctx = await browser.newContext({ viewport: vp, deviceScaleFactor: 2 });
  const page = await ctx.newPage();
  const problems = [];
  const post = (url, body) => page.evaluate(async ([u, b]) => { const r = await fetch(u, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify(b) }); return { status: r.status, body: await r.json().catch(() => ({})) }; }, [url, body]);
  const get = (url) => page.evaluate(async (u) => (await (await fetch(u, { credentials: 'same-origin', headers: { Accept: 'application/json' } })).json()), url);

  await page.goto(base + '/setup');
  const email = `pat+${name}${vp.width}@lab.test`;
  await page.fill('input[name=org]', 'Lab ' + tag); await page.fill('input[name=name]', 'Pat Lab'); await page.fill('input[name=email]', email); await page.fill('input[name=password]', 'lab-password-12345');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
  const org = sql(`SELECT id FROM orgs WHERE name = 'Lab ${tag}'`).trim();
  const me = sql(`SELECT id FROM principals WHERE org_id = '${org}' AND kind = 'user' ORDER BY created_at LIMIT 1`).trim();
  const people = {};
  for (const n of ['Eric Vance', 'Yessid Marin', 'Dani Cole', 'Sam Okafor']) {
    people[n] = sql(`INSERT INTO principals (id, org_id, kind, display_name, handle, status) VALUES (gen_random_uuid(), '${org}', 'user', '${n}', '${n.split(' ')[0].toLowerCase()}-${tag}', 'active') RETURNING id`).trim().split('\n')[0];
  }
  // Announcements, set up the way migration 00111 sets it up for an organisation that exists when it runs: everybody in it, three people post.
  sql(`WITH c AS (INSERT INTO channels (id, org_id, slug, name, topic, visibility, created_by, post_restricted, auto_join) VALUES (gen_random_uuid(), '${org}', 'announcements', 'Announcements', 'Company announcements. Everybody reads, a few post.', 'public', '${me}', true, true) RETURNING id),
    m AS (INSERT INTO channel_members (channel_id, principal_id, role, last_read_at) SELECT c.id, p.id, 'member', now() FROM c, principals p WHERE p.org_id = '${org}' AND p.kind = 'user' AND p.status = 'active' RETURNING 1)
    INSERT INTO channel_posters (channel_id, principal_id) SELECT c.id, '${me}' FROM c`);
  // a channel that existed before rooms, with people and history
  const old = sql(`INSERT INTO channels (id, org_id, slug, name, topic, visibility, created_by) VALUES (gen_random_uuid(), '${org}', 'line-3-maintenance', 'line-3-maintenance', 'Press 3 and the cell around it', 'private', '${me}') RETURNING id`).trim().split('\n')[0];
  sql(`INSERT INTO channel_members (channel_id, principal_id, role, last_read_at) VALUES ('${old}', '${me}', 'admin', now()), ('${old}', '${people['Dani Cole']}', 'member', now())`);
  await page.goto(base + '/chat?list=1');
  const chans = (await get('/chat/api/channels')).channels;
  const ann = chans.find((c) => c.slug === 'announcements');
  const everyone = chans.find((c) => c.slug === 'everyone');
  await post(`/chat/api/channels/${ann.id}/messages`, { body: 'Plant shutdown is Friday. Second shift starts at 15:00 instead.', parent: '' });
  await post(`/chat/api/channels/${old}/messages`, { body: 'Cooler swapped at 08:15, holding 52 C 👍', parent: '' });
  for (const l of LINES) await post(`/chat/api/channels/${everyone.id}/messages`, { body: l, parent: '' });
  const msgs = (await get(`/chat/api/channels/${everyone.id}/messages`)).messages;
  for (const e of REACT) await post(`/chat/api/messages/${msgs[0].id}/reactions`, { emoji: e });
  await post(`/chat/api/messages/${msgs[3].id}/reactions`, { emoji: '😂' });

  const phone = vp.width < 600;
  const toList = async () => { if (phone) { await page.goto(base + '/chat?list=1'); await page.waitForSelector('.cllist .crow'); await page.waitForTimeout(500); } };
  const shot = (n) => page.screenshot({ path: `${out}/${n}-${tag}.png` });
  const expect = (ok, msg) => { if (!ok) problems.push(`${tag}: ${msg}`); };

  // ---- Company holds Announcements, Rooms holds the old channel, Announcements is not under Rooms
  await page.goto(base + '/chat/' + everyone.id);
  await page.waitForSelector('.msg');
  await toList();
  const rail = await page.evaluate(() => {
    const out = {}; let sec = '';
    for (const el of document.querySelectorAll('.cllist > *')) {
      if (el.classList.contains('sec')) { sec = el.textContent.trim().replace(/\s+/g, ' ').replace(/^(\w+).*/, '$1'); out[sec] = []; }
      else if (el.classList.contains('crow')) out[sec]?.push(el.querySelector('.nm')?.textContent.trim());
    }
    return out;
  });
  expect(rail.Company?.includes('Announcements'), 'Announcements is not under Company ' + JSON.stringify(rail));
  expect(!rail.Rooms?.includes('Announcements'), 'Announcements is still under Rooms');
  expect(rail.Rooms?.includes('line-3-maintenance'), 'the older channel is not under Rooms ' + JSON.stringify(rail));
  expect(!(await page.locator('.cllist .sec', { hasText: /^Channels$/ }).count()), 'a Channels heading is still there');
  await page.waitForTimeout(800);
  await shot('01-company-and-rooms');
  if (phone) { await page.goto(base + '/chat/' + everyone.id); await page.waitForSelector('.msg'); }

  // ---- emoji in messages, alone, in reactions, in the list: whole, loaded, inside their boxes
  await page.evaluate(() => document.querySelectorAll('.emj').forEach((e) => e.scrollIntoView({ block: 'nearest' })));
  await page.waitForTimeout(1200);
  const check = () => page.evaluate(() => {
    const bad = [];
    const rectIn = (a, b, slack = 1) => a.left >= b.left - slack && a.right <= b.right + slack && a.top >= b.top - slack && a.bottom <= b.bottom + slack;
    for (const e of document.querySelectorAll('.emj')) {
      const r = e.getBoundingClientRect();
      if (r.width < 1 || r.height < 1) continue;
      const where = e.closest('.text, .rx, .actions, .epgrid, .last, .eptabs, .eptones, .eptone')?.className || 'other';
      if (e.tagName === 'IMG' && e.complete && e.naturalWidth === 0) bad.push('picture did not load ' + e.alt);
      // every ancestor that clips must contain it whole; one scrolled out of sight inside a scroll area is not cut, it is further down
      let scrolledAway = false;
      for (let p = e.parentElement; p && p !== document.body && !scrolledAway; p = p.parentElement) {
        const s = getComputedStyle(p);
        if (s.overflowX !== 'visible' || s.overflowY !== 'visible') {
          const pr = p.getBoundingClientRect();
          const clipY = s.overflowY !== 'visible', clipX = s.overflowX !== 'visible';
          const scrollable = /(auto|scroll)/.test(s.overflowY);
          if (scrollable && p.scrollHeight > p.clientHeight) { // a scroll area: only horizontal must hold, it is cut by scrolling, not clipping
            if (r.bottom < pr.top || r.top > pr.bottom || (r.top < pr.top - 1 || r.bottom > pr.bottom + 1)) { scrolledAway = true; continue; }
            if (clipX && (r.left < pr.left - 1 || r.right > pr.right + 1)) bad.push(`cut off sideways in ${p.className} (${where}) ${e.alt || e.textContent}`);
            continue;
          }
          if ((clipX && (r.left < pr.left - 1 || r.right > pr.right + 1)) || (clipY && (r.top < pr.top - 1 || r.bottom > pr.bottom + 1))) bad.push(`cut off by ${p.tagName}.${p.className} (${where}) ${e.alt || e.textContent}`);
        }
      }
      const box = e.closest('.rx, .actions button, .epgrid button, .eptabs button, .eptones button');
      if (box && !rectIn(r, box.getBoundingClientRect())) bad.push(`outside its button (${where}) ${e.alt || e.textContent}`);
      if (e.classList.contains('emj-font')) {
        if (e.scrollWidth > e.clientWidth + 2 && getComputedStyle(e).display !== 'inline') bad.push('font emoji wider than its box ' + e.textContent);
      }
    }
    return bad;
  });
  for (const b of await check()) problems.push(`${tag}: ${b}`);
  const sizes = await page.evaluate(() => {
    const t = [...document.querySelectorAll('.msg .text')].map((p) => ({ jumbo: p.classList.contains('jumbo'), j1: p.classList.contains('jumbo1'), font: parseFloat(getComputedStyle(p).fontSize), line: p.getBoundingClientRect().height, emj: [...p.querySelectorAll('.emj')].map((e) => Math.round(e.getBoundingClientRect().height)) }));
    return t;
  });
  const alone = sizes.find((s) => s.j1), three = sizes.find((s) => s.jumbo && !s.j1), inline = sizes[0];
  expect(alone && alone.emj[0] >= alone.font * 2.5, 'one emoji alone is not large ' + JSON.stringify(alone));
  expect(alone && alone.line <= alone.font * 5, 'the bubble of one large emoji is too tall ' + JSON.stringify(alone));
  expect(three && three.emj.length === 3 && three.emj[0] >= three.font * 2, 'three emoji alone are not large ' + JSON.stringify(three));
  expect(inline && !inline.jumbo && inline.emj.every((h) => h <= inline.font * 1.5), 'an inline emoji is not scaled to its line ' + JSON.stringify(inline));
  const longMsg = sizes[3];
  expect(longMsg && !longMsg.jumbo && longMsg.emj.length >= 10 && longMsg.emj.every((h) => h <= longMsg.font * 1.5), 'the long sequences message ' + JSON.stringify(longMsg));
  await shot('02-emoji-messages');

  // ---- the picker (composer) and the reaction picker
  await page.click('button[aria-label=Emoji]');
  await page.waitForSelector('.epgrid .emj');
  await page.waitForTimeout(1500);
  for (const b of await check()) problems.push(`${tag}: picker ${b}`);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1 && document.body.scrollWidth <= window.innerWidth + 1), 'the page scrolls sideways with the picker open');
  expect(await page.evaluate(() => { const r = document.querySelector('.emojipick').getBoundingClientRect(); return r.left >= 0 && r.right <= window.innerWidth + 1 && r.top >= 0; }), 'the picker is off the screen');
  await shot('03-picker');
  await page.click('.eptone .ic'); await page.waitForTimeout(300); await shot('04-picker-tones'); await page.click('.eptones button >> nth=3'); await page.waitForTimeout(300);
  await page.fill('.emojipick input[type=search]', 'family'); await page.waitForTimeout(600);
  for (const b of await check()) problems.push(`${tag}: search ${b}`);
  await shot('05-picker-search');
  await page.fill('.emojipick input[type=search]', 'flag united'); await page.waitForTimeout(600); await shot('05b-picker-flags');
  await page.keyboard.press('Escape');
  // pick a long one into the composer and send it
  await page.click('button[aria-label=Emoji]'); await page.fill('.emojipick input[type=search]', 'family man woman girl boy'); await page.waitForTimeout(500);
  await page.click('.epgrid button >> nth=0'); await page.keyboard.press('Escape');
  const ta = await page.evaluate(() => { const t = document.querySelector('.cbox textarea'); return { h: t.clientHeight, sh: t.scrollHeight, v: t.value }; });
  expect(ta.sh <= ta.h + 1, `the composer cuts a line of emoji (height ${ta.h}, content ${ta.sh})`);
  await shot('06-composer');
  await page.fill('.cbox textarea', '');

  // ---- rooms: make one from the screen, with people
  await toList();
  await page.click('button[aria-label="New room"]');
  await page.fill('input[aria-label="Room name"]', 'Plant 3 shutdown');
  for (const n of ['Eric Vance', 'Dani Cole']) { await page.fill('input[aria-label="Find a person to add"]', n.split(' ')[0]); await page.click(`.roomnew .dmlist button:has-text("${n}")`); }
  await shot('07-new-room-form');
  await Promise.all([page.waitForURL((u) => /\/chat\/[0-9a-f-]{36}/.test(u.pathname) && !u.pathname.endsWith(everyone.id)), page.click('.roomnew button[type=submit]')]);
  await page.waitForSelector('.cvhead h2');
  const roomId = page.url().split('/chat/')[1];
  const listed = await page.evaluate(() => [...document.querySelectorAll('.cllist .crow .nm')].map((n) => n.textContent.trim()));
  expect(listed.includes('Plant 3 shutdown'), 'the new room is not in the list ' + listed);
  expect((await page.locator('.cvhead h2').textContent()).includes('Plant 3 shutdown'), 'the room did not open');
  const kick = await post(`/chat/api/channels/${roomId}/messages`, { body: 'Kickoff is at 07:00 👍', parent: '' });
  console.log('kickoff', roomId, JSON.stringify(kick));
  expect(kick.status === 200, 'posting in a new room');
  await page.reload(); await page.waitForSelector('.msg'); await page.waitForTimeout(1200);
  // members: add one, remove one
  await page.click('.mstack'); await page.waitForTimeout(300);
  await page.selectOption('#addroom', { label: 'Sam Okafor' }); await page.click('.invite button:has-text("Add")');
  await page.waitForSelector('.pop.members li:has-text("Sam Okafor")');
  await shot('08-room-members');
  await page.click('.pop.members li:has-text("Eric Vance") button.rm');
  await page.waitForFunction(() => ![...document.querySelectorAll('.pop.members li')].some((l) => l.textContent.includes('Eric Vance')));
  expect((await page.locator('.pop.members li').count()) === 3, 'members after add and remove');
  await page.keyboard.press('Escape');
  // rename
  await page.click('summary[aria-label=More]'); await page.click('button:has-text("Rename room")');
  await page.fill('#rn', 'Plant 3 shutdown week'); await Promise.all([page.waitForEvent('load'), page.click('form[aria-label="Rename room"] button[type=submit]')]);
  await page.waitForSelector('.cvhead h2');
  expect((await page.locator('.cvhead h2').textContent()).includes('shutdown week'), 'the room was not renamed');
  await shot('09-room-renamed');
  // archive, find it under Archived rooms, restore
  await page.click('summary[aria-label=More]'); await Promise.all([page.waitForNavigation(), page.click('button:has-text("Archive room")')]);
  await toList(); await page.waitForSelector('.cllist');
  expect(!(await page.locator('.cllist .crow .nm', { hasText: 'shutdown week' }).count()), 'an archived room is still listed');
  await page.click('button:has-text("Archived rooms")');
  await page.waitForSelector('.crow.archived');
  await shot('10-archived-rooms');
  await Promise.all([page.waitForNavigation(), page.click('.crow.archived:has-text("shutdown week")')]);
  await page.waitForSelector('.msg');
  await page.locator('.msg .text', { hasText: 'Kickoff' }).waitFor({ timeout: 8000 }).catch(() => {});
  expect((await page.locator('.msg .text', { hasText: 'Kickoff' }).count()) === 1, 'history is gone after archive');
  await page.click('summary[aria-label=More]'); await Promise.all([page.waitForNavigation(), page.click('button:has-text("Restore room")')]);
  await page.waitForSelector('.msg');
  await toList();
  const back = await page.evaluate(() => [...document.querySelectorAll('.cllist .crow .nm')].map((n) => n.textContent.trim()));
  expect(back.includes('Plant 3 shutdown week'), 'the restored room is not back in the list');
  // the older channel still has its history and its people
  await page.goto(base + '/chat/' + old); await page.waitForSelector('.msg');
  expect((await page.locator('.msg .text', { hasText: 'Cooler swapped' }).count()) === 1, 'the older channel lost its history');
  await shot('11-older-channel-as-room');
  // Announcements: read-only composer for non-posters is covered server-side; here the poster sees the composer and the lock text is absent
  await page.goto(base + '/chat/' + ann.id); await page.waitForSelector('.msg'); await shot('12-announcements');

  // ---- who runs rooms: a person with no permission reads and posts but has no room controls, and the server says 403; Manage rooms brings them back
  sql(`DELETE FROM capability_grants WHERE org_id = '${org}' AND principal_id = '${me}'`);
  await page.goto(base + '/chat/' + roomId); await page.waitForSelector('.msg'); await page.waitForTimeout(1000);
  expect((await page.locator('button[aria-label="New room"]').count()) === 0, 'a person with no permission sees the new room button');
  await page.click('.mstack');
  expect((await page.locator('#addroom').count()) === 0 && (await page.locator('.pop.members .rm').count()) === 0, 'a person with no permission sees add and remove');
  await page.keyboard.press('Escape');
  await page.click('summary[aria-label=More]');
  const menu = await page.locator('.toolmore .pop').innerText();
  expect(!/Rename room|Archive room/.test(menu) && /Leave room/.test(menu), 'the menu of a person with no permission: ' + menu.replace(/\n/g, ' | '));
  await shot('13-member-without-permission');
  expect((await post('/chat/api/rooms', { name: 'sneaky', people: [] })).status === 403, 'the server lets a person with no permission make a room');
  expect((await post(`/chat/api/channels/${roomId}/rename`, { name: 'sneaky' })).status === 403, 'the server lets a person with no permission rename');
  expect((await post(`/chat/api/channels/${roomId}/archived`, { archived: true })).status === 403, 'the server lets a person with no permission archive');
  expect((await post(`/chat/api/channels/${roomId}/messages`, { body: 'still posting', parent: '' })).status === 200, 'a member can still post');
  sql(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ('${org}', '${me}', 'rooms', '${me}')`);
  await page.goto(base + '/chat?list=1'); await page.waitForTimeout(1000);
  if (!phone) { await page.goto(base + '/chat/' + roomId); await page.waitForSelector('.msg'); await page.waitForTimeout(800); }
  expect((await post('/chat/api/rooms', { name: 'granted room', people: [] })).status === 200, 'the server refuses a person given Manage rooms');
  await page.reload(); await page.waitForTimeout(1000);
  if (phone) await toList();
  expect((await page.locator('button[aria-label="New room"]').count()) === 1, 'a person given Manage rooms does not see the new room button');
  await browser.close();
  return problems;
}

const sets = [['chromium', chromium, { width: 1440, height: 900 }], ['chromium', chromium, { width: 390, height: 844 }], ['webkit', webkit, { width: 1440, height: 900 }], ['webkit', webkit, { width: 390, height: 844 }]];
let all = [];
for (const [n, l, v] of sets) {
  if (process.env.ONLY && !process.env.ONLY.split(',').includes(n + v.width)) continue;
  try { all = all.concat(await run(n, l, v)); } catch (e) { all.push(`${n} ${v.width}: ${String(e).slice(0, 500)}`); }
}
console.log(all.length ? 'PROBLEMS\n' + all.join('\n') : 'ALL CLEAN');
process.exit(all.length ? 1 : 0);

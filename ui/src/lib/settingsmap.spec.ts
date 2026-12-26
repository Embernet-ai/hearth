import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { describe, expect, test } from 'vitest';
import { ENTRIES, TAB_LABELS, entryFor, trailFor } from './settingsmap';

const page = readFileSync(fileURLToPath(new URL('../views/pages/settings.svelte', import.meta.url)), 'utf8');

describe('settings map', () => {
  // Every link Settings shows has a place in the map, and every place in the map is a link Settings shows: a page added to a tab without
  // the map would have no way back.
  test('the map is the links of settings.svelte, in the tab each sits in', () => {
    const found: [string, string, string][] = [];
    for (const m of page.matchAll(/id="settab-([a-z]+)"[\s\S]*?(?=<div\s+class="settingspanel|\{\/if\}\s*<\/div>\s*<\/section>)/g)) {
      for (const l of m[0].matchAll(/href=\{\("([^"#?]+)[^"]*"\)\}><span\s+class="sl-title">([^<]+)</g)) found.push([m[1], l[1], l[2]]);
    }
    expect(found.length).toBeGreaterThanOrEqual(34);
    const seen = new Set<string>();
    for (const [tab, href, title] of found) {
      const e = ENTRIES.find((x) => x.path === href);
      expect(e, `${href} is not in the map`).toBeDefined();
      expect(e!.tabs, `${href} sits in tab ${tab}`).toContain(tab);
      // the admin link to /settings/ai#admin is a second row on the same page: the first row names it
      if (!seen.has(href)) expect(e!.title.replace(/&amp;/g, '&'), href).toBe(title.replace(/&amp;/g, '&'));
      seen.add(href);
    }
    for (const e of ENTRIES) expect(found.some(([, h]) => h === e.path), `${e.path} is mapped but not linked`).toBe(true);
  });
  test('every tab in settings.svelte has a label here', () => {
    for (const m of page.matchAll(/\{ id: '([a-z]+)', label: '([^']+)'/g)) expect(TAB_LABELS[m[1]], m[1]).toBe(m[2]);
  });
});

describe('the trail', () => {
  test('a page under /settings/ always has one, on the tab that links it', () => {
    const t = trailFor('/settings/blocklist', null, 'Block list')!;
    expect(t.back).toBe('/settings?tab=blocklist');
    expect(t.items.map((i) => i.label)).toEqual(['Settings', 'Block list', 'People and companies nobody contacts']);
  });
  test('an everyday page has one only after a Settings link, and then goes back to that tab', () => {
    expect(trailFor('/tags', null, 'Tags')).toBeNull();
    const t = trailFor('/tags', { path: '/tags', tab: 'worktools' }, 'Tags')!;
    expect(t.items.map((i) => i.label)).toEqual(['Settings', 'Work tools', 'Tags']);
    expect(t.back).toBe('/settings?tab=worktools');
    expect(trailFor('/people', { path: '/tags', tab: 'worktools' }, 'People')).toBeNull();
  });
  test('Connectors sits in two tabs and goes back to the one the person came from', () => {
    expect(trailFor('/settings/connectors', { path: '/settings/connectors', tab: 'automation' }, '')!.back).toBe('/settings?tab=automation');
    expect(trailFor('/settings/connectors', null, '')!.back).toBe('/settings?tab=connections');
  });
  test('Rooms answers on the address it redirects to', () => {
    expect(entryFor('/chat/booking')!.path).toBe('/rooms');
    expect(trailFor('/chat/booking', { path: '/rooms', tab: 'compliance' }, 'Book a room')!.back).toBe('/settings?tab=compliance');
  });
  test('a page inside a Settings page adds its own title', () => {
    const t = trailFor('/settings/matters/42', null, 'Acme matter')!;
    expect(t.items.map((i) => i.label)).toEqual(['Settings', 'Compliance and usage', 'Matters', 'Acme matter']);
  });
  test('Settings itself and other pages have none', () => {
    expect(trailFor('/settings', null, 'Settings')).toBeNull();
    expect(trailFor('/tasks', null, 'Tasks')).toBeNull();
  });
});

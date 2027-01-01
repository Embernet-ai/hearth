import { describe, expect, test } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

// The Settings page is open to everybody, so the Administration section inside it is the only thing standing between an
// ordinary account and links to pages it cannot open. Each group has to appear for exactly the grant it needs.
const admin = ['/people', '/rules', '/audit', '/reports/time', '/time/imported'];

describe('settings', () => {
  const cases: [string, string[]][] = [
    ['settings-nobody', []],
    ['settings-finance', ['/reports/time', '/time/imported']],
    ['settings-owner', admin],
  ];
  test.each(cases)('%s', (name, want) => {
    const d = draw('settings', fixture(name));
    expect(d.querySelector('a[href="/account"]'), 'personal settings missing').not.toBeNull();
    for (const link of admin) {
      expect(d.querySelector(`a[href="${link}"]`) !== null, `${link} shown`).toBe(want.includes(link));
    }
    expect([...d.querySelectorAll('h2')].some((h) => h.textContent === 'Administration')).toBe(want.length > 0);
  });
});

describe('settings: the archive', () => {
  test('everybody can reach it, the archive is not an administration page', () => {
    const d = draw('settings', fixture('settings-nobody'));
    expect(d.querySelector('a[href="/archive"]'), 'archive link missing').not.toBeNull();
  });
});

// Settings is one row of tabs, a section to a tab, and the active one is named by ?tab=. Every link that sat in a column block is still
// on the page, in the panel of the tab it belongs to.
describe('settings: tabs', () => {
  const tabs = (d: Document) => [...d.querySelectorAll('[role="tab"]')];
  const shown = (d: Document) => [...d.querySelectorAll('[role="tabpanel"]')].filter((p) => !p.hasAttribute('hidden'));
  test('an ordinary account has the personal tabs only, the first one open', () => {
    const d = draw('settings', fixture('settings-nobody'));
    expect(tabs(d).map((t) => t.getAttribute('href'))).toEqual(['account', 'notifications', 'timezone', 'outbox', 'phone', 'blocklist', 'booking', 'worktools', 'archive', 'ai', 'tutorial'].map((i) => `/settings?tab=${i}`));
    expect(shown(d).map((p) => p.id)).toEqual(['settab-account']);
    expect(tabs(d).filter((t) => t.getAttribute('aria-selected') === 'true')).toHaveLength(1);
  });
  test('the owner has all fifteen sections, each tab pointing at its own panel', () => {
    const d = draw('settings', fixture('settings-everything', { ConnectorsOn: true }));
    expect(tabs(d)).toHaveLength(17);
    for (const t of tabs(d)) {
      const panel = d.getElementById(t.getAttribute('aria-controls')!);
      expect(panel, t.textContent ?? '').not.toBeNull();
      expect(panel!.getAttribute('aria-labelledby')).toBe(t.id);
      expect(panel!.querySelectorAll('a.settinglink').length, t.textContent ?? '').toBeGreaterThan(0);
    }
    expect(d.querySelectorAll('a.settinglink')).toHaveLength(37);
  });
  test('the Outbox is a tab for everybody, and its panel opens the offline queue', () => {
    const d = draw('settings', fixture('settings-nobody'));
    expect(tabs(d).map((t) => t.textContent)).toContain('Outbox');
    expect(d.querySelector('#settab-outbox a.settinglink[href="/outbox"]')).not.toBeNull();
  });
  test('a finance account sees the Billing tab and no other administration tab', () => {
    const d = draw('settings', fixture('settings-finance'));
    expect(tabs(d).map((t) => t.textContent)).toContain('Billing');
    expect(tabs(d).map((t) => t.textContent)).not.toContain('People');
  });
});

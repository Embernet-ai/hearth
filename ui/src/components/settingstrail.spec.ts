import { describe, expect, test } from 'vitest';
import { render } from 'svelte/server';
import { Window } from 'happy-dom';
import SettingsTrail from './SettingsTrail.svelte';

function draw(path: string, title: string) {
  (globalThis as any).location = { pathname: path, origin: 'http://hearth.test' };
  const { body } = render(SettingsTrail as any, { props: { title, epoch: 1 } });
  const win = new Window();
  win.document.body.innerHTML = body;
  delete (globalThis as any).location;
  return win.document as unknown as Document;
}

describe('the Settings trail', () => {
  test('a Settings page has a back arrow to its tab and a breadcrumb that ends on the page', () => {
    const d = draw('/settings/retention', 'Retention');
    const back = d.querySelector('a[data-settings-back]')!;
    expect(back.getAttribute('href')).toBe('/settings?tab=compliance');
    expect(back.getAttribute('aria-label')).toBe('Back to Settings');
    expect([...d.querySelectorAll('.en-crumbs li')].map((x) => x.textContent!.trim())).toEqual(['Settings', 'Compliance and usage', 'Retention and legal hold']);
    expect(d.querySelector('.en-crumbs [aria-current="page"]')!.textContent).toBe('Retention and legal hold');
    expect(d.querySelector('.en-crumbs a[href="/settings"]')).not.toBeNull();
  });
  test('any other page draws nothing', () => {
    expect(draw('/tasks', 'Tasks').querySelector('.settrail')).toBeNull();
    expect(draw('/settings', 'Settings').querySelector('.settrail')).toBeNull();
  });
});

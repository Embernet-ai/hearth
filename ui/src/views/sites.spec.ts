import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fills } from '../lib/fill';
import { groups, mine, visibleItems } from '../lib/rail';
import { page } from './testing/draw';

describe('Sites in Work', () => {
  it('is a Work entry and not a Mine entry', () => {
    const pg: any = page({ Identity: { PrincipalID: 'p1', DisplayName: 'Pat' } });
    expect(mine.items.map((i) => i.href)).not.toContain('/sites');
    const work = groups.find((g) => g.key === 'g-work')!;
    expect(visibleItems(work.items, pg).map((i) => i.label)).toContain('Sites');
    expect(work.items.find((i) => i.label === 'Sites')!.on!('/sites/abc')).toBe(true);
  });

  it('both screens use the full width', () => {
    expect(fills('sites')).toBe(true);
    expect(fills('siteeditor')).toBe(true);
  });

  it('the list keeps every site with its publish state, and the make form', () => {
    const d = draw('sites', page({"Title": "Sites", "Path": "/sites", "SitesSeed": [{"id": "s1", "title": "Fireball Customers", "slug": "customers", "published": true}, {"id": "s2", "title": "Open House", "slug": "open-house", "published": false}]}));
    const t = d.body.textContent ?? '';
    expect(t).toContain('Published at /s/customers');
    expect(t).toContain('Draft, not published');
    for (const sel of ['[data-site-title]', '[data-site-slug]', '[data-site-make]']) expect(d.querySelector(sel), sel).toBeTruthy();
  });

  it('the builder keeps every control: pages, publish, preview, save, look, and every block', () => {
    const d = draw('siteeditor', page({"Title": "Site", "Path": "/sites/s2", "SiteSeed": {"id": "s2", "title": "Open House", "slug": "open-house", "published": false, "theme": {"color": "#c2410c", "font": "sans"}, "pages": [{"slug": "home", "title": "Home", "blocks": [{"type": "heading", "text": "Welcome", "level": 1}, {"type": "text", "text": "Come by"}, {"type": "image", "file": "", "alt": ""}, {"type": "button", "label": "Read more", "url": ""}, {"type": "video", "url": ""}, {"type": "divider"}, {"type": "columns", "cols": [[{"type": "text", "text": "Left"}], [{"type": "text", "text": "Right"}]]}]}, {"slug": "about", "title": "About", "blocks": []}]}}));
    for (const sel of ['[data-site-publish]', '[data-site-save]', '[data-site-addpage]', '[data-site-preview]', '[data-add-block]', '[data-site-state]',
      '[data-sb-pages]', '[data-sb-settings]', 'input[type=color]', '[data-block=heading]', '[data-block=text]', '[data-block=image]', '[data-block=button]',
      '[data-block=video]', '[data-block=divider]', '[data-block=columns]', 'select[aria-label="Add to this column"]', 'a[href="/sites"]']) {
      expect(d.querySelector(sel), sel).toBeTruthy();
    }
    expect(d.querySelector('[data-site-state]')!.textContent).toContain('Draft');
    expect(d.querySelector('[data-site-publish]')!.textContent).toBe('Publish');
    expect(d.querySelectorAll('[data-sb-pages] li').length).toBe(2);
    for (const l of ['Up', 'Down', 'Remove']) expect([...d.querySelectorAll('[data-block=heading] button')].map((b) => b.textContent?.trim())).toContain(l);
  });
});

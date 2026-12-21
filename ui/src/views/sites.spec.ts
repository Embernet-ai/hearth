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
    const d = draw('sites', page({"IsAdmin": true, "Title": "Sites", "Path": "/sites", "SitesSeed": [{"id": "s1", "title": "Fireball Customers", "slug": "customers", "published": true}, {"id": "s2", "title": "Open House", "slug": "open-house", "published": false}]}));
    const t = d.body.textContent ?? '';
    expect(t).toContain('Published at /s/customers');
    expect(t).toContain('Draft, not published');
    for (const sel of ['[data-site-title]', '[data-site-slug]', '[data-site-make]']) expect(d.querySelector(sel), sel).toBeTruthy();
  });

  // Only an admin makes a site (the server refuses everybody else); the rest read and open the sites they can already see.
  it('offers the create button and form to an admin and to nobody else', () => {
    const seed = [{ id: 's1', title: 'Fireball Customers', slug: 'customers', published: true }];
    const base = { Title: 'Sites', Path: '/sites', SitesSeed: seed };
    for (const admin of [{ IsAdmin: true }, { Can: { super_admin: true } }]) {
      const d = draw('sites', page({ ...base, ...admin }));
      for (const sel of ['[data-site-new]', '[data-site-make-panel]', '[data-site-make]']) expect(d.querySelector(sel), sel).toBeTruthy();
    }
    const d = draw('sites', page(base));
    for (const sel of ['[data-site-new]', '[data-site-make-panel]', '[data-site-make]']) expect(d.querySelector(sel), sel + ' shown to a non-admin').toBeNull();
    expect(d.body.textContent).toContain('Fireball Customers');
    expect(d.querySelector('a[href="/sites/s1"]')).toBeTruthy();
  });

  it('the builder keeps every control: pages, publish, preview, save, look, and every block', () => {
    const d = draw('siteeditor', page({"Title": "Site", "Path": "/sites/s2", "SiteSeed": {"id": "s2", "level": "admin", "kind": "communication", "nav": [], "footer": "", "description": "", "logo": "", "require_approval": false, "hub": false, "title": "Open House", "slug": "open-house", "published": false, "theme": {"color": "#c2410c", "font": "sans"}, "pages": [{"slug": "home", "title": "Home", "blocks": [{"type": "heading", "text": "Welcome", "level": 1}, {"type": "text", "text": "Come by"}, {"type": "image", "file": "", "alt": ""}, {"type": "button", "label": "Read more", "url": ""}, {"type": "video", "url": ""}, {"type": "divider"}, {"type": "columns", "cols": [[{"type": "text", "text": "Left"}], [{"type": "text", "text": "Right"}]]}]}, {"slug": "about", "title": "About", "blocks": []}]}}));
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

  const team = (level: string) => ({ "Title": "Site", "Path": "/sites/s9", "SiteSeed": { "id": "s9", "title": "Plant Engineering", "slug": "plant-eng", "kind": "team", "level": level, "published": false, "following": false, "space_id": "sp1", "footer": "Fireball", "nav": [{ "label": "Home", "url": "home" }, { "label": "Policies", "url": "policies" }],
    "theme": { "color": "#c2410c", "font": "sans" }, "pages": [{ "slug": "home", "title": "Home", "kind": "page", "status": "published", "blocks": [] }, { "slug": "policies", "title": "Policies", "kind": "page", "status": "published", "blocks": [] }] },
    "PageSeed": { "slug": "home", "title": "Home", "kind": "page", "status": "published", "likes": 2, "liked": false, "views": 14, "comments": 0, "blocks": [{ "type": "hero", "title": "Plant Engineering", "text": "Everything we share" }, { "type": "richtext", "text": "x", "html": "<p>Hello <b>team</b></p>" },
      { "type": "quicklinks", "title": "Quick links", "links": [{ "label": "Files", "url": "/files?space=sp1" }] }, { "type": "countdown", "title": "Starts in", "until": "2031-01-01T09:00" }, { "type": "callout", "title": "Heads up", "text": "Friday shutdown" },
      { "type": "news", "title": "News", "scope": "site", "limit": 5 }, { "type": "library", "title": "Documents", "limit": 5 }, { "type": "list", "title": "Open tasks", "kind": "task", "limit": 5 }] } });

  it('the reader shows a team site with its left navigation, news, library, list, links, social bar and comments', () => {
    const d = draw('siteview', page(team('edit')));
    for (const sel of ['[data-site-view]', '[data-site-search]', '[data-site-follow]', '[data-site-edit]', '.sv-left', '[data-part=quicklinks]', '[data-part=countdown]', '[data-part=news]', '[data-part=library]', '[data-part=list]', '[data-site-like]', '[data-site-comments]', '[data-site-comment]']) {
      expect(d.querySelector(sel), sel).toBeTruthy();
    }
    const t = d.body.textContent ?? '';
    for (const w of ['Plant Engineering', 'Team site', 'Hello', 'Heads up', 'Friday shutdown', 'Fireball', 'News', 'Files']) expect(t).toContain(w);
    expect(d.querySelector('[data-site-share]')).toBeFalsy();
  });

  it('an owner of the site also gets Share, and a visitor gets no Edit', () => {
    expect(draw('siteview', page(team('admin'))).querySelector('[data-site-share]')).toBeTruthy();
    expect(draw('siteview', page(team('view'))).querySelector('[data-site-edit]')).toBeFalsy();
  });

  it('a communication site is navigated along the top', () => {
    const p: any = team('view'); p.SiteSeed.kind = 'communication';
    const d = draw('siteview', page(p));
    expect(d.querySelector('.sv-nav')).toBeTruthy();
    expect(d.querySelector('.sv-left')).toBeFalsy();
  });

  it('the builder offers every web part and the panels for settings, sharing and history', () => {
    const d = draw('siteeditor', page({ "Title": "Site", "Path": "/sites/edit/s9", "SiteSeed": { ...team('admin').SiteSeed, "nav": [], "pages": [{ "slug": "home", "title": "Home", "kind": "page", "status": "published", "blocks": [{ "type": "richtext", "text": "Hi" }, { "type": "library", "title": "Docs", "limit": 5 }, { "type": "list", "title": "Tasks", "kind": "task", "limit": 5 }, { "type": "news", "title": "News", "scope": "site", "limit": 5 }, { "type": "hero", "title": "H" }, { "type": "quicklinks", "title": "Q", "links": [] }] }, { "slug": "update", "title": "Update", "kind": "news", "status": "draft", "blocks": [] }] } }));
    for (const sel of ['[data-block=richtext]', '[data-block=library]', '[data-block=list]', '[data-block=news]', '[data-block=hero]', '[data-block=quicklinks]', 'textarea[data-rich]', '[data-tab-share]', '[data-tab-history]', '[data-nav-edit]', '[data-site-publish]', '[data-page-draft]', '[data-site-addpage]']) {
      expect(d.querySelector(sel), sel).toBeTruthy();
    }
    const opts = [...d.querySelectorAll('select[data-add-block] option')].map((o) => o.textContent);
    for (const w of ['Rich text', 'Document library', 'List', 'News', 'Events', 'People', 'Quick links', 'Hero', 'Image gallery', 'Countdown', 'Call to action']) expect(opts).toContain(w);
    expect(d.body.textContent).toContain('Draft');
  });

  it('the start page keeps the make form and groups the sites', () => {
    const d = draw('sites', page({ "IsAdmin": true, "Title": "Sites", "Path": "/sites", "SitesSeed": [{ "id": "a", "title": "Plant Engineering", "slug": "pe", "kind": "team", "level": "admin", "following": true, "visits": 3, "published": false, "owner_id": "me", "theme": {} }], "NewsSeed": [{ "site_id": "a", "slug": "x", "title": "Shutdown", "site_title": "Plant Engineering", "summary": "Friday" }] }));
    for (const sel of ['[data-sites-following]', '[data-sites-frequent]', '[data-sites-mine]', '[data-sites-all]', '[data-sites-news]', '[data-sites-search]', '[data-site-new]']) expect(d.querySelector(sel), sel).toBeTruthy();
    expect(d.body.textContent).toContain('Shutdown');
    expect(d.body.textContent).toContain('Team site');
  });
});

import { beforeAll, describe, expect, test, vi } from 'vitest';
import { render } from 'svelte/server';
import { Window } from 'happy-dom';
import { page } from './testing/draw';

// The router (pulled in by the search field) reads the address bar when it loads, and a server-drawn page has none, so the test gives it one.
let Topbar: any;
beforeAll(async () => {
  vi.stubGlobal('location', { pathname: '/', search: '', href: 'http://hearth.test/' });
  vi.stubGlobal('addEventListener', () => {});
  Topbar = (await import('../components/Topbar.svelte')).default;
});

// The top bar (Patrick 2026-12-21): Assistant is a button left of the search field, Notes is a dropdown button with a notepad icon right of the
// search field and before the bell.
function bar(extra: Record<string, unknown> = {}) {
  const pg: any = page({ Title: 'Dashboard', Path: '/', Unread: 2, ...extra });
  const { body } = render(Topbar, { props: { pg, onMenu: () => {}, onSignOut: () => {}, onEnv: () => {} } });
  const win = new Window();
  win.document.body.innerHTML = body;
  return win.document as unknown as Document;
}
// Where each piece sits, in document order, among the bar's own children.
const order = (d: Document) => [...d.querySelectorAll('header.topbar .en-appbar__tools > *')].map((e) => (e.matches('.en-ab--assistant') ? 'assistant' : e.matches('.en-appbar__search') ? 'search' : e.matches('.notesmenu') ? 'notes' : e.matches('.en-ab--bell') ? 'bell' : ''));

describe('the top bar', () => {
  test('Assistant sits left of the search field, Notes right of it and before the bell', () => {
    const o = order(bar()).filter(Boolean);
    expect(o).toEqual(['assistant', 'search', 'notes', 'bell']);
  });

  test('Assistant opens the assistant page', () => {
    const a = bar().querySelector('a.en-ab--assistant')!;
    expect(a.getAttribute('href')).toBe('/assistant');
    expect(a.getAttribute('aria-label')).toBe('Assistant');
  });

  test('the user side is the moon, the name and the exit door, in that order', () => {
    const k = [...bar().querySelectorAll('header.topbar .en-appbar__user > *')].map((e) => (e.matches('.en-ab--theme') ? 'moon' : e.matches('.en-ab__who') ? 'name' : e.matches('.en-ab--exit') ? 'exit' : ''));
    expect(k).toEqual(['moon', 'name', 'exit']);
  });

  test('Notes is a dropdown button with a notepad icon, closed until it is opened', () => {
    const d = bar();
    const b = d.querySelector('.notesmenu button.notesbtn')!;
    expect(b.getAttribute('aria-haspopup')).toBe('true');
    expect(b.getAttribute('aria-expanded')).toBe('false');
    expect(b.getAttribute('aria-label')).toBe('Notes');
    expect(b.querySelector('svg')).not.toBeNull();
    expect(d.querySelector('.notesdrop')).toBeNull();
  });

  test('there is no Chat link in the top bar: Chat and its unread badge live on the rail (Patrick 2026-12-21)', () => {
    const d = bar({ ChatUnread: 4 });
    expect(d.querySelector('header.topbar a[href="/chat"]')).toBeNull();
    expect(d.querySelector('.chatbell')).toBeNull();
  });

  test('the bell, search, theme and sign out are all still there', () => {
    const d = bar();
    expect(d.querySelector('a.en-ab--bell[href="/inbox"]')).not.toBeNull();
    expect(d.querySelector('.topsearch')).not.toBeNull();
    expect(d.querySelector('button[aria-label="Sign out"]')).not.toBeNull();
    expect(d.querySelector('button[aria-label^="Switch between"]')).not.toBeNull();
    expect(d.querySelector('a.en-ab__who[href="/account"]')).not.toBeNull();
  });

  test('a contractor account gets neither button, since the server refuses both pages to it', () => {
    const d = bar({ Identity: { PrincipalID: 'c1', DisplayName: 'Carol', Contractor: true } });
    expect(d.querySelector('.en-ab--assistant')).toBeNull();
    expect(d.querySelector('.notesmenu')).toBeNull();
  });
});

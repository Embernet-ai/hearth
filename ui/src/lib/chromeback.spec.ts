import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { Window } from 'happy-dom';

// The arrow at the start of the Documents, Sheets and Slides header (internal/web/static/chrome.js) is the editors' Back button. It is drawn by
// the shared chrome, so the three cannot drift; this loads that file in a stand-in page and checks the arrow and where it goes.
const src = readFileSync(fileURLToPath(new URL('../../../internal/web/static/chrome.js', import.meta.url)), 'utf8');

function page(state: unknown, referrer = '') {
  const win = new Window({ url: 'http://hearth.test/sheets/abc' }) as any;
  const doc = win.document;
  doc.body.innerHTML = '<main><div class="sheet-head"><form><input name="title" value="Budget"><button type="submit">Rename</button></form></div></main>';
  if (state !== undefined) win.history.replaceState(state, '');
  Object.defineProperty(doc, 'referrer', { value: referrer });
  Object.defineProperty(win.history, 'length', { value: 3 });
  new Function('window', 'with (window) {' + src + '\n}').call(win, win);
  const head = doc.querySelector('.sheet-head');
  const bar = win.HearthChrome.header(head, { home: { href: '/files?kind=sheet', tip: 'All sheets' }, form: head.querySelector('form'), input: head.querySelector('input'), title: 'Budget' });
  return { win, doc, bar, back: bar.querySelector('[data-editor-back]') as HTMLButtonElement };
}

describe('the editors Back arrow', () => {
  it('is the first control in the header, a labelled button a keyboard reaches', () => {
    const { bar, back } = page({ d: 0 });
    expect(back).not.toBeNull();
    expect(back.tagName).toBe('BUTTON');
    expect(back.getAttribute('aria-label')).toBe('Back');
    expect(back.getAttribute('data-tip')).toBe('Back');
    expect(back.tabIndex).toBe(0);
    expect(bar.firstElementChild).toBe(back);
    expect(back.querySelector('svg')!.getAttribute('aria-hidden')).toBe('true');
  });

  it('goes back in history when the person came from another page of the app', () => {
    const { win, back } = page({ d: 2 });
    let went = 0;
    win.history.back = () => { went++; };
    back.click();
    expect(went).toBe(1);
  });

  it('goes to the editors own list when the file was opened straight from a link', () => {
    const { win, doc, back } = page({ d: 0 });
    const clicked: string[] = [];
    doc.body.addEventListener('click', (e: any) => { const a = e.target.closest('a'); if (a) { clicked.push(a.getAttribute('href')); e.preventDefault(); } });
    let went = 0;
    win.history.back = () => { went++; };
    back.click();
    expect(went).toBe(0);
    expect(clicked).toEqual(['/files?kind=sheet']);
  });

  it('goes back when the page was loaded from another page of the site, as a New file is', () => {
    const { win, back } = page({ d: 0 }, 'http://hearth.test/files?kind=sheet');
    let went = 0;
    win.history.back = () => { went++; };
    back.click();
    expect(went).toBe(1);
  });

  it('does not go back to another site: a link from elsewhere is opened straight', () => {
    const { win, doc, back } = page({ d: 0 }, 'https://mail.example.com/inbox');
    const clicked: string[] = [];
    doc.body.addEventListener('click', (e: any) => { const a = e.target.closest('a'); if (a) { clicked.push(a.getAttribute('href')); e.preventDefault(); } });
    let went = 0;
    win.history.back = () => { went++; };
    back.click();
    expect(went).toBe(0);
    expect(clicked).toEqual(['/files?kind=sheet']);
  });

  it('treats a page with no history record as opened from a link', () => {
    const { doc, back } = page(undefined);
    const clicked: string[] = [];
    doc.body.addEventListener('click', (e: any) => { const a = e.target.closest('a'); if (a) { clicked.push(a.getAttribute('href')); e.preventDefault(); } });
    back.click();
    expect(clicked).toEqual(['/files?kind=sheet']);
  });
});

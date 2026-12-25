// The phone user button, the same in Hearth, EmberOps and Thoth. At 860 px and below the top bar has no room for the moon, the name and the
// exit door, so they move into one round button that floats over the page: the person's picture (or initials), and a tap opens a small menu
// with the name, Notes, the dark and daylight switch and Sign out. The button hides itself when you scroll down or leave it alone for a few
// seconds, and a short translucent triangle tab stays at the screen edge; tap or pull the tab and the button comes back.
// Import once, next to ui-wc.js:  <script type="module" src=".../user-fab.js"></script>
// It reads the app's own .en-appbar__user cluster and clicks its real buttons, so every app keeps its own sign out, theme and account logic.

export const IDLE_MS = 4000;
export const SCROLL_PX = 12;
export const PULL_PX = 14;

// state: 'shown' | 'hidden' | 'open'.   event: 'idle' | 'scroll-down' | 'tab' | 'toggle' | 'close'
export function reduce(state, event) {
  switch (event) {
    case 'idle':
    case 'scroll-down': return state === 'shown' ? 'hidden' : state;
    case 'tab': return state === 'hidden' ? 'shown' : state;
    case 'toggle': return state === 'open' ? 'shown' : state === 'shown' ? 'open' : state;
    case 'close': return state === 'open' ? 'shown' : state;
    default: return state;
  }
}

export function initials(name) {
  return (String(name || '?').match(/[\p{L}\p{N}]+/gu) || ['?']).map((w) => w[0]).slice(0, 2).join('').toUpperCase();
}

const NS = 'http://www.w3.org/2000/svg';
const PATHS = {
  moon: 'M21 12.8A9 9 0 1 1 11.2 3 7 7 0 0 0 21 12.8z',
  notes: 'M7 3h10a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2zM9 3v3M15 3v3M9 11h6M9 15h4',
  exit: 'M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9',
};
const LABELS = { menu: 'Your account', name: 'Your account', notes: 'Notes', dark: 'Dark mode', on: 'On', off: 'Off', signOut: 'Sign out', tab: 'Show your account button' };
const label = (k) => (typeof window !== 'undefined' && window.EN_FAB_LABELS && window.EN_FAB_LABELS[k]) || LABELS[k];

function icon(name) {
  const s = document.createElementNS(NS, 'svg');
  s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('fill', 'none'); s.setAttribute('stroke', 'currentColor');
  s.setAttribute('stroke-width', '2'); s.setAttribute('stroke-linecap', 'round'); s.setAttribute('stroke-linejoin', 'round');
  s.setAttribute('aria-hidden', 'true'); s.setAttribute('class', 'en-fab__ico');
  const p = document.createElementNS(NS, 'path'); p.setAttribute('d', PATHS[name]); s.appendChild(p);
  return s;
}
function el(tag, cls, attrs) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  for (const k in attrs || {}) e.setAttribute(k, attrs[k]);
  return e;
}

// The name is the text beside the picture, never the picture's own initials: take the element's direct text nodes.
export function nameOf(who) {
  const own = [...who.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join(' ').replace(/\s+/g, ' ').trim();
  return own || (who.textContent || '').replace(/\s+/g, ' ').trim();
}

function read(bar) {
  const who = bar.querySelector('.en-ab__who');
  const img = who && who.querySelector('img');
  return {
    who,
    name: who ? nameOf(who) : '',
    picture: img ? img.getAttribute('src') || '' : '',
    theme: bar.querySelector('.en-ab--theme'),
    exit: bar.querySelector('.en-ab--exit'),
    notes: document.querySelector('.en-appbar__tools .notesbtn, .en-appbar__tools .en-ab--notes, .en-appbar__tools button[aria-label="Notes"]'),
  };
}

function build(bar) {
  const root = el('div', 'en-fab', { 'data-state': 'shown' });
  const btn = el('button', 'en-fab__btn', { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false', 'aria-label': label('menu') });
  const face = el('span', 'en-fab__face'); btn.appendChild(face);
  const menu = el('div', 'en-fab__menu', { role: 'menu', 'aria-label': label('menu'), hidden: '' });
  const head = el('button', 'en-fab__row en-fab__row--name', { type: 'button', role: 'menuitem' });
  const headFace = el('span', 'en-fab__face en-fab__face--sm'); const headName = el('span', 'en-fab__rowname');
  head.append(headFace, headName);
  const notesRow = el('button', 'en-fab__row', { type: 'button', role: 'menuitem', 'data-fab': 'notes' });
  notesRow.append(icon('notes'), el('span', 'en-fab__rowname')); notesRow.lastChild.textContent = label('notes');
  const themeRow = el('button', 'en-fab__row', { type: 'button', role: 'menuitemcheckbox', 'data-fab': 'theme' });
  const themeState = el('span', 'en-fab__state');
  themeRow.append(icon('moon'), el('span', 'en-fab__rowname'), themeState); themeRow.children[1].textContent = label('dark');
  const exitRow = el('button', 'en-fab__row en-fab__row--exit', { type: 'button', role: 'menuitem', 'data-fab': 'exit' });
  exitRow.append(icon('exit'), el('span', 'en-fab__rowname')); exitRow.lastChild.textContent = label('signOut');
  menu.append(head, notesRow, themeRow, exitRow);
  const tab = el('button', 'en-fab__tab', { type: 'button', 'aria-label': label('tab'), 'data-fab': 'tab' });
  tab.appendChild(el('span', 'en-fab__tabbar', { 'aria-hidden': 'true' }));
  root.append(menu, btn, tab);

  let state = 'shown', timer = 0, info = read(bar);
  const dark = () => (document.documentElement.getAttribute('data-theme') || 'light') === 'dark';
  const paintFace = (node) => {
    node.textContent = '';
    if (info.picture) { const i = el('img', 'en-fab__img', { src: info.picture, alt: '' }); i.addEventListener('error', () => { node.textContent = initials(info.name); }); node.appendChild(i); }
    else node.textContent = initials(info.name);
  };
  const paint = () => {
    info = read(bar);
    paintFace(face); paintFace(headFace);
    headName.textContent = info.name || label('name');
    btn.setAttribute('aria-label', info.name || label('menu'));
    themeRow.setAttribute('aria-checked', String(dark()));
    themeState.textContent = dark() ? label('on') : label('off');
    notesRow.hidden = !info.notes; themeRow.hidden = !info.theme; exitRow.hidden = !info.exit;
  };
  const apply = (next) => {
    state = next;
    root.dataset.state = state;
    btn.setAttribute('aria-expanded', String(state === 'open'));
    menu.hidden = state !== 'open';
    if (state === 'hidden') { btn.inert = true; tab.inert = false; } else { btn.inert = false; tab.inert = true; }
    clearTimeout(timer);
    if (state === 'shown') timer = setTimeout(() => send('idle'), IDLE_MS);
    if (state === 'open') paint();
  };
  const send = (ev) => { const n = reduce(state, ev); if (n !== state) apply(n); else if (ev === 'toggle' || ev === 'tab') apply(n); };
  const poke = () => { if (state === 'shown') apply('shown'); };

  btn.addEventListener('click', () => send('toggle'));
  head.addEventListener('click', () => { send('close'); if (info.who) info.who.click(); });
  notesRow.addEventListener('click', () => { send('close'); if (info.notes) info.notes.click(); });
  themeRow.addEventListener('click', () => { if (info.theme) info.theme.click(); setTimeout(paint, 60); });
  exitRow.addEventListener('click', () => { send('close'); if (info.exit) info.exit.click(); });

  // the tab: a tap, or a pull toward the middle of the screen, brings the button back
  let x0 = null;
  tab.addEventListener('pointerdown', (e) => { x0 = e.clientX; });
  tab.addEventListener('pointermove', (e) => { if (x0 !== null && x0 - e.clientX > PULL_PX) { x0 = null; send('tab'); } });
  tab.addEventListener('pointerup', () => { if (x0 !== null) { x0 = null; send('tab'); } });
  tab.addEventListener('pointercancel', () => { x0 = null; });
  tab.addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); send('tab'); } });

  document.addEventListener('pointerdown', (e) => { if (state === 'open' && !root.contains(e.target)) send('close'); else poke(); }, true);
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && state === 'open') { send('close'); btn.focus(); } }, true);
  const last = new WeakMap();
  document.addEventListener('scroll', (e) => {
    const t = e.target === document ? document.scrollingElement : e.target;
    if (!t || t.scrollTop === undefined || root.contains(t)) return;
    const prev = last.get(t) ?? t.scrollTop;
    last.set(t, t.scrollTop);
    if (t.scrollTop - prev > SCROLL_PX) send('scroll-down');
  }, { capture: true, passive: true });

  // the app redraws its bar (Svelte, Frappe): keep the picture and name current
  new MutationObserver(() => { if (state !== 'hidden') paint(); }).observe(bar, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['src'] });

  paint(); apply('shown');
  root.send = send;
  return root;
}

export function start() {
  if (typeof document === 'undefined') return;
  const sweep = () => {
    const bar = document.querySelector('.en-appbar__user');
    const have = document.querySelector('.en-fab');
    if (bar && !have && document.body) document.body.appendChild(build(bar));
    else if (!bar && have) have.remove();
  };
  new MutationObserver(sweep).observe(document.documentElement, { childList: true, subtree: true });
  sweep();
}
if (typeof document !== 'undefined') { if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start); else start(); }

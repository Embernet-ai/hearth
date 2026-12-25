// The shortcuts sheet's logic, shared by the Svelte component and mirrored in the <en-shortcuts> web component (src/wc/ui-wc.js).
// Pure functions only, so they run under node's test runner. tests/shortcuts.test.mjs holds the two copies to the same answers.

const TEXT_TYPES = new Set(['', 'text', 'search', 'email', 'url', 'tel', 'password', 'number', 'date', 'datetime-local', 'month', 'time', 'week']);

// True when the key would land in a field a person is typing in: an input that takes text, a textarea, a select, or an editable region.
export function isTyping(el) {
  if (!el || typeof el !== 'object') return false;
  const tag = String(el.tagName || '').toUpperCase();
  if (tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (tag === 'INPUT') return TEXT_TYPES.has(String(el.type || '').toLowerCase());
  if (el.isContentEditable) return true;
  const role = el.getAttribute && el.getAttribute('role');
  if (role === 'textbox' || role === 'combobox' || role === 'searchbox') return true;
  return !!(el.closest && el.closest('[contenteditable=""], [contenteditable="true"]'));
}

// A terminal, a remote screen, a frame or a canvas keeps its own keys.
export function isOwned(el) {
  if (!el || typeof el !== 'object') return false;
  if (String(el.tagName || '').toUpperCase() === 'IFRAME') return true;
  return !!(el.closest && el.closest('.xterm, [data-kbd-skip], iframe, canvas, [role="application"]'));
}

// "?" opens the sheet, anywhere a person is not typing. Ctrl, Cmd and Alt with it belong to the browser.
export function isSheetKey(e) {
  if (!e || e.defaultPrevented || e.isComposing || e.key !== '?') return false;
  if (e.ctrlKey || e.metaKey || e.altKey) return false;
  return !isTyping(e.target) && !isOwned(e.target);
}

const NAMES = { escape: 'Esc', enter: 'Enter', delete: 'Del', backspace: 'Backspace', tab: 'Tab', arrowup: '\u2191', arrowdown: '\u2193', arrowleft: '\u2190', arrowright: '\u2192', ' ': 'Space', space: 'Space' };

// "mod+shift+z" as the key caps a person presses: Ctrl or Cmd, Shift, Z.
export function keyCaps(spec, mac) {
  return String(spec).split('+').map((p) => {
    const k = p.toLowerCase();
    if (k === 'mod') return mac ? 'Cmd' : 'Ctrl';
    if (k === 'alt') return mac ? 'Option' : 'Alt';
    if (k === 'shift') return 'Shift';
    return NAMES[k] || (p.length === 1 ? p.toUpperCase() : p);
  });
}

// A flat list of { keys, label, group } as the sheet's groups, in the order each group first appears.
export function groupShortcuts(list, fallback = 'On every screen') {
  const m = new Map();
  for (const s of list || []) {
    const g = s.group || fallback;
    if (!m.has(g)) m.set(g, []);
    m.get(g).push({ keys: s.keys, label: s.label });
  }
  return [...m.entries()].map(([title, items]) => ({ title, items }));
}

export const isMac = () => typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || '');

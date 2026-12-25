// The console's keyboard: one small module every screen leans on.
//
//  - An Escape stack. Every dialog, menu, popover and panel that opens registers a layer; Escape closes the top-most one
//    only and puts focus back on whatever opened it. A menu inside a dialog closes first, then the dialog.
//  - A typing guard. Letter shortcuts ("/", "?") never fire in an input, a textarea, a select, an editable region, a
//    terminal or a remote screen, and the browser and OS keys (Ctrl+W, Ctrl+T, Ctrl+L, F5, Alt+Left...) are never touched.
//  - A shortcut registry that feeds the "?" sheet: a screen registers what it answers while it is mounted, and the sheet
//    lists exactly that.
//  - Paste to upload. A screen that takes a file registers a paste target while it is open; Ctrl/Cmd+V with a file or an
//    image on the clipboard hands it over. Plain text paste is never intercepted.
//
// Nothing here reads the page except through the event it is handed, so it runs under node's test runner.

export interface KeyLike {
  key: string;
  ctrlKey?: boolean;
  metaKey?: boolean;
  altKey?: boolean;
  shiftKey?: boolean;
  isComposing?: boolean;
  defaultPrevented?: boolean;
  target?: unknown;
  preventDefault?: () => void;
  stopPropagation?: () => void;
}

interface ElLike {
  tagName?: string;
  isContentEditable?: boolean;
  type?: string;
  form?: unknown;
  closest?: (sel: string) => ElLike | null;
  getAttribute?: (n: string) => string | null;
  matches?: (sel: string) => boolean;
  focus?: () => void;
  isConnected?: boolean;
}

// Where keys belong to something else: a terminal, a remote desktop canvas, a frame, or anything a screen marks.
const OWNED = '.xterm, [data-kbd-skip], iframe, canvas, [role="application"]';

const TEXT_TYPES = new Set(['', 'text', 'search', 'email', 'url', 'tel', 'password', 'number', 'date', 'datetime-local', 'month', 'time', 'week']);

export function isEditable(target: unknown): boolean {
  const el = target as ElLike | null;
  if (!el || typeof el !== 'object') return false;
  const tag = (el.tagName ?? '').toUpperCase();
  if (tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (tag === 'INPUT') return TEXT_TYPES.has((el.type ?? '').toLowerCase());
  if (el.isContentEditable) return true;
  const role = el.getAttribute?.('role');
  return role === 'textbox' || role === 'combobox' || role === 'searchbox' || !!el.closest?.('[contenteditable=""], [contenteditable="true"]');
}

// A single-line text field (Enter there means "submit").
export function isSingleLine(target: unknown): boolean {
  const el = target as ElLike | null;
  if (!el || (el.tagName ?? '').toUpperCase() !== 'INPUT') return false;
  return TEXT_TYPES.has((el.type ?? '').toLowerCase());
}

export function isOwned(target: unknown): boolean {
  const el = target as ElLike | null;
  if (!el || typeof el !== 'object') return false;
  if ((el.tagName ?? '').toUpperCase() === 'IFRAME') return true;
  return !!el.closest?.(OWNED);
}

// ---- Escape stack ----------------------------------------------------------------------------------------------------

interface Layer {
  id: number;
  close: () => void;
  opener: ElLike | null;
}
let nextId = 1;
const layers: Layer[] = [];
let activeEl: () => unknown = () => (typeof document !== 'undefined' ? document.activeElement : null);

// For tests: where "the element that has focus" comes from.
export function setActiveSource(f: () => unknown): void {
  activeEl = f;
}

// Register something that Escape closes. Returns the function that takes it off again (call it when the thing closes by
// any other route, too). The element holding focus now is where focus goes back to.
export function layer(close: () => void): () => void {
  const l: Layer = { id: nextId++, close, opener: (activeEl() as ElLike | null) ?? null };
  layers.push(l);
  return () => {
    const i = layers.findIndex((x) => x.id === l.id);
    if (i >= 0) layers.splice(i, 1);
  };
}

export function layerDepth(): number {
  return layers.length;
}

// Close the top-most layer. True when there was one.
export function closeTop(): boolean {
  const l = layers.pop();
  if (!l) return false;
  l.close();
  const o = l.opener;
  if (o && o.isConnected !== false && typeof o.focus === 'function') o.focus();
  return true;
}

// ---- Shortcut registry ------------------------------------------------------------------------------------------------

export interface Shortcut {
  // "mod+k", "/", "?", "escape", "enter", "shift+enter". mod is Ctrl, or Cmd on a Mac.
  keys: string;
  // An i18n key for what it does (the sheet translates it).
  label: string;
  // An i18n key for the group it sits in; default is the screen's own.
  group?: string;
  // Called when the keys are pressed. A shortcut with no run is listed only (the browser or the control answers it).
  run?: (e: KeyLike) => void;
  // True to fire even while typing in a field (a modified key such as mod+s). Letters never do.
  whileTyping?: boolean;
  // Asked first: false leaves the key to the browser (mod+s with no form to save).
  when?: (e: KeyLike) => boolean;
}
interface Entry extends Shortcut { id: number }
const registry: Entry[] = [];

export function shortcut(s: Shortcut): () => void {
  const e: Entry = { ...s, id: nextId++ };
  registry.push(e);
  return () => {
    const i = registry.findIndex((x) => x.id === e.id);
    if (i >= 0) registry.splice(i, 1);
  };
}

export function shortcuts(): Shortcut[] {
  const seen = new Set<string>();
  const out: Shortcut[] = [];
  for (const e of registry) {
    const k = `${e.keys}|${e.label}`;
    if (seen.has(k)) continue;
    seen.add(k);
    out.push({ keys: e.keys, label: e.label, group: e.group });
  }
  return out;
}

export function matches(e: KeyLike, spec: string): boolean {
  const parts = spec.toLowerCase().split('+');
  const key = parts[parts.length - 1];
  const want = new Set(parts.slice(0, -1));
  const mod = !!(e.ctrlKey || e.metaKey);
  if (want.has('mod') !== mod) return false;
  if (!!e.altKey !== want.has('alt')) return false;
  // "?" is shift+/ on a US keyboard: the character is the spec, so shift is not compared for a symbol.
  const symbol = key.length === 1 && !/[a-z0-9]/.test(key);
  if (!symbol && !!e.shiftKey !== want.has('shift')) return false;
  return e.key.toLowerCase() === key || (key === 'escape' && e.key === 'Esc');
}

// What the global listener does for the keys that are the console's own. The shell sets these once.
export const actions: { palette?: () => void; sheet?: () => void; search?: () => boolean } = {};

function prevent(e: KeyLike): void {
  e.preventDefault?.();
}

// The one keydown handler. Returns what it did, for tests and for the page's own diagnostics.
export function dispatch(e: KeyLike): 'escape' | 'palette' | 'search' | 'sheet' | 'enter' | 'shortcut' | 'none' {
  if (e.defaultPrevented || e.isComposing || e.key === 'Process') return 'none';
  const owned = isOwned(e.target);
  const typing = isEditable(e.target);
  const mod = !!(e.ctrlKey || e.metaKey);

  if (e.key === 'Escape') {
    // Nothing open: Escape is the page's (a terminal or a remote screen uses it itself).
    if (layers.length === 0) return 'none';
    prevent(e);
    e.stopPropagation?.();
    closeTop();
    return 'escape';
  }

  if (owned) return 'none';

  if (mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k') {
    if (!actions.palette) return 'none';
    prevent(e);
    actions.palette();
    return 'palette';
  }

  // Registered shortcuts: letters only outside fields; modified ones may fire in a field when they say so.
  for (let i = registry.length - 1; i >= 0; i--) {
    const r = registry[i];
    if (!r.run || !matches(e, r.keys)) continue;
    if (r.when && !r.when(e)) continue;
    const modified = /(^|\+)(mod|alt)\+/.test(r.keys.toLowerCase());
    if (typing && !(modified && r.whileTyping)) continue;
    prevent(e);
    r.run(e);
    return 'shortcut';
  }

  if (mod || e.altKey) return 'none';

  if (!typing && e.key === '/') {
    prevent(e);
    if (actions.search?.()) return 'search';
    actions.palette?.();
    return actions.palette ? 'palette' : 'none';
  }
  if (!typing && e.key === '?') {
    if (!actions.sheet) return 'none';
    prevent(e);
    actions.sheet();
    return 'sheet';
  }

  // Enter in a single-line field inside a dialog presses the dialog's main button, the way a form does.
  if (e.key === 'Enter' && !e.shiftKey && isSingleLine(e.target)) {
    const el = e.target as ElLike;
    if (el.form) return 'none';
    if (el.getAttribute?.('aria-autocomplete') || el.getAttribute?.('list')) return 'none';
    const dlg = el.closest?.('dialog[open], [data-kbd-form]') as (ElLike & { querySelector?: (s: string) => (ElLike & { click?: () => void; disabled?: boolean }) | null }) | null;
    const btn = dlg?.querySelector?.('[data-kbd-submit]:not(:disabled), .btn-primary:not(:disabled)');
    if (btn?.click) {
      prevent(e);
      btn.click();
      return 'enter';
    }
  }
  return 'none';
}

// ---- Paste to upload -------------------------------------------------------------------------------------------------

export interface PasteTarget {
  // Called with the files that were pasted and this target accepts.
  // Return false when there is nowhere here to put them, and the next target is asked.
  onfiles: (files: File[]) => void | boolean;
  // A file input's accept string: ".csv,text/csv", "image/*". Empty takes any file.
  accept?: string;
}
interface PEntry extends PasteTarget { id: number }
const pasteTargets: PEntry[] = [];

export function pasteTarget(t: PasteTarget): () => void {
  const e: PEntry = { ...t, id: nextId++ };
  pasteTargets.push(e);
  // A screen that takes a pasted file says so on the "?" sheet.
  const listed = shortcut({ keys: 'mod+v', label: 'Paste a file or image to upload it' });
  return () => {
    const i = pasteTargets.findIndex((x) => x.id === e.id);
    if (i >= 0) pasteTargets.splice(i, 1);
    listed();
  };
}

export function accepts(accept: string | undefined, f: { name: string; type: string }): boolean {
  const list = (accept ?? '').split(',').map((s) => s.trim().toLowerCase()).filter(Boolean);
  if (!list.length) return true;
  const name = f.name.toLowerCase();
  const type = f.type.toLowerCase();
  return list.some((a) => (a.startsWith('.') ? name.endsWith(a) : a.endsWith('/*') ? type.startsWith(a.slice(0, -1)) : type === a));
}

export interface PasteLike {
  target?: unknown;
  clipboardData?: { files?: ArrayLike<File>; types?: ArrayLike<string>; getData?: (t: string) => string } | null;
  preventDefault?: () => void;
  defaultPrevented?: boolean;
}

// True when the paste was a file the top screen took. A paste that carries text into a field is left to the browser.
export function dispatchPaste(e: PasteLike): boolean {
  if (e.defaultPrevented || pasteTargets.length === 0) return false;
  const files = Array.from(e.clipboardData?.files ?? []);
  if (!files.length) return false;
  if (isOwned(e.target)) return false;
  const text = e.clipboardData?.getData?.('text/plain') ?? '';
  if (isEditable(e.target) && text.trim()) return false;
  for (let i = pasteTargets.length - 1; i >= 0; i--) {
    const t = pasteTargets[i];
    const ok = files.filter((f) => accepts(t.accept, f));
    if (!ok.length) continue;
    if (t.onfiles(ok) === false) continue;
    e.preventDefault?.();
    return true;
  }
  return false;
}

// A pasted image has no name ("image.png"); give it one that says when it was made.
export function nameClip(f: File, now = new Date()): File {
  if (f.name && f.name !== 'image.png' && f.name !== 'image.jpg') return f;
  const ext = (f.type.split('/')[1] || 'png').replace('jpeg', 'jpg');
  const stamp = now.toISOString().replace(/[-:]/g, '').replace(/\..*/, '').replace('T', '-');
  return new File([f], `pasted-${stamp}.${ext}`, { type: f.type });
}

// Install the page's listeners. Returns the function that removes them.
export function install(win: Window = window): () => void {
  const onKey = (e: KeyboardEvent) => void dispatch(e);
  const onPaste = (e: ClipboardEvent) => void dispatchPaste(e);
  win.addEventListener('keydown', onKey);
  win.addEventListener('paste', onPaste);
  return () => {
    win.removeEventListener('keydown', onKey);
    win.removeEventListener('paste', onPaste);
  };
}

// For tests: empty every stack.
export function reset(): void {
  layers.length = 0;
  registry.length = 0;
  pasteTargets.length = 0;
  actions.palette = actions.sheet = actions.search = undefined;
}

import { test, beforeEach } from 'node:test';
import assert from 'node:assert/strict';
import { layer, closeTop, layerDepth, dispatch, shortcut, shortcuts, matches, actions, reset, setActiveSource, pasteTarget, dispatchPaste, accepts, isEditable, isOwned } from './kbd.ts';

const el = (tagName, extra = {}) => ({ tagName, closest: () => null, getAttribute: () => null, ...extra });
const ev = (key, extra = {}) => ({ key, target: el('BODY'), preventDefault() { this.defaultPrevented = true; }, ...extra });
let focus;
beforeEach(() => { reset(); focus = { id: 'body', focus() { focus.got = this.id; }, isConnected: true }; setActiveSource(() => focus); });

test('Escape closes only the top-most layer and returns focus to its opener', () => {
  const log = [];
  const opener1 = { id: 'btn1', focus() { log.push('focus btn1'); }, isConnected: true };
  const opener2 = { id: 'btn2', focus() { log.push('focus btn2'); }, isConnected: true };
  setActiveSource(() => opener1);
  layer(() => log.push('dialog'));
  setActiveSource(() => opener2);
  layer(() => log.push('menu'));
  assert.equal(dispatch(ev('Escape')), 'escape');
  assert.deepEqual(log, ['menu', 'focus btn2']);
  assert.equal(dispatch(ev('Escape')), 'escape');
  assert.deepEqual(log, ['menu', 'focus btn2', 'dialog', 'focus btn1']);
  assert.equal(dispatch(ev('Escape')), 'none');
});

test('a layer removed by another route is not closed by Escape', () => {
  const off = layer(() => assert.fail('closed'));
  off();
  assert.equal(layerDepth(), 0);
  assert.equal(dispatch(ev('Escape')), 'none');
});

test('Escape works from inside an input (it closes the dialog around it)', () => {
  let closed = false;
  layer(() => (closed = true));
  assert.equal(dispatch(ev('Escape', { target: el('INPUT', { type: 'text' }) })), 'escape');
  assert.ok(closed);
});

test('Escape with nothing open is left to the page', () => {
  assert.equal(dispatch(ev('Escape')), 'none');
});

test('slash and question mark never fire while typing', () => {
  let n = 0;
  actions.palette = () => n++;
  actions.sheet = () => n++;
  for (const t of [el('INPUT', { type: 'text' }), el('TEXTAREA'), el('SELECT'), el('DIV', { isContentEditable: true }), el('DIV', { getAttribute: (a) => (a === 'role' ? 'textbox' : null) })]) {
    assert.equal(dispatch(ev('/', { target: t })), 'none');
    assert.equal(dispatch(ev('?', { target: t, shiftKey: true })), 'none');
  }
  assert.equal(n, 0);
});

test('slash and question mark never fire in a terminal, a remote canvas or a frame', () => {
  let n = 0;
  actions.palette = () => n++;
  actions.sheet = () => n++;
  const owned = [el('DIV', { closest: (s) => (s.includes('.xterm') ? {} : null) }), el('IFRAME'), el('CANVAS', { closest: () => ({}) })];
  for (const t of owned) {
    assert.ok(isOwned(t));
    assert.equal(dispatch(ev('/', { target: t })), 'none');
    assert.equal(dispatch(ev('?', { target: t, shiftKey: true })), 'none');
    assert.equal(dispatch(ev('k', { target: t, ctrlKey: true })), 'none');
  }
  assert.equal(n, 0);
});

test('a checkbox is not a text field, so slash works there', () => {
  assert.equal(isEditable(el('INPUT', { type: 'checkbox' })), false);
  actions.search = () => true;
  assert.equal(dispatch(ev('/', { target: el('INPUT', { type: 'checkbox' }) })), 'search');
});

test('Ctrl+K and Cmd+K open the palette, including from a text field', () => {
  let n = 0;
  actions.palette = () => n++;
  assert.equal(dispatch(ev('k', { ctrlKey: true })), 'palette');
  assert.equal(dispatch(ev('K', { metaKey: true, target: el('INPUT', { type: 'text' }) })), 'palette');
  assert.equal(n, 2);
});

test('slash focuses a search when the page has one, else opens the palette; question mark opens the sheet', () => {
  const log = [];
  actions.palette = () => log.push('palette');
  actions.sheet = () => log.push('sheet');
  actions.search = () => false;
  assert.equal(dispatch(ev('/')), 'palette');
  actions.search = () => (log.push('search'), true);
  assert.equal(dispatch(ev('/')), 'search');
  assert.equal(dispatch(ev('?', { shiftKey: true })), 'sheet');
  assert.deepEqual(log, ['palette', 'search', 'sheet']);
});

test('browser and OS keys are never taken', () => {
  actions.palette = () => assert.fail('palette');
  actions.sheet = () => assert.fail('sheet');
  for (const k of [['w', { ctrlKey: true }], ['t', { ctrlKey: true }], ['l', { ctrlKey: true }], ['r', { metaKey: true }], ['F5', {}], ['ArrowLeft', { altKey: true }], ['/', { ctrlKey: true }], ['?', { altKey: true }], ['Tab', {}]]) {
    assert.equal(dispatch(ev(k[0], k[1])), 'none', k[0]);
  }
});

test('composition (an IME) is never interrupted', () => {
  layer(() => assert.fail('closed'));
  assert.equal(dispatch(ev('Escape', { isComposing: true })), 'none');
});

test('registered shortcuts fire outside fields, and a modified one fires in a field only when it says so', () => {
  const log = [];
  shortcut({ keys: 'g', label: 'go', run: () => log.push('g') });
  shortcut({ keys: 'mod+s', label: 'save', run: () => log.push('s'), whileTyping: true });
  shortcut({ keys: 'mod+b', label: 'bold', run: () => log.push('b') });
  const input = el('INPUT', { type: 'text' });
  dispatch(ev('g'));
  dispatch(ev('g', { target: input }));
  dispatch(ev('s', { ctrlKey: true, target: input }));
  dispatch(ev('b', { ctrlKey: true, target: input }));
  assert.deepEqual(log, ['g', 's']);
});

test('the sheet lists what is registered, once, and drops it when the screen goes', () => {
  const off = shortcut({ keys: 'g', label: 'go' });
  shortcut({ keys: 'g', label: 'go' });
  assert.equal(shortcuts().length, 1);
  off();
  assert.equal(shortcuts().length, 1);
});

test('matches reads mod, shift and symbols', () => {
  assert.ok(matches({ key: 'k', ctrlKey: true }, 'mod+k'));
  assert.ok(matches({ key: 'k', metaKey: true }, 'mod+k'));
  assert.ok(!matches({ key: 'k' }, 'mod+k'));
  assert.ok(matches({ key: '?', shiftKey: true }, '?'));
  assert.ok(matches({ key: 'z', ctrlKey: true, shiftKey: true }, 'mod+shift+z'));
  assert.ok(!matches({ key: 'z', ctrlKey: true, shiftKey: true }, 'mod+z'));
});

test('Enter in a dialog field presses the dialog main button; not in a form, a list field, or a page field', () => {
  let clicked = 0;
  const btn = { click: () => clicked++ };
  const dlg = { querySelector: () => btn };
  const cl = (s) => (s.includes('dialog') ? dlg : null);
  const inDialog = el('INPUT', { type: 'text', closest: cl });
  assert.equal(dispatch(ev('Enter', { target: inDialog })), 'enter');
  assert.equal(clicked, 1);
  assert.equal(dispatch(ev('Enter', { target: el('INPUT', { type: 'text', form: {}, closest: cl }) })), 'none');
  assert.equal(dispatch(ev('Enter', { target: el('INPUT', { type: 'text', getAttribute: (a) => (a === 'list' ? 'x' : null), closest: cl }) })), 'none');
  assert.equal(dispatch(ev('Enter', { target: el('INPUT', { type: 'text' }) })), 'none');
  assert.equal(dispatch(ev('Enter', { target: el('TEXTAREA', { closest: cl }) })), 'none');
  assert.equal(dispatch(ev('Enter', { shiftKey: true, target: inDialog })), 'none');
  assert.equal(clicked, 1);
});

const file = (name, type) => ({ name, type });
const paste = (files, text = '', target = el('BODY')) => ({ target, clipboardData: { files, getData: () => text }, preventDefault() { this.defaultPrevented = true; } });

test('a pasted file goes to the top paste target that accepts it', () => {
  const got = [];
  pasteTarget({ onfiles: (f) => got.push(['any', f.length]) });
  pasteTarget({ accept: '.csv,text/csv', onfiles: (f) => got.push(['csv', f.length]) });
  const e1 = paste([file('a.csv', 'text/csv')]);
  assert.ok(dispatchPaste(e1));
  assert.ok(e1.defaultPrevented);
  const e2 = paste([file('shot.png', 'image/png')]);
  assert.ok(dispatchPaste(e2));
  assert.deepEqual(got, [['csv', 1], ['any', 1]]);
});

test('plain text paste is never intercepted, and a text paste into a field wins over a file', () => {
  pasteTarget({ onfiles: () => assert.fail('took it') });
  assert.equal(dispatchPaste(paste([], 'hello')), false);
  assert.equal(dispatchPaste(paste([file('c.png', 'image/png')], 'cell text', el('TEXTAREA'))), false);
});

test('no paste target registered, nothing happens; a paste inside a terminal or frame is left alone', () => {
  assert.equal(dispatchPaste(paste([file('c.png', 'image/png')])), false);
  pasteTarget({ onfiles: () => assert.fail('took it') });
  assert.equal(dispatchPaste(paste([file('c.png', 'image/png')], '', el('IFRAME'))), false);
});

test('accept matches extensions, exact types and wildcards', () => {
  assert.ok(accepts('.yml,.yaml,text/yaml', file('x.YAML', '')));
  assert.ok(accepts('image/*', file('p', 'image/webp')));
  assert.ok(!accepts('.csv', file('p.png', 'image/png')));
  assert.ok(accepts('', file('any', '')));
});

test('a shortcut whose when says no leaves the key to the browser', () => {
  let ran = 0;
  let ok = false;
  shortcut({ keys: 'mod+s', label: 'save', whileTyping: true, when: () => ok, run: () => ran++ });
  const e1 = ev('s', { ctrlKey: true });
  assert.equal(dispatch(e1), 'none');
  assert.ok(!e1.defaultPrevented);
  ok = true;
  assert.equal(dispatch(ev('s', { ctrlKey: true })), 'shortcut');
  assert.equal(ran, 1);
});

test('a paste target with nowhere to put the file passes it on', () => {
  const got = [];
  pasteTarget({ onfiles: () => got.push('under') });
  pasteTarget({ onfiles: () => false });
  const e = paste([file('a.png', 'image/png')]);
  assert.ok(dispatchPaste(e));
  assert.deepEqual(got, ['under']);
});

test('the next-unread key fires inside the composer, and a bare letter still does not', () => {
  const log = [];
  shortcut({ keys: 'alt+shift+arrowdown', label: 'next unread', whileTyping: true, run: () => log.push('next') });
  shortcut({ keys: 'j', label: 'a letter', run: () => log.push('j') });
  const box = el('TEXTAREA');
  assert.equal(dispatch(ev('ArrowDown', { altKey: true, shiftKey: true, target: box })), 'shortcut');
  assert.equal(dispatch(ev('j', { target: box })), 'none');
  assert.deepEqual(log, ['next']);
  assert.equal(dispatch(ev('ArrowDown', { shiftKey: true, target: box })), 'none', 'without Alt it is a text selection key');
});

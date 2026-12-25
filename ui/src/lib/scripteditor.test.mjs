// The script editor's colors and suggestions (internal/web/static/scripting.js): the tokenizer that paints the code and the suggestion list built from the API
// catalogue the server sends (internal/scripting/api.json). Run with: node --test src/lib/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';

const dir = new URL('../../../internal/', import.meta.url);
const source = fs.readFileSync(new URL('web/static/scripting.js', dir), 'utf8');
const api = JSON.parse(fs.readFileSync(new URL('scripting/api.json', dir), 'utf8'));
const win = { document: { createElement: () => ({}) }, fetch: () => {} };
vm.runInNewContext(source, { window: win, document: win.document, fetch: win.fetch, setTimeout, clearTimeout, console });
const E = win.HearthScripts.editor;
const words = (files) => E.hlWords(api, files);
// values made inside the script's own realm are compared by what they hold
const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

test('comments, strings, numbers, keywords and the API names are painted, and the rest is escaped', () => {
  const h = E.hlHTML('// note\nvar a = "x<y"; return Sheets.active() + 12;', words([]));
  assert.match(h, /<span class="hs-c">\/\/ note<\/span>/);
  assert.match(h, /<span class="hs-k">var<\/span>/);
  assert.match(h, /<span class="hs-s">&quot;|<span class="hs-s">"x&lt;y"<\/span>/);
  assert.match(h, /<span class="hs-k">return<\/span>/);
  assert.match(h, /<span class="hs-a">Sheets<\/span>/);
  assert.match(h, /<span class="hs-n">12<\/span>/);
  assert.ok(!/<y/.test(h), 'angle brackets in a string must be escaped');
});

test('a function being defined gets its own color, a block comment and JSDoc are kept whole, a regex is not read as division', () => {
  const src = '/**\n * @customfunction\n */\nfunction TRIPLE(x) { return x / 3; /* half */ }\nvar r = /a"b/g;';
  const h = E.hlHTML(src, words([{ name: 'Code.js', code: src }]));
  assert.match(h, /<span class="hs-d">\/\*\*\n \* @customfunction\n \*\/<\/span>/);
  assert.match(h, /<span class="hs-f">TRIPLE<\/span>/);
  assert.match(h, /<span class="hs-c">\/\* half \*\/<\/span>/);
  assert.match(h, /<span class="hs-r">\/a"b\/g<\/span>/);
});

test('the painted text is the typed text: removing the tags gives the code back', () => {
  const src = 'function f(a, b) {\n  // x & y\n  return `t ${a}` + \'q\' + 0x1f + a<b;\n}\n';
  const h = E.hlHTML(src, words([{ code: src }])).replace(/<[^>]+>/g, '').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&');
  assert.equal(h, src);
});

test('after a dot the list holds the methods of the thing before it', () => {
  const files = [{ name: 'Code.js', code: 'var sheet = Sheets.active().getActiveSheet();\nvar r = sheet.getRange("A1");' }];
  let s = E.suggest('Sheets.', api, files, false);
  same(s.items.map((i) => i.n), ['active']);
  s = E.suggest('Sheets.active().get', api, files, false);
  assert.ok(s.items.map((i) => i.n).includes('getActiveSheet') && !s.items.map((i) => i.n).includes('getValues'));
  s = E.suggest('sheet.getRange("A1").setB', api, files, false);
  same(s.items.map((i) => i.n), ['setBackground']);
  s = E.suggest('var r = sheet.getRange("A1");\nr.setVal', api, files, false);
  assert.ok(s.items.map((i) => i.n).includes('setValues') && s.items.map((i) => i.n).includes('setValue'));
  s = E.suggest('Docs.active().', api, files, false);
  assert.ok(s.items.map((i) => i.n).includes('append'));
  s = E.suggest('UI.menu("Inventory").', api, files, false);
  same(s.items.map((i) => i.n).sort(), ['add', 'item', 'separator']);
});

test('a word with no dot lists the API, the project\'s own functions and keywords; an unknown owner lists every method', () => {
  const files = [{ name: 'Code.js', code: 'function totalRow(a, b) { return a + b; }' }];
  let s = E.suggest('  Spr', api, files, false);
  same(s.items.map((i) => i.n), ['Spreadsheet', 'SpreadsheetApp']);
  s = E.suggest('tot', api, files, false);
  assert.equal(s.items[0].n, 'totalRow');
  assert.equal(s.items[0].sig, 'totalRow(a, b)');
  s = E.suggest('mystery.setV', api, files, false);
  assert.ok(s.items.map((i) => i.n).includes('setValue'));
  assert.equal(E.suggest('', api, files, false), null);
});

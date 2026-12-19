// The browser's copy of the text rules gives the same answers as internal/collab/text.go.
import fs from 'node:fs'
import vm from 'node:vm'
import assert from 'node:assert/strict'

const src = fs.readFileSync(new URL('../../internal/web/static/collab.js', import.meta.url), 'utf8')
const ctx = { window: { addEventListener() {}, removeEventListener() {} }, document: { addEventListener() {}, querySelectorAll: () => [] }, fetch() {}, setTimeout, clearTimeout, setInterval, clearInterval, Promise, console }
ctx.window.window = ctx.window
vm.createContext(ctx)
vm.runInContext(src, ctx)
const { Text } = ctx.window.HearthCollab
const vectors = JSON.parse(fs.readFileSync(new URL('../../internal/collab/testdata/text-vectors.json', import.meta.url), 'utf8'))
const norm = (op) => JSON.parse(JSON.stringify({ s: op.s || [] }))
const wire = (op) => ({ s: (op.s || []).map((x) => ({ p: x.p, d: x.d, i: x.i || '' })) })
let n = 0
for (const v of vectors) {
  assert.deepEqual(norm(Text.transform(wire(v.a), wire(v.b), true)), norm(wire(v.aOverB)), 'aOverB ' + JSON.stringify(v))
  assert.deepEqual(norm(Text.transform(wire(v.b), wire(v.a), false)), norm(wire(v.bOverA)), 'bOverA ' + JSON.stringify(v))
  const afterB = Text.apply(v.doc, wire(v.b))
  assert.equal(Text.apply(afterB, Text.transform(wire(v.a), wire(v.b), true)), v.result)
  n++
}
assert.equal(Text.apply('hello world', Text.diff('hello world', 'hello brave world')), 'hello brave world')
console.log('collab: ' + n + ' vectors agree with the server')

// The spreadsheet rules.
const sctx = { window: ctx.window, document: ctx.document, console }
vm.createContext(sctx)
vm.runInContext(fs.readFileSync(new URL('../../internal/web/static/sheets.js', import.meta.url), 'utf8'), sctx)
const S = ctx.window.HearthSheets
const sv = JSON.parse(fs.readFileSync(new URL('../../internal/collab/testdata/sheet-vectors.json', import.meta.url), 'utf8'))
const gridOf = (cells) => { const g = S.emptyGrid(); for (const [k, v] of Object.entries(cells)) g.cells[k] = { v }; return g }
const plainJSON = (x) => JSON.parse(JSON.stringify(x))
for (const f of sv.formulas) {
  const ev = new S.Eval(gridOf(f.cells))
  assert.equal(S.text(ev.cell(f.cell)), f.want, JSON.stringify(f))
}
for (const a of sv.applies) {
  assert.deepEqual(plainJSON(S.apply(gridOf(a.cells), a.op)), plainJSON(a.out), JSON.stringify(a.op))
}
for (const f of sv.filters || []) {
  const g = gridOf(f.cells)
  const hidden = Object.keys(S.filterHidden(g, f.filter, new S.Eval(g))).map(Number).sort((a, b) => a - b)
  assert.deepEqual(hidden, f.hidden || [], JSON.stringify(f.filter))
}
assert.equal(JSON.stringify(S.fillSeries(['1', '2', '3'], 3)), JSON.stringify(['4', '5', '6']))
assert.equal(JSON.stringify(S.fillSeries(['Mon'], 3)), JSON.stringify(['Tue', 'Wed', 'Thu']))
assert.equal(JSON.stringify(S.fillSeries(['Item 1'], 2)), JSON.stringify(['Item 2', 'Item 3']))
assert.equal(JSON.stringify(S.fillSeries(['2023-01-30', '2023-01-31'], 2)), JSON.stringify(['2023-02-01', '2023-02-02']))
assert.equal(JSON.stringify(S.fillSeries(['a', 'b'], 5)), JSON.stringify(['a', 'b', 'a', 'b', 'a']))
assert.equal(JSON.stringify(S.fillSeries(['December'], 2)), JSON.stringify(['January', 'February']))
assert.equal(JSON.stringify(S.fillSeries(['3', '2', '1'], 2)), JSON.stringify(['0', '-1']))
assert.equal(JSON.stringify(S.fillSeries(['Item 3'], 2, true)), JSON.stringify(['Item 2', 'Item 1']))
assert.equal(JSON.stringify(S.fillSeries(['Mon'], 2, true)), JSON.stringify(['Sun', 'Sat']))
assert.equal(JSON.stringify(S.fillSeries(['1', '2'], 3, true)), JSON.stringify(['0', '-1', '-2']))
assert.equal(JSON.stringify(S.fillSeries(['a', 'b'], 3, true)), JSON.stringify(['b', 'a', 'b']))
{
  // smart fill: split a name, join with a separator, take an email's local part, initials
  const eqJ = (a, b) => assert.equal(JSON.stringify(a), JSON.stringify(b))
  const names = [['John Smith'], ['Mary Ann Jones'], ['Li Wei'], ['Ada Lovelace']]
  eqJ(S.smartFill(names, ['John', '', '', '']), ['John', 'Mary', 'Li', 'Ada'])
  eqJ(S.smartFill(names, ['Smith', '', '', '']), ['Smith', 'Jones', 'Wei', 'Lovelace'])
  assert.equal(S.smartFill(names, ['', '', '', '']), null)
  eqJ(S.smartFill([['john@acme.com'], ['sara@beta.org']], ['JOHN', '']), ['JOHN', 'SARA'])
  eqJ(S.smartFill([['john@acme.com'], ['sara@beta.org']], ['acme.com', '']), ['acme.com', 'beta.org'])
  eqJ(S.smartFill([['John', 'Smith'], ['Mary', 'Jones'], ['Li', 'Wei']], ['Smith, John', '', '']), ['Smith, John', 'Jones, Mary', 'Wei, Li'])
  eqJ(S.smartFill([['John', 'Smith'], ['Mary', 'Jones'], ['Li', 'Wei']], ['J. Smith', '', '']), ['J. Smith', 'M. Jones', 'L. Wei'])
  eqJ(S.smartFill([['Widget-1042'], ['Gadget-77']], ['1042', '']), ['1042', '77'])
  eqJ(S.smartFill([['john smith'], ['mary jones']], ['John Smith', '']), ['John Smith', 'Mary Jones'])
}
assert.equal(S.shiftFormula('A1+$B$2+C3:D4', 2, 1), 'B3+$B$2+D5:E6')
for (const ch of sv.chains || []) {
  let g = gridOf(ch.cells)
  for (const op of ch.ops) g = S.apply(g, op)
  assert.deepEqual(plainJSON(g), plainJSON(ch.out), JSON.stringify(ch.ops))
}
for (const o of sv.over) {
  const norm = (op) => { const x = plainJSON(op); for (const k of Object.keys(x)) { if (!x[k] || (Array.isArray(x[k]) && !x[k].length)) delete x[k] } return x }
  assert.deepEqual(norm(S.transform(o.a, o.b)), norm(o.out), JSON.stringify(o))
}
console.log('sheets: ' + sv.formulas.length + ' formulas, ' + sv.applies.length + ' edits, ' + sv.over.length + ' rebases and ' + (sv.chains || []).length + ' edit chains agree with the server')

// The slide deck rules.
const dctx = { window: ctx.window, document: ctx.document, console }
vm.createContext(dctx)
vm.runInContext(fs.readFileSync(new URL('../../internal/web/static/deck.js', import.meta.url), 'utf8'), dctx)
const D = ctx.window.HearthDeck
const dv = JSON.parse(fs.readFileSync(new URL('../../internal/collab/testdata/deck-vectors.json', import.meta.url), 'utf8'))
const strip = (x) => { if (Array.isArray(x)) return x.map(strip); if (x && typeof x === 'object') { const o = {}; for (const [k, v] of Object.entries(x)) { if (v === false || v === '' || v === 0 || v === undefined || v === null) continue; o[k] = strip(v) } return o } return x }
let deck = D.parse(JSON.stringify(dv.start))
for (const a of dv.applies) {
  deck = D.apply(deck, a.op)
  assert.deepEqual(strip(plainJSON(deck)), strip(a.out), JSON.stringify(a.op))
}
console.log('deck: ' + dv.applies.length + ' edits agree with the server')

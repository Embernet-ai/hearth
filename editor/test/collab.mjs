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

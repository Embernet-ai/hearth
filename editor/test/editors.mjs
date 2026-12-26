// Who typed what: the edit log replayed gives each stretch of text its editor, through inserts and deletes by other people.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { Transform } from '@tiptap/pm/transform'
import { richExtensions } from '../src/rich-ext.js'
import { attribute, editorsIn, readSeen, writeSeen, unseenChange } from '../src/editors.js'

const schema = getSchema(richExtensions())
const doc0 = schema.nodeFromJSON({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'hello world' }] }] })
// a logged op is the steps of one edit
const opOf = (by, tr) => ({ by, op: { steps: tr.steps.map((s) => s.toJSON()) } })
let cur = doc0
const edit = (by, fn) => { const tr = new Transform(cur); fn(tr); cur = tr.doc; return opOf(by, tr) }
const ops = [
  edit('ann', (tr) => tr.insert(7, schema.text('BIG '))),              // hello BIG world: ann typed 7..11
  edit('ben', (tr) => tr.insert(9, schema.text('ZZ'))),                // inside ann's words: ben typed 9..11, ann keeps 7..9 and 11..13
  edit('ann', (tr) => tr.delete(1, 3)),                       // the first two original letters go, everything moves left by 2
]
assert.equal(cur.textContent, 'llo BIZZG world')
const ranges = attribute(ops, schema)
const by = (from, to) => editorsIn(ranges, from, to).map((x) => x.by + ':' + x.n).join(',')
// positions now: 1..: "llo " is original (1..5), BI 5..7 is ann, ZZ 7..9 is ben, G 9..10 is ann
assert.equal(by(1, 5), '', 'the opening words have no editor')
assert.equal(by(5, 7), 'ann:2')
assert.equal(by(7, 9), 'ben:2')
assert.equal(by(9, 10), 'ann:1')
assert.equal(by(5, 10), 'ann:3,ben:2', 'sorted by how much each typed')
assert.deepEqual(editorsIn([], 0, 10), [])
assert.deepEqual(attribute([{ by: 'x', op: { steps: [{ stepType: 'nope' }] } }], schema), [], 'a step it cannot read is skipped')
// the unseen dot
const mem = new Map(); const store = { getItem: (k) => (mem.has(k) ? mem.get(k) : null), setItem: (k, v) => mem.set(k, v) }
assert.equal(readSeen('d1', store), 0)
writeSeen('d1', 12, store); assert.equal(readSeen('d1', store), 12)
writeSeen('d1', 0, store); assert.equal(readSeen('d1', store), 12, 'zero is never written')
assert.equal(unseenChange(12, 15), true); assert.equal(unseenChange(12, 12), false); assert.equal(unseenChange(0, 15), false, 'a first visit has no dot')
console.log('editors ok')

// Suggesting mode: typing and deleting become marks that name their author, and accept and reject put the words right.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { EditorState, TextSelection } from '@tiptap/pm/state'
import { richExtensions } from '../src/rich-ext.js'
import { suggest, suggestions, resolve } from '../src/suggest.js'

const schema = getSchema(richExtensions())
const para = (t) => ({ type: 'paragraph', content: t ? [{ type: 'text', text: t }] : [] })
const start = (t) => EditorState.create({ schema, doc: schema.nodeFromJSON({ type: 'doc', content: [para(t)] }) })
const ann = { by: 'ann', name: 'Ann' }, bo = { by: 'bo', name: 'Bo' }
const view = (state) => ({ state, dispatch(tr) { this.state = this.state.apply(tr) } })
const text = (st, kind) => {
  let out = ''
  st.doc.descendants((n) => { if (n.isText && (!kind || n.marks.some((m) => m.type.name === kind))) out += n.text })
  return out
}
// the suggestion a typed edit becomes, applied the way the plugin applies it
const type = (v, who, at, str) => { const tr = v.state.tr.insertText(str, at); const m = suggest(v.state, tr, who); assert.ok(m, 'typing becomes a suggestion'); v.dispatch(m.tr); return m.cursor }
const del = (v, who, from, to) => { const tr = v.state.tr.delete(from, to); const m = suggest(v.state, tr, who); assert.ok(m, 'deleting becomes a suggestion'); v.dispatch(m.tr); return m.cursor }

// typing one letter at a time is one suggestion
let v = view(start('Hello world'))
let c = 12
for (const ch of ' now') c = type(v, ann, c, ch)
assert.equal(text(v.state), 'Hello world now')
assert.equal(text(v.state, 'suggestInsert'), ' now')
assert.equal(suggestions(v.state.doc).length, 1, 'one suggestion, not four')
assert.equal(suggestions(v.state.doc)[0].by, 'ann')

// deleting leaves the words in place, struck
del(v, bo, 1, 6)
assert.equal(text(v.state), 'Hello world now', 'the words are still there')
assert.equal(text(v.state, 'suggestDelete'), 'Hello')
assert.equal(suggestions(v.state.doc).length, 2)

// accept all by Bo: the deletion goes, Ann's insertion stays suggested
resolve(v, 'accept', (s) => s.by === 'bo')
assert.equal(text(v.state), ' world now')
assert.equal(suggestions(v.state.doc).length, 1)
// reject Ann's
resolve(v, 'reject', (s) => s.by === 'ann')
assert.equal(text(v.state), ' world')
assert.equal(suggestions(v.state.doc).length, 0)

// replace a selection: the old words are struck and the new ones follow
v = view(start('We ship on Friday'))
{
  const tr = v.state.tr.insertText('Monday', 12, 18)
  const m = suggest(v.state, tr, ann)
  v.dispatch(m.tr)
  assert.equal(text(v.state), 'We ship on FridayMonday')
  assert.equal(text(v.state, 'suggestDelete'), 'Friday')
  assert.equal(text(v.state, 'suggestInsert'), 'Monday')
  resolve(v, 'accept', () => true)
  assert.equal(text(v.state), 'We ship on Monday')
}
// reject all restores the original
v = view(start('We ship on Friday'))
v.dispatch(suggest(v.state, v.state.tr.insertText('Monday', 12, 18), ann).tr)
resolve(v, 'reject', () => true)
assert.equal(text(v.state), 'We ship on Friday')

// taking back your own suggested words just removes them
v = view(start('abc'))
type(v, ann, 4, 'XY')
del(v, ann, 4, 6)
assert.equal(text(v.state), 'abc')
assert.equal(suggestions(v.state.doc).length, 0)
console.log('suggest: typing, deleting, replacing, accept and reject by person all hold')

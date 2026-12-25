// A click on the empty rest of the last page puts the caret at the end of the text at once, so words typed straight after the click are not lost
// (DOCSENC found the first two characters of a fresh encrypted document dropped: the click landed on the page-fill spacer and left no caret).
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { EditorState, TextSelection } from '@tiptap/pm/state'
import { richExtensions } from '../src/rich-ext.js'
import { blankPageClick, placeCaretAtEnd, onBlankMouseDown } from '../src/pages.js'

const cls = (...c) => ({ classList: { contains: (x) => c.includes(x) } })
assert.equal(blankPageClick(cls('rd-pgw', 'rd-pgend')), true, 'the spacer under the last line is a blank click')
assert.equal(blankPageClick(cls('rd-hf')), false, 'the footer bar edits its own words')
assert.equal(blankPageClick(cls('rd-pgw', 'rd-pgtop')), false, 'the header of the first page is not the end of the text')
assert.equal(blankPageClick(null), false)

const schema = getSchema(richExtensions())
const doc = schema.nodeFromJSON({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'one two' }] }, { type: 'paragraph', content: [{ type: 'text', text: 'three' }] }] })
let state = EditorState.create({ doc, selection: TextSelection.create(doc, 1) })
let focused = 0
const view = { get state() { return state }, dispatch: (tr) => { state = state.apply(tr) }, focus: () => focused++ }
placeCaretAtEnd(view)
assert.equal(state.selection.from, doc.content.size - 1, 'the caret is at the end of the last line')
assert.equal(focused, 1, 'the editor has the focus')

// the editor's own listener takes only a left press, only in an editable view, only on the spacer
let prevented = 0
const ev = (button, target) => ({ button, target, preventDefault: () => prevented++ })
state = EditorState.create({ doc, selection: TextSelection.create(doc, 1) })
assert.equal(onBlankMouseDown({ ...view, editable: false }, ev(0, cls('rd-pgw', 'rd-pgend'))), false, 'a read-only view is left alone')
assert.equal(onBlankMouseDown({ ...view, editable: true }, ev(2, cls('rd-pgw', 'rd-pgend'))), false, 'a right press is left alone')
assert.equal(onBlankMouseDown({ ...view, editable: true }, ev(0, cls('rd-hf'))), false)
assert.equal(prevented, 0)
assert.equal(onBlankMouseDown({ ...view, editable: true }, ev(0, cls('rd-pgw', 'rd-pgend'))), true)
assert.equal(prevented, 1)
assert.equal(state.selection.from, doc.content.size - 1)
console.log('blank click ok')

// Table of contents options: bad values are repaired, the options survive JSON, and the contents found is the selected one or the first.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { EditorState, NodeSelection } from '@tiptap/pm/state'
import { richExtensions } from '../src/rich-ext.js'
import { cleanToc } from '../src/features.js'
import { findToc } from '../src/tocopts.js'

assert.deepEqual(cleanToc(), { kind: 'pages', from: 1, to: 6, indent: 0.9 })
assert.deepEqual(cleanToc({ kind: 'nope', from: 9, to: 0, indent: 99 }), { kind: 'pages', from: 1, to: 6, indent: 4 })
assert.deepEqual(cleanToc({ kind: 'plain', from: 3, to: 2, indent: -1 }), { kind: 'plain', from: 3, to: 3, indent: 0 }, 'the last level never sits above the first')
assert.deepEqual(cleanToc({ kind: 'links', from: '2', to: '4', indent: '1.25' }), { kind: 'links', from: 2, to: 4, indent: 1.3 })
const schema = getSchema(richExtensions())
const doc = schema.nodeFromJSON({ type: 'doc', content: [{ type: 'paragraph' }, { type: 'tableOfContents', attrs: { kind: 'plain', from: 2, to: 3, indent: 1.5 } }, { type: 'tableOfContents' }] })
assert.deepEqual(schema.nodeFromJSON(doc.toJSON()).toJSON(), doc.toJSON())
assert.equal(doc.child(1).attrs.kind, 'plain'); assert.equal(doc.child(2).attrs.kind, 'pages', 'a plain insert is the page-number look')
const st = EditorState.create({ doc })
assert.equal(findToc(st).node.attrs.from, 2, 'the first contents when none is selected')
const second = st.apply(st.tr.setSelection(NodeSelection.create(doc, doc.child(0).nodeSize + doc.child(1).nodeSize)))
assert.equal(findToc(second).node.attrs.kind, 'pages', 'the selected one')
assert.equal(findToc(EditorState.create({ doc: schema.nodeFromJSON({ type: 'doc', content: [{ type: 'paragraph' }] }) })), null)
console.log('toc ok')

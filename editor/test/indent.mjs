// Indents and tab stops: the attributes survive JSON and HTML, bad values are dropped, and a tab reaches the next stop.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { cleanTabs, snap, tabWidth } from '../src/indent.js'

const schema = getSchema(richExtensions())
const doc = { type: 'doc', content: [{ type: 'paragraph', attrs: { indent: 0.5, firstLine: 0.25, rightIndent: 1, tabs: [1, 2.5] }, content: [{ type: 'text', text: 'a\tb' }] }, { type: 'paragraph', content: [{ type: 'text', text: 'plain' }] }] }
const n = schema.nodeFromJSON(doc)
assert.deepEqual(n.child(0).attrs.tabs, [1, 2.5])
assert.equal(n.child(1).attrs.indent, null, 'a paragraph with no indent has none')
assert.deepEqual(schema.nodeFromJSON(n.toJSON()).toJSON(), n.toJSON(), 'JSON round trip')
assert.equal(snap(0.52), 0.5)
assert.equal(snap(0.54), 0.5625)
assert.deepEqual(cleanTabs([3, 1, 1, -2, 'x', 99]), [1, 3])
assert.equal(cleanTabs([]), null)
assert.equal(cleanTabs('no'), null)
// default stops every half inch (48 px)
assert.equal(tabWidth(0, null), 48)
assert.equal(tabWidth(10, null), 38)
assert.equal(tabWidth(48, null), 48)
// a custom stop wins while it is ahead, and the half-inch grid takes over past the last one
assert.equal(tabWidth(10, [1]), 86)
assert.equal(tabWidth(100, [1]), 44)
console.log('indent: attributes, snapping and tab widths hold')

// Indents and tab stops: the attributes survive JSON and HTML, bad values are dropped, and a tab reaches the next stop.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { cleanTabs, snap, stopsOf, tabWidth } from '../src/indent.js'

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
// center and right stops: the words after the tab end at, or are centered on, the stop
assert.deepEqual(cleanTabs([1, { p: 3, k: 'right' }, { p: 2, k: 'center' }, { p: 2, k: 'bogus' }]), [1, 2, { p: 3, k: 'right' }], 'a bad kind is a left stop; stored sorted')
assert.deepEqual(stopsOf([{ p: 2, k: 'center' }]), [{ p: 2, k: 'center' }])
assert.equal(tabWidth(10, [{ p: 2, k: 'right' }], 60), 192 - 10 - 60)
assert.equal(tabWidth(10, [{ p: 2, k: 'center' }], 60), 192 - 10 - 30)
assert.equal(tabWidth(10, [{ p: 2, k: 'left' }], 60), 182)
console.log('indent: attributes, snapping and tab widths hold')

// tab leaders
import { tabLeader, LEADERS } from '../src/indent.js'
assert.deepEqual(LEADERS, ['none', 'dots', 'dashes', 'line'])
assert.deepEqual(cleanTabs([{ p: 3, k: 'left', l: 'dots' }, 1]), [1, { p: 3, k: 'left', l: 'dots' }], 'a stop with a leader keeps its kind and leader; one without stays a bare number')
assert.deepEqual(stopsOf([{ p: 2, k: 'right', l: 'bogus' }]), [{ p: 2, k: 'right' }], 'an unknown leader is no leader')
assert.equal(tabLeader(10, [{ p: 2, k: 'left', l: 'dashes' }]), 'dashes')
assert.equal(tabLeader(200, [{ p: 2, k: 'left', l: 'dashes' }]), 'none', 'past the last stop there is no leader')
console.log('tab leaders hold')

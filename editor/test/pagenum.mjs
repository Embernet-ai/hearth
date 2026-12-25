// Header and footer margins, removal, and page number words: bad values are repaired, a section's margins survive JSON, the number words come out clean.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { pageOf } from '../src/layout-nodes.js'
import { withoutNumber } from '../src/pagenum.js'

const p = pageOf({ attrs: { page: { header: { margin: 99, off: 1 }, footer: { margin: -2 } } } })
assert.equal(p.header.margin, 5, 'a margin is held to five inches')
assert.equal(p.footer.margin, 0)
assert.equal(p.header.off, true)
assert.equal(pageOf({ attrs: {} }).footer.margin, 0.5, 'a new document puts the footer half an inch from the edge')
assert.equal(pageOf({ attrs: {} }).footer.off, false)
assert.equal(withoutNumber('Plant manual  Page {page} of {pages}'), 'Plant manual')
assert.equal(withoutNumber('{page}'), '')
assert.equal(withoutNumber('Draft {PAGE}/{PAGES}'), 'Draft /')
const schema = getSchema(richExtensions())
const n = schema.nodeFromJSON({ type: 'doc', content: [{ type: 'sectionBreak', attrs: { hmargin: 0.25, fmargin: 1 } }, { type: 'paragraph' }] })
assert.equal(n.child(0).attrs.hmargin, 0.25)
assert.deepEqual(schema.nodeFromJSON(n.toJSON()).toJSON(), n.toJSON(), 'JSON round trip')
assert.equal(schema.nodeFromJSON({ type: 'doc', content: [{ type: 'sectionBreak' }, { type: 'paragraph' }] }).child(0).attrs.hmargin, null, 'no margin means the document default')
console.log('pagenum ok')
import { NAMES, SYMBOL_GROUPS } from '../src/symbols.js'
assert.equal(NAMES.alpha, 'α')
assert.equal(NAMES.rightarrow, '→')
assert.equal(NAMES.frac, undefined, 'a command that needs arguments is not a typed symbol name')
assert.deepEqual(SYMBOL_GROUPS.map((g) => g[0]), ['Greek letters', 'Operators', 'Relations', 'Math operators', 'Arrows'])
console.log('symbols ok')
import { cleanRate, cleanSize, cleanColor, readTime } from '../src/listen.js'
assert.equal(cleanRate('9'), 1)
assert.equal(cleanRate('1.5'), 1.5)
assert.equal(cleanSize('x'), 'm')
assert.equal(cleanColor('#ABCDEF'), '#abcdef')
assert.equal(cleanColor('red'), '')
assert.equal(readTime(Array(150).fill('w').join(' '), 1), '1 min')
assert.equal(readTime(Array(150).fill('w').join(' '), 2), '30 sec')
console.log('listen ok')

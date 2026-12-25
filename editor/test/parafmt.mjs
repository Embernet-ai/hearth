// Paragraph borders, shading, keeps, single lines, case change and letter spacing: the attributes survive JSON, bad values are dropped.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { cleanBorder, cleanShade, cleanPad, borderCss, recase } from '../src/indent.js'

const schema = getSchema(richExtensions())
const doc = { type: 'doc', content: [{ type: 'paragraph', attrs: { keepNext: true, keepLines: true, singles: true, pb: { s: 'tbm', w: 2, k: 'dashed', c: '#FF0000' }, pshade: '#fff2cc', ppad: 4 }, content: [{ type: 'text', text: 'x', marks: [{ type: 'letterSpacing', attrs: { pt: 1.5 } }] }] }, { type: 'paragraph', content: [{ type: 'text', text: 'plain' }] }] }
const n = schema.nodeFromJSON(doc)
assert.equal(n.child(0).attrs.keepNext, true)
assert.equal(n.child(1).attrs.keepLines, null, 'a plain paragraph keeps nothing')
assert.deepEqual(schema.nodeFromJSON(n.toJSON()).toJSON(), n.toJSON(), 'JSON round trip')
assert.deepEqual(cleanBorder({ s: 'xtt', w: 99, k: 'wavy', c: 'red' }), { s: 't', w: 6, k: 'solid', c: '#000000' }, 'bad width, style and color are repaired')
assert.equal(cleanBorder({ s: 'x' }), null, 'no real side is no border')
assert.equal(cleanBorder('top'), null)
assert.equal(cleanShade('red'), null)
assert.equal(cleanShade('#ABCDEF'), '#abcdef')
assert.equal(cleanPad(-1), null)
assert.equal(cleanPad(100), 36)
assert.equal(borderCss({ s: 'tm', w: 1, k: 'dotted', c: '#00ff00' }), 'border-top:1px dotted #00ff00;--pbm:1px dotted #00ff00')
assert.equal(recase('plant NOTES', 'lower'), 'plant notes')
assert.equal(recase('plant notes', 'upper'), 'PLANT NOTES')
assert.equal(recase("the pump's o-ring, in x2 units", 'title'), "The Pump's O-Ring, In X2 Units")
console.log('parafmt: attributes, repairs and case change hold')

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

// pictures: adjustments; tables: alignment, vertical alignment and padding
import { adjustOf, adjustCss, RECOLORS } from '../src/extras2.js'
assert.equal(adjustOf({ tr: 0, br: 0, ct: 0, rc: 'none' }), null, 'no adjustment is none')
assert.deepEqual(adjustOf({ tr: 500, br: -500, ct: 20, rc: 'sepia' }), { tr: 100, br: -100, ct: 20, rc: 'sepia' }, 'values are clamped')
assert.equal(adjustOf({ rc: 'bogus' }), null)
assert.equal(adjustCss({ tr: 25, br: 50, ct: -50, rc: 'grayscale' }), 'filter:brightness(1.5) contrast(0.5) grayscale(1);opacity:0.75')
assert.equal(RECOLORS.length, 4)
const tdoc = { type: 'doc', content: [{ type: 'table', attrs: { talign: 'center' }, content: [{ type: 'tableRow', content: [{ type: 'tableCell', attrs: { valign: 'middle', pad: 12 }, content: [{ type: 'paragraph' }] }] }] }, { type: 'paragraph', content: [{ type: 'image', attrs: { src: 'https://x.test/a.png', adjust: { tr: 10, br: 0, ct: 0, rc: 'invert' } } }] }] }
const tn = schema.nodeFromJSON(tdoc)
assert.equal(tn.child(0).attrs.talign, 'center')
assert.equal(tn.child(0).child(0).child(0).attrs.valign, 'middle')
assert.equal(tn.child(0).child(0).child(0).attrs.pad, 12)
assert.deepEqual(schema.nodeFromJSON(tn.toJSON()).toJSON(), tn.toJSON())
console.log('parafmt: picture adjustments and table properties hold')

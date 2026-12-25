// Font weight, font search and More fonts: weight is a clean mark that survives JSON, the search matches any words in any order, and a person's own fonts are kept.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { cleanWeight, WEIGHTS, searchFonts, MORE_FONTS, myFonts, saveMyFonts, DEFAULT_FONTS } from '../src/fonts.js'

assert.equal(cleanWeight(300), 300); assert.equal(cleanWeight('640'), 600); assert.equal(cleanWeight(0), 0); assert.equal(cleanWeight(1200), 0); assert.equal(cleanWeight('x'), 0)
assert.deepEqual(WEIGHTS.map((w) => w[0]), [100, 200, 300, 400, 500, 600, 700, 800, 900])
const schema = getSchema(richExtensions())
const n = schema.nodeFromJSON({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Light', marks: [{ type: 'fontWeight', attrs: { w: 300 } }] }] }] })
assert.deepEqual(schema.nodeFromJSON(n.toJSON()).toJSON(), n.toJSON(), 'weight survives JSON')
assert.equal(n.firstChild.firstChild.marks[0].attrs.w, 300)
assert.deepEqual(searchFonts('mono', MORE_FONTS).map((f) => f[0]).includes('Consolas'), true, 'a kind is searchable')
assert.deepEqual(searchFonts('new courier', MORE_FONTS).map((f) => f[0]), ['Courier New'], 'words in any order')
assert.equal(searchFonts('zzz', MORE_FONTS).length, 0)
const mem = new Map(); const store = { getItem: (k) => (mem.has(k) ? mem.get(k) : null), setItem: (k, v) => mem.set(k, v) }
assert.deepEqual(myFonts(store), DEFAULT_FONTS)
saveMyFonts([...DEFAULT_FONTS, 'Garamond', 'Not a real font'], store)
assert.deepEqual(myFonts(store), [...DEFAULT_FONTS, 'Garamond'], 'only listed families are kept, and only once')
mem.set('hearth:myfonts', '{bad'); assert.deepEqual(myFonts(store), DEFAULT_FONTS, 'a broken list is ignored')
console.log('fonts ok')

// Copy the pictures: up to 50 of them, in order, from a selection or the whole document
import { getSchema as gs } from '@tiptap/core'
import { picturesIn, MAX_PICTURES } from '../src/pictures.js'
{
  const sch = gs(richExtensions())
  const img = (n) => ({ type: 'image', attrs: { src: '/files/x' + n + '.png' } })
  const mk = (n) => sch.nodeFromJSON({ type: 'doc', content: Array.from({ length: n }, (_, i) => ({ type: 'paragraph', content: [{ type: 'text', text: 'p' + i }, img(i)] })) })
  const d = mk(60)
  const all = picturesIn(d, 0, d.content.size)
  assert.equal(all.nodes.length, MAX_PICTURES); assert.equal(all.more, true); assert.equal(all.nodes[0].attrs.src, '/files/x0.png'); assert.equal(all.nodes[49].attrs.src, '/files/x49.png')
  const few = picturesIn(mk(3), 0, mk(3).content.size)
  assert.equal(few.nodes.length, 3); assert.equal(few.more, false)
  assert.equal(picturesIn(sch.nodeFromJSON({ type: 'doc', content: [{ type: 'paragraph' }] }), 0, 2).nodes.length, 0)
}

import { creditFor } from '../src/picsearch.js'
assert.equal(creditFor({ title: 'Conveyor', by: 'Ann Lee', license: 'CC BY-SA 4.0' }), 'Conveyor. Picture: Ann Lee, CC BY-SA 4.0, Openverse')
assert.equal(creditFor({ title: 'Belt' }), 'Belt. Picture: Openverse')
assert.equal(creditFor({}), 'Picture. Picture: Openverse')

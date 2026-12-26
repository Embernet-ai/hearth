// Moving a row or a column: the cells travel whole, merged tables are left alone, bad places are refused.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { isPlain, moveRowIn, moveColIn } from '../src/tablemove.js'

const schema = getSchema(richExtensions())
const cell = (t, extra) => ({ type: 'tableCell', attrs: extra || {}, content: [{ type: 'paragraph', content: [{ type: 'text', text: t }] }] })
const table = (rows) => schema.nodeFromJSON({ type: 'table', content: rows.map((r) => ({ type: 'tableRow', content: r.map((c) => (typeof c === 'string' ? cell(c) : c)) })) })
const grid = (t) => { const out = []; t.forEach((r) => { const row = []; r.forEach((c) => row.push(c.textContent)); out.push(row) }); return out }

const t = table([['a1', 'b1', 'c1'], ['a2', 'b2', 'c2'], ['a3', 'b3', 'c3']])
assert.ok(isPlain(t))
assert.deepEqual(grid(moveRowIn(t, 0, 2)), [['a2', 'b2', 'c2'], ['a3', 'b3', 'c3'], ['a1', 'b1', 'c1']])
assert.deepEqual(grid(moveRowIn(t, 2, 1)), [['a1', 'b1', 'c1'], ['a3', 'b3', 'c3'], ['a2', 'b2', 'c2']])
assert.deepEqual(grid(moveColIn(t, 0, 2)), [['b1', 'c1', 'a1'], ['b2', 'c2', 'a2'], ['b3', 'c3', 'a3']])
assert.deepEqual(grid(moveColIn(t, 2, 0)), [['c1', 'a1', 'b1'], ['c2', 'a2', 'b2'], ['c3', 'a3', 'b3']])
assert.equal(moveRowIn(t, 1, 1), null, 'no move is no change')
assert.equal(moveRowIn(t, 0, 3), null, 'past the end is refused')
assert.equal(moveColIn(t, -1, 1), null)
const merged = table([[cell('x', { colspan: 2 })], ['a', 'b']])
assert.equal(isPlain(merged), false); assert.equal(moveRowIn(merged, 0, 1), null, 'merged cells stay put'); assert.equal(moveColIn(merged, 0, 1), null)
const ragged = table([['a', 'b'], ['c']]); assert.equal(isPlain(ragged), false)
console.log('table move ok')

// text wrapped around a table, and the quick layouts
import { tableWrapCss, cleanMargin, LAYOUTS } from '../src/extras2.js'
assert.equal(tableWrapCss({}), ''); assert.equal(tableWrapCss({ twrap: 'center' }), '')
assert.equal(tableWrapCss({ twrap: 'left', tmargin: 12 }), 'float:left;margin:0 12px 12px 0')
assert.equal(tableWrapCss({ twrap: 'right' }), 'float:right;margin:0 0 8px 8px', 'eight pixels of room unless told')
assert.equal(cleanMargin(99), 48); assert.equal(cleanMargin(-4), 0); assert.equal(cleanMargin('x'), null)
assert.deepEqual(Object.keys(LAYOUTS), ['plain', 'grid', 'banded', 'lines'])
assert.equal(LAYOUTS.banded.cell(0, true).shade, '#d9e2f3'); assert.equal(LAYOUTS.banded.cell(1, false).shade, '#f3f6fb'); assert.equal(LAYOUTS.banded.cell(2, false).shade, null)
assert.equal(LAYOUTS.plain.cell(3, false).border.style, 'none')

// a grip names the table by a position inside it, wherever that is
import { tableAround } from '../src/tablemove.js'
{
  const d = schema.node('doc', null, [schema.nodeFromJSON({ type: 'paragraph', content: [{ type: 'text', text: 'before' }] }), table([['a', 'b'], ['c', 'd']])])
  const at = d.child(0).nodeSize
  assert.equal(tableAround(d, at + 1).pos, at, 'between the table and its first row')
  assert.equal(tableAround(d, at + 4).node.childCount, 2, 'inside a cell')
  assert.equal(tableAround(d, 2), null, 'in the paragraph there is no table')
}

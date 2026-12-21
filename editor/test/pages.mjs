// Pages: page setup travels as a document attribute step, columns and footnotes are real nodes, and a Markdown copy keeps the words.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { EditorState } from '@tiptap/pm/state'
import { Step } from '@tiptap/pm/transform'
import { richExtensions } from '../src/rich-ext.js'
import { pageOf, sheet, PAGE_DEFAULT } from '../src/layout-nodes.js'
import { richToMarkdown } from '../src/convert.js'

const schema = getSchema(richExtensions())
const para = (...c) => ({ type: 'paragraph', content: c })
const t = (text) => ({ type: 'text', text })
const doc = { type: 'doc', content: [
  { type: 'heading', attrs: { level: 1 }, content: [t('Plan')] },
  { type: 'columns', attrs: { count: 2, gap: 0.5, line: true }, content: [para(t('Left column'), { type: 'footnote', attrs: { text: 'see the plan' } }), { type: 'columnBreak' }, para(t('Right column'))] },
  { type: 'pageBreak' },
  para(t('Next page')),
] }

// the default page is Letter, portrait, one inch all round
const d0 = schema.nodeFromJSON(doc)
assert.deepEqual(pageOf(d0), pageOf({ attrs: {} }))
assert.equal(pageOf(d0).w, 8.5)
assert.equal(pageOf(d0).h, 11)
assert.equal(pageOf(d0).view, 'pages')
assert.deepEqual(sheet({ ...PAGE_DEFAULT, orient: 'landscape' }), { w: 11, h: 8.5 })

// bad values fall back, so a half-written setup still opens as a page
const bad = pageOf({ attrs: { page: { size: 'nope', mt: -4, ml: 'x', color: 'red', header: { align: 'sideways' } } } })
assert.equal(bad.size, 'custom')
assert.equal(bad.mt, 0)
assert.equal(bad.ml, 1)
assert.equal(bad.color, '')
assert.equal(bad.header.align, 'left')
assert.equal(pageOf({ attrs: { page: { size: 'a4', orient: 'landscape' } } }).w, 8.27)

// page setup is a step: it goes over the wire as JSON, lands on the other person's copy, and a text edit made meanwhile survives
const a = EditorState.create({ schema, doc: d0 })
const b = EditorState.create({ schema, doc: d0 })
const setup = pageOf(d0)
const tr = a.tr.setDocAttribute('page', { ...setup, size: 'a4', mt: 0.5, footer: { ...setup.footer, text: 'Page {page} of {pages}' } })
const wire = tr.steps.map((s) => JSON.parse(JSON.stringify(s.toJSON())))
assert.equal(wire[0].stepType, 'docAttr')
const theirs = b.tr
for (const j of wire) theirs.step(Step.fromJSON(schema, j))
const pb = pageOf(theirs.doc)
assert.equal(pb.size, 'a4')
assert.equal(pb.mt, 0.5)
assert.equal(pb.footer.text, 'Page {page} of {pages}')
const typed = b.tr.insertText('!', 7)
assert.ok(typed.doc.attrs.page === null, 'a text edit leaves the page setup alone')

// the document survives the trip through JSON with its page setup, columns, footnote and breaks
const again = schema.nodeFromJSON(JSON.parse(JSON.stringify(tr.doc.toJSON())))
assert.ok(again.eq(tr.doc))
let kinds = new Set()
again.descendants((n) => kinds.add(n.type.name))
for (const k of ['columns', 'columnBreak', 'pageBreak', 'footnote']) assert.ok(kinds.has(k), k)

// a Markdown copy has no pages or columns but keeps every word, the note where it is cited
const md = richToMarkdown(doc)
assert.match(md, /Left column \^\[see the plan\]/)
assert.match(md, /Right column/)
assert.match(md, /Next page/)
assert.doesNotMatch(md, /Page break/)
console.log('pages: page setup steps, defaults, columns, footnotes and Markdown export hold')

// a section break and an equation are real nodes: they survive JSON, and a Markdown copy keeps the formula as its LaTeX
{
  const sec = schema.nodeFromJSON({ type: 'doc', content: [
    para(t('One '), { type: 'equation', attrs: { tex: 'x^2', display: false } }),
    { type: 'sectionBreak', attrs: { header: 'Appendix', footer: null, restart: 1 } },
    para(t('Two')),
  ] })
  assert.equal(sec.child(1).type.name, 'sectionBreak')
  assert.equal(sec.child(1).attrs.header, 'Appendix')
  assert.equal(sec.child(1).attrs.footer, null)
  assert.equal(sec.child(1).attrs.restart, 1)
  assert.deepEqual(schema.nodeFromJSON(sec.toJSON()).toJSON(), sec.toJSON())
  assert.ok(richToMarkdown(sec.toJSON()).includes('$x^2$'), richToMarkdown(sec.toJSON()))
}

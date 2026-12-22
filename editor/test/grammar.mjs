// Grammar suggestions: each rule finds its mistake and leaves a correct sentence alone.
import assert from 'node:assert/strict'
import { check } from '../src/grammar.js'

const fix = (t) => {
  let out = t
  for (const g of check(t).reverse()) out = out.slice(0, g.start) + g.fix + out.slice(g.end)
  return out
}
const rules = (t) => check(t).map((g) => g.rule)

assert.equal(fix('We sent the the invoice.'), 'We sent the invoice.')
assert.equal(fix('She ate a apple and an banana.'), 'She ate an apple and a banana.')
assert.equal(fix('They could of won.'), 'They could have won.')
assert.equal(fix('Then i left , and said nothing.'), 'Then I left, and said nothing.')
assert.equal(fix('It was alot of work.'), 'It was a lot of work.')
assert.equal(fix('It ended.  The next day began. then we left.'), 'It ended. The next day began. Then we left.')
// correct writing stays untouched
for (const ok of ['A unit of work, an hour long, with a one-time fee.', 'An FAQ and a USB cable.', 'See e.g. the manual, then ask.', 'Version 2. the next step.'.replace('the', 'The'), 'A university, an honest answer, a European plan.']) {
  assert.deepEqual(rules(ok), [], ok)
}
console.log('grammar: every rule fixes its mistake and leaves correct sentences alone')

// offsets map to real document positions, so Fix lands on the right words even after a link or a hard break
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { grammarIssues } from '../src/tools3.js'
const schema = getSchema(richExtensions())
const doc = schema.nodeFromJSON({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Fine.' }] }, { type: 'paragraph', content: [{ type: 'text', text: 'We sent the ' }, { type: 'text', marks: [{ type: 'bold' }], text: 'the' }, { type: 'text', text: ' note.' }] }] })
const found = grammarIssues(doc)
assert.equal(found.length, 1)
assert.equal(doc.textBetween(found[0].from, found[0].to), found[0].was)
assert.equal(found[0].was, 'the the')
console.log('grammar: positions in the document line up with the words')

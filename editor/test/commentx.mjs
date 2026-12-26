// Comment action items, quick replies and the out-of-office notice.
import assert from 'node:assert/strict'
import { mentionedPeople, suggestedAssignee, actionSummary, smartReplies, awayNotice } from '../src/commentx.js'

const people = [{ id: 'a', name: 'Ann' }, { id: 'al', name: 'Ann Lee' }, { id: 'b', name: 'Ben' }]
assert.deepEqual(mentionedPeople('please check @Ann Lee and @Ben', people).map((p) => p.id), ['al', 'b'], 'the longer name wins over its first word')
assert.deepEqual(mentionedPeople('mail @Annabel', people).map((p) => p.id), [], 'a name that continues is not a mention')
assert.deepEqual(mentionedPeople('', people), [])
const c = { id: 'c1', body: '@Ben please fix the heading', author_id: 'a', anchor_kind: 'doc' }
assert.equal(suggestedAssignee(c, people).id, 'b')
assert.equal(suggestedAssignee({ ...c, assignee_id: 'b' }, people), null, 'already assigned')
assert.equal(suggestedAssignee({ ...c, resolved_at: 'x' }, people), null, 'resolved')
assert.equal(suggestedAssignee({ ...c, author_id: 'b' }, people), null, 'not the one who wrote it')
const th = [{ id: '1', anchor_kind: 'doc', assignee_id: 'me' }, { id: '2', anchor_kind: 'doc', assignee_id: 'b' }, { id: '3', anchor_kind: 'doc' }, { id: '4', anchor_kind: 'doc', assignee_id: 'b', resolved_at: 'x' }, { id: '5', parent_id: '1', anchor_kind: 'doc', assignee_id: 'b' }]
assert.deepEqual(actionSummary(th, 'me', 2), { items: 2, mine: 1, suggestions: 2, first: '1' })
assert.deepEqual(actionSummary([], 'me', 0), { items: 0, mine: 0, suggestions: 0, first: null })
assert.deepEqual(smartReplies('Can you check the total?'), ['Yes', 'No', 'Let me check'])
assert.deepEqual(smartReplies('Thanks for the help'), ['You are welcome', 'Anytime', 'Glad it helped'])
assert.deepEqual(smartReplies('Updated the table'), ['Thanks, looks good', 'Confirmed', 'Great, thanks'])
assert.deepEqual(smartReplies('Please add a source'), ['Done', 'On it', 'I will take a look'])
assert.deepEqual(smartReplies('The line runs at noon'), ['Thanks', 'Got it', 'Will do'])
assert.deepEqual(smartReplies('  '), [])
assert.match(awayNotice(['b'], people, { b: '2026-12-29' }), /^Ben is out of the office until .*29/)
assert.equal(awayNotice(['a'], people, { b: '2026-12-29' }), '')
assert.equal(awayNotice(['b', 'a'], people, { b: '2026-12-29', a: '2026-12-30' }).split('. ').length, 2)
console.log('comment extras ok')

import { copyDoc } from '../src/commentx.js'
{
  const t = (text, marks) => ({ type: 'text', text, marks })
  const doc = { type: 'doc', content: [{ type: 'paragraph', content: [t('keep '), t('noted', [{ type: 'comment', attrs: { id: 'old1' } }]), t(' added', [{ type: 'suggestInsert', attrs: { id: 's1' } }]), t(' removed', [{ type: 'suggestDelete', attrs: { id: 's2' } }, { type: 'bold' }])] }] }
  let n = 0
  const without = copyDoc(doc, false, () => 'n' + ++n)
  const txt = (d) => d.content[0].content.map((x) => x.text).join('')
  assert.equal(txt(without.doc), 'keep noted removed', 'suggested additions are left out, suggested deletions stay')
  assert.equal(JSON.stringify(without.doc).includes('comment'), false); assert.equal(JSON.stringify(without.doc).includes('suggest'), false); assert.equal(without.marks.size, 0)
  assert.deepEqual(without.doc.content[0].content[2].marks, [{ type: 'bold' }], 'other marks stay')
  const withNotes = copyDoc(doc, true, () => 'n' + ++n)
  assert.equal(txt(withNotes.doc), 'keep noted added removed')
  assert.equal(withNotes.marks.get('old1'), 'n1'); assert.equal(withNotes.doc.content[0].content[1].marks[0].attrs.id, 'n1', 'the copy has its own comment ids')
  assert.equal(JSON.stringify(doc).includes('n1'), false, 'the original is not touched')
  assert.ok(JSON.stringify(withNotes.doc).includes('suggestInsert'))
}

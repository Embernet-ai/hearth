// Insert, Audio: a Listen block is ordinary text inside a node, so the words survive a JSON round trip, a Markdown copy, and the schema accepts it inside a paragraph.
import assert from 'node:assert/strict'
import { getSchema } from '@tiptap/core'
import { richExtensions } from '../src/rich-ext.js'
import { richToMarkdown } from '../src/convert.js'
import { pieces } from '../src/narrate.js'

const schema = getSchema(richExtensions())
const doc = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Before. ' }, { type: 'listen', attrs: { narrator: 'atlas' }, content: [{ type: 'text', text: 'Read this aloud.' }] }, { type: 'text', text: ' After.' }] }] }
const d = schema.nodeFromJSON(doc)
d.check()
const l = d.toJSON().content[0].content[1]
assert.equal(l.type, 'listen')
assert.equal(l.attrs.narrator, 'atlas')
assert.equal(l.content[0].text, 'Read this aloud.')
assert.equal(d.textContent, 'Before. Read this aloud. After.')
assert.match(richToMarkdown(doc), /Before\. Read this aloud\. After\./)

// long text is cut at sentences for the speech model, never past the limit, and nothing is lost
const long = 'One sentence here. '.repeat(60) + 'x'.repeat(900)
const ps = pieces(long, 400)
assert.ok(ps.every((p) => p.length <= 400), 'a piece is over the limit')
assert.equal(ps.join(' ').replace(/\s+/g, ''), long.replace(/\s+/g, ''))
console.log('listen: the block, its words and the cutting into pieces hold')

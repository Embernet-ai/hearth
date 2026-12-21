// A paste from Word: Office markup is dropped and its typed-bullet paragraphs become a real list.
import assert from 'node:assert/strict'
import { cleanPastedHTML } from '../src/paste.js'

const word = '<p class="MsoNormal"><b>Head</b><o:p></o:p></p>' +
  '<p class="MsoListParagraphCxSpFirst" style="margin-left:.5in;mso-list:l0 level1 lfo1"><span style="mso-list:Ignore">&#8226;<span>&nbsp;&nbsp;</span></span>one<o:p></o:p></p>' +
  '<p class="MsoListParagraphCxSpLast" style="mso-list:l0 level1 lfo1"><span style="mso-list:Ignore">&#8226;<span>&nbsp;&nbsp;</span></span>two<o:p></o:p></p>' +
  '<p class="MsoListParagraph" style="mso-list:l1 level1 lfo2"><span style="mso-list:Ignore">1.<span>&nbsp;&nbsp;</span></span>first</p>'
const out = cleanPastedHTML(word)
assert.ok(!/o:p|mso-list|•/.test(out), 'no Office markup and no typed bullet: ' + out)
assert.match(out, /<ul><li><p>one<\/p><\/li><li><p>two<\/p><\/li><\/ul>/, 'bullets become one list')
assert.match(out, /<ol><li><p>first<\/p><\/li><\/ol>/, 'a numbered marker makes an ordered list')
assert.match(out, /<p class="MsoNormal"><b>Head<\/b><\/p>/, 'other paragraphs stay')
// Google Docs and plain HTML pass through untouched
const g = '<b style="font-weight:normal" id="docs-internal-guid-1"><p><span style="font-weight:700">x</span></p></b>'
assert.equal(cleanPastedHTML(g), g)
assert.equal(cleanPastedHTML('<p>hi</p>'), '<p>hi</p>')
assert.equal(cleanPastedHTML(null), null)
console.log('paste ok')

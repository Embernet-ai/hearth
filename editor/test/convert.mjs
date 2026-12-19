// Every Markdown Hearth writes converts to the rich document and comes back the same, so an old document opened for editing loses
// nothing. The dry run over all stored documents (test/dryrun.mjs) holds the real ones to this too.
import { roundTrips, markdownToRich } from '../src/convert.js'

const r = String.raw
const same = [
  r`Hello **bold** and *italic* and [a link](https://example.com)`,
  'line one\nline two',
  '- one\n- two\n\n1. first\n2. second',
  '- [ ] todo\n- [x] done',
  '# Title\n\n> quoted\n\n```\ncode *here* ' + r`\\x` + '\n```\n\nuse `x*y` inline',
  r`file\_name and 5\*3 and a # sign and a < b & c <b>x</b>`,
  'Intro:\nhttps://youtu.be/dQw4w9WgXcQ\nEnd',
  'https://youtu.be/ab_cd-EF_12',
  'see https://example.com/a_b_c here',
  'https://hearth.local/documents/8d186793-1345-47ab-81a5-73f739c7d37e',
  r`C:\Users\x and \\server\share`,
  r`\# not a heading`,
  r`\- not a list`,
  r`1\. not a list`,
  r`\> not a quote`,
  'a ++under++ and ~~gone~~ and [size=large]big[/size] text',
  '[size=giant]**bold** and ++under++[/size]',
  r`C\++ and C\++ are fine`,
  'one ~tilde~ and 5~6 stay',
  r`\++not underline\++ and \~~not struck\~~`,
  r`\[size=large\]literal\[/size\]`,
  '1. **Direct:** x | [a@b.com](mailto:a@b.com)\n2. **Dist:** y',
  'Address:\n\nLic. Marco Jaramillo <m.j@x.com>',
  'competitor at this layer.\nvs. EmberRTOS (edge OS)',
  '1. Dismantle  \na. Cameras\nb. Other',
  'x <a href="mailto:a@b.com" rel="n">hi</a> y',
  '[site](https://x.com/a%28b%29) and [https://youtu.be/a_b](https://youtu.be/a_b)',
  '\\### 1. Core',
  'Messaging line:\n\\> quoted looking',
]
// A pasted program listing becomes a code block, and a pipe table is written with its columns padded: both are written differently, on purpose
const listing = markdownToRich('text\n\n    x = f(1)\n    # 1. step\n    y = g(2)\n\nmore')
if (!listing.content.some((n) => n.type === 'codeBlock')) { console.log('NOT A CODE BLOCK'); process.exit(1) }
let bad = 0
for (const s of same) {
  const { ok, back } = roundTrips(s)
  if (!ok) { bad++; console.log('CHANGED', JSON.stringify(s), '\n     =>', JSON.stringify(back)) }
}
// A document of nothing, and one with only blank lines, still open.
for (const s of ['', '\n\n', '   ']) {
  const d = markdownToRich(s)
  if (d.type !== 'doc') { bad++; console.log('NOT A DOC', JSON.stringify(s)) }
}
if (bad) { console.log(bad + ' did not round-trip'); process.exit(1) }
console.log('convert: ' + same.length + ' samples round-trip through the rich document')

// The dry run: every stored Markdown document is converted to the rich document and written back out, and any whose Markdown
// does not come back byte for byte is counted and listed. Input is JSON lines, {"id","kind","body"}, one per document, read from a
// restored copy of the live database (see work/out/hearth/parity/docs.md). Nothing is written anywhere; the report names ids and
// where the first difference is, never the text.
// A third argument writes the changed ones, original and written-back, for tools/mdcompare, which asks Hearth's own renderer whether
// the two draw the same. Run: node test/dryrun.mjs docs.jsonl [report.json [changed.jsonl]]
import fs from 'node:fs'
import readline from 'node:readline'
import { markdownToRich, richToMarkdown } from '../src/convert.js'

const [, , input, reportPath, changedPath] = process.argv
if (!input) { console.error('usage: node test/dryrun.mjs docs.jsonl [report.json]'); process.exit(2) }
// What a reader reads: the words and numbers, with entities written as characters, list numbers (a list is numbered again from its
// first item), addresses (a link whose text is its address is written once) and every mark and space ignored.
const words = (s) => s.replace(/^[ \t]*(?:[-*+][ \t]+)?\d+[.)][ \t]/gm, '').replace(/https?:\/\/[^\s)\]>]+/g, '').replace(/\/documents\/[0-9a-f-]+(\/files\/[0-9a-f-]+)?/g, '').replace(/&#?\w+;/g, '').replace(/[^\p{L}\p{N}]/gu, '')
const rl = readline.createInterface({ input: fs.createReadStream(input), crlfDelay: Infinity })
let total = 0, same = 0, crashed = 0, lost = 0
const lostIds = []
const byKind = {}
const failures = []
const changedOut = changedPath ? fs.createWriteStream(changedPath) : null
const t0 = Date.now()
for await (const line of rl) {
  if (!line.trim()) continue
  const { id, kind, body } = JSON.parse(line)
  total++
  const k = (byKind[kind] ||= { total: 0, same: 0, changed: 0, crashed: 0 })
  k.total++
  try {
    const back = richToMarkdown(markdownToRich(body || ''))
    if (back === (body || '')) { same++; k.same++ } else {
      k.changed++
      let i = 0
      const a = body || ''
      while (i < a.length && i < back.length && a[i] === back[i]) i++
      failures.push({ id, kind, at: i, length: a.length, backLength: back.length })
      if (words(a) !== words(back)) { lost++; lostIds.push(id) }
      if (changedOut) changedOut.write(JSON.stringify({ id, kind, orig: a, back }) + '\n')
    }
  } catch (e) {
    crashed++; k.crashed++
    failures.push({ id, kind, error: String(e.message || e).slice(0, 120) })
  }
}
const report = { total, same, changed: failures.length - crashed, crashed, contentLost: lost, contentLostIds: lostIds, ms: Date.now() - t0, byKind, failures }
if (reportPath) fs.writeFileSync(reportPath, JSON.stringify(report, null, 1))
console.log(JSON.stringify({ total, same, changed: report.changed, crashed, contentLost: lost, ms: report.ms, byKind }))
process.exit(failures.length ? 1 : 0)

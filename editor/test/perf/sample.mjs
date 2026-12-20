// The Documents performance sample: 120 pages' worth of text, 60,000 words, 40 tables, 60 pictures and 300 comment marks, built from a fixed seed so every run makes the
// same document. node sample.mjs prints a summary; the lab runner (secrets/access/hearth-docs-sample.cjs) builds it into a throwaway Hearth and the measure scripts time it.
import { createHash } from 'node:crypto'
import { deflateSync } from 'node:zlib'

const rng = (seed) => () => {
  seed |= 0
  seed = (seed + 0x6d2b79f5) | 0
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296
}

const SYL = ['pump', 'skid', 'valve', 'line', 'gauge', 'tank', 'seal', 'belt', 'drive', 'motor', 'plant', 'shift', 'press', 'flow', 'level', 'trip', 'alarm', 'check', 'log', 'rate', 'load', 'zone', 'cell', 'oven', 'chill', 'fan', 'coil', 'duct', 'grid', 'bay']
const GLUE = ['the', 'and', 'then', 'while', 'with', 'before', 'after', 'runs', 'holds', 'reads', 'moves', 'stops', 'starts', 'near', 'past', 'under', 'over', 'each', 'every', 'once']

export function words(r, n) {
  const out = []
  for (let i = 0; i < n; i++) out.push(r() < 0.45 ? GLUE[Math.floor(r() * GLUE.length)] : SYL[Math.floor(r() * SYL.length)] + (r() < 0.3 ? SYL[Math.floor(r() * SYL.length)] : ''))
  return out
}

const sentence = (r, n) => {
  const w = words(r, n)
  w[0] = w[0][0].toUpperCase() + w[0].slice(1)
  return w.join(' ') + '.'
}
const para = (r, n) => {
  const out = []
  let left = n
  while (left > 0) {
    const k = Math.min(left, 8 + Math.floor(r() * 10))
    out.push(sentence(r, k))
    left -= k
  }
  return out.join(' ')
}

// a small PNG of flat colors, built here so no file is needed
export function png(r, w = 240, h = 120) {
  const crcT = new Int32Array(256).map((_, n) => {
    let c = n
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    return c
  })
  const crc = (b) => {
    let c = -1
    for (const x of b) c = crcT[(c ^ x) & 255] ^ (c >>> 8)
    return (c ^ -1) >>> 0
  }
  const chunk = (t, d) => {
    const b = Buffer.alloc(12 + d.length)
    b.writeUInt32BE(d.length, 0)
    b.write(t, 4, 'ascii')
    d.copy(b, 8)
    b.writeUInt32BE(crc(b.subarray(4, 8 + d.length)), 8 + d.length)
    return b
  }
  const hdr = Buffer.alloc(13)
  hdr.writeUInt32BE(w, 0)
  hdr.writeUInt32BE(h, 4)
  hdr[8] = 8
  hdr[9] = 2
  const base = [Math.floor(r() * 200), Math.floor(r() * 200), Math.floor(r() * 200)]
  const raw = Buffer.alloc((w * 3 + 1) * h)
  for (let y = 0; y < h; y++) {
    const o = y * (w * 3 + 1)
    for (let x = 0; x < w; x++) for (let c = 0; c < 3; c++) raw[o + 1 + x * 3 + c] = (base[c] + (x >> 3) * 3 + y) & 255
  }
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', hdr), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))])
}

// build the document. imgSrcs are the 60 uploaded picture URLs, in order; marks are the 300 comment ids, in order.
export function build({ seed = 20261219, imgSrcs, marks }) {
  const r = rng(seed)
  const content = []
  const text = (t, comment) => ({ type: 'text', text: t, ...(comment ? { marks: [{ type: 'comment', attrs: { id: comment } }] } : {}) })
  let wordCount = 0
  let tables = 0
  let imgs = 0
  let cm = 0
  const quotes = []
  const total = 60000
  const sections = 120
  const perSection = total / sections
  for (let s = 0; s < sections; s++) {
    const h = sentence(r, 4).replace(/\.$/, '')
    content.push({ type: 'heading', attrs: { level: 1 + (s % 6 === 0 ? 0 : 1) }, content: [text(h)] })
    wordCount += h.split(' ').length
    let left = perSection
    while (left > 0) {
      const n = Math.min(left, 90 + Math.floor(r() * 30))
      const p = para(r, n)
      const parts = p.split(' ')
      const nodes = []
      // about five comments in every two sections, spread by the seed
      if (cm < marks.length && parts.length >= 20 && r() < 300 / (total / 105)) {
        const a = 3 + Math.floor(r() * (parts.length - 12))
        const quote = parts.slice(a, a + 4).join(' ')
        nodes.push(text(parts.slice(0, a).join(' ') + ' '), text(quote, marks[cm]), text(' ' + parts.slice(a + 4).join(' ')))
        quotes.push({ mark: marks[cm], quote })
        cm++
      } else nodes.push(text(p))
      content.push({ type: 'paragraph', content: nodes })
      wordCount += n
      left -= n
    }
    if (tables < 40 && s % 3 === 1) {
      const rows = []
      for (let i = 0; i < 6; i++) {
        const cells = []
        for (let c = 0; c < 4; c++) cells.push({ type: i === 0 ? 'tableHeader' : 'tableCell', content: [{ type: 'paragraph', content: [text(words(r, 2).join(' '))] }] })
        rows.push({ type: 'tableRow', content: cells })
      }
      content.push({ type: 'table', content: rows })
      content.push({ type: 'paragraph' })
      tables++
    }
    if (imgs < 60 && s % 2 === 0) {
      content.push({ type: 'paragraph', content: [{ type: 'image', attrs: { src: imgSrcs[imgs], alt: 'Picture ' + (imgs + 1), width: '40%' } }] })
      imgs++
    }
  }
  // any comment still unplaced goes on short paragraphs at the end, so there are exactly marks.length of them
  while (cm < marks.length) {
    const p = words(r, 6)
    content.push({ type: 'paragraph', content: [text(p.slice(0, 2).join(' ') + ' '), text(p.slice(2, 5).join(' '), marks[cm]), text(' ' + p[5])] })
    quotes.push({ mark: marks[cm], quote: p.slice(2, 5).join(' ') })
    cm++
  }
  return { doc: { type: 'doc', content }, quotes, summary: { words: wordCount, tables, images: imgs, comments: cm } }
}

if (process.argv[1] && process.argv[1].endsWith('sample.mjs')) {
  const marks = Array.from({ length: 300 }, (_, i) => 'm' + String(i).padStart(3, '0'))
  const imgSrcs = Array.from({ length: 60 }, (_, i) => '/img/' + i + '.png')
  const { doc, summary } = build({ imgSrcs, marks })
  const sha = createHash('sha256').update(JSON.stringify(doc)).digest('hex').slice(0, 16)
  console.log(JSON.stringify({ ...summary, sha }))
}

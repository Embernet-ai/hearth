// Markdown to the rich document and back, with no browser in it, so the editor, the test and the dry run over every stored
// document use the same code.
import { Marked } from 'marked'
import { patchManager, hearthMarked, MarkdownManager } from './hearth-md.js'
import { richExtensions } from './rich-ext.js'

patchManager()

// Hearth's renderer draws <a@b.c> and a bare a@b.c as the text it is, not as a mailto link, and a run of blank lines as nothing.
// marked would make a link of the first two and a paragraph of each extra blank line, so a converted document would draw differently.
const EMAIL = /^[A-Za-z0-9._+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+/
function plainMail(m) {
  m.use({
    tokenizer: {
      // Four spaces make code in Markdown, but not in Hearth, which draws an indented line as an ordinary one (and a fenced block as code),
      // so a pasted program or an indented list does not turn into a code block here either.
      code() {
        return undefined
      },
      // Raw HTML is text in Hearth (the renderer escapes it and shows it), so it stays text here instead of being read as markup and dropped.
      tag(src) {
        const c = /^<\/?[A-Za-z][^<>]*>|^<!--[\s\S]*?-->/.exec(src)
        return c ? { type: 'text', raw: c[0], text: c[0] } : false
      },
      html(src) {
        const c = /^ {0,3}<(?:[A-Za-z\/!?])[\s\S]*?(?:\n\s*\n|$)/.exec(src)
        return c ? { type: 'paragraph', raw: c[0], text: c[0].trim(), tokens: [{ type: 'text', raw: c[0].trim(), text: c[0].trim() }] } : false
      },
      autolink(src) {
        const c = /^<([^<>\s]+@[^<>\s]+)>/.exec(src)
        return c ? { type: 'text', raw: c[0], text: c[0] } : false
      },
      url(src) {
        // an email, or a bare www. address: Hearth links only http and https addresses
        const c = EMAIL.exec(src) || /^www\.[^\s<]+/i.exec(src)
        return c ? { type: 'text', raw: c[0], text: c[0] } : false
      },
    },
  })
  return m
}

let manager
function mgr() {
  return (manager ||= new MarkdownManager({ extensions: richExtensions(), marked: plainMail(hearthMarked(new Marked())) }))
}

// Empty paragraphs between blocks come from blank lines in the Markdown, and go back out as &nbsp; lines Hearth would draw as text.
// Between blocks they are dropped both ways; inside a table cell or a list item one is part of the structure and stays.
function dropEmpty(node) {
  if (!node || !Array.isArray(node.content)) return node
  const keep = node.type === 'doc' || node.type === 'blockquote'
  const content = node.content
    .filter((c) => !(keep && c.type === 'paragraph' && (!c.content || c.content.length === 0)))
    .map(dropEmpty)
  return { ...node, content: content.length || !keep ? content : [{ type: 'paragraph' }] }
}
// A pipe table whose body rows are wider than its header: the Markdown rules (and marked) keep only as many cells as the header has, so
// the extra cells would be lost. The header and the separator line are widened with empty cells first, so every cell comes through.
const cells = (line) => line.trim().replace(/^\|/, '').replace(/\|$/, '').split(/(?<!\\)\|/).length
const SEP = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/
export function widenTables(md) {
  const lines = md.split('\n')
  let fence = false
  for (let i = 0; i < lines.length - 1; i++) {
    if (/^\s*(```|~~~)/.test(lines[i])) fence = !fence
    if (fence || !lines[i].includes('|') || !SEP.test(lines[i + 1]) || !lines[i + 1].includes('-')) continue
    let width = cells(lines[i]), j = i + 2
    for (; j < lines.length && lines[j].trim().startsWith('|'); j++) width = Math.max(width, cells(lines[j]))
    const have = cells(lines[i])
    if (width > have) {
      lines[i] = lines[i].replace(/\s*\|?\s*$/, '') + ' |'.repeat(width - have).replace(/\|/g, '|  ') + ' |'
      lines[i + 1] = lines[i + 1].replace(/\s*\|?\s*$/, '') + ' | ---'.repeat(width - have) + ' |'
    }
    i = j - 1
  }
  return lines.join('\n')
}
// Raw HTML tags in a document are text to Hearth, attributes and all. They are swapped for a placeholder while the Markdown is read, so a
// mail address or an address inside an attribute is not turned into a link, and put back in the text afterwards.
const TAG = /<\/?[A-Za-z][^<>]*>|<!--[\s\S]*?-->/g
function restore(node, tags) {
  if (node.type === 'text' && node.text) node.text = node.text.replace(/\uE000(\d+)\uE001/g, (_m, i) => tags[+i])
  if (node.content) node.content.forEach((c) => restore(c, tags))
  return node
}
export function markdownToRich(md) {
  const tags = []
  const safe = widenTables(md).replace(TAG, (t) => {
    tags.push(t)
    return `\uE000${tags.length - 1}\uE001`
  })
  return restore(dropEmpty(mgr().parse(safe)), tags)
}
export function richToMarkdown(doc) {
  return mgr().serialize(dropEmpty(doc))
}
// A document round-trips when writing its rich form back out gives the Markdown it started as.
export function roundTrips(md) {
  const back = richToMarkdown(markdownToRich(md))
  return { ok: back === md, back }
}

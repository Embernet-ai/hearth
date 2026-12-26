// Insert, Table of contents: pick how it looks (with page numbers, with links, or plain words), which heading levels it lists, and how far each level is indented.
// The same dialog opens again from Format, Table of contents options, on the contents the caret is in or the first one in the document.
import { cleanToc } from './features.js'

const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}
const field = (label, input) => {
  const l = el('label', 'rd-field')
  l.append(el('span', '', label), input)
  return l
}
const sel = (opts, v, f) => {
  const x = el('select')
  for (const [k, t] of opts) x.appendChild(Object.assign(el('option'), { value: k, textContent: t }))
  x.value = String(v)
  x.dataset.f = f
  return x
}

export const TOC_KINDS = [['pages', 'With page numbers'], ['links', 'With blue links'], ['plain', 'Plain text']]

// where the table of contents is that Format should change: a selected one, or the first in the document
export function findToc(state) {
  const s = state.selection
  if (s.node && s.node.type.name === 'tableOfContents') return { pos: s.from, node: s.node }
  let hit = null
  state.doc.descendants((n, pos) => {
    if (hit) return false
    if (n.type.name === 'tableOfContents') hit = { pos, node: n }
    return !hit
  })
  return hit
}

export function installToc(Session) {
  const P = Session.prototype
  P.tocDialog = function (insert) {
    const e = this.editor
    const at = insert ? null : findToc(e.state)
    if (!insert && !at) {
      this.setSaved && this.setSaved('There is no table of contents in this document yet')
      return
    }
    const cur = cleanToc(at ? at.node.attrs : {})
    const levels = [1, 2, 3, 4, 5, 6].map((n) => [String(n), 'Heading ' + n])
    const kind = sel(TOC_KINDS, cur.kind, 'tockind')
    const from = sel(levels, cur.from, 'tocfrom')
    const to = sel(levels, cur.to, 'tocto')
    const ind = Object.assign(el('input'), { type: 'number', min: '0', max: '4', step: '0.1', value: String(cur.indent) })
    ind.dataset.f = 'tocindent'
    const body = el('div', 'rd-fields')
    body.append(field('Look', kind), field('First level listed', from), field('Last level listed', to), field('Indent for each level below it (rem)', ind))
    this.dialog(insert ? 'Insert a table of contents' : 'Table of contents options', body, () => {
      const a = cleanToc({ kind: kind.value, from: from.value, to: to.value, indent: ind.value })
      if (insert) e.chain().focus().insertTableOfContents(a).run()
      else e.chain().focus().setNodeSelection(at.pos).setTableOfContents(a).run()
    }, insert ? 'Insert' : 'Apply')
  }
}

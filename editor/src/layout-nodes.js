// What makes a rich document a page: the page setup the document carries, page and column breaks, columns, and footnotes.
// Nothing here touches the browser, so the Markdown converter and the tests load it too. The drawing of pages (page breaks, headers,
// footers, page numbers, footnote lists) is pages.js, which only the editor loads.
import { Node } from '@tiptap/core'
import Document from '@tiptap/extension-document'

export const PAPER = {
  letter: { name: 'Letter (8.5 x 11 in)', w: 8.5, h: 11 },
  legal: { name: 'Legal (8.5 x 14 in)', w: 8.5, h: 14 },
  tabloid: { name: 'Tabloid (11 x 17 in)', w: 11, h: 17 },
  a3: { name: 'A3 (11.69 x 16.54 in)', w: 11.69, h: 16.54 },
  a4: { name: 'A4 (8.27 x 11.69 in)', w: 8.27, h: 11.69 },
  a5: { name: 'A5 (5.83 x 8.27 in)', w: 5.83, h: 8.27 },
  executive: { name: 'Executive (7.25 x 10.5 in)', w: 7.25, h: 10.5 },
}

const bar = (align) => ({ text: '', first: '', even: '', diffFirst: false, oddEven: false, align, margin: 0.5, off: false })

// The page setup of a document that has none: what Docs gives a new one (Letter, portrait, one inch all round, pages; the page takes the color of the theme until one is chosen).
export const PAGE_DEFAULT = {
  view: 'pages',
  size: 'letter',
  orient: 'portrait',
  w: 8.5,
  h: 11,
  mt: 1,
  mb: 1,
  ml: 1,
  mr: 1,
  color: '',
  start: 1,
  lines: { on: false, restart: 'continue', scope: 'document', section: 0 },
  watermark: '',
  header: bar('left'),
  footer: bar('center'),
}

const num = (v, d, lo, hi) => (typeof v === 'number' && isFinite(v) ? Math.min(hi, Math.max(lo, v)) : d)

// The page setup a document carries, with every field present and in range. Whatever is missing or wrong falls back to the default,
// so an older document and a half-written one both open as a normal page.
export function pageOf(doc) {
  const raw = (doc && doc.attrs && doc.attrs.page) || {}
  const p = { ...PAGE_DEFAULT, ...raw, header: { ...PAGE_DEFAULT.header, ...(raw.header || {}) }, footer: { ...PAGE_DEFAULT.footer, ...(raw.footer || {}) } }
  p.view = p.view === 'pageless' ? 'pageless' : 'pages'
  if (p.size !== 'custom' && PAPER[p.size]) {
    p.w = PAPER[p.size].w
    p.h = PAPER[p.size].h
  } else {
    p.size = 'custom'
    p.w = num(p.w, 8.5, 2, 40)
    p.h = num(p.h, 11, 2, 60)
  }
  p.orient = p.orient === 'landscape' ? 'landscape' : 'portrait'
  p.mt = num(p.mt, 1, 0, 5)
  p.mb = num(p.mb, 1, 0, 5)
  p.ml = num(p.ml, 1, 0, 5)
  p.mr = num(p.mr, 1, 0, 5)
  p.start = Math.round(num(p.start, 1, 0, 9999))
  p.color = /^#[0-9a-f]{6}$/i.test(p.color) ? p.color : ''
  p.watermark = typeof raw.watermark === 'string' ? raw.watermark.slice(0, 60) : ''
  p.lines = { on: !!(raw.lines && raw.lines.on), restart: raw.lines && ['page', 'section'].includes(raw.lines.restart) ? raw.lines.restart : 'continue', scope: raw.lines && raw.lines.scope === 'section' ? 'section' : 'document', section: raw.lines && Number.isInteger(raw.lines.section) && raw.lines.section >= 0 ? Math.min(raw.lines.section, 9999) : 0 }
  for (const k of ['header', 'footer']) {
    const b = p[k]
    b.align = ['left', 'center', 'right'].includes(b.align) ? b.align : PAGE_DEFAULT[k].align
    for (const t of ['text', 'first', 'even']) b[t] = typeof b[t] === 'string' ? b[t].slice(0, 500) : ''
    b.diffFirst = !!b.diffFirst
    b.margin = num(b.margin, 0.5, 0, 5)
    b.off = !!b.off
    b.oddEven = !!b.oddEven
  }
  return p
}

// The sheet in inches as it lies: landscape swaps the two.
export function sheet(p) {
  return p.orient === 'landscape' ? { w: p.h, h: p.w } : { w: p.w, h: p.h }
}

// The document node itself, with the page setup as one attribute. Changing it is a step (a document attribute step), so two people editing
// see each other's page setup arrive like any other edit.
export const RichDocument = Document.extend({
  addAttributes() {
    return { page: { default: null, rendered: false }, styles: { default: null, rendered: false }, sources: { default: null, rendered: false }, citeStyle: { default: null, rendered: false } }
  },
})

// A page break: the next block starts on a new page.
export const PageBreak = Node.create({
  name: 'pageBreak',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  parseHTML: () => [{ tag: 'div[data-page-break]' }],
  renderHTML: () => ['div', { class: 'rd-pagebreak', 'data-page-break': '', contenteditable: 'false' }, ['span', {}, 'Page break']],
  // a Markdown copy has no pages
  renderMarkdown: () => '',
  addCommands() {
    return { insertPageBreak: () => ({ commands }) => commands.insertContent([{ type: this.name }, { type: 'paragraph' }]) }
  },
})

// A section break: the next section starts on a new page, and may carry its own header, footer and page numbering. A header or footer left empty
// (null) is the one of the section before, as "Link to previous" in Docs; page numbers carry on unless "restart" gives the number the section begins at.
export const SectionBreak = Node.create({
  name: 'sectionBreak',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  addAttributes() {
    return {
      header: { default: null, parseHTML: (el) => el.getAttribute('data-header'), renderHTML: (a) => (a.header == null ? {} : { 'data-header': a.header }) },
      footer: { default: null, parseHTML: (el) => el.getAttribute('data-footer'), renderHTML: (a) => (a.footer == null ? {} : { 'data-footer': a.footer }) },
      hmargin: { default: null, parseHTML: (el) => (el.hasAttribute('data-hmargin') ? +el.getAttribute('data-hmargin') : null), renderHTML: (a) => (a.hmargin == null ? {} : { 'data-hmargin': String(a.hmargin) }) },
      fmargin: { default: null, parseHTML: (el) => (el.hasAttribute('data-fmargin') ? +el.getAttribute('data-fmargin') : null), renderHTML: (a) => (a.fmargin == null ? {} : { 'data-fmargin': String(a.fmargin) }) },
      restart: { default: null, parseHTML: (el) => (el.hasAttribute('data-restart') ? +el.getAttribute('data-restart') : null), renderHTML: (a) => (a.restart == null ? {} : { 'data-restart': String(a.restart) }) },
    }
  },
  parseHTML: () => [{ tag: 'div[data-section-break]' }],
  renderHTML: () => ['div', { class: 'rd-pagebreak rd-sectionbreak', 'data-section-break': '', contenteditable: 'false', title: 'Double-click to set this section\'s header, footer and page numbers' }, ['span', {}, 'Section break (next page)']],
  renderMarkdown: () => '',
  addCommands() {
    return { insertSectionBreak: () => ({ commands }) => commands.insertContent([{ type: this.name }, { type: 'paragraph' }]) }
  },
})

// A column break: the text after it starts in the next column of the section it sits in.
export const ColumnBreak = Node.create({
  name: 'columnBreak',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  parseHTML: () => [{ tag: 'div[data-column-break]' }],
  renderHTML: () => ['div', { class: 'rd-colbreak', 'data-column-break': '', contenteditable: 'false' }, ['span', {}, 'Column break']],
  renderMarkdown: () => '',
  addCommands() {
    return { insertColumnBreak: () => ({ commands }) => commands.insertContent({ type: this.name }) }
  },
})

// A section laid out in columns (Docs makes one with a continuous section break). Its text flows down the first column and on to the next.
export const Columns = Node.create({
  name: 'columns',
  group: 'block',
  content: 'block+',
  defining: true,
  isolating: false,
  addAttributes() {
    return {
      count: { default: 2, parseHTML: (el) => +el.getAttribute('data-columns') || 2, renderHTML: () => ({}) },
      gap: { default: 0.5, parseHTML: (el) => parseFloat(el.getAttribute('data-gap')) || 0.5, renderHTML: () => ({}) },
      line: { default: false, parseHTML: (el) => el.hasAttribute('data-line'), renderHTML: () => ({}) },
    }
  },
  parseHTML: () => [{ tag: 'div[data-columns]' }],
  renderHTML({ node }) {
    const { count, gap, line } = node.attrs
    const attrs = { class: 'rd-columns', 'data-columns': String(count), 'data-gap': String(gap), style: `column-count:${count};column-gap:${gap}in` }
    if (line) {
      attrs['data-line'] = ''
      attrs.style += ';column-rule:1px solid #5f6368'
    }
    return ['div', attrs, 0]
  },
  // a Markdown copy has no columns: the text comes out in order
  renderMarkdown: (node, h) => h.renderChildren(node.content || [], '\n\n'),
  addCommands() {
    return {
      // n = 1 takes the section away, 2 or 3 makes or changes one around the selected blocks
      setColumns: (n, opts = {}) => ({ state, tr, dispatch }) => {
        const { $from, $to } = state.selection
        let depth = $from.depth
        while (depth > 0 && $from.node(depth).type.name !== 'columns') depth--
        const inside = depth > 0 ? $from.node(depth) : null
        if (n <= 1) {
          if (!inside) return false
          if (dispatch) {
            const start = $from.before(depth)
            tr.replaceWith(start, start + inside.nodeSize, inside.content)
            dispatch(tr)
          }
          return true
        }
        const attrs = { count: n, gap: opts.gap ?? (inside ? inside.attrs.gap : 0.5), line: opts.line ?? (inside ? inside.attrs.line : false) }
        if (inside) {
          if (dispatch) dispatch(tr.setNodeMarkup($from.before(depth), undefined, attrs))
          return true
        }
        const range = $from.blockRange($to)
        if (!range) return false
        if (dispatch) {
          const type = state.schema.nodes.columns
          tr.wrap(range, [{ type, attrs }])
          dispatch(tr)
        }
        return true
      },
    }
  },
})

// A footnote: a number in the text, and the note itself kept at the foot of the page it is on. The note is one line of words.
export const Footnote = Node.create({
  name: 'footnote',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    return { text: { default: '', parseHTML: (el) => el.getAttribute('data-footnote') || '', renderHTML: (a) => ({ 'data-footnote': a.text }) } }
  },
  parseHTML: () => [{ tag: 'sup[data-footnote]' }],
  renderHTML: ({ HTMLAttributes }) => ['sup', { ...HTMLAttributes, class: 'rd-fn' }],
  // Markdown has no footnote that Hearth draws, so the note is written where it is cited, the way Pandoc writes an inline note
  renderMarkdown: (node) => ` ^[${String((node.attrs && node.attrs.text) || '').replace(/[\[\]\n]/g, ' ')}]`,
  addCommands() {
    return { insertFootnote: (text = '') => ({ commands }) => commands.insertContent({ type: this.name, attrs: { text } }) }
  },
})

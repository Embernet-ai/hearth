// Parts of the Documents editor that are not formatting: find and replace, the table of contents, the outline.
import { Extension, Node, Mark } from '@tiptap/core'
import { Plugin, PluginKey, TextSelection } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { layoutKey, layoutState, pageOfPos } from './pages.js'

// ---- the headings of a document, in order, with where each one is ----
export function headings(doc, forOutline) {
  const out = []
  doc.descendants((node, pos) => {
    if (node.type.name === 'heading') {
      if (!(forOutline && node.attrs.outline === 'off')) out.push({ level: node.attrs.level, text: node.textContent, pos, off: node.attrs.outline === 'off' })
    } else if (forOutline && node.type.name === 'paragraph' && node.attrs.outline === 'on') out.push({ level: 2, text: node.textContent, pos, added: true })
    return node.type.name === 'doc'
  })
  return out.filter((h) => h.text.trim())
}

// ---- find and replace ----
const findKey = new PluginKey('hearthFind')

function search(doc, term, matchCase, regex) {
  if (!term) return []
  let re
  try {
    re = regex ? new RegExp(term, matchCase ? 'g' : 'gi') : new RegExp(term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), matchCase ? 'g' : 'gi')
  } catch (e) {
    return []
  }
  const found = []
  doc.descendants((node, pos) => {
    if (!node.isText) return
    re.lastIndex = 0
    let m
    while ((m = re.exec(node.text)) !== null) {
      if (m[0] === '') {
        re.lastIndex++
        continue
      }
      found.push({ from: pos + m.index, to: pos + m.index + m[0].length })
    }
  })
  return found
}

export const Find = Extension.create({
  name: 'hearthFind',
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: findKey,
        state: {
          init: () => ({ term: '', matchCase: false, regex: false, matches: [], index: 0 }),
          apply(tr, st) {
            const set = tr.getMeta(findKey)
            let next = st
            if (set) next = { ...st, ...set }
            if (set || tr.docChanged) {
              const matches = search(tr.doc, next.term, next.matchCase, next.regex)
              next = { ...next, matches, index: Math.min(next.index, Math.max(0, matches.length - 1)) }
            }
            return next
          },
        },
        props: {
          decorations(state) {
            const st = findKey.getState(state)
            if (!st.matches.length) return DecorationSet.empty
            return DecorationSet.create(
              state.doc,
              st.matches.map((m, i) => Decoration.inline(m.from, m.to, { class: i === st.index ? 'rd-find rd-find-now' : 'rd-find' })),
            )
          },
        },
      }),
    ]
  },
})

export function findState(state) {
  return findKey.getState(state)
}

export function findSet(view, patch) {
  view.dispatch(view.state.tr.setMeta(findKey, patch).setMeta('addToHistory', false))
}

export function findStep(view, dir) {
  const st = findKey.getState(view.state)
  if (!st.matches.length) return
  const index = (st.index + dir + st.matches.length) % st.matches.length
  const m = st.matches[index]
  view.dispatch(view.state.tr.setMeta(findKey, { index }).setSelection(TextSelection.create(view.state.doc, m.from, m.to)).scrollIntoView())
}

export function replaceOne(view, text) {
  const st = findKey.getState(view.state)
  const m = st.matches[st.index]
  if (!m) return 0
  const tr = view.state.tr
  tr.insertText(text, m.from, m.to)
  view.dispatch(tr)
  return 1
}

// All of them in one edit, from the end so no position moves under the next.
export function replaceAll(view, text) {
  const st = findKey.getState(view.state)
  if (!st.matches.length) return 0
  const tr = view.state.tr
  for (const m of [...st.matches].reverse()) tr.insertText(text, m.from, m.to)
  view.dispatch(tr)
  return st.matches.length
}

// ---- table of contents: a block that lists the headings of the document and follows them as they change ----
export const TableOfContents = Node.create({
  name: 'tableOfContents',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  parseHTML: () => [{ tag: 'nav[data-toc]' }],
  renderHTML: () => ['nav', { 'data-toc': '' }, 'Table of contents'],
  // A table of contents is built from the headings, so a Markdown copy of the document has nothing to write for it.
  renderMarkdown: () => '',
  addNodeView() {
    return ({ editor }) => {
      const dom = document.createElement('nav')
      dom.className = 'rd-toc'
      dom.setAttribute('data-toc', '')
      dom.setAttribute('aria-label', 'Table of contents')
      dom.contentEditable = 'false'
      const draw = () => {
        dom.textContent = ''
        const title = document.createElement('div')
        title.className = 'rd-toc-title'
        title.textContent = 'Table of contents'
        dom.appendChild(title)
        const hs = headings(editor.state.doc)
        if (!hs.length) {
          const p = document.createElement('div')
          p.className = 'muted small'
          p.textContent = 'Headings you add appear here.'
          dom.appendChild(p)
          return
        }
        const ls = layoutState(editor.state)
        const start = ls && ls.page ? ls.page.start : 1
        for (const h of hs) {
          const a = document.createElement('a')
          a.href = '#'
          a.className = 'rd-toc-' + h.level
          const label = document.createElement('span')
          label.className = 'rd-toc-text'
          label.textContent = h.text
          a.appendChild(label)
          // the page the heading is on, from the last layout, with a dotted leader between; a pageless document has no pages to number
          if (ls && ls.paged) {
            const lead = document.createElement('span')
            lead.className = 'rd-toc-leader'
            const num = document.createElement('span')
            num.className = 'rd-toc-page'
            num.textContent = String(pageOfPos(editor.state, h.pos) - 1 + start)
            a.append(lead, num)
          }
          a.addEventListener('click', (ev) => {
            ev.preventDefault()
            const dd = editor.view.nodeDOM(h.pos)
            if (dd && dd.scrollIntoView) dd.scrollIntoView({ block: 'start', behavior: 'smooth' })
          })
          dom.appendChild(a)
        }
      }
      draw()
      const redo = ({ transaction }) => {
        if (transaction.getMeta(layoutKey)) draw()
      }
      editor.on('update', draw)
      editor.on('transaction', redo)
      return { dom, destroy: () => (editor.off('update', draw), editor.off('transaction', redo)), ignoreMutation: () => true }
    }
  },
  addCommands() {
    return { insertTableOfContents: () => ({ commands }) => commands.insertContent({ type: this.name }) }
  },
})

// ---- comments: the words a comment is about carry a mark with the comment's id; the thread itself is in the comments table ----
export const CommentMark = Mark.create({
  name: 'comment',
  inclusive: false,
  excludes: '',
  addAttributes() {
    return { id: { default: null, parseHTML: (el) => el.getAttribute('data-comment'), renderHTML: (a) => (a.id ? { 'data-comment': a.id } : {}) } }
  },
  parseHTML: () => [{ tag: 'span[data-comment]' }],
  renderHTML: ({ HTMLAttributes }) => ['span', { ...HTMLAttributes, class: 'rd-comment' }, 0],
  // A comment is not part of the words, so a Markdown copy of the document drops the mark and keeps the text.
  renderMarkdown: (_n, h) => h.renderChildren(_n),
})

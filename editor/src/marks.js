// Non-printing characters: the paragraph mark, tabs and page breaks are drawn by CSS (the .rd-np class on the sheet). Spaces, non-breaking spaces and line breaks are
// characters inside the text, so they are marked here, with decorations, only for the part of the document near the screen. A document of a hundred pages is never
// marked all at once.
import { Extension } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'

export const marksKey = new PluginKey('hearthMarks')

function brMark() {
  const n = document.createElement('span')
  n.className = 'rd-brmark'
  n.setAttribute('aria-hidden', 'true')
  n.textContent = '\u21b5'
  return n
}

export function marksFor(doc, from, to) {
  const size = doc.content.size
  const a = Math.max(0, from)
  const b = to > a ? Math.min(size, to) : size
  const out = []
  doc.nodesBetween(a, b, (node, pos) => {
    if (node.isText) {
      const t = node.text
      for (let i = 0; i < t.length; i++) {
        if (t[i] === ' ') out.push(Decoration.inline(pos + i, pos + i + 1, { class: 'rd-sp' }))
        else if (t[i] === '\u00a0') out.push(Decoration.inline(pos + i, pos + i + 1, { class: 'rd-sp rd-nbsp' }))
      }
    } else if (node.type.name === 'hardBreak') out.push(Decoration.widget(pos, brMark, { side: -1, key: 'br' }))
    return true
  })
  return out
}

export const Marks = Extension.create({
  name: 'hearthMarks',
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: marksKey,
        state: {
          init: () => ({ on: false, from: 0, to: 0 }),
          apply(tr, old) {
            const m = tr.getMeta(marksKey)
            return m ? { ...old, ...m } : old
          },
        },
        props: {
          decorations(state) {
            const st = marksKey.getState(state)
            if (!st.on) return null
            return DecorationSet.create(state.doc, marksFor(state.doc, st.from, st.to))
          },
        },
      }),
    ]
  },
})

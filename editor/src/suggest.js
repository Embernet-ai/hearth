// Suggesting mode for the Documents editor. In Suggesting a person's typing and deleting do not change the words: typed text is
// written with an "insertion" mark and deleted text keeps its place with a "deletion" mark, each carrying who made it. Somebody with
// edit access then accepts (the insertion becomes plain text, the deletion goes) or rejects (the insertion goes, the deletion is
// lifted). Both marks are ordinary ProseMirror marks in the stored document, so they travel through live editing like any other edit.
//
// Limits, written down: only typing, deleting, cutting and pasting become suggestions. Formatting changes and structural edits made in
// Suggesting mode (a list lifted, a table row added) are applied as edits, as they are in a plain editor; the person making them sees
// the mode label so it is never a surprise. The author on a suggestion is the one the editor wrote on it; the server stores it as given.
import { Mark } from '@tiptap/core'
import { Plugin, PluginKey, TextSelection } from '@tiptap/pm/state'
import { ReplaceStep } from '@tiptap/pm/transform'

export const suggestKey = new PluginKey('hearthSuggest')

function attrs() {
  return {
    id: { default: '', parseHTML: (el) => el.getAttribute('data-sug') || '', renderHTML: (a) => (a.id ? { 'data-sug': a.id } : {}) },
    by: { default: '', parseHTML: (el) => el.getAttribute('data-by') || '', renderHTML: (a) => (a.by ? { 'data-by': a.by } : {}) },
    name: { default: '', parseHTML: (el) => el.getAttribute('data-name') || '', renderHTML: (a) => (a.name ? { 'data-name': a.name, title: a.name } : {}) },
    at: { default: 0, parseHTML: (el) => Number(el.getAttribute('data-at')) || 0, renderHTML: (a) => (a.at ? { 'data-at': String(a.at) } : {}) },
    color: { default: '#2563eb', parseHTML: (el) => el.getAttribute('data-color') || '#2563eb', renderHTML: (a) => ({ 'data-color': a.color, style: `--sug:${a.color}` }) },
  }
}

export const SuggestInsert = Mark.create({
  name: 'suggestInsert',
  inclusive: false,
  addAttributes: attrs,
  parseHTML: () => [{ tag: 'ins[data-sug]' }],
  renderHTML: ({ HTMLAttributes }) => ['ins', { ...HTMLAttributes, class: 'rd-sug rd-sug-ins' }, 0],
  // A Markdown copy of a document with open suggestions is the document as it reads with every suggestion accepted.
  renderMarkdown: (n, h) => h.renderChildren(n),
})

export const SuggestDelete = Mark.create({
  name: 'suggestDelete',
  inclusive: false,
  addAttributes: attrs,
  parseHTML: () => [{ tag: 'del[data-sug]' }],
  renderHTML: ({ HTMLAttributes }) => ['del', { ...HTMLAttributes, class: 'rd-sug rd-sug-del' }, 0],
  renderMarkdown: () => '',
})

const COLORS = ['#2563eb', '#c2410c', '#047857', '#7c3aed', '#be123c', '#0e7490', '#a16207', '#4d7c0f']
export function colorFor(id) {
  let h = 0
  for (const ch of String(id)) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return COLORS[h % COLORS.length]
}

// The suggestions in a document: one entry per suggestion id, with the words it covers and where.
export function suggestions(doc) {
  const by = new Map()
  doc.descendants((node, pos) => {
    if (!node.isText) return
    for (const m of node.marks) {
      if (m.type.name !== 'suggestInsert' && m.type.name !== 'suggestDelete') continue
      const k = m.attrs.id
      let s = by.get(k)
      if (!s) {
        s = { id: k, kind: m.type.name === 'suggestInsert' ? 'insert' : 'delete', by: m.attrs.by, name: m.attrs.name, at: m.attrs.at, color: m.attrs.color, text: '', ranges: [] }
        by.set(k, s)
      }
      s.text += node.text
      const last = s.ranges[s.ranges.length - 1]
      if (last && last.to === pos) last.to = pos + node.nodeSize
      else s.ranges.push({ from: pos, to: pos + node.nodeSize })
    }
  })
  return [...by.values()].sort((a, b) => a.ranges[0].from - b.ranges[0].from)
}

// Accept or reject every suggestion that `pick` says yes to, as one edit that is not itself turned into a suggestion.
export function resolve(view, action, pick) {
  const state = view.state
  const list = suggestions(state.doc).filter(pick)
  if (!list.length) return 0
  const tr = state.tr.setMeta(suggestKey, { skip: true })
  const cuts = []
  for (const s of list) {
    const remove = (action === 'accept') === (s.kind === 'delete')
    for (const r of s.ranges) {
      if (remove) cuts.push(r)
      else tr.removeMark(r.from, r.to, state.schema.marks[s.kind === 'insert' ? 'suggestInsert' : 'suggestDelete'])
    }
  }
  cuts.sort((a, b) => b.from - a.from)
  for (const r of cuts) tr.delete(r.from, r.to)
  view.dispatch(tr)
  return list.length
}

// ---- turning typing into suggestions ----
function markFor(type, who, neighbour) {
  // text typed or deleted right beside a suggestion of mine joins it, so a sentence is one suggestion and not one per key
  if (neighbour) return neighbour
  const id = (crypto.randomUUID && crypto.randomUUID()) || 's' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6)
  return type.create({ id, by: who.by, name: who.name, at: Date.now(), color: colorFor(who.by) })
}

function mine(marks, type, who) {
  return marks.find((m) => m.type === type && m.attrs.by === who.by) || null
}

export function suggest(state, tr, who) {
  const step = tr.steps[0]
  const before = tr.docs[0]
  const schema = state.schema
  const ins = schema.marks.suggestInsert, del = schema.marks.suggestDelete
  const out = state.tr.setMeta(suggestKey, { skip: true })
  const { from, to, slice } = step
  const cuts = []
  if (to > from) {
    let neighbour = null
    const rb = before.resolve(from), ra = before.resolve(to)
    if (rb.nodeBefore) neighbour = mine(rb.nodeBefore.marks, del, who)
    if (!neighbour && ra.nodeAfter) neighbour = mine(ra.nodeAfter.marks, del, who)
    const mark = markFor(del, who, neighbour)
    before.nodesBetween(from, to, (node, pos) => {
      if (!node.isText) return
      const a = Math.max(from, pos), b = Math.min(to, pos + node.nodeSize)
      if (mine(node.marks, ins, who)) cuts.push({ from: a, to: b })
      else if (!node.marks.some((m) => m.type === del)) out.addMark(a, b, mark)
    })
  }
  const at = to
  if (slice.size) {
    const rb = before.resolve(to)
    const neighbour = rb.nodeBefore ? mine(rb.nodeBefore.marks, ins, who) : null
    const mark = markFor(ins, who, neighbour)
    out.replace(at, at, slice)
    const end = out.mapping.map(at, 1)
    out.removeMark(at, end, del)
    out.addMark(at, end, mark)
  }
  // text a person typed as a suggestion and now deletes is simply taken back; it was never in the document
  cuts.sort((a, b) => b.from - a.from)
  for (const c of cuts) out.delete(c.from, c.to)
  // nothing to mark, nothing inserted, nothing taken back: a structural edit, applied as it was
  if (!out.docChanged) return null
  return { tr: out, cursor: slice.size ? out.mapping.map(to, 1) : out.mapping.map(from, -1) }
}

export function SuggestPlugin(who, getMode) {
  let view = null
  return new Plugin({
    key: suggestKey,
    view(v) {
      view = v
      return { destroy() { view = null } }
    },
    filterTransaction(tr, state) {
      if (!tr.docChanged || getMode() !== 'suggest') return true
      const meta = tr.getMeta(suggestKey)
      if (meta && meta.skip) return true
      if (tr.getMeta('addToHistory') === false || tr.getMeta('rebased') !== undefined || tr.getMeta('appendedTransaction')) return true
      if (tr.steps.length !== 1 || !(tr.steps[0] instanceof ReplaceStep)) return true
      const w = who()
      if (!w.by) return true
      let made
      try {
        made = suggest(state, tr, w)
      } catch (e) {
        return true
      }
      if (!made) return true
      // The change is held back and written again as suggestions once this transaction has been refused.
      const { tr: out, cursor } = made
      const end = Math.max(0, Math.min(cursor, out.doc.content.size))
      try {
        out.setSelection(TextSelection.near(out.doc.resolve(end), -1))
      } catch (e) {
        /* the cursor stays where the edit left it */
      }
      queueMicrotask(() => view && !view.isDestroyed && view.state === state && view.dispatch(out))
      return false
    },
  })
}

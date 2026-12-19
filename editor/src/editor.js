// The rich-text editor for Hearth's writing boxes: bold shows as bold while
// you type. Built into internal/web/static/editor.js (see README.md).
//
// Progressive enhancement, never a replacement: a <textarea data-rich> stays
// in the form and stays what gets submitted. The editor sits beside it, hides
// it, and writes Markdown back into it on every change, so the server, the
// Preview button and a browser with scripting off all see a plain textarea.
//
// The toolbar (ui.js, data-md) talks to the editor through textarea.hearthRich
// when one is attached, and edits the raw text when it is not.

import { Editor } from '@tiptap/core'
import { Markdown } from '@tiptap/markdown'
import { Placeholder } from '@tiptap/extensions'
import { Marked } from 'marked'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Node as PMNode, Slice } from '@tiptap/pm/model'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { extensions, patchManager, hearthMarked } from './hearth-md.js'

patchManager()

// The non-breaking space, U+00A0, spelled so no tool can quietly swap it.
const NBSP = new RegExp(String.fromCharCode(160), 'g')

// Other people's carets and selections while a document is edited together (collab.js hands them over as positions).
const caretKey = new PluginKey('collab-carets')
const caretPlugin = () => new Plugin({
  key: caretKey,
  state: {
    init: () => DecorationSet.empty,
    apply: (tr, set) => tr.getMeta(caretKey) || set.map(tr.mapping, tr.doc),
  },
  props: { decorations: (state) => caretKey.getState(state) },
})
function caretWidget(c) {
  const el = document.createElement('span')
  el.className = 'collab-caret'
  el.style.setProperty('--peer', c.color)
  const tag = document.createElement('span')
  tag.className = 'collab-caret-name'
  tag.textContent = c.name
  el.appendChild(tag)
  return el
}

// The whitespace a block ends with, and the block with that whitespace put back on its last text. A space typed at the end of a
// line is in the editor before it is in the Markdown, so comparing the two blocks without it keeps it from being "undone".
function trailingSpace(node) {
  let last = null
  node.descendants((n) => { if (n.isText) last = n })
  const m = last && last.text.match(/\s+$/)
  return m ? m[0] : ''
}
function withTrailing(node, ws) {
  if (!ws) return node
  const json = node.toJSON()
  let last = null
  ;(function walk(j) { if (j.type === 'text') last = j; (j.content || []).forEach(walk) })(json)
  if (last && !/\s$/.test(last.text)) last.text += ws
  return PMNode.fromJSON(node.type.schema, json)
}

function attach(box) {
  if (box.hearthRich || box.closest('[data-rich-off]')) return
  const holder = document.createElement('div')
  holder.className = 'richbox'
  holder.style.setProperty('--rows', box.getAttribute('rows') || '4')
  box.after(holder)

  const editor = new Editor({
    element: holder,
    injectCSS: false,
    extensions: [
      ...extensions(),
      Markdown.configure({ marked: hearthMarked(new Marked()) }),
      Placeholder.configure({ placeholder: box.getAttribute('placeholder') || '' }),
    ],
    content: box.value,
    contentType: 'markdown',
    editorProps: {
      attributes: {
        class: 'prose richtext',
        role: 'textbox',
        'aria-multiline': 'true',
        'aria-label': box.getAttribute('aria-label') || box.getAttribute('placeholder') || 'Text',
      },
    },
    onUpdate: () => sync(),
  })
  editor.registerPlugin(caretPlugin())

  // The form submits the textarea, so it must always hold the current text.
  // An input event, so the Preview and anything else listening still hears it.
  function sync() {
    // Trailing blank lines are the editor's empty last paragraph, not text.
    // Non-breaking spaces are how the editor keeps a space beside bold or a
    // link; saved, they are just spaces, or lines would refuse to wrap there.
    const md = editor.isEmpty ? '' : editor.getMarkdown().replace(NBSP, ' ').replace(/\s+$/, '')
    if (box.value === md) return
    box.value = md
    box.dispatchEvent(new Event('input', { bubbles: true }))
  }

  // A hidden required field cannot show its "fill this in" bubble, and the
  // browser then refuses to submit without saying why. So the check moves to
  // the editor: an empty one stops the submit and takes the cursor.
  const required = box.required
  box.required = false
  box.hidden = true
  const form = box.form
  if (form) form.classList.add('rich-on')
  if (form && required) {
    form.addEventListener('submit', (ev) => {
      sync()
      if (!box.hidden || box.value.trim() !== '') return
      ev.preventDefault()
      ev.stopImmediatePropagation()
      editor.commands.focus()
      holder.classList.add('richbox-empty')
      setTimeout(() => holder.classList.remove('richbox-empty'), 1500)
    }, true)
  }

  box.hearthRich = {
    editor,
    format(kind) {
      const c = editor.chain().focus()
      if (kind === 'bold') c.toggleBold().run()
      else if (kind === 'italic') c.toggleItalic().run()
      else if (kind === 'underline') c.toggleUnderline().run()
      else if (kind === 'strike') c.toggleStrike().run()
      else if (kind.startsWith('size:')) {
        const size = kind.slice(5)
        if (size) c.setTextSize(size).run()
        else c.unsetTextSize().run()
      }
      else if (kind === 'list') c.toggleBulletList().run()
      else if (kind === 'checklist') c.toggleTaskList().run()
      else if (kind === 'heading') c.toggleHeading({ level: 2 }).run()
      else if (kind === 'quote') c.toggleBlockquote().run()
      else if (kind === 'code') c.toggleCodeBlock().run()
    },
    link(href) {
      const { empty } = editor.state.selection
      if (empty) {
        editor.chain().focus().insertContent({ type: 'text', text: href, marks: [{ type: 'link', attrs: { href } }] }).run()
      } else {
        editor.chain().focus().extendMarkRange('link').setLink({ href }).run()
      }
    },
    // A link alone on a line of its own -- what makes a YouTube address play.
    block(href) {
      editor.chain().focus().insertContent([
        { type: 'paragraph', content: [{ type: 'text', text: href, marks: [{ type: 'link', attrs: { href } }] }] },
        { type: 'paragraph' },
      ]).run()
    },
    // Show the Markdown itself instead, for whoever wants it -- and as the
    // way out should the editor ever get something wrong.
    toggleRaw() {
      if (box.hidden) {
        sync()
        box.hidden = false
        holder.hidden = true
        box.focus()
        return true
      }
      editor.commands.setContent(box.value, { contentType: 'markdown' })
      box.hidden = true
      holder.hidden = false
      editor.commands.focus('end')
      return false
    },
    // Somebody else's edit arrived as new Markdown: change only the stretch of the document that differs, as one transaction that
    // does not count as typing, so the caret and a half-typed word stay where they are. Returns false when it could not.
    applyRemote(md) {
      try {
        const json = editor.markdown.parse(md)
        const next = PMNode.fromJSON(editor.schema, json.type === 'doc' ? json : { type: 'doc', content: json.content || [] })
        const cur = editor.state.doc
        const tr = editor.state.tr
        if (cur.childCount === next.childCount) {
          // Same blocks: touch only the blocks that differ. A space typed at the end of a block is not in the Markdown yet, so it is not a difference.
          let pos = 0, changed = false
          for (let i = 0; i < cur.childCount; i++) {
            const c = cur.child(i), n = next.child(i), at = pos
            pos += c.nodeSize
            const ws = trailingSpace(c)
            const cj = JSON.stringify(c.toJSON()), nj = JSON.stringify(withTrailing(n, ws).toJSON())
            if (cj === nj) continue
            changed = true
            const n2 = withTrailing(n, ws)
            const start = c.content.findDiffStart(n2.content)
            if (start === null) continue
            let { a, b } = c.content.findDiffEnd(n2.content)
            const overlap = start - Math.min(a, b)
            if (overlap > 0) { a += overlap; b += overlap }
            // positions inside block i, shifted by the edits already made to the blocks before it
            const base = tr.mapping.map(at + 1)
            tr.replace(base + start, base + a, new Slice(n2.content.cut(start, b), 0, 0))
          }
          if (!changed) return true
        } else {
          const start = cur.content.findDiffStart(next.content)
          if (start === null) return true
          let { a, b } = cur.content.findDiffEnd(next.content)
          const overlap = start - Math.min(a, b)
          if (overlap > 0) { a += overlap; b += overlap }
          tr.replace(start, a, next.slice(start, b))
        }
        editor.view.dispatch(tr.setMeta('preventUpdate', true).setMeta('addToHistory', false))
        return true
      } catch (e) { return false }
    },
    // carets: [{from, to, color, name}] as editor positions; an empty list clears them.
    setCarets(list) {
      const size = editor.state.doc.content.size
      const decos = []
      for (const c of list) {
        const from = Math.max(0, Math.min(c.from, size)), to = Math.max(0, Math.min(c.to, size))
        if (from !== to) decos.push(Decoration.inline(Math.min(from, to), Math.max(from, to), { class: 'collab-sel', style: `--peer:${c.color}` }))
        decos.push(Decoration.widget(to, () => caretWidget(c), { side: 1, key: c.name + c.color + to }))
      }
      editor.view.dispatch(editor.state.tr.setMeta(caretKey, DecorationSet.create(editor.state.doc, decos)).setMeta('addToHistory', false))
    },
    selectedText() {
      const { from, to } = editor.state.selection
      return editor.state.doc.textBetween(from, to, ' ')
    },
  }

  // A form that is reset (after posting a comment, say) empties the
  // textarea; the editor follows it.
  if (form) form.addEventListener('reset', () => setTimeout(() => editor.commands.setContent(box.value, { contentType: 'markdown' })))
}

function scan(root) {
  if (root.matches && root.matches('textarea[data-rich]')) attach(root)
  root.querySelectorAll && root.querySelectorAll('textarea[data-rich]').forEach(attach)
}

scan(document)
// The quick view and pages the app draws after this script loaded arrive later, and announce themselves (hearth:load).
document.addEventListener('hearth:load', (ev) => scan(ev.target))

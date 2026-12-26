// Edit, Copy the pictures: every picture in the selection (or in the whole document when nothing is selected) goes to the clipboard at once, up to 50,
// and pasting puts them all back in the order they had. Docs lets a person copy up to 50 images in one go.
import { Fragment, DOMSerializer } from '@tiptap/pm/model'

export const MAX_PICTURES = 50

// the picture nodes between two positions, in order, and whether more were left out
export function picturesIn(doc, from, to, max = MAX_PICTURES) {
  const out = []
  let more = false
  doc.nodesBetween(from, to, (n) => {
    if (n.type.name === 'image') {
      if (out.length < max) out.push(n)
      else more = true
      return false
    }
    return true
  })
  return { nodes: out, more }
}

export function installPictures(Session) {
  Session.prototype.copyPictures = async function () {
    const e = this.editor
    const { from, to, empty } = e.state.selection
    const found = picturesIn(e.state.doc, empty ? 0 : from, empty ? e.state.doc.content.size : to)
    if (!found.nodes.length) {
      this.setSaved('There are no pictures to copy')
      return
    }
    const frag = DOMSerializer.fromSchema(e.schema).serializeFragment(Fragment.from(found.nodes))
    const box = document.createElement('div')
    box.appendChild(frag)
    const html = box.innerHTML
    try {
      await navigator.clipboard.write([new window.ClipboardItem({ 'text/html': new Blob([html], { type: 'text/html' }), 'text/plain': new Blob([found.nodes.length + ' pictures'], { type: 'text/plain' }) })])
      this.setSaved(found.nodes.length + (found.nodes.length === 1 ? ' picture copied' : ' pictures copied') + (found.more ? ', the first ' + MAX_PICTURES + ' of them' : ''))
    } catch (_) {
      this.setSaved('The browser did not allow the copy')
    }
  }
}

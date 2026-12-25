// The cover image: a banner picture that opens the document, as in Docs (type @cover image, or Insert, Cover image). It can be replaced, moved up and down
// inside its frame by dragging, removed, or drawn from words by the picture model when one is connected. It is the first block of the document, so a file
// export carries it as the picture that opens the document.
import { Node } from '@tiptap/core'

export const cleanY = (v) => {
  const n = +v
  return Number.isFinite(n) ? Math.min(100, Math.max(0, Math.round(n))) : 50
}

const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}

export const Cover = Node.create({
  name: 'cover',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: false,
  addAttributes() {
    return {
      src: { default: '', parseHTML: (e) => e.getAttribute('data-src') || '', renderHTML: (a) => ({ 'data-src': a.src }) },
      y: { default: 50, parseHTML: (e) => cleanY(e.getAttribute('data-y') || 50), renderHTML: (a) => ({ 'data-y': String(cleanY(a.y)) }) },
    }
  },
  parseHTML: () => [{ tag: 'div[data-cover]' }],
  renderHTML: ({ node }) => ['div', { 'data-cover': '', class: 'rd-cover', 'data-src': node.attrs.src, 'data-y': String(cleanY(node.attrs.y)) }],
  renderMarkdown: () => '',
  addNodeView() {
    return ({ node, editor, getPos }) => {
      let cur = node
      const dom = el('div', 'rd-cover')
      dom.contentEditable = 'false'
      dom.dataset.cover = ''
      const img = el('img', 'rd-cover-img')
      img.alt = 'Cover image'
      img.draggable = false
      const bar = el('div', 'rd-cover-bar')
      const act = (action) => dom.dispatchEvent(new CustomEvent('cover-action', { bubbles: true, detail: { action, pos: getPos() } }))
      const mk = (label, action) => {
        const b = el('button', 'ghost small', label)
        b.type = 'button'
        b.dataset.cover = action
        b.addEventListener('mousedown', (e) => e.preventDefault())
        b.addEventListener('click', () => act(action))
        return b
      }
      bar.append(mk('Replace', 'replace'), mk('Draw a new one', 'draw'), mk('Remove', 'remove'))
      const hint = el('span', 'rd-cover-hint', 'Drag the picture to reposition it')
      bar.appendChild(hint)
      dom.append(img, bar)
      const draw = () => {
        img.src = cur.attrs.src
        img.style.objectPosition = '50% ' + cleanY(cur.attrs.y) + '%'
        bar.hidden = !editor.isEditable
      }
      draw()
      // dragging on the picture moves it in its frame: up shows more of the bottom
      let drag = null
      img.addEventListener('pointerdown', (e) => {
        if (!editor.isEditable) return
        drag = { y0: e.clientY, at: cleanY(cur.attrs.y) }
        img.setPointerCapture(e.pointerId)
        e.preventDefault()
      })
      img.addEventListener('pointermove', (e) => {
        if (!drag) return
        const h = img.clientHeight || 1
        const y = cleanY(drag.at - ((e.clientY - drag.y0) / h) * 100)
        img.style.objectPosition = '50% ' + y + '%'
        drag.y = y
      })
      const end = () => {
        if (!drag) return
        const y = drag.y
        drag = null
        if (y !== undefined && y !== cleanY(cur.attrs.y)) editor.view.dispatch(editor.state.tr.setNodeMarkup(getPos(), undefined, { ...cur.attrs, y }))
      }
      img.addEventListener('pointerup', end)
      img.addEventListener('pointercancel', end)
      return {
        dom,
        update(n) {
          if (n.type !== node.type) return false
          cur = n
          draw()
          return true
        },
        stopEvent: () => true,
        ignoreMutation: () => true,
      }
    }
  },
})

const upload = async (id, file) => {
  const fd = new FormData()
  fd.append('file', file, file.name || 'cover.png')
  const r = await fetch(`/documents/${id}/files?json=1`, { method: 'POST', body: fd, credentials: 'same-origin', headers: { Accept: 'application/json' } })
  if (!r.ok) throw new Error('The picture could not be saved')
  return r.json()
}

export function installCover(Session) {
  const P = Session.prototype

  // the cover is the first block; putting one in takes the old one out
  P.setCover = function (src) {
    const e = this.editor
    const first = e.state.doc.firstChild
    const node = e.state.schema.nodes.cover.create({ src, y: 50 })
    const tr = e.state.tr
    if (first && first.type.name === 'cover') tr.replaceWith(0, first.nodeSize, node)
    else tr.insert(0, node)
    e.view.dispatch(tr)
  }

  P.pickCover = function () {
    const i = document.createElement('input')
    i.type = 'file'
    i.accept = 'image/png,image/jpeg,image/gif,image/webp'
    i.dataset.f = 'cover-file'
    i.addEventListener('change', async () => {
      const f = i.files[0]
      if (!f || !/^image\/(png|jpeg|gif|webp)$/.test(f.type)) return
      try {
        this.setCover((await upload(this.id, f)).src)
      } catch (err) {
        this.setSaved(err.message)
      }
    })
    i.click()
  }

  P.removeCover = function () {
    const e = this.editor
    const first = e.state.doc.firstChild
    if (first && first.type.name === 'cover') e.view.dispatch(e.state.tr.delete(0, first.nodeSize))
  }

  // draw a cover from words with the picture model the company connected
  P.drawCover = async function () {
    const info = await this.assistInfo(true)
    if (!info.on || !info.images) return this.setSaved(info.on ? 'No picture model is connected, so a cover cannot be drawn.' : info.message)
    const words = document.createElement('textarea')
    words.rows = 3
    words.dataset.f = 'cover-prompt'
    words.placeholder = 'Describe the cover: a wide picture of a factory floor at dawn'
    words.value = this.editor.state.doc.firstChild && this.editor.state.doc.firstChild.type.name === 'heading' ? this.editor.state.doc.firstChild.textContent : ''
    const body = el('div', 'rd-fields')
    const l = el('label', 'rd-field')
    l.append(el('span', '', 'Describe the cover'), words)
    body.append(l)
    this.dialog('Draw a cover image', body, async () => {
      const p = words.value.trim()
      if (!p) return
      this.setSaved('Drawing the cover\u2026')
      const r = await fetch(`/documents/${this.id}/assist/image`, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify({ prompt: p + ', a wide banner picture' }) })
      const j = await r.json().catch(() => ({}))
      if (!r.ok) return this.setSaved(j.error || 'The model could not draw that')
      const bytes = Uint8Array.from(atob(j.data), (c) => c.charCodeAt(0))
      const ext = (j.type.split('/')[1] || 'png').replace('jpeg', 'jpg')
      try {
        this.setCover((await upload(this.id, new File([bytes], `cover.${ext}`, { type: j.type }))).src)
        this.setSaved('Cover drawn')
      } catch (err) {
        this.setSaved(err.message)
      }
    }, 'Draw')
    setTimeout(() => words.focus(), 0)
  }

  // Insert, Image, Take a photo: the device's camera, a preview, and Capture puts the picture in the document at the caret
  P.cameraPicture = async function () {
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) return this.setSaved('This browser cannot reach a camera.')
    let stream
    try {
      stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' }, audio: false })
    } catch (_) {
      return this.setSaved('The camera did not open. Allow the camera for this page and try again.')
    }
    const video = el('video', 'rd-camera')
    video.autoplay = true
    video.muted = true
    video.playsInline = true
    video.dataset.f = 'camera-preview'
    video.srcObject = stream
    const body = el('div', 'rd-fields')
    body.append(video)
    const stop = () => stream.getTracks().forEach((t) => t.stop())
    this.dialog('Take a photo', body, async () => {
      const w = video.videoWidth || 1280
      const h = video.videoHeight || 720
      const c = document.createElement('canvas')
      c.width = w
      c.height = h
      c.getContext('2d').drawImage(video, 0, 0, w, h)
      stop()
      const blob = await new Promise((res) => c.toBlob(res, 'image/jpeg', 0.9))
      if (blob) await this.addImages([new File([blob], 'Photo.jpg', { type: 'image/jpeg' })])
    }, 'Capture')
    // closing the dialog any other way lets the camera go
    const d = document.querySelector('dialog.rd-dialog')
    if (d) d.addEventListener('close', stop)
  }

  P.onCoverAction = function (ev) {
    if (!this.canEdit || this.mode === 'view') return
    const a = ev.detail.action
    if (a === 'replace') this.pickCover()
    else if (a === 'draw') this.drawCover()
    else if (a === 'remove') this.removeCover()
  }
}

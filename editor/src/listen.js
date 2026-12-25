// Insert, Audio: a Listen button in the text. The words after the button are what a reader hears when they press it, in the narrator the
// button names (or the one they chose for themselves). The words are ordinary text, so every export and a Markdown copy keep them.
import { Node } from '@tiptap/core'
import { Reader, narrationInfo, savedNarrator } from './narrate.js'

export const SIZES = { s: 1.1, m: 1.5, l: 2.1 }
export const cleanRate = (v) => {
  const n = +v
  return Number.isFinite(n) && n >= 0.5 && n <= 3 ? Math.round(n * 100) / 100 : 1
}
export const cleanSize = (v) => (SIZES[v] ? v : 'm')
export const cleanColor = (v) => (/^#[0-9a-f]{6}$/i.test(v || '') ? v.toLowerCase() : '')
// how long the words take to read aloud at a speed: about 150 words a minute at normal speed
export function readTime(text, rate) {
  const words = String(text || '').trim().split(/\s+/).filter(Boolean).length
  const sec = Math.max(1, Math.round((words / 150) * 60 / cleanRate(rate)))
  return sec < 60 ? sec + ' sec' : Math.round(sec / 60) + ' min'
}

export const Listen = Node.create({
  name: 'listen',
  group: 'inline',
  inline: true,
  content: 'text*',
  marks: '',
  selectable: true,
  addAttributes() {
    return {
      narrator: { default: '', parseHTML: (el) => el.getAttribute('data-narrator') || '', renderHTML: (a) => (a.narrator ? { 'data-narrator': a.narrator } : {}) },
      // how fast it reads, how big the button is and what color, as Docs lets the author set them
      rate: { default: 1, parseHTML: (el) => cleanRate(el.getAttribute('data-rate')), renderHTML: (a) => (cleanRate(a.rate) !== 1 ? { 'data-rate': String(cleanRate(a.rate)) } : {}) },
      size: { default: 'm', parseHTML: (el) => cleanSize(el.getAttribute('data-size')), renderHTML: (a) => (cleanSize(a.size) !== 'm' ? { 'data-size': cleanSize(a.size) } : {}) },
      color: { default: '', parseHTML: (el) => cleanColor(el.getAttribute('data-color')), renderHTML: (a) => (cleanColor(a.color) ? { 'data-color': cleanColor(a.color) } : {}) },
    }
  },
  parseHTML: () => [{ tag: 'span[data-listen]', contentElement: '.rd-listen-text' }],
  renderHTML: ({ node }) => ['span', { 'data-listen': '', class: 'rd-listen', 'data-narrator': node.attrs.narrator || null }, ['span', { class: 'rd-listen-text' }, 0]],
  // a Markdown or plain copy keeps what the button reads
  renderMarkdown: (n, h) => h.renderChildren(n.content || []),
  addNodeView() {
    return ({ node, editor }) => {
      let cur = node
      const dom = document.createElement('span')
      dom.className = 'rd-listen'
      dom.dataset.listen = ''
      const btn = document.createElement('button')
      btn.type = 'button'
      btn.contentEditable = 'false'
      btn.className = 'rd-listen-btn hc-listen'
      btn.setAttribute('aria-label', 'Listen')
      btn.title = 'Listen'
      const icon = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
      icon.setAttribute('viewBox', '0 0 16 16')
      icon.setAttribute('width', '14')
      icon.setAttribute('height', '14')
      icon.setAttribute('aria-hidden', 'true')
      const path = document.createElementNS('http://www.w3.org/2000/svg', 'path')
      icon.appendChild(path)
      btn.appendChild(icon)
      const contentDOM = document.createElement('span')
      contentDOM.className = 'rd-listen-text'
      const who = document.createElement('span')
      who.className = 'rd-listen-who'
      who.contentEditable = 'false'
      dom.append(btn, contentDOM, who)
      const draw = (state) => {
        const playing = state === 'playing' || state === 'loading'
        path.setAttribute('d', playing ? 'M4 3h3v10H4zM9 3h3v10H9z' : 'M4 2.5v11l9-5.5z')
        path.setAttribute('fill', 'currentColor')
        btn.setAttribute('aria-label', playing ? 'Pause' : 'Listen')
        btn.title = playing ? 'Pause' : 'Listen'
        btn.dataset.state = state || 'idle'
      }
      draw('idle')
      const docId = () => {
        const h = dom.closest('[data-richdoc]')
        return h ? h.getAttribute('data-richdoc') : ''
      }
      let reader = null
      const label = async () => {
        // a node view is made before it is in the page, so the document is found on the next turn
        if (!docId()) return setTimeout(label, 50)
        const info = await narrationInfo(docId())
        const id = cur.attrs.narrator || savedNarrator()
        const nn = info.narrators.find((x) => x.id === id) || info.narrators[0]
        who.textContent = [info.speech && nn ? nn.name : '', cur.textContent.trim() ? readTime(cur.textContent, cur.attrs.rate) : ''].filter(Boolean).join(', ')
        const k = SIZES[cleanSize(cur.attrs.size)]
        btn.style.width = btn.style.height = k + 'em'
        btn.style.background = cleanColor(cur.attrs.color) || ''
      }
      btn.addEventListener('mousedown', (e) => e.preventDefault())
      btn.addEventListener('click', () => {
        const text = cur.textContent.trim()
        if (!reader) {
          reader = new Reader(docId(), {
            narrator: cur.attrs.narrator || savedNarrator(),
            onState: (s, d) => {
              draw(s)
              dom.dataset.reading = s === 'playing' || s === 'loading' || s === 'paused' ? '1' : ''
              if (s === 'error') {
                btn.title = d || 'It could not be read'
                dom.dataset.error = d || ''
              } else dom.dataset.error = ''
            },
          })
        }
        if (reader.state === 'playing' || reader.state === 'loading') return reader.pause()
        if (reader.state === 'paused') return reader.resume()
        reader.narrator = cur.attrs.narrator || savedNarrator()
        reader.setRate(cleanRate(cur.attrs.rate))
        reader.start(text)
      })
      label()
      return {
        dom,
        contentDOM,
        update(n) {
          if (n.type !== node.type) return false
          cur = n
          label()
          return true
        },
        destroy() {
          if (reader) reader.stop()
        },
        stopEvent: (e) => e.target === btn,
        // only changes to the words are the editor's business; the button, the narrator's name and this wrapper's own state are drawn here
        ignoreMutation: (m) => m.type !== 'selection' && !contentDOM.contains(m.target),
      }
    }
  },
})

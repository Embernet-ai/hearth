// Chips, captions and cross-references, citations, drawings and video: the things Docs lets a person drop into the text from the Insert menu or the @ menu.
import { Node, Extension } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'

const str = (v, n) => (typeof v === 'string' ? v.slice(0, n) : '')

// ---- chips: date, dropdown, variable, person, file, place, cross-reference, citation -----------------------------------------
export const KINDS = ['date', 'dropdown', 'variable', 'person', 'file', 'place', 'event', 'link', 'ref', 'cite']
export const Chip = Node.create({
  name: 'chip',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    const j = (name, d) => ({
      default: d,
      parseHTML: (el) => {
        try {
          return JSON.parse(el.getAttribute('data-' + name) || 'null') ?? d
        } catch (_) {
          return d
        }
      },
      renderHTML: (a) => (a[name] !== d && a[name] !== null ? { ['data-' + name]: JSON.stringify(a[name]) } : {}),
    })
    return { kind: j('kind', 'date'), label: j('label', ''), value: j('value', ''), options: j('options', null), href: j('href', '') }
  },
  parseHTML: () => [{ tag: 'span[data-chip]' }],
  renderHTML: ({ node }) => ['span', { 'data-chip': '', class: 'rd-chip-n', 'data-kind': JSON.stringify(node.attrs.kind) }, node.attrs.label || node.attrs.value || ''],
  // Markdown and plain copies keep what the chip says
  renderMarkdown: (n) => n.attrs.label || n.attrs.value || '',
  addNodeView() {
    return ({ node, editor, getPos }) => {
      let cur = node
      const dom = document.createElement('span')
      dom.className = 'rd-chip-n'
      dom.contentEditable = 'false'
      const text = (n) => {
        const a = n.attrs
        if (a.kind === 'ref') return refLabel(editor.state.doc, a.value) || a.label || 'reference'
        if (a.kind === 'cite') return citeText(editor.state.doc, a.value)
        if (a.kind === 'dropdown') return (a.value || 'Choose') + ' \u25be'
        if (a.kind === 'variable') return a.value ? a.value : '{' + (a.label || 'variable') + '}'
        if (a.kind === 'person') return '@' + (a.label || 'person')
        return a.label || a.value || ''
      }
      const draw = () => {
        dom.dataset.kind = cur.attrs.kind
        dom.textContent = text(cur)
        if (cur.attrs.kind === 'dropdown') dom.title = 'Click to choose'
        if (['file', 'place', 'event', 'link'].includes(cur.attrs.kind)) dom.title = cur.attrs.href || ''
      }
      draw()
      const live = cur.attrs.kind === 'ref' || cur.attrs.kind === 'cite'
      if (live) editor.on('update', draw)
      dom.addEventListener('click', (ev) => {
        if (!editor.isEditable && !['file', 'event', 'link'].includes(cur.attrs.kind)) return
        const pos = getPos()
        const a = cur.attrs
        const opens = ['file', 'event', 'link'].includes(a.kind)
        if (opens && a.href && (ev.ctrlKey || ev.metaKey || !editor.isEditable || a.kind !== 'file')) window.open(a.href, '_blank', 'noopener')
        else if (a.kind === 'file' && a.href) dom.dispatchEvent(new CustomEvent('chip-card', { bubbles: true, detail: { pos, href: a.href } }))
        else dom.dispatchEvent(new CustomEvent('chip-edit', { bubbles: true, detail: { pos, node: cur } }))
      })
      return {
        dom,
        update: (n) => {
          if (n.type !== cur.type) return false
          cur = n
          draw()
          return true
        },
        stopEvent: () => false,
        destroy: () => live && editor.off('update', draw),
      }
    }
  },
  addCommands() {
    return { insertChip: (attrs) => ({ commands }) => commands.insertContent([{ type: this.name, attrs }, { type: 'text', text: ' ' }]) }
  },
})

// ---- captions and cross-references -----------------------------------------------------------------------------------------
// A caption is a paragraph with a kind ("Figure", "Table") and an id; numbers count the captions of that kind in order and are drawn in front by a decoration.
export const Captions = Extension.create({
  name: 'hearthCaptions',
  addGlobalAttributes() {
    return [
      {
        types: ['paragraph'],
        attributes: {
          caption: { default: null, keepOnSplit: false, parseHTML: (el) => el.getAttribute('data-caption'), renderHTML: (a) => (a.caption ? { 'data-caption': a.caption } : {}) },
          cid: { default: null, keepOnSplit: false, parseHTML: (el) => el.getAttribute('data-cid'), renderHTML: (a) => (a.cid ? { 'data-cid': a.cid } : {}) },
        },
      },
    ]
  },
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('hearthCaptions'),
        props: {
          decorations(state) {
            let ds = null
            const n = {}
            state.doc.descendants((node, pos) => {
              if (node.type.name === 'paragraph' && node.attrs.caption) {
                n[node.attrs.caption] = (n[node.attrs.caption] || 0) + 1
                const w = document.createElement('span')
                w.className = 'rd-cap-n'
                w.textContent = `${node.attrs.caption} ${n[node.attrs.caption]}: `
                ;(ds = ds || []).push(Decoration.widget(pos + 1, w, { side: -1, key: 'cap' + node.attrs.cid + n[node.attrs.caption] }))
              }
              return !node.isLeaf && node.type.name !== 'paragraph'
            })
            return ds ? DecorationSet.create(state.doc, ds) : null
          },
        },
      }),
    ]
  },
})

export function captionsOf(doc) {
  const out = []
  const n = {}
  doc.descendants((node) => {
    if (node.type.name === 'paragraph' && node.attrs.caption) {
      n[node.attrs.caption] = (n[node.attrs.caption] || 0) + 1
      out.push({ id: node.attrs.cid, kind: node.attrs.caption, n: n[node.attrs.caption], text: node.textContent })
    }
    return node.type.name !== 'paragraph'
  })
  return out
}
export function refLabel(doc, id) {
  const c = captionsOf(doc).find((x) => x.id === id)
  return c ? `${c.kind} ${c.n}` : ''
}

// ---- citations --------------------------------------------------------------------------------------------------------------
// Sources live on the document (doc.attrs.sources); a citation chip points at one by id, and the bibliography block lists them in the document's style.
export const CITE_STYLES = [['apa', 'APA'], ['mla', 'MLA'], ['chicago', 'Chicago']]
export function sourcesOf(doc) {
  const s = doc.attrs.sources
  return Array.isArray(s) ? s.filter((x) => x && typeof x === 'object' && x.id) : []
}
const lastName = (a) => (str(a, 120).split(',')[0] || str(a, 120).split(' ').pop() || '').trim()
export function citeText(doc, id) {
  const s = sourcesOf(doc).find((x) => x.id === id)
  if (!s) return '(source missing)'
  const style = doc.attrs.citeStyle || 'apa'
  const who = lastName(s.author) || str(s.title, 30)
  if (style === 'mla') return `(${who}${s.page ? ' ' + s.page : ''})`
  if (style === 'chicago') return `(${who} ${s.year || 'n.d.'}${s.page ? ', ' + s.page : ''})`
  return `(${who}, ${s.year || 'n.d.'}${s.page ? ', p. ' + s.page : ''})`
}
export function bibliographyLines(doc) {
  const style = doc.attrs.citeStyle || 'apa'
  return sourcesOf(doc)
    .slice()
    .sort((a, b) => lastName(a.author).localeCompare(lastName(b.author)) || String(a.title).localeCompare(String(b.title)))
    .map((s) => {
      const au = str(s.author, 200) || 'Unknown author'
      const url = s.url ? ` ${s.url}` : ''
      if (style === 'mla') return `${au}. "${s.title}." ${s.publisher ? s.publisher + ', ' : ''}${s.year || 'n.d.'}.${url}`
      if (style === 'chicago') return `${au}. ${s.title}. ${s.publisher ? s.publisher + ', ' : ''}${s.year || 'n.d.'}.${url}`
      return `${au} (${s.year || 'n.d.'}). ${s.title}. ${s.publisher ? s.publisher + '.' : ''}${url}`
    })
}
export const Bibliography = Node.create({
  name: 'bibliography',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  parseHTML: () => [{ tag: 'section[data-bibliography]' }],
  renderHTML: () => ['section', { 'data-bibliography': '' }, 'Bibliography'],
  renderMarkdown: () => '',
  addNodeView() {
    return ({ editor }) => {
      const dom = document.createElement('section')
      dom.className = 'rd-bib'
      dom.contentEditable = 'false'
      const draw = () => {
        dom.textContent = ''
        const h = document.createElement('div')
        h.className = 'rd-toc-title'
        h.textContent = { mla: 'Works Cited', chicago: 'Bibliography' }[editor.state.doc.attrs.citeStyle] || 'References'
        dom.appendChild(h)
        const lines = bibliographyLines(editor.state.doc)
        if (!lines.length) {
          const p = document.createElement('div')
          p.className = 'muted small'
          p.textContent = 'Sources you add appear here.'
          dom.appendChild(p)
        }
        for (const l of lines) {
          const p = document.createElement('p')
          p.className = 'rd-bib-line'
          p.textContent = l
          dom.appendChild(p)
        }
      }
      draw()
      editor.on('update', draw)
      return { dom, destroy: () => editor.off('update', draw), ignoreMutation: () => true }
    }
  },
  addCommands() {
    return { insertBibliography: () => ({ commands }) => commands.insertContent({ type: this.name }) }
  },
})

// ---- drawings: shapes kept as data and drawn as SVG -------------------------------------------------------------------------------
const NUM = (v, d = 0) => (typeof v === 'number' && isFinite(v) ? v : d)
const COL = (v, d) => (typeof v === 'string' && /^#[0-9a-f]{3,8}$/i.test(v) ? v : d)
export function drawingSvg(a, doc = document) {
  const ns = 'http://www.w3.org/2000/svg'
  const w = Math.max(40, Math.min(1200, NUM(a.w, 480)))
  const h = Math.max(40, Math.min(1200, NUM(a.h, 280)))
  const svg = doc.createElementNS(ns, 'svg')
  svg.setAttribute('viewBox', `0 0 ${w} ${h}`)
  svg.setAttribute('width', String(w))
  svg.setAttribute('height', String(h))
  svg.setAttribute('class', 'rd-drawing-svg')
  svg.setAttribute('role', 'img')
  svg.setAttribute('aria-label', str(a.alt, 200) || 'Drawing')
  for (const s of Array.isArray(a.shapes) ? a.shapes.slice(0, 2000) : []) {
    if (!s || typeof s !== 'object') continue
    const stroke = COL(s.c, '#000000')
    const fill = s.f ? COL(s.f, 'none') : 'none'
    const sw = Math.max(1, Math.min(30, NUM(s.w, 2)))
    let n
    if (s.t === 'path' && Array.isArray(s.p)) {
      n = doc.createElementNS(ns, 'path')
      n.setAttribute('d', s.p.slice(0, 5000).map((q, i) => `${i ? 'L' : 'M'}${NUM(q[0]).toFixed(1)} ${NUM(q[1]).toFixed(1)}`).join(' '))
      n.setAttribute('fill', 'none')
      n.setAttribute('stroke-linecap', 'round')
      n.setAttribute('stroke-linejoin', 'round')
    } else if (s.t === 'line') {
      n = doc.createElementNS(ns, 'line')
      for (const [k, v] of [['x1', s.x], ['y1', s.y], ['x2', s.x2], ['y2', s.y2]]) n.setAttribute(k, String(NUM(v)))
    } else if (s.t === 'rect') {
      n = doc.createElementNS(ns, 'rect')
      n.setAttribute('x', String(Math.min(NUM(s.x), NUM(s.x2))))
      n.setAttribute('y', String(Math.min(NUM(s.y), NUM(s.y2))))
      n.setAttribute('width', String(Math.abs(NUM(s.x2) - NUM(s.x))))
      n.setAttribute('height', String(Math.abs(NUM(s.y2) - NUM(s.y))))
      n.setAttribute('fill', fill)
    } else if (s.t === 'ellipse') {
      n = doc.createElementNS(ns, 'ellipse')
      n.setAttribute('cx', String((NUM(s.x) + NUM(s.x2)) / 2))
      n.setAttribute('cy', String((NUM(s.y) + NUM(s.y2)) / 2))
      n.setAttribute('rx', String(Math.abs(NUM(s.x2) - NUM(s.x)) / 2))
      n.setAttribute('ry', String(Math.abs(NUM(s.y2) - NUM(s.y)) / 2))
      n.setAttribute('fill', fill)
    } else if (s.t === 'text') {
      n = doc.createElementNS(ns, 'text')
      n.setAttribute('x', String(NUM(s.x)))
      n.setAttribute('y', String(NUM(s.y)))
      n.setAttribute('font-size', String(Math.max(8, Math.min(120, NUM(s.size, 18)))))
      n.setAttribute('fill', stroke)
      n.textContent = str(s.text, 200)
      svg.appendChild(n)
      continue
    } else continue
    n.setAttribute('stroke', stroke)
    n.setAttribute('stroke-width', String(sw))
    svg.appendChild(n)
  }
  return svg
}

export const Drawing = Node.create({
  name: 'drawing',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  addAttributes() {
    const j = (name, d) => ({
      default: d,
      parseHTML: (el) => {
        try {
          return JSON.parse(el.getAttribute('data-' + name) || 'null') ?? d
        } catch (_) {
          return d
        }
      },
      renderHTML: (a) => ({ ['data-' + name]: JSON.stringify(a[name]) }),
    })
    return { w: j('w', 480), h: j('h', 280), shapes: j('shapes', []), alt: j('alt', '') }
  },
  parseHTML: () => [{ tag: 'figure[data-drawing]' }],
  renderHTML: ({ node }) => ['figure', { 'data-drawing': '', 'data-w': JSON.stringify(node.attrs.w), 'data-h': JSON.stringify(node.attrs.h), 'data-shapes': JSON.stringify(node.attrs.shapes), 'data-alt': JSON.stringify(node.attrs.alt) }, 'Drawing'],
  renderMarkdown: () => '',
  addNodeView() {
    return ({ node }) => {
      const dom = document.createElement('figure')
      dom.className = 'rd-drawing'
      dom.contentEditable = 'false'
      let cur = node
      const draw = () => {
        dom.textContent = ''
        dom.appendChild(drawingSvg(cur.attrs))
        dom.title = 'Double-click to edit the drawing'
      }
      draw()
      dom.addEventListener('dblclick', () => dom.dispatchEvent(new CustomEvent('drawing-edit', { bubbles: true })))
      return {
        dom,
        update: (n) => {
          if (n.type !== cur.type) return false
          cur = n
          draw()
          return true
        },
        stopEvent: () => false,
        ignoreMutation: () => true,
      }
    }
  },
})

// ---- video -------------------------------------------------------------------------------------------------------------------
export function youtubeId(u) {
  const m = /^(?:https?:\/\/)?(?:www\.|m\.)?(?:youtube\.com\/(?:watch\?(?:.*&)?v=|embed\/|shorts\/)|youtu\.be\/)([\w-]{11})/.exec(String(u).trim())
  return m ? m[1] : ''
}
export const Video = Node.create({
  name: 'video',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  addAttributes() {
    return {
      src: { default: '', parseHTML: (el) => el.getAttribute('data-src') || '', renderHTML: (a) => ({ 'data-src': a.src }) },
      yt: { default: '', parseHTML: (el) => el.getAttribute('data-yt') || '', renderHTML: (a) => ({ 'data-yt': a.yt }) },
    }
  },
  parseHTML: () => [{ tag: 'figure[data-video]' }],
  renderHTML: ({ node }) => ['figure', { 'data-video': '', 'data-src': node.attrs.src, 'data-yt': node.attrs.yt }, 'Video'],
  renderMarkdown: (n) => (n.attrs.yt ? `https://www.youtube.com/watch?v=${n.attrs.yt}\n\n` : ''),
  addNodeView() {
    return ({ node }) => {
      const dom = document.createElement('figure')
      dom.className = 'rd-video'
      dom.contentEditable = 'false'
      const a = node.attrs
      if (/^[\w-]{11}$/.test(a.yt)) {
        const f = document.createElement('iframe')
        f.src = `https://www.youtube-nocookie.com/embed/${a.yt}`
        f.setAttribute('allowfullscreen', '')
        f.setAttribute('loading', 'lazy')
        f.setAttribute('referrerpolicy', 'strict-origin-when-cross-origin')
        f.title = 'Video'
        dom.appendChild(f)
      } else if (/^\/documents\/[0-9a-f-]{36}\/files\//.test(a.src)) {
        const v = document.createElement('video')
        v.controls = true
        v.preload = 'metadata'
        v.src = a.src
        dom.appendChild(v)
      }
      return { dom, stopEvent: () => false, ignoreMutation: () => true }
    }
  },
})

// ---- linked Sheets ranges and Slides slides ---------------------------------------------------------------------------------------
// The document keeps only where the object comes from. It is read again each time the document opens (and on Refresh), so it is always as the
// sheet or the deck is now.
const UUID = /^[0-9a-f-]{36}$/i
const svgEl = (tag, attrs, text) => {
  const n = document.createElementNS('http://www.w3.org/2000/svg', tag)
  for (const [k, v] of Object.entries(attrs || {})) n.setAttribute(k, String(v))
  if (text !== undefined) n.textContent = text
  return n
}
const PALETTE = ['#3b6fd1', '#e0883a', '#4aa36b', '#b24ba3', '#d1493b', '#7a7a7a']

// a bar chart of a range: the first column names the groups, every other numeric column is a series
export function chartSvg(rows) {
  const body = rows.slice(1)
  const heads = rows[0] || []
  const series = []
  for (let c = 1; c < heads.length; c++) {
    const vals = body.map((r) => parseFloat(String(r[c] || '').replace(/[$,%\s]/g, '')))
    if (vals.some((v) => !isNaN(v))) series.push({ name: heads[c], vals: vals.map((v) => (isNaN(v) ? 0 : v)), c })
  }
  const W = 520
  const H = 260
  const svg = svgEl('svg', { viewBox: `0 0 ${W} ${H}`, width: W, height: H, class: 'rd-linked-chart', role: 'img', 'aria-label': 'Chart from a sheet' })
  const max = Math.max(1, ...series.flatMap((s) => s.vals))
  const gw = (W - 60) / Math.max(1, body.length)
  const bw = Math.max(4, (gw * 0.8) / Math.max(1, series.length))
  svg.appendChild(svgEl('line', { x1: 40, y1: H - 40, x2: W - 10, y2: H - 40, stroke: '#888' }))
  body.forEach((r, i) => {
    series.forEach((s, j) => {
      const h = (s.vals[i] / max) * (H - 80)
      svg.appendChild(svgEl('rect', { x: 45 + i * gw + j * bw, y: H - 40 - h, width: bw - 1, height: h, fill: PALETTE[j % PALETTE.length], 'data-bar': '' }))
    })
    svg.appendChild(svgEl('text', { x: 45 + i * gw, y: H - 24, 'font-size': 11, fill: '#555' }, String(r[0] || '').slice(0, 10)))
  })
  series.forEach((s, j) => {
    svg.appendChild(svgEl('rect', { x: 45 + j * 90, y: 8, width: 10, height: 10, fill: PALETTE[j % PALETTE.length] }))
    svg.appendChild(svgEl('text', { x: 59 + j * 90, y: 17, 'font-size': 11, fill: '#555' }, String(s.name || '').slice(0, 10)))
  })
  return svg
}

export const Linked = Node.create({
  name: 'linked',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  addAttributes() {
    const a = (name, d) => ({ default: d, parseHTML: (el) => el.getAttribute('data-' + name) || d, renderHTML: (at) => ({ ['data-' + name]: at[name] }) })
    return { kind: a('kind', 'sheet'), id: a('id', ''), tab: a('tab', ''), range: a('range', ''), n: a('n', '1'), view: a('view', 'table'), title: a('title', '') }
  },
  parseHTML: () => [{ tag: 'figure[data-linked]' }],
  renderHTML: ({ node }) => ['figure', { 'data-linked': '', 'data-kind': node.attrs.kind, 'data-id': node.attrs.id, 'data-tab': node.attrs.tab, 'data-range': node.attrs.range, 'data-n': node.attrs.n, 'data-view': node.attrs.view, 'data-title': node.attrs.title }, node.attrs.title || 'Linked object'],
  renderMarkdown: (n) => (n.attrs.title ? n.attrs.title + '\n\n' : ''),
  addNodeView() {
    return ({ node }) => {
      let cur = node
      const dom = document.createElement('figure')
      dom.className = 'rd-linked'
      dom.contentEditable = 'false'
      const body = document.createElement('div')
      const bar = document.createElement('figcaption')
      bar.className = 'rd-linked-bar muted small'
      dom.append(body, bar)
      const draw = async () => {
        const a = cur.attrs
        body.textContent = ''
        bar.textContent = ''
        if (!UUID.test(a.id)) {
          body.textContent = 'This link is broken.'
          return
        }
        const base = a.kind === 'slide' ? `/slides/${a.id}` : `/sheets/${a.id}`
        const open = document.createElement('a')
        open.href = base
        open.target = '_blank'
        open.rel = 'noopener'
        open.textContent = 'Open ' + (a.title || (a.kind === 'slide' ? 'the deck' : 'the sheet'))
        const refresh = document.createElement('button')
        refresh.type = 'button'
        refresh.className = 'ghost small'
        refresh.textContent = 'Refresh'
        refresh.addEventListener('click', draw)
        bar.append(open, document.createTextNode(' '), refresh)
        if (a.kind === 'slide') {
          const img = document.createElement('img')
          img.alt = (a.title || 'Slide') + ', slide ' + a.n
          img.src = `${base}/slide.svg?n=${encodeURIComponent(a.n)}&t=${Date.now()}`
          img.className = 'rd-linked-slide'
          body.appendChild(img)
          return
        }
        body.textContent = 'Loading'
        try {
          const r = await fetch(`${base}/range.json?range=${encodeURIComponent(a.range)}&tab=${encodeURIComponent(a.tab)}`, { credentials: 'same-origin', headers: { Accept: 'application/json' } })
          const j = await r.json().catch(() => ({}))
          body.textContent = ''
          if (r.status !== 200) {
            body.textContent = j.error || 'The sheet could not be read.'
            return
          }
          if (a.view === 'chart') body.appendChild(chartSvg(j.rows))
          else {
            const t = document.createElement('table')
            t.className = 'rd-linked-table'
            j.rows.forEach((row, i) => {
              const tr = document.createElement('tr')
              for (const c of row) {
                const td = document.createElement(i === 0 ? 'th' : 'td')
                td.textContent = c
                tr.appendChild(td)
              }
              t.appendChild(tr)
            })
            body.appendChild(t)
          }
        } catch (_) {
          body.textContent = 'The sheet could not be read.'
        }
      }
      draw()
      return {
        dom,
        update: (n) => {
          if (n.type !== cur.type) return false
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

// ---- equations (D6) --------------------------------------------------------------------------------------------------------------
// An equation is LaTeX the person typed, drawn by KaTeX. The drawing code (static/math.js and katex/katex.css) loads the first time a document holds a
// formula, so a document without one opens as fast as before. Until it arrives, and in any file that cannot typeset, the formula reads as its LaTeX.
// where this bundle was loaded from, so math.js and the katex files come from the same versioned folder
const MATHBASE = typeof document !== 'undefined' && document.currentScript && document.currentScript.src ? document.currentScript.src.replace(/[^/]*$/, '') : '/static/'
let mathWait = []
let mathState = ''
export function needMath(fn) {
  if (window.hearthMath) return fn()
  mathWait.push(fn)
  if (mathState) return
  mathState = 'loading'
  const base = MATHBASE
  const l = document.createElement('link')
  l.rel = 'stylesheet'
  l.href = base + 'katex/katex.css'
  document.head.appendChild(l)
  const sc = document.createElement('script')
  sc.src = base + 'math.js'
  sc.async = true
  sc.onload = () => {
    mathState = 'ready'
    const w = mathWait
    mathWait = []
    w.forEach((f) => f())
  }
  sc.onerror = () => {
    mathState = ''
    mathWait = []
  }
  document.head.appendChild(sc)
}
export function drawMath(el, tex, display) {
  el.textContent = tex
  needMath(() => window.hearthMath.render(tex, el, display))
}
export const Equation = Node.create({
  name: 'equation',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    return {
      tex: { default: '', parseHTML: (el) => el.getAttribute('data-tex') || '', renderHTML: (a) => ({ 'data-tex': a.tex }) },
      display: { default: false, parseHTML: (el) => el.hasAttribute('data-display'), renderHTML: (a) => (a.display ? { 'data-display': '' } : {}) },
    }
  },
  parseHTML: () => [{ tag: 'span[data-equation]' }],
  renderHTML: ({ node }) => ['span', { 'data-equation': '', class: 'rd-eq' }, node.attrs.display ? '$$' + node.attrs.tex + '$$' : '$' + node.attrs.tex + '$'],
  renderMarkdown: (n) => (n.attrs.display ? '$$' + n.attrs.tex + '$$' : '$' + n.attrs.tex + '$'),
  addNodeView() {
    return ({ node, getPos }) => {
      let cur = node
      const dom = document.createElement('span')
      dom.className = 'rd-eq'
      dom.contentEditable = 'false'
      const draw = () => {
        dom.classList.toggle('rd-eq-display', !!cur.attrs.display)
        dom.title = 'Double-click to edit the equation'
        dom.setAttribute('aria-label', 'Equation: ' + cur.attrs.tex)
        drawMath(dom, cur.attrs.tex, !!cur.attrs.display)
      }
      draw()
      dom.addEventListener('dblclick', () => dom.dispatchEvent(new CustomEvent('equation-edit', { bubbles: true, detail: { pos: getPos(), node: cur } })))
      return {
        dom,
        update: (n) => {
          if (n.type !== cur.type) return false
          if (n.attrs.tex !== cur.attrs.tex || n.attrs.display !== cur.attrs.display) {
            cur = n
            draw()
          }
          cur = n
          return true
        },
        stopEvent: () => false,
        // KaTeX writes its own children into the view; none of that is a change to the document
        ignoreMutation: () => true,
      }
    }
  },
  addCommands() {
    return { insertEquation: (attrs) => ({ commands }) => commands.insertContent([{ type: this.name, attrs }, { type: 'text', text: ' ' }]) }
  },
})

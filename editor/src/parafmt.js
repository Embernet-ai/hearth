// Format menu dialogs for the paragraph: borders and shading, custom spacing, letter spacing. The paragraph attributes live in indent.js.
import { cleanBorder } from './indent.js'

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
const numberIn = (v, min, max, step, f) => {
  const x = el('input')
  x.type = 'number'
  x.min = String(min)
  x.max = String(max)
  x.step = String(step)
  x.value = v === null || v === undefined ? '' : String(v)
  x.dataset.f = f
  return x
}
const box = (on, f) => {
  const x = el('input')
  x.type = 'checkbox'
  x.checked = !!on
  x.dataset.f = f
  return x
}

export function installParaFormat(Session) {
  const P = Session.prototype

  // Format, Paragraph styles, Borders and shading: which sides, width, dash style and color, the paragraph's own color and padding, and a reset.
  P.paraBorderDialog = function () {
    const e = this.editor
    const a = e.getAttributes('paragraph').pb !== undefined ? e.getAttributes('paragraph') : e.getAttributes('heading')
    const cur = cleanBorder(a.pb) || { s: '', w: 1, k: 'solid', c: '#000000' }
    const sides = [['t', 'Top'], ['b', 'Bottom'], ['l', 'Left'], ['r', 'Right'], ['m', 'Between paragraphs']]
    const boxes = sides.map(([k]) => box(cur.s.includes(k), 'side-' + k))
    const w = numberIn(cur.w, 0.5, 6, 0.5, 'width')
    const k = el('select')
    k.dataset.f = 'style'
    for (const [v, t] of [['solid', 'Solid'], ['dashed', 'Dashed'], ['dotted', 'Dotted']]) {
      const o = el('option', '', t)
      o.value = v
      k.appendChild(o)
    }
    k.value = cur.k
    const c = el('input')
    c.type = 'color'
    c.value = cur.c
    c.dataset.f = 'color'
    const sh = el('input')
    sh.type = 'color'
    sh.value = a.pshade || '#ffffff'
    sh.dataset.f = 'shade'
    const useSh = box(!!a.pshade, 'useshade')
    const pad = numberIn(a.ppad || 0, 0, 36, 1, 'padding')
    const body = el('div', 'rd-fields')
    sides.forEach(([, t], i) => body.append(field(t + ' border', boxes[i])))
    body.append(field('Border width (px)', w), field('Border style', k), field('Border color', c), field('Shade the paragraph', useSh), field('Shading color', sh), field('Padding (pt)', pad))
    this.dialog('Paragraph borders and shading', body, () => {
      const s = sides.filter((_, i) => boxes[i].checked).map(([x]) => x).join('')
      e.chain().focus().setParaFormat({ pb: s ? { s, w: +w.value || 1, k: k.value, c: c.value } : null, pshade: useSh.checked ? sh.value : null, ppad: +pad.value > 0 ? +pad.value : null }).run()
    })
  }
  // Format, Reset borders and color
  P.resetParaBorders = function () {
    this.editor.chain().focus().setParaFormat({ pb: null, pshade: null, ppad: null }).run()
  }

  // Format, Line and paragraph spacing, Custom spacing: the points before and after, and the line spacing as a multiple.
  P.spacingDialog = function () {
    const e = this.editor
    const a = e.getAttributes('paragraph').spaceAfter !== undefined ? e.getAttributes('paragraph') : e.getAttributes('heading')
    const lh = numberIn(a.lineHeight || '', 0.5, 6, 0.05, 'lineheight')
    const before = numberIn(a.spaceBefore === null || a.spaceBefore === undefined ? '' : a.spaceBefore, 0, 200, 1, 'before')
    const after = numberIn(a.spaceAfter === null || a.spaceAfter === undefined ? '' : a.spaceAfter, 0, 200, 1, 'after')
    const body = el('div', 'rd-fields')
    body.append(field('Line spacing (times the type size)', lh), field('Space before (pt)', before), field('Space after (pt)', after))
    this.dialog('Custom spacing', body, () => {
      const n = (x) => (x.value === '' ? null : Math.max(0, +x.value))
      e.chain().focus().setParaFormat({ lineHeight: n(lh) || null, spaceBefore: n(before), spaceAfter: n(after) }).run()
    })
  }

  // Format, Text, Letter spacing: points added between letters, negative to tighten.
  P.letterSpacingDialog = function () {
    const e = this.editor
    const cur = e.getAttributes('letterSpacing').pt || 0
    const v = numberIn(cur, -3, 20, 0.1, 'letterspacing')
    const body = el('div', 'rd-fields')
    body.append(field('Letter spacing (pt, 0 is normal)', v))
    this.dialog('Letter spacing', body, () => {
      const n = +v.value || 0
      if (n) e.chain().focus().setLetterSpacing(n).run()
      else e.chain().focus().unsetLetterSpacing().run()
    })
  }
}

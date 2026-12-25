// Tables and pictures beyond the basics: cell borders and shading, sorting, distributing, a pinned header row, and picture crop, rotation, wrapping and borders.
import { Extension } from '@tiptap/core'
import { Fragment } from '@tiptap/pm/model'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { CellSelection } from '@tiptap/pm/tables'
import Image from '@tiptap/extension-image'

const COLOR = /^#[0-9a-f]{3,8}$/i
const STYLES = ['solid', 'dashed', 'dotted', 'double', 'none']

// ---- D1: tables ----------------------------------------------------------------------------------------------------------------
// text wrapped around a table (Docs, Table properties, Text wrapping): the room around it, 0 to 48 px, and the style that floats it
export const cleanMargin = (v) => {
  const n = parseFloat(v)
  return isFinite(n) ? Math.max(0, Math.min(48, Math.round(n))) : null
}
export function tableWrapCss(a) {
  if (!a || (a.twrap !== 'left' && a.twrap !== 'right')) return ''
  const m = cleanMargin(a.tmargin) ?? 8
  return a.twrap === 'left' ? `float:left;margin:0 ${m}px ${m}px 0` : `float:right;margin:0 0 ${m}px ${m}px`
}
// quick layouts (Docs, Table properties, Layout): a header row and the rows under it, each cell given a border and a shade
const rule = (c) => ({ width: 1, style: 'solid', color: c })
export const LAYOUTS = {
  plain: { label: 'Plain, no borders', cell: () => ({ border: { width: 0, style: 'none', color: '#000000' }, shade: null }) },
  grid: { label: 'Grid with a gray header', cell: (r, head) => ({ border: rule('#8a8f98'), shade: r === 0 || head ? '#e8eaed' : null }) },
  banded: { label: 'Blue header, striped rows', cell: (r, head) => ({ border: rule('#c9d3e6'), shade: r === 0 || head ? '#d9e2f3' : r % 2 === 1 ? '#f3f6fb' : null }) },
  lines: { label: 'Lines between rows', cell: (r) => ({ border: rule(r === 0 ? '#555555' : '#d0d4da'), shade: null }) },
}

export const TableExtras = Extension.create({
  name: 'tableExtras',
  addGlobalAttributes() {
    return [
      {
        types: ['tableCell', 'tableHeader'],
        attributes: {
          shade: {
            default: null,
            parseHTML: (el) => el.getAttribute('data-shade'),
            renderHTML: (a) => (a.shade && COLOR.test(a.shade) ? { 'data-shade': a.shade, style: `background-color:${a.shade}` } : {}),
          },
          valign: {
            default: null,
            parseHTML: (el) => (['top', 'middle', 'bottom'].includes(el.getAttribute('data-valign')) ? el.getAttribute('data-valign') : null),
            renderHTML: (a) => (['top', 'middle', 'bottom'].includes(a.valign) ? { 'data-valign': a.valign, style: `vertical-align:${a.valign}` } : {}),
          },
          pad: {
            default: null,
            parseHTML: (el) => (+el.getAttribute('data-pad') >= 0 && el.hasAttribute('data-pad') ? Math.min(40, +el.getAttribute('data-pad')) : null),
            renderHTML: (a) => (typeof a.pad === 'number' && a.pad >= 0 ? { 'data-pad': String(Math.min(40, a.pad)), style: `padding:${Math.min(40, a.pad)}px` } : {}),
          },
          border: {
            default: null,
            parseHTML: (el) => {
              try {
                return JSON.parse(el.getAttribute('data-border') || 'null')
              } catch (_) {
                return null
              }
            },
            renderHTML: (a) => {
              const b = a.border
              if (!b || typeof b !== 'object') return {}
              const w = Math.max(0, Math.min(12, +b.width || 0))
              const st = STYLES.includes(b.style) ? b.style : 'solid'
              const c = COLOR.test(b.color) ? b.color : '#000000'
              return { 'data-border': JSON.stringify({ width: w, style: st, color: c }), style: st === 'none' || !w ? 'border:none' : `border:${w}px ${st} ${c}` }
            },
          },
        },
      },
      {
        types: ['table'],
        attributes: {
          talign: {
            default: null,
            parseHTML: (el) => (['left', 'center', 'right'].includes(el.getAttribute('data-talign')) ? el.getAttribute('data-talign') : null),
            renderHTML: (a) => (a.talign === 'center' ? { 'data-talign': 'center', style: 'margin-left:auto;margin-right:auto' } : a.talign === 'right' ? { 'data-talign': 'right', style: 'margin-left:auto;margin-right:0' } : a.talign === 'left' ? { 'data-talign': 'left' } : {}),
          },
          twidth: {
            default: null,
            parseHTML: (el) => (+el.getAttribute('data-twidth') >= 10 && +el.getAttribute('data-twidth') <= 100 ? +el.getAttribute('data-twidth') : null),
            renderHTML: (a) => (typeof a.twidth === 'number' && a.twidth >= 10 && a.twidth < 100 ? { 'data-twidth': String(a.twidth), style: `width:${a.twidth}%` } : {}),
          },
          // text wraps around the table: "left" or "right" floats it, with tmargin pixels of room between it and the words
          twrap: {
            default: null,
            parseHTML: (el) => (['left', 'right'].includes(el.getAttribute('data-twrap')) ? el.getAttribute('data-twrap') : null),
            renderHTML: () => ({}),
          },
          tmargin: {
            default: null,
            parseHTML: (el) => cleanMargin(el.getAttribute('data-tmargin')),
            renderHTML: () => ({}),
          },
          pinHeader: {
            default: false,
            parseHTML: (el) => el.hasAttribute('data-pin'),
            renderHTML: (a) => (a.pinHeader ? { 'data-pin': '' } : {}),
          },
        },
      },
      {
        types: ['tableRow'],
        attributes: {
          h: {
            default: null,
            parseHTML: (el) => (+el.getAttribute('data-h') > 0 ? +el.getAttribute('data-h') : null),
            renderHTML: (a) => (a.h > 0 ? { 'data-h': String(a.h), style: `height:${a.h}px` } : {}),
          },
        },
      },
    ]
  },
  // The table is drawn by Tiptap's own view, which keeps its attributes off the page, so a pinned header is marked on the table's wrapper here.
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('hearthPinHeader'),
        props: {
          decorations(state) {
            let ds = null
            state.doc.forEach((n, off) => {
              if (n.type.name !== 'table') return
              const a = {}
              if (n.attrs.pinHeader) a['data-pin'] = ''
              // the table's width and its place on the page sit on the wrapper, the box that holds the table
              const w = typeof n.attrs.twidth === 'number' && n.attrs.twidth >= 10 && n.attrs.twidth < 100 ? n.attrs.twidth : null
              const al = n.attrs.talign
              const css = []
              if (w) css.push(`width:${w}%`)
              if (al === 'center') css.push('margin-left:auto;margin-right:auto')
              else if (al === 'right') css.push('margin-left:auto;margin-right:0')
              const wrapCss = tableWrapCss(n.attrs)
              if (wrapCss) { css.push(wrapCss); a['data-twrap'] = n.attrs.twrap; a['data-tmargin'] = String(cleanMargin(n.attrs.tmargin) ?? 8) }
              if (css.length) { a.style = css.join(';'); a['data-talign'] = al || '' }
              if (Object.keys(a).length) (ds = ds || []).push(Decoration.node(off, off + n.nodeSize, a))
            })
            return ds ? DecorationSet.create(state.doc, ds) : null
          },
        },
      }),
    ]
  },
  addCommands() {
    const cells = (state) => {
      const sel = state.selection
      const out = []
      if (sel instanceof CellSelection) sel.forEachCell((node, pos) => out.push({ node, pos }))
      else {
        const { $from } = sel
        for (let d = $from.depth; d > 0; d--) {
          const n = $from.node(d)
          if (n.type.name === 'tableCell' || n.type.name === 'tableHeader') {
            out.push({ node: n, pos: $from.before(d) })
            break
          }
        }
      }
      return out
    }
    const tableAt = (state) => {
      const { $from } = state.selection
      for (let d = $from.depth; d > 0; d--) if ($from.node(d).type.name === 'table') return { node: $from.node(d), pos: $from.before(d), depth: d }
      return null
    }
    return {
      // Give the selected cells (or the cell the caret is in) a shade and/or a border. Pass only what changes.
      setCellStyle: (patch, whole) => ({ state, tr, dispatch }) => {
        let list = cells(state)
        if (whole) {
          const t = tableAt(state)
          if (!t) return false
          list = []
          t.node.descendants((n, p) => {
            if (n.type.name === 'tableCell' || n.type.name === 'tableHeader') list.push({ node: n, pos: t.pos + 1 + p })
            return n.type.name === 'tableRow' || n.type.name === 'table'
          })
        }
        if (!list.length) return false
        if (dispatch) for (const c of list) tr.setNodeMarkup(c.pos, undefined, { ...c.node.attrs, ...patch })
        return true
      },
      // left, center or right for the whole table the caret is in (null is the default)
      setTableAlign: (v, width) => ({ state, tr, dispatch }) => {
        const t = tableAt(state)
        if (!t) return false
        const next = { ...t.node.attrs }
        if (v !== undefined && v !== '') next.talign = ['left', 'center', 'right'].includes(v) ? v : null
        if (width !== undefined) next.twidth = typeof width === 'number' && width >= 10 && width < 100 ? width : null
        if (dispatch) tr.setNodeMarkup(t.pos, undefined, next)
        return true
      },
      // wrap text around the table the caret is in ("none" puts it back in line), and the room around it
      setTableWrap: (wrap, margin) => ({ state, tr, dispatch }) => {
        const t = tableAt(state)
        if (!t) return false
        const next = { ...t.node.attrs, twrap: wrap === 'left' || wrap === 'right' ? wrap : null }
        if (margin !== undefined) next.tmargin = cleanMargin(margin)
        if (next.twrap && !(typeof next.twidth === 'number' && next.twidth >= 10 && next.twidth < 100)) next.twidth = 50
        if (dispatch) tr.setNodeMarkup(t.pos, undefined, next)
        return true
      },
      // a quick layout: a look for the whole table, header row first (see LAYOUTS)
      applyTableLayout: (name) => ({ state, tr, dispatch }) => {
        const t = tableAt(state)
        const L = LAYOUTS[name]
        if (!t || !L) return false
        if (dispatch) {
          let row = -1
          t.node.forEach((r, off) => {
            row++
            r.forEach((cell, o2) => {
              const patch = L.cell(row, cell.type.name === 'tableHeader')
              tr.setNodeMarkup(t.pos + 1 + off + 1 + o2, undefined, { ...cell.attrs, ...patch })
            })
          })
        }
        return true
      },
      togglePinHeader: () => ({ state, tr, dispatch }) => {
        const t = tableAt(state)
        if (!t) return false
        if (dispatch) tr.setNodeMarkup(t.pos, undefined, { ...t.node.attrs, pinHeader: !t.node.attrs.pinHeader })
        return true
      },
      // Sort the rows by the column the caret is in. A header row stays on top. A table with merged cells cannot be sorted.
      sortTable: (dir) => ({ state, tr, dispatch }) => {
        const t = tableAt(state)
        const c = cells(state)[0]
        if (!t || !c) return false
        const rows = []
        t.node.forEach((r) => rows.push(r))
        let col = -1
        t.node.forEach((r, off) => {
          r.forEach((cell, o2) => {
            if (t.pos + 1 + off + 1 + o2 === c.pos) {
              let i = 0
              r.forEach((x, o3) => {
                if (o3 < o2) i += 1
              })
              col = i
            }
          })
        })
        if (col < 0) return false
        for (const r of rows) {
          let merged = false
          r.forEach((cell) => {
            if ((cell.attrs.colspan || 1) > 1 || (cell.attrs.rowspan || 1) > 1) merged = true
          })
          if (merged || r.childCount !== rows[0].childCount) return false
        }
        const head = rows[0].firstChild && rows[0].firstChild.type.name === 'tableHeader' ? [rows.shift()] : []
        const key = (r) => r.child(col).textContent.trim()
        const num = (s) => (s !== '' && isFinite(+s.replace(/[$,%\s]/g, '')) ? +s.replace(/[$,%\s]/g, '') : NaN)
        const sorted = rows
          .map((r, i) => ({ r, i, k: key(r) }))
          .sort((a, b) => {
            const x = num(a.k)
            const y = num(b.k)
            const v = !isNaN(x) && !isNaN(y) ? x - y : a.k.localeCompare(b.k, undefined, { sensitivity: 'base', numeric: true })
            return (dir === 'desc' ? -v : v) || a.i - b.i
          })
          .map((x) => x.r)
        if (dispatch) tr.replaceWith(t.pos, t.pos + t.node.nodeSize, t.node.copy(Fragment.from([...head, ...sorted])))
        return true
      },
      // Make every column the same width, from the width the table has on screen now.
      distributeColumns: () => ({ state, tr, dispatch, view }) => {
        const t = tableAt(state)
        if (!t) return false
        const dom = view.nodeDOM(t.pos)
        const wrap = dom && dom.querySelector ? dom : null
        const table = wrap && (wrap.tagName === 'TABLE' ? wrap : wrap.querySelector('table'))
        const width = table ? table.getBoundingClientRect().width / (+(table.closest('[data-z]') || { dataset: {} }).dataset.z || 1) : 0
        const first = t.node.firstChild
        if (!first || !width) return false
        let n = 0
        first.forEach((c) => (n += c.attrs.colspan || 1))
        const w = Math.max(40, Math.floor(width / n))
        if (dispatch)
          t.node.descendants((cell, p) => {
            if (cell.type.name === 'tableCell' || cell.type.name === 'tableHeader') {
              const span = cell.attrs.colspan || 1
              tr.setNodeMarkup(t.pos + 1 + p, undefined, { ...cell.attrs, colwidth: Array(span).fill(w) })
              return false
            }
            return true
          })
        return true
      },
      // Make every row as tall as the tallest one is now.
      distributeRows: () => ({ state, tr, dispatch, view }) => {
        const t = tableAt(state)
        if (!t) return false
        const dom = view.nodeDOM(t.pos)
        const table = dom && (dom.tagName === 'TABLE' ? dom : dom.querySelector && dom.querySelector('table'))
        if (!table) return false
        const z = +(table.closest('[data-z]') || { dataset: {} }).dataset.z || 1
        let tall = 0
        for (const r of table.rows) tall = Math.max(tall, r.getBoundingClientRect().height / z)
        if (!tall) return false
        if (dispatch)
          t.node.forEach((r, off) => {
            tr.setNodeMarkup(t.pos + 1 + off, undefined, { ...r.attrs, h: Math.ceil(tall) })
          })
        return true
      },
    }
  },
})

// ---- D2: pictures ----------------------------------------------------------------------------------------------------------------
export const WRAPS = [['inline', 'In line with text'], ['left', 'Wrap text, picture on the left'], ['right', 'Wrap text, picture on the right'], ['break', 'Break text, picture on its own line'], ['behind', 'Behind text'], ['front', 'In front of text']]

const num = (v, lo, hi) => (typeof v === 'number' && isFinite(v) ? Math.max(lo, Math.min(hi, v)) : 0)
export function cropOf(c) {
  if (!c || typeof c !== 'object') return null
  const k = { t: num(+c.t, 0, 90), r: num(+c.r, 0, 90), b: num(+c.b, 0, 90), l: num(+c.l, 0, 90) }
  if (k.l + k.r > 95) k.l = k.r = 0
  if (k.t + k.b > 95) k.t = k.b = 0
  return k.t || k.r || k.b || k.l ? k : null
}

// Picture adjustments (Docs, Image options, Recolor and Adjustments): transparency, brightness and contrast as percentages and one recolor, drawn with a CSS filter
export const RECOLORS = [['none', 'No recolor'], ['grayscale', 'Grayscale'], ['sepia', 'Sepia'], ['invert', 'Negative']]
export function adjustOf(a) {
  if (!a || typeof a !== 'object') return null
  const k = { tr: num(+a.tr, 0, 100), br: num(+a.br, -100, 100), ct: num(+a.ct, -100, 100), rc: RECOLORS.some((r) => r[0] === a.rc && r[0] !== 'none') ? a.rc : null }
  return k.tr || k.br || k.ct || k.rc ? k : null
}
export function adjustCss(a) {
  const k = adjustOf(a)
  if (!k) return ''
  const f = []
  if (k.br) f.push(`brightness(${(100 + k.br) / 100})`)
  if (k.ct) f.push(`contrast(${(100 + k.ct) / 100})`)
  if (k.rc === 'grayscale') f.push('grayscale(1)')
  if (k.rc === 'sepia') f.push('sepia(1)')
  if (k.rc === 'invert') f.push('invert(1)')
  return (f.length ? `filter:${f.join(' ')};` : '') + (k.tr ? `opacity:${(100 - k.tr) / 100}` : '')
}

export const HearthImage = Image.extend({
  addAttributes() {
    return {
      ...this.parent?.(),
      width: {
        default: null,
        parseHTML: (el) => el.getAttribute('data-width') || el.style.width || null,
        rendered: false,
      },
      align: { default: null, parseHTML: (el) => el.getAttribute('data-align'), rendered: false },
      rotate: { default: 0, parseHTML: (el) => +el.getAttribute('data-rotate') || 0, rendered: false },
      wrap: { default: 'inline', parseHTML: (el) => el.getAttribute('data-wrap') || 'inline', rendered: false },
      crop: {
        default: null,
        parseHTML: (el) => {
          try {
            return cropOf(JSON.parse(el.getAttribute('data-crop') || 'null'))
          } catch (_) {
            return null
          }
        },
        rendered: false,
      },
      ratio: { default: null, parseHTML: (el) => +el.getAttribute('data-ratio') || null, rendered: false },
      adjust: {
        default: null,
        parseHTML: (el) => {
          try {
            return adjustOf(JSON.parse(el.getAttribute('data-adjust') || 'null'))
          } catch (_) {
            return null
          }
        },
        rendered: false,
      },
      border: {
        default: null,
        parseHTML: (el) => {
          try {
            return JSON.parse(el.getAttribute('data-border') || 'null')
          } catch (_) {
            return null
          }
        },
        rendered: false,
      },
    }
  },
  renderHTML({ node }) {
    const a = node.attrs
    const crop = cropOf(a.crop)
    const css = []
    const data = {}
    if (a.align) data['data-align'] = a.align
    if (a.width) data['data-width'] = a.width
    if (a.rotate) {
      data['data-rotate'] = String(a.rotate)
      css.push(`transform:rotate(${num(+a.rotate, -360, 360)}deg)`)
    }
    if (a.wrap && a.wrap !== 'inline') data['data-wrap'] = a.wrap
    const b = a.border
    if (b && typeof b === 'object' && +b.width > 0) {
      const w = num(+b.width, 0, 20)
      const c = COLOR.test(b.color) ? b.color : '#000000'
      data['data-border'] = JSON.stringify({ width: w, color: c })
      css.push(`border:${w}px solid ${c}`)
    }
    const adj = adjustOf(a.adjust)
    if (adj) data['data-adjust'] = JSON.stringify(adj)
    const img = { src: a.src, alt: a.alt || null, title: a.title || null, ...data }
    if (!crop) {
      if (adj) css.push(adjustCss(adj))
      if (a.width) css.push(`width:${a.width}`)
      return ['img', { ...img, style: css.join(';') || null }]
    }
    // A cropped picture is the picture drawn larger inside a box that shows only the part left: the box has the shape of what remains.
    const keepW = (100 - crop.l - crop.r) / 100
    const keepH = (100 - crop.t - crop.b) / 100
    const ratio = +a.ratio > 0 ? +a.ratio : 1
    const box = [`width:${a.width || '100%'}`, `aspect-ratio:${(ratio * keepW) / keepH}`, `--cw:${100 / keepW}%`, `--cl:${-(crop.l / 100 / keepW) * 100}%`, `--ct:${-(crop.t / 100 / keepH) * 100}%`, ...css]
    const outer = { class: 'rd-crop', style: box.join(';') }
    if (a.wrap && a.wrap !== 'inline') outer['data-wrap'] = a.wrap
    if (a.align) outer['data-align'] = a.align
    if (a.rotate) outer['data-rotate'] = String(a.rotate)
    return ['span', outer, ['img', { ...img, 'data-crop': JSON.stringify(crop), 'data-ratio': String(ratio), style: adj ? adjustCss(adj) : null, 'data-wrap': null, 'data-align': null, 'data-border': null }]]
  },
  parseHTML() {
    return [{ tag: 'span.rd-crop > img[src]' }, { tag: 'img[src]' }]
  },
})

// ---- collapsing a heading's content (Docs, pageless: the triangle beside a heading, and expand or collapse every heading) ----------
// Folded headings are view state, never saved: the plugin remembers the headings by position and maps them through every edit. Only a pageless view folds.
export const foldKey = new PluginKey('hearthFold')
export const FoldHeadings = Extension.create({
  name: 'foldHeadings',
  addCommands() {
    return {
      toggleFold: (pos) => ({ tr, dispatch }) => { if (dispatch) dispatch(tr.setMeta(foldKey, { toggle: pos })); return true },
      // every heading of one level (or of every level when level is 0), folded or open
      foldAll: (level, fold) => ({ tr, dispatch }) => { if (dispatch) dispatch(tr.setMeta(foldKey, { all: level, fold })); return true },
    }
  },
  addProseMirrorPlugins() {
    const editor = this.editor
    const pageless = () => {
      const h = editor.view && editor.view.dom && editor.view.dom.closest('.rd')
      return !!(h && (h.classList.contains('rd-pageless') || h.querySelector('.rd-pageless')))
    }
    return [
      new Plugin({
        key: foldKey,
        state: {
          init: () => new Set(),
          apply(tr, old) {
            let set = old
            if (tr.docChanged) set = new Set([...old].map((p) => tr.mapping.map(p)))
            const m = tr.getMeta(foldKey)
            if (m) {
              set = new Set(set)
              if (m.toggle !== undefined) set.has(m.toggle) ? set.delete(m.toggle) : set.add(m.toggle)
              else tr.doc.descendants((n, pos) => {
                if (n.type.name === 'heading' && (!m.all || n.attrs.level === m.all)) m.fold ? set.add(pos) : set.delete(pos)
                return n.type.name === 'doc'
              })
            }
            return set
          },
        },
        props: {
          decorations(state) {
            if (!pageless()) return null
            const folded = foldKey.getState(state)
            const ds = []
            let hide = null
            state.doc.forEach((n, off) => {
              if (n.type.name === 'heading') {
                if (hide && n.attrs.level <= hide) hide = null
                const open = !folded.has(off)
                ds.push(Decoration.widget(off + 1, () => {
                  const b = document.createElement('button')
                  b.type = 'button'
                  b.className = 'rd-fold'
                  b.contentEditable = 'false'
                  b.setAttribute('aria-label', open ? 'Collapse this heading' : 'Expand this heading')
                  b.setAttribute('aria-expanded', String(open))
                  b.textContent = open ? '\u25be' : '\u25b8'
                  b.addEventListener('mousedown', (ev) => ev.preventDefault())
                  b.addEventListener('click', () => editor.commands.toggleFold(off))
                  return b
                }, { side: -1, key: 'fold' + off + open }))
                if (!open && !hide) hide = n.attrs.level
                return
              }
              if (hide) ds.push(Decoration.node(off, off + n.nodeSize, { class: 'rd-folded' }))
            })
            return ds.length ? DecorationSet.create(state.doc, ds) : null
          },
        },
      }),
    ]
  },
})

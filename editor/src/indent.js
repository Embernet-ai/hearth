// Paragraph indents and tab stops, the way the Docs ruler sets them. A paragraph or heading may carry
//   indent      inches from the left margin to every line,
//   firstLine   inches from the left margin to the first line (so a hanging indent is firstLine below indent),
//   rightIndent inches from the right margin,
//   lineHeight  line spacing as a multiple of the type size (1, 1.15, 1.5, 2),
//   spaceBefore, spaceAfter  points of space above and below the paragraph,
//   keepNext, keepLines  keep the paragraph on the page of the next one, and keep its own lines on one page,
//   outline     'off' keeps a heading out of the outline pane, 'on' puts a plain paragraph in it (Docs, Add to document outline),
//   singles     true lets one line of it stand alone at a page end (the default keeps two),
//   pb          a border: { s: sides among t b l r and m (between two bordered paragraphs), w: px, k: solid dashed or dotted, c: color },
//   pshade      a background color, ppad padding in points,
//   tabs        sorted tab stops, inches from the left margin; a left stop is a number, a center or right stop is { p, k }.
// Every attribute is optional and a paragraph with none of them is drawn exactly as before. A tab character in the text moves to the next stop, or to the next half inch
// when the paragraph has no stop past it.
import { Extension } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { rectOf, zoomOf, box } from './pages.js'

export const TYPES = ['paragraph', 'heading']
const STEP = 1 / 16
export const snap = (inch) => Math.round(inch / STEP) * STEP
const num = (v) => (typeof v === 'number' && isFinite(v) ? v : null)
const round = (n) => Math.round(n * 10000) / 10000

const KINDS = ['left', 'center', 'right']
// what fills the space a tab leaves: nothing, dots, dashes or a line
export const LEADERS = ['none', 'dots', 'dashes', 'line']

// every tab stop as { p, k }: p inches from the left margin, k left, center or right. A stop may be stored as a bare number (a left stop) or as { p, k }.
export function stopsOf(list) {
  if (!Array.isArray(list)) return []
  const by = new Map()
  for (const t of list) {
    const p = round(typeof t === 'number' ? t : t && typeof t === 'object' ? Number(t.p) : NaN)
    if (!isFinite(p) || p <= 0 || p >= 40) continue
    const k = t && typeof t === 'object' && KINDS.includes(t.k) ? t.k : 'left'
    const l = t && typeof t === 'object' && LEADERS.includes(t.l) && t.l !== 'none' ? t.l : null
    by.set(p, l ? { p, k, l } : { p, k })
  }
  return [...by.values()].sort((a, b) => a.p - b.p)
}

// the stored form: a left stop is a bare number, the others carry their kind
export function cleanTabs(list) {
  const out = stopsOf(list).map((s) => (s.l ? s : s.k === 'left' ? s.p : { p: s.p, k: s.k }))
  return out.length ? out : null
}

export const tabKey = new PluginKey('hearthTabs')
const DEFAULT_STOP = 48

// The width of a tab that starts x pixels from the left margin. w is the width of the words after the tab, up to the next tab or the end of the line: a right
// stop ends them at the stop and a center stop centers them on it.
export function tabWidth(x, list, w = 0) {
  const stops = stopsOf(list)
  const next = stops.find((s) => s.p * 96 > x + 0.5)
  if (next) {
    const at = next.p * 96
    if (next.k === 'center') return Math.max(1, at - x - w / 2)
    if (next.k === 'right') return Math.max(1, at - x - w)
    return at - x
  }
  if (stops.length) return Math.max(1, DEFAULT_STOP - ((x - stops[stops.length - 1].p * 96) % DEFAULT_STOP))
  return DEFAULT_STOP - (x % DEFAULT_STOP) || DEFAULT_STOP
}

// the leader of the stop a tab runs to, or 'none'
export function tabLeader(x, list) {
  const next = stopsOf(list).find((s) => s.p * 96 > x + 0.5)
  return next && next.l ? next.l : 'none'
}

const SIDES = { t: 'top', b: 'bottom', l: 'left', r: 'right' }
const BSTYLES = ['solid', 'dashed', 'dotted']
const HEX = /^#[0-9a-fA-F]{6}$/
// a paragraph border as stored: sides, width in px (0.5 to 6), line style and a six-digit color; anything else is no border
export function cleanBorder(b) {
  if (!b || typeof b !== 'object') return null
  const s = [...new Set(String(b.s || '').split('').filter((x) => 'tblrm'.includes(x)))].sort().join('')
  const w = Math.min(6, Math.max(0.5, Number(b.w) || 1))
  if (!s) return null
  return { s, w, k: BSTYLES.includes(b.k) ? b.k : 'solid', c: HEX.test(b.c) ? b.c.toLowerCase() : '#000000' }
}
export const cleanShade = (c) => (typeof c === 'string' && HEX.test(c) ? c.toLowerCase() : null)
export const cleanPad = (v) => (typeof v === 'number' && isFinite(v) && v > 0 ? Math.min(36, Math.round(v * 10) / 10) : null)
// the CSS of a border: one line per side, and a custom property the between rule reads
export function borderCss(b) {
  const x = cleanBorder(b)
  if (!x) return ''
  const line = `${x.w}px ${x.k} ${x.c}`
  const out = []
  for (const k of Object.keys(SIDES)) if (x.s.includes(k)) out.push(`border-${SIDES[k]}:${line}`)
  if (x.s.includes('m')) out.push(`--pbm:${line}`)
  return out.join(';')
}

// the words of a selection in lower case, upper case or Title Case (each word's first letter a capital, the rest left as typed)
export function recase(text, kind) {
  if (kind === 'lower') return text.toLowerCase()
  if (kind === 'upper') return text.toUpperCase()
  return text.replace(/(^|[^\p{L}\p{N}'\u2019])(\p{L})/gu, (_, a, c) => a + c.toUpperCase())
}

export const ParaFormat = Extension.create({
  name: 'paraFormat',
  addStorage() {
    return { escaped: false }
  },
  addGlobalAttributes() {
    return [
      {
        types: TYPES,
        attributes: {
          indent: {
            default: null,
            parseHTML: (el) => num(parseFloat(el.getAttribute('data-indent'))),
            renderHTML: (a) => (num(a.indent) !== null && a.indent > 0 ? { 'data-indent': String(a.indent), style: `margin-left:${a.indent}in` } : {}),
          },
          firstLine: {
            default: null,
            parseHTML: (el) => num(parseFloat(el.getAttribute('data-first'))),
            renderHTML: (a) => (num(a.firstLine) !== null ? { 'data-first': String(a.firstLine), style: `text-indent:${round(a.firstLine - (num(a.indent) || 0))}in` } : {}),
          },
          rightIndent: {
            default: null,
            parseHTML: (el) => num(parseFloat(el.getAttribute('data-right'))),
            renderHTML: (a) => (num(a.rightIndent) !== null && a.rightIndent > 0 ? { 'data-right': String(a.rightIndent), style: `margin-right:${a.rightIndent}in` } : {}),
          },
          lineHeight: {
            default: null,
            parseHTML: (el) => num(parseFloat(el.getAttribute('data-lh'))),
            renderHTML: (a) => (num(a.lineHeight) !== null && a.lineHeight > 0 ? { 'data-lh': String(a.lineHeight), style: `line-height:${a.lineHeight}` } : {}),
          },
          spaceBefore: {
            default: null,
            parseHTML: (el) => num(parseFloat(el.getAttribute('data-sb'))),
            renderHTML: (a) => (num(a.spaceBefore) !== null && a.spaceBefore >= 0 ? { 'data-sb': String(a.spaceBefore), style: `margin-top:${a.spaceBefore}pt` } : {}),
          },
          spaceAfter: {
            default: null,
            parseHTML: (el) => num(parseFloat(el.getAttribute('data-sa'))),
            renderHTML: (a) => (num(a.spaceAfter) !== null && a.spaceAfter >= 0 ? { 'data-sa': String(a.spaceAfter), style: `margin-bottom:${a.spaceAfter}pt` } : {}),
          },
          dir: {
            default: null,
            parseHTML: (el) => (['ltr', 'rtl'].includes(el.getAttribute('dir')) ? el.getAttribute('dir') : null),
            renderHTML: (a) => (a.dir === 'rtl' || a.dir === 'ltr' ? { dir: a.dir } : {}),
          },
          pstyle: {
            default: null,
            parseHTML: (el) => (['title', 'subtitle'].includes(el.getAttribute('data-pstyle')) ? el.getAttribute('data-pstyle') : null),
            renderHTML: (a) => (a.pstyle === 'title' || a.pstyle === 'subtitle' ? { 'data-pstyle': a.pstyle } : {}),
          },
          outline: {
            default: null,
            parseHTML: (el) => (['on', 'off'].includes(el.getAttribute('data-outline')) ? el.getAttribute('data-outline') : null),
            renderHTML: (a) => (a.outline === 'on' || a.outline === 'off' ? { 'data-outline': a.outline } : {}),
          },
          keepNext: {
            default: null,
            parseHTML: (el) => (el.hasAttribute('data-keepnext') ? true : null),
            renderHTML: (a) => (a.keepNext ? { 'data-keepnext': '' } : {}),
          },
          keepLines: {
            default: null,
            parseHTML: (el) => (el.hasAttribute('data-keeplines') ? true : null),
            renderHTML: (a) => (a.keepLines ? { 'data-keeplines': '' } : {}),
          },
          singles: {
            default: null,
            parseHTML: (el) => (el.hasAttribute('data-singles') ? true : null),
            renderHTML: (a) => (a.singles ? { 'data-singles': '' } : {}),
          },
          pb: {
            default: null,
            parseHTML: (el) => {
              try {
                return cleanBorder(JSON.parse(el.getAttribute('data-pb') || 'null'))
              } catch (_) {
                return null
              }
            },
            renderHTML: (a) => {
              const x = cleanBorder(a.pb)
              return x ? { 'data-pb': JSON.stringify(x), style: borderCss(x), ...(x.s.includes('m') ? { 'data-pbm': '' } : {}) } : {}
            },
          },
          pshade: {
            default: null,
            parseHTML: (el) => cleanShade(el.getAttribute('data-pshade')),
            renderHTML: (a) => (cleanShade(a.pshade) ? { 'data-pshade': cleanShade(a.pshade), style: `background-color:${cleanShade(a.pshade)}` } : {}),
          },
          ppad: {
            default: null,
            parseHTML: (el) => cleanPad(parseFloat(el.getAttribute('data-ppad'))),
            renderHTML: (a) => (cleanPad(a.ppad) ? { 'data-ppad': String(cleanPad(a.ppad)), style: `padding:${cleanPad(a.ppad)}pt` } : {}),
          },
          tabs: {
            default: null,
            parseHTML: (el) => {
              try {
                return cleanTabs(JSON.parse(el.getAttribute('data-tabs') || 'null'))
              } catch (_) {
                return null
              }
            },
            renderHTML: (a) => (cleanTabs(a.tabs) ? { 'data-tabs': JSON.stringify(a.tabs) } : {}),
          },
        },
      },
    ]
  },
  addCommands() {
    // apply a patch of the four attributes to every paragraph and heading the selection touches
    const patch = (attrs) => ({ state, dispatch }) => {
      const { from, to } = state.selection
      const tr = state.tr
      let hit = false
      state.doc.nodesBetween(from, to, (node, pos) => {
        if (!TYPES.includes(node.type.name)) return true
        const next = { ...node.attrs, ...attrs }
        if (next.tabs) next.tabs = cleanTabs(next.tabs)
        if (next.pb) next.pb = cleanBorder(next.pb)
        if (next.pshade) next.pshade = cleanShade(next.pshade)
        if (next.ppad) next.ppad = cleanPad(next.ppad)
        if (JSON.stringify(next) !== JSON.stringify(node.attrs)) {
          tr.setNodeMarkup(pos, undefined, next)
          hit = true
        }
        return false
      })
      if (hit && dispatch) dispatch(tr)
      return hit
    }
    // the leader of every tab stop in the selected paragraphs
    const leader = (l) => ({ state, dispatch }) => {
      const { from, to } = state.selection
      const tr = state.tr
      let hit = false
      state.doc.nodesBetween(from, to, (node, pos) => {
        if (!TYPES.includes(node.type.name)) return true
        const stops = stopsOf(node.attrs.tabs)
        if (stops.length) {
          tr.setNodeMarkup(pos, undefined, { ...node.attrs, tabs: cleanTabs(stops.map((x) => ({ p: x.p, k: x.k, l }))) })
          hit = true
        }
        return false
      })
      if (hit && dispatch) dispatch(tr)
      return hit
    }
    return {
      setParaFormat: patch,
      // lower case, UPPER CASE or Title Case for the words selected, marks kept
      changeCase: (kind) => ({ state, dispatch }) => {
        const { from, to, empty } = state.selection
        if (empty) return false
        const tr = state.tr
        let hit = false
        state.doc.nodesBetween(from, to, (node, pos) => {
          if (!node.isText) return true
          const a = Math.max(from, pos), b = Math.min(to, pos + node.nodeSize)
          const old = node.text.slice(a - pos, b - pos)
          const out = recase(old, kind)
          if (out !== old && out.length === old.length) {
            tr.replaceWith(a, b, state.schema.text(out, node.marks))
            hit = true
          }
          return false
        })
        if (hit && dispatch) dispatch(tr)
        return hit
      },
      setTabLeader: leader,
      // half an inch more or less on the left indent, keeping the first line where it sits against it
      changeIndent: (inches) => ({ state, commands }) => {
        const $f = state.selection.$from
        const a = $f.parent.attrs
        const ind = Math.max(0, round((num(a.indent) || 0) + inches))
        const first = num(a.firstLine)
        return commands.setParaFormat({ indent: ind || null, firstLine: first === null ? null : Math.max(0, round(first + (ind - (num(a.indent) || 0)))) })
      },
    }
  },
  addKeyboardShortcuts() {
    const e = () => this.editor
    const leave = () => {
      const host = e().view.dom.closest('.rd')
      const bar = host && host.querySelector('.rd-toolbar button, .rd-bar button')
      if (bar) bar.focus()
      else e().view.dom.blur()
      return true
    }
    const plain = () => !['listItem', 'taskItem', 'tableCell', 'tableHeader'].some((n) => e().isActive(n)) && TYPES.some((t) => e().isActive(t))
    return {
      // a Tab in a plain paragraph is a tab, as in Docs; in a list or a table it keeps its work. Escape then Tab, or Ctrl+Shift+M, leaves the editor
      // for the toolbar, so the keyboard is never trapped.
      Tab: () => {
        if (this.storage.escaped) {
          this.storage.escaped = false
          return leave()
        }
        return plain() ? e().commands.insertContent('\t') : false
      },
      Escape: () => {
        this.storage.escaped = true
        return false
      },
      'Mod-Shift-m': leave,
      'Mod-]': () => e().commands.changeIndent(0.5),
      'Mod-[': () => e().commands.changeIndent(-0.5),
    }
  },
  addProseMirrorPlugins() {
    const storage = this.storage
    return [
      new Plugin({
        key: tabKey,
        state: {
          init: (_c, st) => ({ widths: [], deco: mark(st.doc, []) }),
          apply(tr, old) {
            const m = tr.getMeta(tabKey)
            if (m) return { widths: m.widths, deco: mark(tr.doc, m.widths) }
            return tr.docChanged ? { widths: old.widths, deco: mark(tr.doc, old.widths) } : old
          },
        },
        props: {
          decorations: (st) => tabKey.getState(st).deco,
          // Escape arms the way out for the next Tab only
          handleKeyDown: (_v, ev) => {
            if (ev.key !== 'Escape' && ev.key !== 'Tab' && ev.key !== 'Shift') storage.escaped = false
            return false
          },
        },
        view(view) {
          let frame = 0
          const run = () => {
            frame = 0
            if (view.isDestroyed) return
            const next = widths(view)
            const cur = tabKey.getState(view.state).widths
            if (next && (next.length !== cur.length || next.some((w, i) => w.w !== cur[i].w || w.l !== cur[i].l))) view.dispatch(view.state.tr.setMeta(tabKey, { widths: next }).setMeta('addToHistory', false))
          }
          const soon = () => {
            if (!frame) frame = requestAnimationFrame(run)
          }
          soon()
          return {
            update: soon,
            destroy() {
              if (frame) cancelAnimationFrame(frame)
            },
          }
        },
      }),
    ]
  },
})

// every tab character is wrapped so its width can be set to reach the next stop; widths[i] is the width of the i-th tab in the document
function mark(doc, widthsList) {
  const decos = []
  let n = 0
  doc.descendants((node, pos) => {
    if (!node.isTextblock) return true
    node.forEach((child, off) => {
      if (!child.isText || child.text.indexOf('\t') < 0) return
      for (let i = 0; i < child.text.length; i++) {
        if (child.text[i] !== '\t') continue
        const e = widthsList[n++]
        const w = e && e.w
        decos.push(Decoration.inline(pos + 1 + off + i, pos + 2 + off + i, { class: e && e.l !== 'none' ? 'rd-tab rd-lead-' + e.l : 'rd-tab', style: w ? `display:inline-block;white-space:pre;width:${w}px` : 'display:inline-block;white-space:pre' }))
      }
    })
    return false
  })
  return decos.length ? DecorationSet.create(doc, decos) : DecorationSet.empty
}

// Where each tab starts is read from the page as it is drawn now; a tab only depends on the ones before it, so each pass settles one more and the widths converge.
function widths(view) {
  const spans = [...view.dom.querySelectorAll('span.rd-tab')]
  if (!spans.length) return []
  const cs = getComputedStyle(view.dom)
  const origin = rectOf(view.dom).left + (parseFloat(cs.paddingLeft) || 0)
  const out = []
  for (const s of spans) {
    const p = s.closest('p,h1,h2,h3,h4,h5,h6')
    let stops = null
    try {
      stops = p ? cleanTabs(JSON.parse(p.getAttribute('data-tabs') || 'null')) : null
    } catch (_) {
      stops = null
    }
    const x = rectOf(s).left - origin
    out.push({ w: Math.max(1, Math.round(tabWidth(x, stops, followWidth(s)) * 100) / 100), l: tabLeader(x, stops) })
  }
  return out
}

// the width of the words after a tab, on the line the tab is on, up to the next tab or the end of the paragraph
function followWidth(span) {
  const block = span.closest('p,h1,h2,h3,h4,h5,h6')
  if (!block) return 0
  const r = document.createRange()
  r.setStartAfter(span)
  let next = null
  for (const t of block.querySelectorAll('span.rd-tab')) {
    if (span.compareDocumentPosition(t) & Node.DOCUMENT_POSITION_FOLLOWING) {
      next = t
      break
    }
  }
  if (next) r.setEndBefore(next)
  else r.setEnd(block, block.childNodes.length)
  const kz = zoomOf(span)
  const rects = [...r.getClientRects()].filter((q) => q.width > 0).map((q) => box(q, kz))
  if (!rects.length) return 0
  const top = rects[0].top
  return rects.filter((q) => Math.abs(q.top - top) < 4).reduce((a, q) => a + q.width, 0)
}

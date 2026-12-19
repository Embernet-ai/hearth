// Drawing a rich document as pages: where each page ends, the footer and header at every break, page numbers, footnotes at the foot of the
// page they are cited on, and the same footnotes listed at the end when the document is pageless.
//
// The document itself is one continuous run of blocks. Layout measures the blocks, finds the block that would cross the bottom of a
// page, and puts a spacer widget in front of it that is exactly as tall as the rest of that page, the footer, the gap between sheets and the
// header of the next page. The widget is not part of the document, so editing, collaboration and Markdown export never see it. A block taller than a
// page is split: a paragraph between two of its lines, a table between two rows, a list between two items. The spacer for those goes inside the block.
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { pageOf, sheet } from './layout-nodes.js'

// When the page is zoomed the whole sheet is drawn scaled, so every rectangle the browser reports is the zoom times too big; measuring divides it back out.
export function zoomOf(n) {
  const e = n && (n.nodeType === 1 ? n : n.parentElement)
  const z = e && e.closest && e.closest('[data-z]')
  const v = z ? parseFloat(z.dataset.z) : 1
  return v > 0 ? v : 1
}
export const box = (r, k) => ({ top: r.top / k, bottom: r.bottom / k, left: r.left / k, right: r.right / k, width: r.width / k, height: r.height / k })
export const rectOf = (e) => box(e.getBoundingClientRect(), zoomOf(e))

export const layoutKey = new PluginKey('hearthLayout')

const DPI = 96
export const GAP = 24
const SEP = 14

// Below this width a sheet of paper does not fit and the document reads as one column, the way Docs does on a phone.
export const NARROW = 700
const isPaged = (page) => page.view === 'pages' && (typeof window === 'undefined' || window.innerWidth >= NARROW)

export function geometry(page) {
  const s = sheet(page)
  const px = (n) => Math.round(n * DPI)
  const H = px(s.h)
  const MT = px(page.mt)
  const MB = px(page.mb)
  return { W: px(s.w), H, MT, MB, ML: px(page.ml), MR: px(page.mr), C: Math.max(48, H - MT - MB) }
}

// the footnotes of a document, in order, with where each one sits
export function footnotes(doc) {
  const out = []
  doc.descendants((node, pos) => {
    if (node.type.name === 'footnote') out.push({ pos, text: node.attrs.text || '', n: out.length + 1 })
    return !node.isLeaf
  })
  return out
}

const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}

// The words of a header or footer with the page number and the page count put in.
export function fill(tpl, n, total, start) {
  return String(tpl || '')
    .replace(/\{page\}/gi, String(n + start - 1))
    .replace(/\{pages\}/gi, String(total))
}

// A line that reads as text and turns into a box to type in when it is clicked. Enter or leaving the box saves it.
function editable(cls, shown, raw, placeholder, canEdit, commit) {
  const box = el('div', cls)
  const draw = () => {
    box.textContent = ''
    const t = el('span', shown ? '' : 'rd-hf-empty', shown || (canEdit ? placeholder : ''))
    box.appendChild(t)
  }
  draw()
  if (!canEdit) return box
  box.tabIndex = 0
  box.setAttribute('role', 'button')
  box.setAttribute('aria-label', placeholder + ', click to edit')
  const open = () => {
    if (box.querySelector('input')) return
    box.textContent = ''
    const i = el('input')
    i.type = 'text'
    i.value = raw
    i.maxLength = 500
    i.setAttribute('aria-label', placeholder)
    let done = false
    const finish = (save) => {
      if (done) return
      done = true
      if (save && i.value !== raw) commit(i.value)
      else draw()
    }
    i.addEventListener('keydown', (ev) => {
      ev.stopPropagation()
      if (ev.key === 'Enter') finish(true)
      if (ev.key === 'Escape') finish(false)
    })
    i.addEventListener('blur', () => finish(true))
    box.appendChild(i)
    i.focus()
    i.select()
  }
  box.addEventListener('click', open)
  box.addEventListener('keydown', (ev) => {
    if (ev.key === 'Enter' && ev.target === box) open()
  })
  return box
}

function bar(kind, page, n, total, canEdit, ctx) {
  const b = page[kind]
  const which = b.diffFirst && n === 1 ? 'first' : b.oddEven && n % 2 === 0 ? 'even' : 'text'
  const raw = b[which]
  const cell = editable('rd-hf rd-hf-' + kind, fill(raw, n, total, page.start), raw, kind === 'header' ? 'Header' : 'Footer', canEdit, (v) => ctx.setBar(kind, which, v))
  cell.style.textAlign = b.align
  cell.dataset.page = String(n)
  return cell
}

function notes(list, canEdit, ctx) {
  const box = el('div', 'rd-fnl')
  for (const f of list) {
    const row = el('div', 'rd-fnl-item')
    row.dataset.fn = String(f.n)
    row.appendChild(el('span', 'rd-fnl-n', String(f.n)))
    const t = editable('rd-fn-text', f.text, f.text, 'Footnote', canEdit, (v) => ctx.setFootnote(f.pos, v))
    row.appendChild(t)
    box.appendChild(row)
  }
  return box
}

// the spacer between two pages: the end of the one that is closing, then the next one's top
function breakWidget(b, page, g, total, fns, canEdit, ctx, view) {
  const w = el('div', 'rd-pgw rd-pgbreak')
  w.contentEditable = 'false'
  w.style.height = b.S + 'px'
  w.style.setProperty('--rd-s', b.S + 'px')
  w.style.setProperty('--rd-gap', GAP + 'px')
  const list = b.fns.map((i) => fns[i]).filter(Boolean)
  if (list.length) {
    const f = notes(list, canEdit, ctx)
    f.style.bottom = g.MT + GAP + g.MB + 'px'
    f.style.left = g.ML + 'px'
    f.style.right = g.MR + 'px'
    w.appendChild(f)
  }
  const foot = bar('footer', page, b.page, total, canEdit, ctx)
  Object.assign(foot.style, { bottom: g.MT + GAP + 'px', height: g.MB + 'px', paddingLeft: g.ML + 'px', paddingRight: g.MR + 'px' })
  w.appendChild(foot)
  const gap = el('div', 'rd-pg-gap')
  Object.assign(gap.style, { bottom: g.MT + 'px', height: GAP + 'px' })
  w.appendChild(gap)
  const head = bar('header', page, b.page + 1, total, canEdit, ctx)
  Object.assign(head.style, { bottom: '0px', height: g.MT + 'px', paddingLeft: g.ML + 'px', paddingRight: g.MR + 'px' })
  w.appendChild(head)
  if (b.kind === 'row') {
    // a table only holds rows: the spacer sits in a row of one cell that spans the table
    const tr = el('tr', 'rd-pgrow')
    tr.contentEditable = 'false'
    const td = el('td', 'rd-pgcell')
    td.colSpan = b.cols || 1
    td.style.cssText = 'padding:0;border:0;background:none;height:' + b.S + 'px;position:relative;overflow:visible'
    td.appendChild(w)
    tr.appendChild(td)
    fitX(w, view, g)
    return tr
  }
  if (b.kind) fitX(w, view, g)
  return w
}

// an inner spacer sits inside a block that may be indented, so it is moved left to the sheet edge once it is on the page
function fitX(w, view, g) {
  requestAnimationFrame(() => {
    const host = w.parentElement
    if (!host || !view || view.isDestroyed) return
    const sheet = rectOf(view.dom).left - g.ML
    const here = rectOf(host).left
    w.style.marginLeft = sheet - here - 1 + 'px'
    w.style.marginRight = '0px'
  })
}

// the header of the first page, which sits in the top margin above the first block
function topWidget(page, g, total, canEdit, ctx) {
  const w = el('div', 'rd-pgw rd-pgtop')
  w.contentEditable = 'false'
  const head = bar('header', page, 1, total, canEdit, ctx)
  Object.assign(head.style, { top: -g.MT + 'px', height: g.MT + 'px', paddingLeft: g.ML + 'px', paddingRight: g.MR + 'px' })
  w.appendChild(head)
  return w
}

// the end of the last page: whatever is left of it, the footnotes cited on it, and its footer
function endWidget(page, g, total, endS, list, canEdit, ctx) {
  const w = el('div', 'rd-pgw rd-pgend')
  w.contentEditable = 'false'
  w.style.height = endS + 'px'
  if (list.length) {
    const f = notes(list, canEdit, ctx)
    f.style.bottom = '0px'
    f.style.left = g.ML + 'px'
    f.style.right = g.MR + 'px'
    w.appendChild(f)
  }
  const foot = bar('footer', page, total, total, canEdit, ctx)
  Object.assign(foot.style, { bottom: -g.MB + 'px', height: g.MB + 'px', paddingLeft: g.ML + 'px', paddingRight: g.MR + 'px' })
  w.appendChild(foot)
  return w
}

const widget = (pos, dom, key, side) => Decoration.widget(pos, dom, { key, side, stopEvent: () => true, ignoreSelection: true })
const innerKind = (k) => (k ? k + '-' : '')

function sig(page, extra) {
  return JSON.stringify([page.header, page.footer, page.start, extra])
}

function build(doc, page, paged, st, ctx) {
  const canEdit = ctx.canEdit()
  const fns = footnotes(doc)
  const decos = []
  if (!paged) {
    if (fns.length) {
      const key = 'end-' + JSON.stringify(fns.map((f) => f.text))
      decos.push(widget(doc.content.size, () => {
        const w = el('div', 'rd-pgw rd-fn-end')
        w.contentEditable = 'false'
        w.appendChild(el('div', 'rd-fn-end-title', 'Footnotes'))
        w.appendChild(notes(fns, canEdit, ctx))
        return w
      }, key, 1))
    }
    return DecorationSet.create(doc, decos)
  }
  const g = geometry(page)
  const total = st.total
  const s = sig(page, total)
  decos.push(widget(0, () => topWidget(page, g, total, canEdit, ctx), 'top-' + s, -1))
  for (const b of st.breaks) {
    if (b.pos < 0 || b.pos > doc.content.size) continue
    const key = `b-${innerKind(b.kind)}${b.page}-${b.S}-${b.fns.join(',')}-${b.fns.map((i) => (fns[i] ? fns[i].text : '')).join('|')}-${s}`
    decos.push(widget(b.pos, (view) => breakWidget(b, page, g, total, fns, canEdit, ctx, view), key, -1))
  }
  const last = st.endFns.map((i) => fns[i]).filter(Boolean)
  const key = `end-${st.endS}-${last.map((f) => f.text).join('|')}-${s}`
  decos.push(widget(doc.content.size, () => endWidget(page, g, total, st.endS, last, canEdit, ctx), key, 1))
  return DecorationSet.create(doc, decos)
}

// ---- measuring ----
function estimate(text, contentW) {
  const lines = Math.max(1, Math.ceil((String(text).length * 6.4 + 22) / Math.max(120, contentW)))
  return lines * 16 + 2
}


// ---- the places inside a tall block where a page may end ----
// Each unit is { pos, t, b }: the document position it starts at and where it sits, in the same measured units as the blocks, with the spacers
// already inside the block taken out.
function innerOffset(e) {
  const ws = [...e.querySelectorAll('.rd-pgw')]
  return ws.map((w) => {
    const r = rectOf(w)
    return { top: r.top, bottom: r.bottom, h: r.height }
  })
}

const shiftOf = (ws, y) => ws.reduce((a, w) => (y >= w.bottom - 0.5 ? a + w.h : a), 0)

function lineUnits(view, e, pos, ws, base) {
  const nodes = []
  const walk = document.createTreeWalker(e, NodeFilter.SHOW_TEXT, {
    acceptNode: (n) => (n.parentElement && n.parentElement.closest('.rd-pgw,[contenteditable="false"]') ? NodeFilter.FILTER_REJECT : n.data.length ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP),
  })
  let cum = 0
  while (walk.nextNode()) {
    nodes.push({ n: walk.currentNode, from: cum })
    cum += walk.currentNode.data.length
  }
  if (!cum) return []
  const at = (i) => {
    let lo = 0
    let hi = nodes.length - 1
    while (lo < hi) {
      const m = (lo + hi + 1) >> 1
      if (nodes[m].from <= i) lo = m
      else hi = m - 1
    }
    return { n: nodes[lo].n, o: i - nodes[lo].from }
  }
  const range = document.createRange()
  const rect = (i) => {
    for (let k = i; k < Math.min(cum, i + 4); k++) {
      const { n, o } = at(k)
      range.setStart(n, o)
      range.setEnd(n, o + 1)
      for (const r of range.getClientRects()) if (r.height > 0) return box(r, zoomOf(n))
    }
    return null
  }
  const cs = getComputedStyle(e)
  const fs = parseFloat(cs.fontSize) || 16
  const lh = parseFloat(cs.lineHeight) || fs * 1.5
  const out = []
  let i = 0
  while (i < cum) {
    const r = rect(i)
    if (!r) {
      i++
      continue
    }
    const hl = Math.max(0, (lh - r.height) / 2)
    // the first character that sits on a lower line than this one
    let lo = i + 1
    let hi = cum
    while (lo < hi) {
      const m = (lo + hi) >> 1
      const rm = rect(m)
      if (rm && rm.top > r.top + r.height * 0.5) hi = m
      else lo = m + 1
    }
    const next = lo
    const last = rect(Math.max(i, next - 1)) || r
    const { n, o } = at(i)
    const dp = view.posAtDOM(n, o)
    out.push({ pos: dp, t: r.top - hl - base - shiftOf(ws, r.top), b: last.bottom + hl - base - shiftOf(ws, last.top) })
    i = next
  }
  // lines are laid out one under the next: close the small gaps so the units tile the block
  for (let k = 0; k + 1 < out.length; k++) out[k].b = out[k + 1].t
  return out
}

function childUnits(e, node, pos, sel, ws, base) {
  const els = [...e.querySelectorAll(sel)].filter((x) => !x.classList.contains('rd-pgrow') && !x.closest('.rd-pgw'))
  const units = []
  node.forEach((c, off, i) => {
    const x = els[i]
    if (x) {
      const r = rectOf(x)
      units.push({ pos: pos + 1 + off, t: r.top - base - shiftOf(ws, r.top), b: r.bottom - base - shiftOf(ws, r.top) })
    }
  })
  return units
}

const rowCols = (node) => {
  let n = 0
  if (node.childCount) node.child(0).forEach((c) => (n += c.attrs.colspan || 1))
  return n || 1
}

// the units of a block that can be split, or null
function unitsOf(view, node, pos, e, ws, base) {
  const name = node.type.name
  if (name === 'paragraph' || name === 'heading') {
    const u = lineUnits(view, e, pos, ws, base)
    return u.length > 1 ? { kind: 'text', units: u } : null
  }
  if (name === 'table') {
    const u = childUnits(e, node, pos, ':scope > table > tbody > tr, :scope > tbody > tr', ws, base)
    return u.length > 1 && u.length === node.childCount ? { kind: 'row', units: u, cols: rowCols(node) } : null
  }
  if (name === 'bulletList' || name === 'orderedList' || name === 'taskList') {
    const u = childUnits(e, node, pos, ':scope > li', ws, base)
    return u.length > 1 && u.length === node.childCount ? { kind: 'item', units: u } : null
  }
  return null
}

function measure(view) {
  const st = layoutKey.getState(view.state)
  if (!st || !st.paged) return
  const { doc } = view.state
  const g = geometry(st.page)
  const kids = []
  const widgets = new Map()
  let pending = 0
  for (const c of view.dom.children) {
    if (c.classList.contains('rd-pgw')) {
      if (!c.classList.contains('rd-pgtop') && !c.classList.contains('rd-pgend')) pending += c.offsetHeight
      continue
    }
    kids.push(c)
    widgets.set(c, pending)
    pending = 0
  }
  if (kids.length !== doc.childCount || !kids.length) return
  const fns = footnotes(doc)
  const contentW = g.W - g.ML - g.MR
  const origin = rectOf(view.dom).top
  const blocks = []
  let shift = 0
  let prev = null
  let fi = 0
  doc.forEach((node, pos, i) => {
    const e = kids[i]
    const cs = getComputedStyle(e)
    const mt = parseFloat(cs.marginTop) || 0
    const mb = parseFloat(cs.marginBottom) || 0
    const w = widgets.get(e)
    if (w && prev) shift += w + Math.min(prev.mb, mt)
    const r = rectOf(e)
    const ws = innerOffset(e)
    const inner = ws.reduce((a, x) => a + x.h, 0)
    const mine = []
    if (node.childCount) node.descendants((d) => {
      if (d.type.name === 'footnote') mine.push(fi++)
      return !d.isLeaf
    })
    const fnH = mine.reduce((a, k) => a + estimate(fns[k] ? fns[k].text : '', contentW), 0)
    const bt = r.top - origin - shift
    const bb = r.bottom - origin - shift - inner
    // a block taller than a page is split inside; the places it may be split at are measured now, with the spacers already in it taken out
    const split = bb - bt > g.C ? unitsOf(view, node, pos, e, ws, r.top - bt) : null
    prev = { t: bt, b: bb, mt, mb, pos, heading: node.type.name === 'heading', brk: node.type.name === 'pageBreak', fns: mine, fnH, split }
    shift += inner
    blocks.push(prev)
  })
  const breaks = []
  let pageNo = 1
  let start = 0
  let top = blocks[0].t - blocks[0].mt
  let used = 0
  let list = []
  const room = (extra) => g.C - ((used + extra) > 0 ? used + extra + SEP : 0)
  const spanned = (endY) => Math.max(1, Math.ceil((endY - top - 1) / g.C))
  for (let i = 0; i < blocks.length; i++) {
    const bl = blocks[i]
    const fits = bl.b + bl.mb <= top + room(bl.fnH)
    const forced = i > 0 && blocks[i - 1].brk
    // a split block starts where the page has room for at least its first piece
    const firstFits = !!bl.split && bl.split.units[0].b <= top + room(0)
    if (i > start && (forced || (!fits && !firstFits))) {
      let k = i
      if (!forced) while (k - 1 > start && blocks[k - 1].heading) k--
      const p = blocks[k - 1]
      const span = spanned(p.b + p.mb)
      const rem = Math.max(0, top + span * g.C - (p.b + p.mb))
      const ending = pageNo + span - 1
      breaks.push({ pos: blocks[k].pos, S: Math.round(rem + g.MB + GAP + g.MT), page: ending, fns: list.filter((x) => blocks.slice(start, k).some((b) => b.fns.includes(x))) })
      pageNo = ending + 1
      start = k
      top = blocks[k].t - blocks[k].mt
      used = 0
      list = []
      for (let j = k; j < i; j++) {
        used += blocks[j].fnH
        list.push(...blocks[j].fns)
      }
    }
    if (bl.split && !fits) {
      // end each page at a line, row or item boundary until what is left of the block fits
      const U = bl.split.units
      let cur = 0
      for (;;) {
        const limit = top + room(0)
        let k = cur
        while (k < U.length && U[k].b <= limit) k++
        if (k >= U.length) break
        if (k === cur) k = cur + 1
        if (k >= U.length) break
        const rem = Math.max(0, top + g.C - U[k - 1].b)
        const fnsHere = cur === 0 ? list.filter((x) => blocks.slice(start, i).some((b) => b.fns.includes(x))) : []
        breaks.push({ pos: U[k].pos, S: Math.round(rem + g.MB + GAP + g.MT), page: pageNo, fns: fnsHere, kind: bl.split.kind, cols: bl.split.cols })
        pageNo++
        start = i
        top = U[k].t
        used = 0
        list = []
        cur = k
      }
    }
    used += bl.fnH
    list.push(...bl.fns)
  }
  const last = blocks[blocks.length - 1]
  const span = spanned(last.b + last.mb)
  const endS = Math.round(Math.max(0, top + span * g.C - (last.b + last.mb)))
  const total = pageNo + span - 1
  const endFns = list.filter((x) => blocks.slice(start).some((b) => b.fns.includes(x)))
  const same = st.total === total && st.endS === endS && st.endFns.join() === endFns.join() && st.breaks.length === breaks.length && breaks.every((b, i) => b.S === st.breaks[i].S && b.kind === st.breaks[i].kind && b.page === st.breaks[i].page && b.fns.join() === st.breaks[i].fns.join() && b.pos === st.breaks[i].pos)
  if (same) return
  view.dispatch(view.state.tr.setMeta(layoutKey, { breaks, total, endS, endFns }).setMeta('addToHistory', false))
}

// ctx: canEdit(), setBar(kind, which, text), setFootnote(pos, text), onLayout(total)
export function LayoutPlugin(ctx) {
  return new Plugin({
    key: layoutKey,
    state: {
      init: (_c, state) => {
        const page = pageOf(state.doc)
        return { breaks: [], total: 1, endS: 0, endFns: [], page, raw: state.doc.attrs.page, paged: isPaged(page), deco: DecorationSet.empty }
      },
      apply(tr, old, _o, ns) {
        const m = tr.getMeta(layoutKey)
        const raw = ns.doc.attrs.page
        if (!m && !tr.docChanged && raw === old.raw) return old
        let { breaks, total, endS, endFns } = old
        if (m && m.breaks) ({ breaks, total, endS, endFns } = m)
        else if (tr.docChanged) breaks = breaks.map((b) => ({ ...b, pos: tr.mapping.map(b.pos, 1) }))
        const page = raw === old.raw ? old.page : pageOf(ns.doc)
        const paged = isPaged(page)
        if (!paged) ({ breaks, total, endS, endFns } = { breaks: [], total: 1, endS: 0, endFns: [] })
        const next = { breaks, total, endS, endFns, page, raw, paged, deco: DecorationSet.empty }
        next.deco = build(ns.doc, page, paged, next, ctx)
        return next
      },
    },
    props: { decorations: (state) => layoutKey.getState(state).deco },
    view(view) {
      let frame = 0
      const run = () => {
        frame = 0
        if (view.isDestroyed) return
        measure(view)
        ctx.onLayout && ctx.onLayout(layoutKey.getState(view.state))
      }
      const soon = () => {
        if (!frame) frame = requestAnimationFrame(run)
      }
      // pictures and fonts arrive after the text, and a window can be resized: each moves the page edges
      const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(soon) : null
      if (ro) ro.observe(view.dom)
      const onResize = () => {
        const st = layoutKey.getState(view.state)
        if (st.paged !== isPaged(st.page)) view.dispatch(view.state.tr.setMeta(layoutKey, { breaks: st.breaks, total: st.total, endS: st.endS, endFns: st.endFns }).setMeta('addToHistory', false))
        soon()
      }
      window.addEventListener('resize', onResize)
      view.dom.addEventListener('load', soon, true)
      soon()
      return {
        update(v, prev) {
          if (prev.doc !== v.state.doc || prev.doc.attrs.page !== v.state.doc.attrs.page) soon()
        },
        destroy() {
          if (ro) ro.disconnect()
          window.removeEventListener('resize', onResize)
          if (frame) cancelAnimationFrame(frame)
        },
      }
    },
  })
}

export function layoutState(state) {
  return layoutKey.getState(state)
}

// which page a position is on, from the last layout
export function pageOfPos(state, pos) {
  const st = layoutKey.getState(state)
  if (!st || !st.paged) return 1
  let n = 1
  for (const b of st.breaks) if (b.pos <= pos) n = b.page + 1
  return n
}

// Draw the headers, footers and notes again with what is already measured, for a change that is not in the document (the editing mode).
export function redraw(view) {
  const st = layoutKey.getState(view.state)
  view.dispatch(view.state.tr.setMeta(layoutKey, { breaks: st.breaks, total: st.total, endS: st.endS, endFns: st.endFns }).setMeta('addToHistory', false))
}

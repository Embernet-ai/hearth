// Google Docs' keyboard shortcuts (support.google.com/docs/answer/179738, Windows and Chrome OS), mapped onto Hearth Documents.
// chordKey turns a key event into a name such as "ca+KeyN" (c ctrl or command, a alt, s shift, then the physical key), so a chord means the same on
// every keyboard layout. DIRECT holds the one-press chords, SEQUENCES the "hold Ctrl+Alt, press N then H" kind: the first press names a family, the
// next one (within three seconds, modifiers still held) names the stop. Both tables are plain data so editor/test/chords.mjs can check every row.
import { TextSelection, NodeSelection } from '@tiptap/pm/state'

export const chordKey = (ev) => {
  const m = (ev.ctrlKey || ev.metaKey ? 'c' : '') + (ev.altKey ? 'a' : '') + (ev.shiftKey ? 's' : '')
  return (m ? m + '+' : '') + (ev.code || ev.key)
}

// one press
export const DIRECT = {
  'c+KeyS': 'save', 'c+KeyO': 'open', 'c+KeyF': 'find', 'c+KeyG': 'findNext', 'cs+KeyG': 'findPrev',
  'as+KeyZ': 'finder', 'a+KeyZ': 'finder',
  'cas+KeyZ': 'modeEdit', 'cas+KeyX': 'modeSuggest', 'cas+KeyC': 'modeView',
  'c+Equal': 'zoomIn', 'cs+Equal': 'zoomIn', 'c+NumpadAdd': 'zoomIn', 'c+Minus': 'zoomOut', 'c+NumpadSubtract': 'zoomOut', 'c+Digit0': 'zoom100',
  'cas+KeyH': 'history', 'F7': 'spelling', 'ca+KeyX': 'spelling', 'cs+KeyY': 'define', 'cs+KeyC': 'wordCount',
  'ca+Period': 'sidePanel', 'ca+Comma': 'sidePanel', 'ca+Enter': 'toggleCheck',
  'a+KeyF': 'menu:File', 'as+KeyF': 'menu:File', 'a+KeyE': 'menu:Edit', 'as+KeyE': 'menu:Edit', 'a+KeyV': 'menu:View', 'as+KeyV': 'menu:View',
  'a+KeyI': 'menu:Insert', 'as+KeyI': 'menu:Insert', 'a+KeyO': 'menu:Format', 'as+KeyO': 'menu:Format', 'a+KeyT': 'menu:Tools', 'as+KeyT': 'menu:Tools',
  'a+KeyH': 'menu:Help', 'as+KeyH': 'menu:Help',
  'as+Digit5': 'strike', 'ca+KeyC': 'copyFormat', 'ca+KeyV': 'pasteFormat', 'c+Space': 'clearFormat',
  'cs+Period': 'sizeUp', 'cs+Comma': 'sizeDown',
  'ca+Digit0': 'style:0', 'ca+Digit1': 'style:1', 'ca+Digit2': 'style:2', 'ca+Digit3': 'style:3', 'ca+Digit4': 'style:4', 'ca+Digit5': 'style:5', 'ca+Digit6': 'style:6',
  'cs+ArrowUp': 'moveUp', 'cs+ArrowDown': 'moveDown',
  'a+Enter': 'openLink', 'ca+KeyY': 'altText',
  'ca+KeyK': 'grow', 'ca+KeyJ': 'shrink', 'ca+KeyB': 'growW', 'ca+KeyW': 'shrinkW', 'ca+KeyI': 'growH', 'ca+KeyQ': 'shrinkH',
  'a+ArrowRight': 'rot:15', 'a+ArrowLeft': 'rot:-15', 'as+ArrowRight': 'rot:1', 'as+ArrowLeft': 'rot:-1',
  'cs+PageDown': 'tabNext', 'cs+PageUp': 'tabPrev',
  'cas+KeyA': 'comments', 'cas+KeyR': 'liveEdits',
}

// two presses: the family key, then the stop key (modifiers held for both)
export const SEQUENCES = {
  'ca+KeyN': { H: 'next:heading', G: 'next:image', O: 'next:list', I: 'next:item', L: 'next:link', B: 'next:bookmark', W: 'next:format', R: 'next:edit', C: 'next:comment', F: 'next:footnote', U: 'next:suggestion', 1: 'next:h1', 2: 'next:h2', 3: 'next:h3', 4: 'next:h4', 5: 'next:h5', 6: 'next:h6' },
  'ca+KeyP': { H: 'prev:heading', G: 'prev:image', O: 'prev:list', I: 'prev:item', L: 'prev:link', B: 'prev:bookmark', W: 'prev:format', R: 'prev:edit', C: 'prev:comment', F: 'prev:footnote', U: 'prev:suggestion', 1: 'prev:h1', 2: 'prev:h2', 3: 'prev:h3', 4: 'prev:h4', 5: 'prev:h5', 6: 'prev:h6' },
  'ca+KeyU': { A: 'selectNone' },
  'ca+KeyA': { H: 'outline', X: 'say:selection', R: 'say:fromCursor', L: 'say:location', F: 'say:format', S: 'say:selFormat', C: 'say:comment', A: 'say:anchor' },
  'ca+KeyO': { H: 'header', F: 'footer', U: 'suggestions' },
  'ca+KeyE': { C: 'enterComment', P: 'popup', F: 'enterFootnote' },
  'cas+KeyN': { T: 'next:table' },
  'cas+KeyP': { T: 'prev:table' },
  'cas+KeyT': { S: 'tbl:start', D: 'tbl:end', I: 'tbl:colStart', K: 'tbl:colEnd', B: 'tbl:nextCol', V: 'tbl:prevCol', J: 'tbl:rowStart', L: 'tbl:rowEnd', M: 'tbl:nextRow', G: 'tbl:prevRow', E: 'tbl:exit', H: 'say:tblHeaders', N: 'say:tblCell', R: 'say:tblRowHeader', C: 'say:tblColHeader' },
  'cas+KeyE': { I: 'selectItem', O: 'selectLevel' },
}
const SEQ_KEYS = new Set(Object.keys(SEQUENCES))
const SEQ_STOP = (ev) => (ev.code || '').replace(/^(Key|Digit)/, '')

// the stop key after a family key: returns the action name or ''
export const resolveSequence = (family, ev) => {
  const t = SEQUENCES[family]
  return (t && t[SEQ_STOP(ev)]) || ''
}
export const isFamily = (k) => SEQ_KEYS.has(k)

// ---- the editor side -------------------------------------------------------------------------------------------------------------------------------
const SIZES = [8, 9, 10, 11, 12, 14, 18, 24, 30, 36, 48, 60, 72, 96]

// the positions of one kind of stop, in document order: [{ pos, label }]
function stops(doc, kind) {
  const out = []
  const lv = /^h([1-6])$/.exec(kind)
  doc.descendants((node, pos) => {
    const t = node.type.name
    if (kind === 'heading' && t === 'heading') out.push({ pos: pos + 1, label: 'Heading ' + node.attrs.level + ': ' + node.textContent })
    else if (lv && t === 'heading' && node.attrs.level === +lv[1]) out.push({ pos: pos + 1, label: 'Heading ' + lv[1] + ': ' + node.textContent })
    else if (kind === 'image' && (t === 'image' || t === 'drawing')) out.push({ pos, label: 'Picture' + (node.attrs.alt ? ': ' + node.attrs.alt : ''), node: true })
    else if (kind === 'list' && /List$/.test(t)) out.push({ pos: pos + 1, label: 'List of ' + node.childCount })
    else if (kind === 'item' && (t === 'listItem' || t === 'taskItem')) out.push({ pos: pos + 1, label: 'List item: ' + node.textContent.slice(0, 60) })
    else if (kind === 'table' && t === 'table') out.push({ pos: pos + 1, label: 'Table, ' + node.childCount + ' rows' })
    else if (kind === 'footnote' && t === 'footnote') out.push({ pos, label: 'Footnote', node: true })
    else if (kind === 'bookmark' && t === 'bookmark') out.push({ pos, label: 'Bookmark ' + (node.attrs.name || ''), node: true })
    if (node.isText) {
      for (const m of node.marks) {
        if (kind === 'link' && m.type.name === 'link') out.push({ pos, label: 'Link: ' + node.text, end: pos + node.nodeSize })
        else if (kind === 'bookmark' && m.type.name === 'bookmark') out.push({ pos, label: 'Bookmark: ' + node.text, end: pos + node.nodeSize })
        else if (kind === 'comment' && m.type.name === 'comment') out.push({ pos, label: 'Comment on: ' + node.text, end: pos + node.nodeSize })
        else if (kind === 'suggestion' && /^suggest/.test(m.type.name)) out.push({ pos, label: 'Suggestion: ' + node.text, end: pos + node.nodeSize })
        else if (kind === 'edit' && /^suggest/.test(m.type.name)) out.push({ pos, label: 'Edit: ' + node.text, end: pos + node.nodeSize })
        else if (kind === 'format' && m.type.name !== 'comment') { out.push({ pos, label: 'Formatting change', end: pos + node.nodeSize }); break }
      }
    }
  })
  // runs of marks on neighbouring text nodes are one stop
  const merged = []
  for (const s of out) {
    const p = merged[merged.length - 1]
    if (p && p.end && s.end && s.pos === p.end && s.label === p.label) p.end = s.end
    else merged.push({ ...s })
  }
  return merged
}

export function installChords(Session) {
  const P = Session.prototype

  P.announce = function (text) {
    let r = this.host.querySelector('.rd-announce')
    if (!r) {
      r = document.createElement('div')
      r.className = 'rd-announce'
      r.setAttribute('role', 'status')
      r.setAttribute('aria-live', 'polite')
      r.style.cssText = 'position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap'
      this.host.appendChild(r)
    }
    r.textContent = ''
    setTimeout(() => (r.textContent = text), 30)
    this.setSaved(text)
  }

  P.goStop = function (dir, kind) {
    const { state, view } = this.editor
    const all = stops(state.doc, kind)
    if (!all.length) return this.announce('No ' + kind + ' in this document')
    const here = state.selection.from
    const pick = dir > 0 ? all.find((s) => s.pos > here) : [...all].reverse().find((s) => (s.end || s.pos) < here || s.pos < here)
    const s = pick || (dir > 0 ? all[0] : all[all.length - 1])
    let tr = state.tr
    tr = s.node ? tr.setSelection(NodeSelection.create(state.doc, s.pos)) : tr.setSelection(TextSelection.near(state.doc.resolve(Math.min(s.pos, state.doc.content.size))))
    view.dispatch(tr.scrollIntoView())
    view.focus()
    this.announce(s.label)
  }

  P.sayText = function (what) {
    const { state } = this.editor
    const sel = state.selection
    const t = (a, b) => state.doc.textBetween(a, b, ' ')
    const $f = sel.$from
    if (what === 'selection') return this.announce(sel.empty ? 'Nothing selected' : t(sel.from, sel.to))
    if (what === 'fromCursor') return this.announce(t(sel.from, Math.min(state.doc.content.size, sel.from + 2000)) || 'End of document')
    if (what === 'location') {
      let idx = 0
      state.doc.forEach((n, off) => { if (off <= $f.before(1)) idx++ })
      return this.announce('Block ' + idx + ' of ' + state.doc.childCount + ', ' + $f.parent.type.name + (this.pageOf ? '' : ''))
    }
    if (what === 'format' || what === 'selFormat') {
      const bits = []
      const ms = what === 'format' ? (state.storedMarks || $f.marks()) : sel.$from.marks()
      for (const m of ms) bits.push(m.type.name === 'textStyle' ? Object.entries(m.attrs).filter(([, v]) => v).map(([k, v]) => k + ' ' + v).join(', ') : m.type.name)
      bits.unshift($f.parent.type.name + (this.editor.getAttributes('heading').level ? ' ' + this.editor.getAttributes('heading').level : ''))
      return this.announce(bits.filter(Boolean).join(', '))
    }
    if (what === 'comment' || what === 'anchor') {
      const m = $f.marks().find((x) => x.type.name === 'comment')
      const th = m && (this.threads || []).find((c) => c.anchor && c.anchor.mark === m.attrs.id)
      return this.announce(th ? (what === 'anchor' ? th.anchor.quote : th.body) : 'No comment here')
    }
    if (what === 'words') {
      const el = this.host.querySelector('.rd-count, [data-count]')
      return this.announce(el ? el.textContent : 'Word count is in the status line')
    }
    if (what.startsWith('tbl')) {
      let cell = null
      for (let d = $f.depth; d > 0; d--) if (/^table(Cell|Header)$/.test($f.node(d).type.name)) { cell = d; break }
      if (cell == null) return this.announce('Not in a table')
      const row = $f.index(cell - 1) + 1, col = $f.index(cell - 1) !== undefined ? $f.index(cell) + 0 : 0
      const rowNode = $f.node(cell - 1), tbl = $f.node(cell - 2)
      const colI = $f.index(cell - 1) + 1
      const rowI = $f.index(cell - 2) + 1
      if (what === 'tblCell') return this.announce('Row ' + rowI + ', column ' + colI)
      const hdr = tbl.firstChild
      if (what === 'tblColHeader') return this.announce(hdr.child(colI - 1).textContent || 'No column header')
      if (what === 'tblRowHeader') return this.announce(rowNode.firstChild.textContent || 'No row header')
      return this.announce('Row header ' + rowNode.firstChild.textContent + ', column header ' + hdr.child(colI - 1).textContent + (col ? '' : ''))
    }
  }

  P.tableMove = function (how) {
    const { state, view } = this.editor
    const $f = state.selection.$from
    let cell = null
    for (let d = $f.depth; d > 0; d--) if (/^table(Cell|Header)$/.test($f.node(d).type.name)) { cell = d; break }
    if (cell == null) return this.announce('Not in a table')
    const tbl = $f.node(cell - 2), tblPos = $f.start(cell - 2)
    let r = $f.index(cell - 2), c = $f.index(cell - 1)
    const rows = tbl.childCount, cols = tbl.child(r).childCount
    if (how === 'exit') {
      const after = $f.after(cell - 2)
      return view.dispatch(state.tr.setSelection(TextSelection.near(state.doc.resolve(Math.min(after, state.doc.content.size)), 1)).scrollIntoView())
    }
    if (how === 'start') { r = 0; c = 0 }
    else if (how === 'end') { r = rows - 1; c = tbl.child(r).childCount - 1 }
    else if (how === 'colStart') r = 0
    else if (how === 'colEnd') r = rows - 1
    else if (how === 'rowStart') c = 0
    else if (how === 'rowEnd') c = cols - 1
    else if (how === 'nextCol') c = Math.min(cols - 1, c + 1)
    else if (how === 'prevCol') c = Math.max(0, c - 1)
    else if (how === 'nextRow') r = Math.min(rows - 1, r + 1)
    else if (how === 'prevRow') r = Math.max(0, r - 1)
    c = Math.min(c, tbl.child(r).childCount - 1)
    let pos = tblPos
    for (let i = 0; i < r; i++) pos += tbl.child(i).nodeSize
    pos += 1
    const row = tbl.child(r)
    for (let i = 0; i < c; i++) pos += row.child(i).nodeSize
    view.dispatch(state.tr.setSelection(TextSelection.near(state.doc.resolve(pos + 1))).scrollIntoView())
    this.announce('Row ' + (r + 1) + ', column ' + (c + 1))
  }

  P.moveBlock = function (dir) {
    const { state, view } = this.editor
    const $f = state.selection.$from
    const idx = $f.index(0), n = state.doc.childCount
    const to = idx + dir
    if (to < 0 || to >= n) return
    const a = state.doc.child(idx), b = state.doc.child(to)
    let start = 0
    for (let i = 0; i < Math.min(idx, to); i++) start += state.doc.child(i).nodeSize
    const lo = dir > 0 ? a : b, hi = dir > 0 ? b : a
    const tr = state.tr.replaceWith(start, start + a.nodeSize + b.nodeSize, [hi, lo])
    const off = dir > 0 ? b.nodeSize : -b.nodeSize
    view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(Math.max(1, state.selection.from + off)))).scrollIntoView())
  }

  P.resizeImage = function (dir, axis) {
    const e = this.editor
    if (!e.isActive('image')) return
    const a = e.getAttributes('image')
    const key = axis === 'h' ? 'height' : 'width'
    if (axis === 'h' && !a.height) return
    const cur = a[key] || (axis === 'w' || axis === 'b' ? '100%' : null)
    if (!cur) return
    const m = /^([\d.]+)(%|px)?$/.exec(String(cur))
    if (!m) return
    const f = dir > 0 ? 1.1 : 1 / 1.1
    let v = parseFloat(m[1]) * f
    const unit = m[2] || 'px'
    if (unit === '%') v = Math.max(5, Math.min(100, v))
    const next = (unit === '%' ? Math.round(v * 10) / 10 : Math.round(v)) + unit
    if (axis === 'b') return e.chain().updateAttributes('image', { width: next, height: a.height ? Math.round(parseFloat(a.height) * f) + 'px' : a.height }).run()
    e.chain().updateAttributes('image', { [key]: next }).run()
  }

  P.runChord = function (act, ev) {
    const e = this.editor
    const can = this.canEdit && this.mode !== 'view'
    const [name, arg] = act.split(':')
    const click = (title) => { const b = [...this.host.querySelectorAll('button')].find((x) => (x.title || '').startsWith(title)); if (b) b.click(); return !!b }
    switch (name) {
      case 'save': this.setSaved('Saved. Changes are kept as you type'); return true
      case 'open': window.location.href = '/documents?kind=doc'; return true
      case 'find': this.openFind(); return true
      case 'findNext': case 'findPrev': {
        const b = this.findEl && this.findEl.querySelector(name === 'findNext' ? '[data-f=next], .rd-find-next, button[title^="Next"]' : '[data-f=prev], .rd-find-prev, button[title^="Previous"]')
        if (this.findEl && this.findEl.hidden) this.openFind()
        if (b) b.click()
        return true
      }
      case 'finder': if (this.finder) this.finder(); return true
      case 'modeEdit': this.setMode('edit'); return true
      case 'modeSuggest': this.setMode('suggest'); return true
      case 'modeView': this.setMode('view'); return true
      case 'zoomIn': this.stepZoom(1); return true
      case 'zoomOut': this.stepZoom(-1); return true
      case 'zoom100': this.setZoom(1); return true
      case 'history': window.location.href = `/documents/${this.id}/history`; return true
      case 'spelling': this.spellingDialog(); return true
      case 'define': this.definePanel(); return true
      case 'wordCount': { const el = this.host.querySelector('.rd-saved, .rd-bar'); const c = this.host.querySelector('.rd-count'); this.announce(c ? c.textContent : (el ? el.textContent : '')); return true }
      case 'sidePanel': { const p = this.host.querySelector('.rd-comments:not([hidden]), .rd-outline:not([hidden])'); const f = p && p.querySelector('button, input, textarea'); if (f) f.focus(); return true }
      case 'toggleCheck': if (!can) return true; e.chain().focus().command(({ tr, state }) => { const $f = state.selection.$from; for (let d = $f.depth; d > 0; d--) { const n = $f.node(d); if (n.type.name === 'taskItem') { tr.setNodeMarkup($f.before(d), undefined, { ...n.attrs, checked: !n.attrs.checked }); return true } } return false }).run(); return true
      case 'menu': { const b = [...this.host.querySelectorAll('.hc-menubtn')].find((x) => x.textContent.trim() === arg); if (b) b.click(); return !!b }
      case 'strike': if (can) e.chain().focus().toggleStrike().run(); return true
      case 'copyFormat': if (!this.paint) this.paintFormat(); return true
      case 'pasteFormat': if (this.paint && !e.state.selection.empty) e.emit('selectionUpdate', { editor: e }); else this.announce('Copy the formatting first with Ctrl+Alt+C, then select words'); return true
      case 'clearFormat': if (can) e.chain().focus().unsetAllMarks().run(); return true
      case 'sizeUp': case 'sizeDown': {
        if (!can) return true
        const cur = parseFloat((e.getAttributes('textStyle').fontSize || '11pt')) || 11
        const i = SIZES.findIndex((n) => n >= cur)
        const next = name === 'sizeUp' ? SIZES[Math.min(SIZES.length - 1, (SIZES[i] === cur ? i : i - 1) + 1)] : SIZES[Math.max(0, (i < 0 ? SIZES.length : i) - 1)]
        e.chain().focus().setFontSize(next + 'pt').run()
        return true
      }
      case 'style': if (!can) return true; if (arg === '0') e.chain().focus().setParagraph().run(); else e.chain().focus().setHeading({ level: +arg }).run(); return true
      case 'moveUp': if (can) this.moveBlock(-1); return true
      case 'moveDown': if (can) this.moveBlock(1); return true
      case 'openLink': { const h = e.getAttributes('link').href; if (!h) return false; window.open(h, '_blank', 'noopener'); return true }
      case 'altText': click('Describe the picture'); return true
      case 'grow': this.resizeImage(1, 'b'); return true
      case 'shrink': this.resizeImage(-1, 'b'); return true
      case 'growW': this.resizeImage(1, 'w'); return true
      case 'shrinkW': this.resizeImage(-1, 'w'); return true
      case 'growH': this.resizeImage(1, 'h'); return true
      case 'shrinkH': this.resizeImage(-1, 'h'); return true
      case 'rot': {
        if (!e.isActive('image')) return false
        const cur = +e.getAttributes('image').rotate || 0
        e.chain().updateAttributes('image', { rotate: Math.max(-360, Math.min(360, cur + +arg)) }).run()
        return true
      }
      case 'tabNext': case 'tabPrev': {
        const tabs = [...this.host.querySelectorAll('[data-doc-tab], .rd-tab')]
        if (!tabs.length) return false
        const at = tabs.findIndex((x) => x.classList.contains('on') || x.getAttribute('aria-selected') === 'true')
        const t = tabs[(Math.max(0, at) + (name === 'tabNext' ? 1 : -1) + tabs.length) % tabs.length]
        t.click()
        return true
      }
      case 'comments': this.toggleComments(); return true
      case 'liveEdits': this.toggleSuggestions(); return true
      case 'next': this.goStop(1, arg); return true
      case 'prev': this.goStop(-1, arg); return true
      case 'selectNone': e.commands.setTextSelection(e.state.selection.to); return true
      case 'outline': this.toggleOutline(); return true
      case 'header': this.headerFooterDialog(); return true
      case 'footer': this.headerFooterDialog(); return true
      case 'suggestions': this.toggleSuggestions(); return true
      case 'enterComment': { const t = this.host.querySelector('.rd-thread textarea, .rd-thread input'); if (t) t.focus(); return true }
      case 'popup': { const t = this.host.querySelector('.rd-link-card a, .rd-link-card button, dialog[open] button'); if (t) t.focus(); return true }
      case 'enterFootnote': this.goStop(1, 'footnote'); return true
      case 'selectItem': case 'selectLevel': {
        const { state, view } = e
        const $f = state.selection.$from
        for (let d = $f.depth; d > 0; d--) {
          const n = $f.node(d)
          if (n.type.name === 'listItem' || n.type.name === 'taskItem') {
            const from = name === 'selectItem' ? $f.start(d) : $f.start(d - 1)
            const to = name === 'selectItem' ? $f.end(d) : $f.end(d - 1)
            view.dispatch(state.tr.setSelection(TextSelection.create(state.doc, from, to)))
            return true
          }
        }
        return true
      }
      case 'say': this.sayText(arg); return true
      case 'tbl': this.tableMove(arg); return true
    }
    return false
  }

  P.chordsStart = function () {
    let family = null
    let timer = null
    const drop = () => { family = null; clearTimeout(timer) }
    this.host.addEventListener('keydown', (ev) => {
      if (ev.isComposing || !this.editor) return
      const inEditor = ev.target.closest && ev.target.closest('.ProseMirror')
      const inField = ev.target.matches && ev.target.matches('input, textarea, select')
      if (inField) return
      if (family) {
        const act = resolveSequence(family, ev)
        if (ev.key === 'Control' || ev.key === 'Alt' || ev.key === 'Shift' || ev.key === 'Meta') return
        drop()
        if (act) { ev.preventDefault(); ev.stopPropagation(); this.runChord(act, ev); return }
      }
      const k = chordKey(ev)
      if (isFamily(k) && inEditor) {
        // a family key that is also a direct chord (Ctrl+Alt+K) acts at once; the rest wait for the stop key
        if (!DIRECT[k]) { family = k; timer = setTimeout(drop, 3000); ev.preventDefault(); return }
        family = k
        timer = setTimeout(drop, 3000)
      }
      const act = DIRECT[k]
      if (!act) return
      if (!inEditor && !/^(save|open|find|findNext|findPrev|finder|zoomIn|zoomOut|zoom100|history|menu|modeEdit|modeSuggest|modeView)/.test(act)) return
      if (this.runChord(act, ev) !== false) { ev.preventDefault(); ev.stopPropagation() }
    }, true)
  }
}

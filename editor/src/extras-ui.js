// The controls for the features in extras.js: the link card and link dialog, bookmarks, the tab strip, list styles, document styles and the
// autocorrect preferences. installExtras(Session) puts them on the editor session, which owns the editor, the dialog helper and the page setup.
import { suggestKey } from './suggest.js'
const post = (url, body) => fetch(url, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))
const json = (url) => fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))
import { WRAPS, cropOf, adjustOf, RECOLORS, LAYOUTS } from './extras2.js'
import { drawMath, drawingSvg, captionsOf, sourcesOf, CITE_STYLES, youtubeId } from './extras3.js'
import { headings } from './features.js'
import { SYMBOL_GROUPS } from './symbols.js'
import {
  BULLETS, NUMBERS, uid, bookmarks, targetPos, slug, tabsOf, tabsKey, MAIN_TAB, STYLE_KEYS, STYLE_NAMES, stylesCss, AUTO_DEFAULT, autoPrefs,
} from './extras.js'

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
const selectOf = (opts, v) => {
  const x = document.createElement('select')
  for (const [k, t] of opts) {
    const o = document.createElement('option')
    o.value = k
    o.textContent = t
    x.appendChild(o)
  }
  x.value = v
  return x
}

export function installExtras(Session) {
  const P = Session.prototype

  // ---- links: the dialog and the card that appears over a link -------------------------------------------------------------
  P.jumpTo = function (href) {
    const pos = targetPos(this.editor.state.doc, href)
    if (pos < 0) return false
    const d = this.editor.view.nodeDOM(pos)
    if (d && d.scrollIntoView) d.scrollIntoView({ block: 'center', behavior: 'smooth' })
    return true
  }

  // Link: the words, the address, or a heading or bookmark of this document to jump to.
  P.linkDialog = function () {
    const e = this.editor
    const { state } = e
    const inLink = e.isActive('link')
    if (inLink) e.chain().extendMarkRange('link').run()
    const sel = e.state.selection
    const text = el('input')
    text.type = 'text'
    text.value = sel.empty ? '' : e.state.doc.textBetween(sel.from, sel.to, ' ')
    text.dataset.f = 'text'
    const url = el('input')
    url.type = 'text'
    url.placeholder = 'https://, mailto:, or a path in Hearth'
    url.value = e.getAttributes('link').href || ''
    url.dataset.f = 'url'
    const jump = document.createElement('select')
    jump.dataset.f = 'jump'
    jump.appendChild(Object.assign(el('option'), { value: '', textContent: 'None' }))
    for (const h of headings(state.doc)) jump.appendChild(Object.assign(el('option'), { value: '#heading=' + encodeURIComponent(slug(h.text)), textContent: 'Heading: ' + h.text }))
    for (const b of bookmarks(state.doc)) jump.appendChild(Object.assign(el('option'), { value: '#bookmark=' + encodeURIComponent(b.id), textContent: 'Bookmark: ' + b.name }))
    jump.value = [...jump.options].some((o) => o.value === url.value) ? url.value : ''
    jump.addEventListener('change', () => {
      if (jump.value) url.value = jump.value
    })
    const body = el('div', 'rd-fields')
    body.append(field('Text', text), field('Link', url), field('Or link to a heading or bookmark', jump))
    this.dialog('Insert link', body, () => {
      const href = url.value.trim()
      const ch = this.editor.chain().focus()
      if (!href) return ch.extendMarkRange('link').unsetLink().run()
      if (!/^(https?:\/\/|mailto:|#|\/(?!\/))/i.test(href)) {
        // a bare address: Google adds the scheme for the person
        return this.insertLink(/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(href) ? 'mailto:' + href : 'https://' + href, text.value)
      }
      this.insertLink(href, text.value)
    })
  }

  P.insertLink = function (href, words) {
    const e = this.editor
    const sel = e.state.selection
    if (sel.empty) {
      const t = words || href
      e.chain().focus().insertContent({ type: 'text', text: t, marks: [{ type: 'link', attrs: { href } }] }).run()
    } else {
      const chain = e.chain().focus()
      if (words && words !== e.state.doc.textBetween(sel.from, sel.to, ' ')) chain.insertContentAt({ from: sel.from, to: sel.to }, { type: 'text', text: words, marks: [{ type: 'link', attrs: { href } }] })
      else chain.setLink({ href })
      chain.run()
    }
  }

  // The card: shows where a link goes, with Open, Copy, Edit and Remove, when the pointer rests on a link or the caret is in one.
  P.linkCard = function () {
    const s = this
    const card = el('div', 'rd-linkcard')
    card.hidden = true
    card.setAttribute('role', 'dialog')
    card.setAttribute('aria-label', 'Link')
    s.host.appendChild(card)
    let hideT = 0
    let shownFor = null
    const hide = () => {
      card.hidden = true
      shownFor = null
    }
    const later = () => {
      clearTimeout(hideT)
      hideT = setTimeout(hide, 450)
    }
    const hold = () => clearTimeout(hideT)
    card.addEventListener('mouseenter', hold)
    card.addEventListener('mouseleave', later)
    const show = (a) => {
      const href = a.getAttribute('href') || ''
      if (shownFor === a && !card.hidden) return
      shownFor = a
      card.textContent = ''
      const internal = href.startsWith('#')
      let label = href
      if (internal) {
        const pos = targetPos(s.editor.state.doc, href)
        label = (href.startsWith('#bookmark=') ? 'Bookmark' : 'Heading') + (pos < 0 ? ' (not found)' : '')
      }
      const u = el('a', 'rd-linkcard-url', label)
      u.title = href
      if (!internal) {
        u.href = href
        u.target = '_blank'
        u.rel = 'noopener noreferrer'
      } else {
        u.href = '#'
        u.addEventListener('click', (ev) => {
          ev.preventDefault()
          s.jumpTo(href)
        })
      }
      card.appendChild(u)
      const row = el('div', 'rd-linkcard-row')
      const b = (t, f, name) => {
        const x = el('button', 'ghost small', t)
        x.type = 'button'
        x.dataset.lc = name
        x.addEventListener('click', f)
        row.appendChild(x)
      }
      b(internal ? 'Go to' : 'Open', () => (internal ? s.jumpTo(href) : window.open(href, '_blank', 'noopener')), 'open')
      b('Copy', () => {
        const full = internal ? window.location.href.split('#')[0] + href : new URL(href, window.location.href).href
        if (navigator.clipboard) navigator.clipboard.writeText(full).catch(() => {})
      }, 'copy')
      if (s.canEdit && s.mode !== 'view') {
        b('Edit', () => {
          const pos = s.editor.view.posAtDOM(a, 0)
          s.editor.chain().focus().setTextSelection(pos + 1).run()
          hide()
          s.linkDialog()
        }, 'edit')
        b('Remove', () => {
          const pos = s.editor.view.posAtDOM(a, 0)
          s.editor.chain().focus().setTextSelection(pos + 1).extendMarkRange('link').unsetLink().run()
          hide()
        }, 'remove')
      }
      card.appendChild(row)
      const host = s.host.getBoundingClientRect()
      const r = a.getBoundingClientRect()
      card.hidden = false
      card.style.left = Math.max(4, Math.min(r.left - host.left, host.width - 280)) + 'px'
      card.style.top = r.bottom - host.top + 4 + 'px'
    }
    s.pageEl.addEventListener('mouseover', (ev) => {
      const a = ev.target.closest && ev.target.closest('a[href]')
      if (a && s.pageEl.contains(a) && !a.closest('.rd-toc')) {
        hold()
        show(a)
      }
    })
    s.pageEl.addEventListener('mouseout', (ev) => {
      if (ev.target.closest && ev.target.closest('a[href]')) later()
    })
    // a click on a link in the text puts the card up; Ctrl+click goes straight there
    s.pageEl.addEventListener('click', (ev) => {
      const a = ev.target.closest && ev.target.closest('a[href]')
      if (!a || a.closest('.rd-toc')) return
      if (ev.ctrlKey || ev.metaKey) {
        const href = a.getAttribute('href')
        ev.preventDefault()
        if (href.startsWith('#')) s.jumpTo(href)
        else window.open(href, '_blank', 'noopener')
      } else show(a)
    })
    document.addEventListener('keydown', (ev) => ev.key === 'Escape' && hide())
  }

  // ---- bookmarks -----------------------------------------------------------------------------------------------------------
  P.bookmarkDialog = function () {
    const name = el('input')
    name.type = 'text'
    name.maxLength = 80
    name.dataset.f = 'name'
    const sel = this.editor.state.selection
    name.value = sel.empty ? '' : this.editor.state.doc.textBetween(sel.from, sel.to, ' ').slice(0, 60)
    const body = el('div', 'rd-fields')
    body.append(field('Bookmark name', name))
    const list = bookmarks(this.editor.state.doc)
    if (list.length) {
      const ul = el('div', 'rd-bm-list')
      ul.appendChild(el('div', 'muted small', 'Bookmarks in this document (click to go there, x to remove)'))
      for (const b of list) {
        const row = el('div', 'rd-bm-row')
        const go = el('button', 'ghost small', b.name)
        go.type = 'button'
        go.addEventListener('click', () => this.jumpTo('#bookmark=' + encodeURIComponent(b.id)))
        const rm = el('button', 'ghost small', 'x')
        rm.type = 'button'
        rm.setAttribute('aria-label', 'Remove bookmark ' + b.name)
        rm.addEventListener('click', () => {
          const cur = bookmarks(this.editor.state.doc).find((x) => x.id === b.id)
          if (cur) this.editor.view.dispatch(this.editor.state.tr.delete(cur.pos, cur.pos + 1))
          row.remove()
        })
        row.append(go, rm)
        ul.appendChild(row)
      }
      body.appendChild(ul)
    }
    this.dialog('Bookmark', body, () => {
      if (name.value.trim()) this.editor.chain().focus().insertBookmark(name.value.trim()).run()
    })
  }

  // ---- list styles ---------------------------------------------------------------------------------------------------------
  P.listStyleDialog = function () {
    const e = this.editor
    if (!e.isActive('bulletList') && !e.isActive('orderedList')) {
      e.chain().focus().toggleBulletList().run()
    }
    const ordered = e.isActive('orderedList')
    const kind = selectOf([['bullet', 'Bulleted'], ['number', 'Numbered']], ordered ? 'number' : 'bullet')
    kind.dataset.f = 'kind'
    const style = document.createElement('select')
    style.dataset.f = 'style'
    const fill = () => {
      style.textContent = ''
      for (const [k, t] of kind.value === 'bullet' ? BULLETS : NUMBERS) style.appendChild(Object.assign(el('option'), { value: k, textContent: t }))
    }
    fill()
    kind.addEventListener('change', fill)
    const cur = e.getAttributes(ordered ? 'orderedList' : 'bulletList')
    style.value = cur.listStyle || (ordered ? 'decimal' : 'disc')
    const start = el('input')
    start.type = 'number'
    start.min = '0'
    start.max = '9999'
    start.value = String(cur.start || 1)
    start.dataset.f = 'start'
    const body = el('div', 'rd-fields')
    body.append(field('List type', kind), field('Style', style), field('Start at (numbered lists)', start))
    this.dialog('List style', body, () => {
      const want = kind.value === 'number'
      if (want !== this.editor.isActive('orderedList')) this.editor.chain().focus()[want ? 'toggleOrderedList' : 'toggleBulletList']().run()
      this.editor.chain().focus().setListStyle(style.value).run()
      if (want) this.editor.chain().focus().setListStart(+start.value).run()
    })
  }

  // ---- document tabs -------------------------------------------------------------------------------------------------------
  P.tabsStart = function () {
    const s = this
    const aside = el('aside', 'rd-tabs')
    aside.setAttribute('aria-label', 'Document tabs')
    aside.hidden = true
    s.host.querySelector('.rd-body').insertBefore(aside, s.host.querySelector('.rd-outline'))
    s.tabsEl = aside
    let sig = ''
    const draw = () => {
      const st = tabsKey.getState(s.editor.state)
      const tabs = tabsOf(s.editor.state.doc)
      const nm = (t) => (t.id === MAIN_TAB ? s.page().mainTab || 'Tab 1' : t.title || 'Untitled tab')
      const next = JSON.stringify([st.active, tabs.map((t) => [t.id, nm(t), t.parent]), s.canEdit && s.mode !== 'view'])
      if (next === sig) return
      sig = next
      aside.hidden = tabs.length < 2
      aside.textContent = ''
      aside.appendChild(el('div', 'rd-outline-title', 'Document tabs'))
      const add = (t, depth) => {
        const row = el('div', 'rd-tab-row')
        row.style.paddingLeft = depth * 14 + 'px'
        const b = el('button', 'ghost small rd-tab' + (t.id === st.active ? ' on' : ''), nm(t))
        b.type = 'button'
        b.dataset.tab = t.id
        b.setAttribute('aria-current', String(t.id === st.active))
        b.addEventListener('click', () => s.selectTab(t.id))
        row.appendChild(b)
        if (s.canEdit && s.mode !== 'view') {
          const sub = el('button', 'ghost small', '+')
          sub.type = 'button'
          sub.title = 'Add a tab under ' + nm(t)
          sub.setAttribute('aria-label', sub.title)
          sub.addEventListener('click', () => s.addTab(t.id))
          const ren = el('button', 'ghost small', 'Rename')
          ren.type = 'button'
          ren.addEventListener('click', () => s.renameTab(t.id))
          row.append(sub, ren)
          if (t.id !== MAIN_TAB) {
            const del = el('button', 'ghost small', 'Delete')
            del.type = 'button'
            del.addEventListener('click', () => s.deleteTab(t.id))
            row.appendChild(del)
          }
        }
        aside.appendChild(row)
        for (const c of tabs.filter((x) => x.parent === t.id && x.id !== t.id)) add(c, depth + 1)
      }
      for (const t of tabs.filter((x) => !x.parent || !tabs.some((y) => y.id === x.parent))) add(t, 0)
    }
    s.editor.on('transaction', draw)
    draw()
  }

  P.selectTab = function (id) {
    this.editor.view.dispatch(this.editor.state.tr.setMeta(tabsKey, { active: id }).setMeta('addToHistory', false))
    const sc = this.host.querySelector('.rd-scroll')
    if (sc) sc.scrollTop = 0
  }

  P.addTab = function (parent) {
    if (!this.canEdit || this.mode === 'view') return
    const { state } = this.editor
    const tabs = tabsOf(state.doc)
    const id = 't' + uid()
    const title = 'Tab ' + (tabs.length + 1)
    const t = state.schema.nodes.docTab.create({ id, title, parent: parent || '' })
    const tr = state.tr.insert(state.doc.content.size, [t, state.schema.nodes.paragraph.create()]).setMeta(suggestKey, { skip: true })
    this.editor.view.dispatch(tr)
    this.editor.view.dispatch(this.editor.state.tr.setMeta(tabsKey, { active: id }).setMeta('addToHistory', false))
    this.editor.commands.focus('end')
    return id
  }

  P.renameTab = function (id) {
    const cur = id === MAIN_TAB ? this.page().mainTab || 'Tab 1' : (tabsOf(this.editor.state.doc).find((t) => t.id === id) || {}).title || ''
    const inp = el('input')
    inp.type = 'text'
    inp.maxLength = 80
    inp.value = cur
    inp.dataset.f = 'tabname'
    const body = el('div', 'rd-fields')
    body.append(field('Tab name', inp))
    this.dialog('Rename tab', body, () => this.setTabTitle(id, inp.value.trim() || 'Untitled tab'))
  }

  P.setTabTitle = function (id, title) {
    if (id === MAIN_TAB) return this.setPage({ mainTab: title.slice(0, 80) })
    const t = tabsOf(this.editor.state.doc).find((x) => x.id === id)
    if (!t) return
    const n = this.editor.state.doc.nodeAt(t.pos)
    this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(t.pos, undefined, { ...n.attrs, title: title.slice(0, 80) }).setMeta(suggestKey, { skip: true }))
  }

  // Deleting a tab takes its words with it, and its sub-tabs; Undo brings them back.
  P.deleteTab = function (id) {
    const tabs = tabsOf(this.editor.state.doc)
    const t = tabs.find((x) => x.id === id)
    if (!t || id === MAIN_TAB) return
    if (!window.confirm(`Delete the tab "${t.title}" and everything in it?`)) return
    const gone = new Set([id])
    for (let grew = true; grew; ) {
      grew = false
      for (const x of tabs) if (x.parent && gone.has(x.parent) && !gone.has(x.id)) (gone.add(x.id), (grew = true))
    }
    const tr = this.editor.state.tr
    for (const x of tabs.filter((y) => gone.has(y.id)).reverse()) tr.delete(x.from, x.to)
    tr.setMeta(suggestKey, { skip: true })
    this.editor.view.dispatch(tr)
    this.selectTab(MAIN_TAB)
  }

  // ---- document styles ("update style to match", default styles) -----------------------------------------------------------
  P.styleAtCaret = function () {
    const n = this.editor.state.selection.$from.parent
    if (n.type.name === 'heading') return 'h' + n.attrs.level
    if (n.attrs && (n.attrs.pstyle === 'title' || n.attrs.pstyle === 'subtitle')) return n.attrs.pstyle
    return 'p'
  }

  P.styles = function () {
    const v = this.editor.state.doc.attrs.styles
    return v && typeof v === 'object' ? v : {}
  }

  P.setStyles = function (next) {
    if (!this.canEdit || this.mode === 'view') return
    this.editor.view.dispatch(this.editor.state.tr.setDocAttribute('styles', next).setMeta(suggestKey, { skip: true }))
  }

  // Take the look of the paragraph the caret is in and make it the look of every paragraph of that style.
  P.updateStyleToMatch = function () {
    const e = this.editor
    const key = this.styleAtCaret()
    const ts = e.getAttributes('textStyle')
    const par = e.state.selection.$from.parent.attrs
    const v = {}
    if (ts.fontFamily) v.fontFamily = String(ts.fontFamily).replace(/["']/g, '')
    if (ts.fontSize && /pt$/.test(ts.fontSize)) v.fontSize = ts.fontSize
    if (ts.color) v.color = /^#[0-9a-f]{3,8}$/i.test(ts.color) ? ts.color : undefined
    v.bold = e.isActive('bold')
    v.italic = e.isActive('italic')
    v.underline = e.isActive('underline')
    if (par.textAlign) v.align = par.textAlign
    if (typeof par.lineHeight === 'number') v.lineHeight = par.lineHeight
    if (typeof par.spaceBefore === 'number') v.spaceBefore = par.spaceBefore
    if (typeof par.spaceAfter === 'number') v.spaceAfter = par.spaceAfter
    for (const k of Object.keys(v)) if (v[k] === undefined) delete v[k]
    this.setStyles({ ...this.styles(), [key]: v })
    return key
  }

  P.resetStyles = function () {
    this.setStyles({})
  }

  P.saveDefaultStyles = function () {
    try {
      window.localStorage.setItem('hearth.docs.defaultStyles', JSON.stringify(this.styles()))
    } catch (_) {
      /* the browser refused: nothing is saved */
    }
  }

  P.useDefaultStyles = function () {
    try {
      const v = JSON.parse(window.localStorage.getItem('hearth.docs.defaultStyles') || 'null')
      if (v && typeof v === 'object') this.setStyles(v)
    } catch (_) {
      /* none saved */
    }
  }

  // the styles the document carries, as CSS on the page; called after every change to the document's attributes
  P.drawStyles = function () {
    const raw = this.editor.state.doc.attrs.styles
    if (this.stylesRaw === raw && this.stylesEl) return
    this.stylesRaw = raw
    if (!this.stylesEl) {
      this.stylesEl = document.createElement('style')
      this.stylesEl.dataset.rdStyles = ''
      this.host.appendChild(this.stylesEl)
    }
    this.stylesEl.textContent = stylesCss(raw, `[data-richdoc="${CSS.escape(String(this.id))}"]`)
  }

  P.stylesDialog = function () {
    const body = el('div', 'rd-fields')
    const key = this.styleAtCaret()
    body.appendChild(el('p', 'muted small', `The caret is in ${STYLE_NAMES[key]}. Update makes every ${STYLE_NAMES[key]} paragraph look like this one.`))
    const mk = (label, fn) => {
      const b = el('button', 'ghost', label)
      b.type = 'button'
      b.dataset.f = 'style-' + label
      b.addEventListener('click', () => {
        fn()
        b.textContent = label + ' (done)'
      })
      body.appendChild(b)
    }
    mk(`Update "${STYLE_NAMES[key]}" to match`, () => this.updateStyleToMatch())
    mk('Save styles as my default', () => this.saveDefaultStyles())
    mk('Use my default styles', () => this.useDefaultStyles())
    mk('Reset styles', () => this.resetStyles())
    const names = STYLE_KEYS.filter((k) => this.styles()[k]).map((k) => STYLE_NAMES[k])
    body.appendChild(el('p', 'muted small', names.length ? 'Styles changed in this document: ' + names.join(', ') : 'No styles changed in this document.'))
    this.dialog('Paragraph styles', body, () => {})
  }

  // ---- autocorrect preferences ---------------------------------------------------------------------------------------------
  P.autocorrectDialog = function () {
    const p = autoPrefs()
    const cb = (label, v) => {
      const x = el('input')
      x.type = 'checkbox'
      x.checked = !!v
      x.dataset.f = label
      return x
    }
    const quotes = cb('quotes', p.quotes)
    const cap = cb('capitalize', p.capitalize)
    const sub = cb('substitute', p.substitute)
    const list = el('textarea')
    list.rows = 10
    list.value = p.list
    list.dataset.f = 'list'
    list.spellcheck = false
    const body = el('div', 'rd-fields')
    body.append(field('Smart quotes', quotes), field('Capitalize the first letter of sentences', cap), field('Replace as I type', sub), field('Replacements, one per line as typed=replacement', list))
    const reset = el('button', 'ghost small', 'Restore the standard list')
    reset.type = 'button'
    reset.addEventListener('click', () => (list.value = AUTO_DEFAULT.list))
    body.appendChild(reset)
    this.dialog('Preferences', body, () => {
      try {
        window.localStorage.setItem('hearth.docs.autocorrect', JSON.stringify({ quotes: quotes.checked, capitalize: cap.checked, substitute: sub.checked, list: list.value }))
      } catch (_) {
        /* the browser refused: the standard list stays */
      }
    })
  }


  // ---- tables: borders, shading ------------------------------------------------------------------------------------------------
  P.tableStyleDialog = function () {
    const e = this.editor
    if (!e.isActive('table')) return
    const scope = selectOf([['cells', 'The selected cells'], ['table', 'The whole table']], 'cells')
    scope.dataset.f = 'scope'
    const bw = el('input')
    bw.type = 'number'
    bw.min = '0'
    bw.max = '12'
    bw.value = '1'
    bw.dataset.f = 'bw'
    const bs = selectOf([['solid', 'Solid'], ['dashed', 'Dashed'], ['dotted', 'Dotted'], ['double', 'Double'], ['none', 'None']], 'solid')
    bs.dataset.f = 'bs'
    const bc = el('input')
    bc.type = 'color'
    bc.value = '#000000'
    bc.dataset.f = 'bc'
    const setB = el('input')
    setB.type = 'checkbox'
    setB.checked = true
    setB.dataset.f = 'setborder'
    const sh = el('input')
    sh.type = 'color'
    sh.value = '#fff2cc'
    sh.dataset.f = 'shade'
    const setS = el('input')
    setS.type = 'checkbox'
    setS.dataset.f = 'setshade'
    const noS = el('input')
    noS.type = 'checkbox'
    noS.dataset.f = 'noshade'
    const va = selectOf([['', 'Leave as it is'], ['top', 'Top'], ['middle', 'Middle'], ['bottom', 'Bottom']], '')
    va.dataset.f = 'valign'
    const pad = el('input')
    pad.type = 'number'
    pad.min = '0'
    pad.max = '40'
    pad.placeholder = 'Leave as it is'
    pad.dataset.f = 'pad'
    const ta = selectOf([['', 'Leave as it is'], ['left', 'Left'], ['center', 'Center'], ['right', 'Right']], '')
    ta.dataset.f = 'talign'
    const tw = el('input')
    tw.type = 'number'
    tw.min = '10'
    tw.max = '100'
    tw.placeholder = 'Leave as it is'
    tw.dataset.f = 'twidth'
    const curT = e.getAttributes('table')
    const wrapSel = selectOf([['', 'In line with text'], ['left', 'Wrap text, table on the left'], ['right', 'Wrap text, table on the right']], curT.twrap || '')
    wrapSel.dataset.f = 'twrap'
    const wrapMargin = el('input')
    wrapMargin.type = 'number'
    wrapMargin.min = '0'
    wrapMargin.max = '48'
    wrapMargin.value = String(curT.tmargin ?? 8)
    wrapMargin.dataset.f = 'tmargin'
    const layoutSel = selectOf([['', 'Leave as it is'], ...Object.entries(LAYOUTS).map(([k, v]) => [k, v.label])], '')
    layoutSel.dataset.f = 'tlayout'
    const body = el('div', 'rd-fields')
    body.append(field('Quick layout', layoutSel), field('Text wrapping', wrapSel), field('Room around the table (px)', wrapMargin), field('Apply to', scope), field('Vertical alignment in the cell', va), field('Cell padding (px)', pad), field('Table width (% of the line)', tw), field('Table alignment on the page', ta), field('Change the border', setB), field('Border width (px)', bw), field('Border style', bs), field('Border color', bc), field('Change the shading', setS), field('Shading color', sh), field('Remove the shading', noS))
    this.dialog('Table properties', body, () => {
      const patch = {}
      if (setB.checked) patch.border = { width: +bw.value || 0, style: bs.value, color: bc.value }
      if (noS.checked) patch.shade = null
      else if (setS.checked) patch.shade = sh.value
      if (va.value) patch.valign = va.value
      if (pad.value !== '' && +pad.value >= 0) patch.pad = Math.min(40, +pad.value)
      if (Object.keys(patch).length) this.editor.chain().focus().setCellStyle(patch, scope.value === 'table').run()
      if (ta.value || tw.value !== '') this.editor.chain().focus().setTableAlign(ta.value || undefined, tw.value === '' ? undefined : +tw.value).run()
      if (layoutSel.value) this.editor.chain().focus().applyTableLayout(layoutSel.value).run()
      if ((wrapSel.value || '') !== (curT.twrap || '') || +wrapMargin.value !== (curT.tmargin ?? 8)) this.editor.chain().focus().setTableWrap(wrapSel.value, wrapMargin.value).run()
    })
  }

  // ---- pictures: crop, rotate, wrap, border ------------------------------------------------------------------------------------
  P.imageDialog = function () {
    const e = this.editor
    if (!e.isActive('image')) return
    const a = e.getAttributes('image')
    const crop = cropOf(a.crop) || { t: 0, r: 0, b: 0, l: 0 }
    const num = (v, min, max, f) => {
      const x = el('input')
      x.type = 'number'
      x.min = String(min)
      x.max = String(max)
      x.value = String(v)
      x.dataset.f = f
      return x
    }
    const width = num(parseInt(a.width, 10) || 100, 5, 100, 'width')
    const rot = num(a.rotate || 0, -360, 360, 'rotate')
    const wrap = selectOf(WRAPS, a.wrap || 'inline')
    wrap.dataset.f = 'wrap'
    const ct = num(crop.t, 0, 90, 'crop-t')
    const cr = num(crop.r, 0, 90, 'crop-r')
    const cb = num(crop.b, 0, 90, 'crop-b')
    const cl = num(crop.l, 0, 90, 'crop-l')
    const bw = num((a.border && a.border.width) || 0, 0, 20, 'bw')
    const bc = el('input')
    bc.type = 'color'
    bc.value = (a.border && a.border.color) || '#000000'
    bc.dataset.f = 'bc'
    const alt = el('input')
    alt.type = 'text'
    alt.value = a.alt || ''
    alt.dataset.f = 'alt'
    const adj = adjustOf(a.adjust) || { tr: 0, br: 0, ct: 0, rc: 'none' }
    const tr = num(adj.tr, 0, 100, 'transparency')
    const br = num(adj.br, -100, 100, 'brightness')
    const ct2 = num(adj.ct, -100, 100, 'contrast')
    const rc = selectOf(RECOLORS, adj.rc || 'none')
    rc.dataset.f = 'recolor'
    const reset = el('button', 'ghost small', 'Reset the picture')
    reset.type = 'button'
    reset.dataset.f = 'resetpic'
    reset.addEventListener('click', () => { tr.value = '0'; br.value = '0'; ct2.value = '0'; rc.value = 'none'; rot.value = '0'; ct.value = cr.value = cb.value = cl.value = '0'; width.value = '100' })
    const rep = el('button', 'ghost small', 'Replace the picture')
    rep.type = 'button'
    rep.dataset.f = 'replace'
    rep.addEventListener('click', () => this.pickImage(true))
    const body = el('div', 'rd-fields')
    body.append(field('Width (% of the line)', width), field('Rotate (degrees)', rot), field('Text wrapping', wrap), field('Crop top (%)', ct), field('Crop right (%)', cr), field('Crop bottom (%)', cb), field('Crop left (%)', cl), field('Transparency (%)', tr), field('Brightness (-100 to 100)', br), field('Contrast (-100 to 100)', ct2), field('Recolor', rc), field('Reset the picture', reset), field('Border width (px)', bw), field('Border color', bc), field('Alt text', alt), rep)
    this.dialog('Picture options', body, () => {
      const k = cropOf({ t: +ct.value, r: +cr.value, b: +cb.value, l: +cl.value })
      let ratio = a.ratio
      const d = this.editor.view.nodeDOM(this.editor.state.selection.from)
      const img = d && (d.tagName === 'IMG' ? d : d.querySelector && d.querySelector('img'))
      if (img && img.naturalWidth) ratio = img.naturalWidth / img.naturalHeight
      this.editor.chain().focus().updateAttributes('image', {
        width: Math.min(100, Math.max(5, +width.value || 100)) + '%',
        rotate: Math.max(-360, Math.min(360, Math.round(+rot.value || 0))),
        wrap: wrap.value,
        crop: k,
        adjust: adjustOf({ tr: +tr.value, br: +br.value, ct: +ct2.value, rc: rc.value }),
        ratio,
        border: +bw.value > 0 ? { width: +bw.value, color: bc.value } : null,
        alt: alt.value,
      }).run()
    })
  }

  P.rotateImage = function (deg) {
    const a = this.editor.getAttributes('image')
    this.editor.chain().focus().updateAttributes('image', { rotate: (((a.rotate || 0) + deg) % 360 + 360) % 360 }).run()
  }

  P.extrasStart2 = function () {}

  // ---- chips, the @ menu and building blocks -----------------------------------------------------------------------------------
  const today = () => {
    const d = new Date()
    const iso = d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0')
    return { iso, text: d.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' }) }
  }
  const dateText = (iso) => {
    const m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(iso)
    return m ? new Date(+m[1], +m[2] - 1, +m[3]).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' }) : iso
  }
  const BLOCKS = {
    'Meeting notes': () => {
      const t = today()
      return [
        { type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text: 'Meeting notes' }] },
        { type: 'paragraph', content: [{ type: 'text', text: 'Date: ' }, { type: 'chip', attrs: { kind: 'date', label: t.text, value: t.iso } }] },
        { type: 'paragraph', content: [{ type: 'text', text: 'Attendees: ' }] },
        { type: 'heading', attrs: { level: 3 }, content: [{ type: 'text', text: 'Agenda' }] },
        { type: 'bulletList', content: [{ type: 'listItem', content: [{ type: 'paragraph' }] }] },
        { type: 'heading', attrs: { level: 3 }, content: [{ type: 'text', text: 'Notes' }] },
        { type: 'paragraph' },
        { type: 'heading', attrs: { level: 3 }, content: [{ type: 'text', text: 'Action items' }] },
        { type: 'taskList', content: [{ type: 'taskItem', attrs: { checked: false }, content: [{ type: 'paragraph' }] }] },
      ]
    },
    'Project plan': () => [
      { type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text: 'Project plan' }] },
      { type: 'paragraph', content: [{ type: 'text', text: 'Owner: ' }] },
      { type: 'paragraph', content: [{ type: 'text', text: 'Status: ' }, { type: 'chip', attrs: { kind: 'dropdown', value: 'In progress', options: ['Not started', 'In progress', 'Blocked', 'Done'] } }] },
      { type: 'heading', attrs: { level: 3 }, content: [{ type: 'text', text: 'Goals' }] },
      { type: 'bulletList', content: [{ type: 'listItem', content: [{ type: 'paragraph' }] }] },
      { type: 'heading', attrs: { level: 3 }, content: [{ type: 'text', text: 'Milestones' }] },
      { type: 'orderedList', content: [{ type: 'listItem', content: [{ type: 'paragraph' }] }] },
      { type: 'heading', attrs: { level: 3 }, content: [{ type: 'text', text: 'Risks' }] },
      { type: 'paragraph' },
    ],
    'Email draft': () => [
      { type: 'paragraph', content: [{ type: 'text', text: 'To: ' }] },
      { type: 'paragraph', content: [{ type: 'text', text: 'Subject: ' }] },
      { type: 'paragraph' },
      { type: 'paragraph', content: [{ type: 'text', text: 'Hi ' }, { type: 'chip', attrs: { kind: 'variable', label: 'name', value: '' } }, { type: 'text', text: ',' }] },
      { type: 'paragraph' },
      { type: 'paragraph', content: [{ type: 'text', text: 'Thanks,' }] },
    ],
    'Product roadmap': () => {
      const cell = (t, h) => ({ type: h ? 'tableHeader' : 'tableCell', content: [{ type: 'paragraph', content: t ? [{ type: 'text', text: t }] : [] }] })
      const row = (a, h) => ({ type: 'tableRow', content: a.map((t) => cell(t, h)) })
      return [
        { type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text: 'Product roadmap' }] },
        { type: 'table', content: [row(['Quarter', 'Theme', 'Items', 'Status'], true), row(['Q1', '', '', '']), row(['Q2', '', '', '']), row(['Q3', '', '', '']), row(['Q4', '', '', ''])] },
        { type: 'paragraph' },
      ]
    },
  }
  // the organization's saved blocks, kept on the server so everyone in the organization has them
  let orgBlocks = []
  const customBlocks = () => orgBlocks
  P.loadBlocks = async function () {
    try {
      const r = await json('/doc-blocks.json')
      if (r.status === 200) orgBlocks = (r.json.blocks || []).filter((b) => b && typeof b.name === 'string' && Array.isArray(b.content))
    } catch (_) {
      /* the built-in blocks still work */
    }
  }
  P.insertBlock = function (name) {
    const b = BLOCKS[name] ? BLOCKS[name]() : (customBlocks().find((x) => x.name === name) || {}).content
    if (b) this.editor.chain().focus().insertContent(b).run()
  }
  P.saveBlock = async function () {
    const sel = this.editor.state.selection
    if (sel.empty) return window.alert('Select what you want to keep as a building block first.')
    const name = window.prompt('Name this building block')
    if (!name) return
    const content = sel.content().content.toJSON()
    const r = await post('/doc-blocks', { name: name.slice(0, 80), content })
    if (r.status !== 200) this.setSaved(r.json.error || 'The block was not saved')
    await this.loadBlocks()
  }
  P.blocksDialog = function () {
    const body = el('div', 'rd-fields')
    for (const n of [...Object.keys(BLOCKS), ...customBlocks().map((b) => b.name)]) {
      const b = el('button', 'ghost', n)
      b.type = 'button'
      b.dataset.block = n
      b.addEventListener('click', () => {
        this.insertBlock(n)
        body.closest('dialog').close()
      })
      const mine = customBlocks().find((x) => x.name === n)
      if (mine) {
        const row = el('div', 'rd-bm-row')
        const rm = el('button', 'ghost small', 'Remove')
        rm.type = 'button'
        rm.dataset.removeBlock = n
        rm.addEventListener('click', async () => {
          await post(`/doc-blocks/${mine.id}/remove`)
          await this.loadBlocks()
          row.remove()
        })
        row.append(b, rm)
        body.appendChild(row)
      } else body.appendChild(b)
    }
    const save = el('button', 'ghost small', 'Save the selection as a building block')
    save.type = 'button'
    save.addEventListener('click', () => this.saveBlock())
    body.appendChild(save)
    this.dialog('Building blocks', body, () => {})
  }

  P.insertDateChip = function () {
    const t = today()
    this.editor.chain().focus().insertChip({ kind: 'date', label: t.text, value: t.iso }).run()
  }
  // ---- equations: LaTeX with a live preview, display or in the line ------------------------------------------------------------
  const SAMPLES = [['x^2 + y^2 = z^2', 'Pythagoras'], ['\\frac{-b \\pm \\sqrt{b^2-4ac}}{2a}', 'Quadratic'], ['\\sum_{i=1}^{n} i = \\frac{n(n+1)}{2}', 'Sum'], ['\\int_a^b f(x)\\,dx', 'Integral'], ['e^{i\\pi} + 1 = 0', 'Euler'], ['\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}', 'Matrix']]
  P.equationDialog = function (pos, node) {
    const tex = el('textarea')
    tex.rows = 3
    tex.dataset.f = 'tex'
    tex.setAttribute('aria-label', 'LaTeX')
    tex.placeholder = 'x^2 + y^2 = z^2'
    tex.value = node ? node.attrs.tex : ''
    const disp = el('input')
    disp.type = 'checkbox'
    disp.dataset.f = 'display'
    disp.checked = node ? !!node.attrs.display : false
    const prev = el('div', 'rd-eq-preview')
    prev.setAttribute('aria-live', 'polite')
    const redraw = () => (tex.value.trim() ? drawMath(prev, tex.value.trim(), disp.checked) : (prev.textContent = ''))
    tex.addEventListener('input', redraw)
    disp.addEventListener('change', redraw)
    const sel = selectOf([['', 'Start from an example']].concat(SAMPLES), '')
    sel.dataset.f = 'sample'
    sel.addEventListener('change', () => {
      if (sel.value) tex.value = sel.value
      redraw()
    })
    const dl = el('label', 'rd-field')
    dl.append(disp, el('span', '', 'Show on its own line'))
    // the equation toolbar: a row of groups, each a row of symbols that go into the formula at the caret
    const bar = el('div', 'rd-eq-bar')
    bar.setAttribute('role', 'toolbar')
    bar.setAttribute('aria-label', 'Equation symbols')
    const tabs = el('div', 'rd-eq-tabs')
    const grid = el('div', 'rd-eq-grid')
    const put = (t) => {
      const a = tex.selectionStart, z = tex.selectionEnd
      const ins = t[0] === '\\' && /[A-Za-z]$/.test(t) ? t + ' ' : t
      tex.value = tex.value.slice(0, a) + ins + tex.value.slice(z)
      const brace = ins.indexOf('{}')
      tex.focus()
      tex.selectionStart = tex.selectionEnd = brace >= 0 ? a + brace + 1 : a + ins.length
      redraw()
    }
    const show = (gi) => {
      grid.textContent = ''
      ;[...tabs.children].forEach((b, i) => b.setAttribute('aria-pressed', String(i === gi)))
      for (const s of SYMBOL_GROUPS[gi][1]) {
        const b = el('button', 'rd-eq-sym', s.ch)
        b.type = 'button'
        b.title = s.name + '  (' + s.tex + ')'
        b.setAttribute('aria-label', s.name)
        b.dataset.tex = s.tex
        b.addEventListener('click', () => put(s.tex))
        grid.appendChild(b)
      }
    }
    SYMBOL_GROUPS.forEach(([name], gi) => {
      const b = el('button', 'rd-eq-tab', name)
      b.type = 'button'
      b.dataset.group = name
      b.addEventListener('click', () => show(gi))
      tabs.appendChild(b)
    })
    bar.append(tabs, grid)
    show(0)
    const body = el('div', 'rd-fields')
    body.append(field('Example', sel), bar, field('LaTeX', tex), dl, el('div', 'muted small', 'Preview'), prev)
    redraw()
    this.dialog(node ? 'Edit equation' : 'Equation', body, () => {
      const t = tex.value.trim().slice(0, 2000)
      if (!t) return
      const attrs = { tex: t, display: disp.checked }
      if (node) this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(pos, undefined, attrs))
      else this.editor.chain().focus().insertEquation(attrs).run()
    })
    setTimeout(() => tex.focus(), 0)
  }
  // ---- section breaks: each section may have its own header, footer and page numbers, or stay linked to the one before ------------------------------
  P.sectionDialog = function (pos, node) {
    const row = (label, val, ph) => {
      const link = el('input')
      link.type = 'checkbox'
      link.checked = val == null
      const t = el('input')
      t.type = 'text'
      t.maxLength = 500
      t.placeholder = ph
      t.value = val == null ? '' : val
      t.disabled = link.checked
      link.addEventListener('change', () => (t.disabled = link.checked))
      const lb = el('label', 'rd-field')
      lb.append(link, el('span', '', 'Link ' + label.toLowerCase() + ' to previous section'))
      return { link, t, nodes: [lb, field(label + ' for this section', t)] }
    }
    const h = row('Header', node.attrs.header, 'Header, {page} and {pages} work here')
    const f = row('Footer', node.attrs.footer, 'Footer, {page} and {pages} work here')
    h.t.dataset.f = 'header'
    f.t.dataset.f = 'footer'
    h.link.dataset.f = 'header-link'
    f.link.dataset.f = 'footer-link'
    const rs = el('input')
    rs.type = 'checkbox'
    rs.checked = node.attrs.restart != null
    rs.dataset.f = 'restart'
    const at = el('input')
    at.type = 'number'
    at.min = '0'
    at.max = '100000'
    at.value = node.attrs.restart == null ? '1' : String(node.attrs.restart)
    at.dataset.f = 'restart-at'
    at.disabled = !rs.checked
    rs.addEventListener('change', () => (at.disabled = !rs.checked))
    const rl = el('label', 'rd-field')
    rl.append(rs, el('span', '', 'Restart page numbers in this section at'))
    const body = el('div', 'rd-fields')
    body.append(...h.nodes, ...f.nodes, rl, at)
    this.dialog('Section', body, () => {
      this.setSectionAttrs(pos, {
        header: h.link.checked ? null : h.t.value,
        footer: f.link.checked ? null : f.t.value,
        restart: rs.checked ? Math.max(0, Math.min(100000, parseInt(at.value, 10) || 0)) : null,
      })
    })
  }
  P.insertDropdownChip = function () {
    const opts = el('input')
    opts.type = 'text'
    opts.value = 'Option 1, Option 2, Option 3'
    opts.dataset.f = 'options'
    const body = el('div', 'rd-fields')
    body.append(field('Choices, separated by commas', opts))
    this.dialog('Dropdown', body, () => {
      const options = opts.value.split(',').map((x) => x.trim()).filter(Boolean).slice(0, 30)
      if (options.length) this.editor.chain().focus().insertChip({ kind: 'dropdown', value: options[0], options }).run()
    })
  }
  P.insertVariableChip = function () {
    const nm = el('input')
    nm.type = 'text'
    nm.dataset.f = 'name'
    nm.placeholder = 'client'
    const body = el('div', 'rd-fields')
    body.append(field('Variable name', nm))
    this.dialog('Variable', body, () => {
      const label = nm.value.trim().slice(0, 40)
      if (label) this.editor.chain().focus().insertChip({ kind: 'variable', label, value: '' }).run()
    })
  }
  P.insertPlaceChip = function () {
    const nm = el('input')
    nm.type = 'text'
    nm.dataset.f = 'place'
    nm.placeholder = 'Address or place'
    const body = el('div', 'rd-fields')
    body.append(field('Place', nm))
    this.dialog('Place', body, () => {
      const q = nm.value.trim().slice(0, 120)
      if (q) this.editor.chain().focus().insertChip({ kind: 'place', label: q, value: q, href: 'https://www.openstreetmap.org/search?query=' + encodeURIComponent(q) }).run()
    })
  }

  // ---- event chips (from the person's own calendar) and third-party link chips (GitHub, Jira, Asana, Salesforce, Drive and the rest) ----
  const PROVIDERS = [
    [/(^|\.)github\.com$/, 'GitHub'], [/(^|\.)gitlab\.com$/, 'GitLab'], [/(^|\.)atlassian\.net$|(^|\.)jira\./, 'Jira'], [/(^|\.)asana\.com$/, 'Asana'],
    [/(^|\.)salesforce\.com$|(^|\.)force\.com$/, 'Salesforce'], [/(^|\.)trello\.com$/, 'Trello'], [/(^|\.)notion\.(so|site)$/, 'Notion'], [/(^|\.)figma\.com$/, 'Figma'],
    [/(^|\.)linear\.app$/, 'Linear'], [/(^|\.)zoom\.us$/, 'Zoom'], [/(^|\.)(drive|docs)\.google\.com$/, 'Google Drive'], [/(^|\.)youtube\.com$|(^|\.)youtu\.be$/, 'YouTube'],
    [/(^|\.)dropbox\.com$/, 'Dropbox'], [/(^|\.)monday\.com$/, 'monday.com'], [/(^|\.)hubspot\.com$/, 'HubSpot'], [/(^|\.)sharepoint\.com$/, 'SharePoint'],
  ]
  // linkChipFor(text): the chip a pasted or typed address makes, or null when it is not an http or https address
  const linkChipFor = (text) => {
    let u
    try {
      u = new URL(String(text).trim())
    } catch (_) {
      return null
    }
    if (u.protocol !== 'https:' && u.protocol !== 'http:') return null
    const host = u.hostname.toLowerCase()
    const hit = PROVIDERS.find(([re]) => re.test(host))
    const provider = hit ? hit[1] : host.replace(/^www\./, '')
    const tail = decodeURIComponent(u.pathname.split('/').filter(Boolean).pop() || '').replace(/[-_]+/g, ' ').trim()
    const label = (provider + (tail ? ': ' + tail : '')).slice(0, 60)
    return { kind: 'link', label, value: provider, href: u.href }
  }
  P.insertLinkChip = function () {
    const url = el('input')
    url.type = 'url'
    url.dataset.f = 'chiplink'
    url.placeholder = 'https://github.com/your-team/your-repo/issues/12'
    const body = el('div', 'rd-fields')
    body.append(field('Address of the item', url))
    this.dialog('Link chip', body, () => {
      const c = linkChipFor(url.value)
      if (c) this.editor.chain().focus().insertChip(c).run()
    })
  }
  const evText = (e) => {
    const d = new Date(e.starts)
    const day = d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
    return String(e.title || 'Event').slice(0, 50) + ', ' + day + (e.all_day ? '' : ' ' + d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' }))
  }
  P.insertEventChip = async function () {
    const from = new Date()
    from.setHours(0, 0, 0, 0)
    const to = new Date(from.getTime() + 60 * 86400000)
    let list = []
    try {
      const r = await fetch('/calendar.json?from=' + encodeURIComponent(from.toISOString()) + '&to=' + encodeURIComponent(to.toISOString()), { credentials: 'include' })
      list = r.ok ? (await r.json()).events || [] : []
    } catch (_) {
      list = []
    }
    if (!Array.isArray(list)) list = []
    list = list.filter((e) => e && e.kind !== 'holiday').sort((a, b) => String(a.starts).localeCompare(String(b.starts))).slice(0, 80)
    const body = el('div', 'rd-fields')
    if (!list.length) body.appendChild(el('p', 'muted small', 'No events in the next 60 days. Add one in Calendar and it shows here.'))
    const sel = selectOf(list.map((e, i) => [String(i), evText(e)]), '0')
    sel.dataset.f = 'event'
    if (list.length) body.append(field('Event', sel))
    this.dialog('Event', body, () => {
      const e = list[Number(sel.value)]
      if (!e) return
      this.editor.chain().focus().insertChip({ kind: 'event', label: evText(e), value: e.id, href: e.link || '/calendar?date=' + String(e.starts).slice(0, 10) }).run()
    })
  }

  // a chip is clicked: change what it says
  P.chipEdit = function (pos, node) {
    const a = node.attrs
    const set = (patch) => this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(pos, undefined, { ...a, ...patch }))
    // clicking a chip selects it; the caret goes after it so the next thing typed or inserted does not replace it
    this.editor.commands.setTextSelection(pos + 1)
    if (a.kind === 'date') {
      const d = el('input')
      d.type = 'date'
      d.value = a.value
      d.dataset.f = 'date'
      const body = el('div', 'rd-fields')
      body.append(field('Date', d))
      this.dialog('Date', body, () => d.value && set({ value: d.value, label: dateText(d.value) }))
    } else if (a.kind === 'dropdown') {
      const sel = selectOf((a.options || []).map((o) => [o, o]), a.value)
      sel.dataset.f = 'choice'
      const body = el('div', 'rd-fields')
      body.append(field('Choice', sel))
      this.dialog('Dropdown', body, () => set({ value: sel.value }))
    } else if (a.kind === 'variable') {
      const v = el('input')
      v.type = 'text'
      v.value = a.value
      v.dataset.f = 'value'
      const all = el('input')
      all.type = 'checkbox'
      all.checked = true
      all.dataset.f = 'all'
      const body = el('div', 'rd-fields')
      body.append(field(`Value for ${a.label}`, v), field('Fill every chip with this name', all))
      this.dialog('Variable', body, () => {
        const tr = this.editor.state.tr
        this.editor.state.doc.descendants((n, p) => {
          if (n.type.name === 'chip' && n.attrs.kind === 'variable' && (p === pos || (all.checked && n.attrs.label === a.label))) tr.setNodeMarkup(p, undefined, { ...n.attrs, value: v.value.slice(0, 200) })
          return !n.isLeaf
        })
        this.editor.view.dispatch(tr)
      })
    } else if (a.kind === 'ref') this.crossRefDialog(pos)
  }

  // ---- captions and cross-references -------------------------------------------------------------------------------------------
  P.captionDialog = function () {
    const kind = selectOf([['Figure', 'Figure'], ['Table', 'Table'], ['', 'No caption (remove)']], 'Figure')
    kind.dataset.f = 'ckind'
    const body = el('div', 'rd-fields')
    body.append(field('Caption kind', kind))
    this.dialog('Caption', body, () => {
      const $f = this.editor.state.selection.$from
      if ($f.parent.type.name !== 'paragraph') return
      const pos = $f.before()
      const at = $f.parent.attrs
      this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(pos, undefined, { ...at, caption: kind.value || null, cid: kind.value ? at.cid || 'c' + uid() : null }))
    })
  }
  P.crossRefDialog = function (replacePos) {
    const caps = captionsOf(this.editor.state.doc)
    const body = el('div', 'rd-fields')
    if (!caps.length) body.appendChild(el('p', 'muted small', 'Add a caption first: put the caret in a line and choose Insert > Caption.'))
    const sel = selectOf(caps.map((c) => [c.id, `${c.kind} ${c.n}${c.text ? ': ' + c.text.slice(0, 40) : ''}`]), (caps[0] || {}).id)
    sel.dataset.f = 'ref'
    if (caps.length) body.append(field('Refer to', sel))
    this.dialog('Cross-reference', body, () => {
      if (!caps.length) return
      if (typeof replacePos === 'number') {
        const n = this.editor.state.doc.nodeAt(replacePos)
        if (n) this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(replacePos, undefined, { ...n.attrs, value: sel.value }))
      } else this.editor.chain().focus().insertChip({ kind: 'ref', value: sel.value }).run()
    })
  }

  // ---- citations ---------------------------------------------------------------------------------------------------------------
  P.sourcesDialog = function () {
    const doc = this.editor.state.doc
    let list = sourcesOf(doc).map((x) => ({ ...x }))
    const style = selectOf(CITE_STYLES, doc.attrs.citeStyle || 'apa')
    style.dataset.f = 'citestyle'
    const body = el('div', 'rd-fields')
    body.append(field('Citation style', style))
    const holder = el('div', 'rd-src-list')
    const draw = () => {
      holder.textContent = ''
      for (const s of list) {
        const row = el('div', 'rd-bm-row')
        row.appendChild(el('span', '', `${s.author || 'Unknown'} (${s.year || 'n.d.'}) ${s.title}`))
        const cite = el('button', 'ghost small', 'Cite')
        cite.type = 'button'
        cite.dataset.cite = s.id
        cite.addEventListener('click', () => {
          this.commitSources(list, style.value)
          this.editor.chain().focus().insertChip({ kind: 'cite', value: s.id }).run()
          holder.closest('dialog').close()
        })
        const rm = el('button', 'ghost small', 'x')
        rm.type = 'button'
        rm.setAttribute('aria-label', 'Remove source ' + s.title)
        rm.addEventListener('click', () => {
          list = list.filter((x) => x.id !== s.id)
          draw()
        })
        row.append(cite, rm)
        holder.appendChild(row)
      }
    }
    draw()
    body.appendChild(holder)
    const f = {}
    for (const [k, t] of [['author', 'Author (Last, First)'], ['title', 'Title'], ['year', 'Year'], ['publisher', 'Publisher'], ['url', 'Web address'], ['page', 'Page']]) {
      f[k] = el('input')
      f[k].type = 'text'
      f[k].dataset.f = 'src-' + k
      body.appendChild(field(t, f[k]))
    }
    const add = el('button', 'ghost', 'Add the source')
    add.type = 'button'
    add.dataset.f = 'src-add'
    add.addEventListener('click', () => {
      if (!f.title.value.trim()) return
      list.push({ id: 's' + uid(), author: f.author.value.trim().slice(0, 200), title: f.title.value.trim().slice(0, 300), year: f.year.value.trim().slice(0, 10), publisher: f.publisher.value.trim().slice(0, 200), url: f.url.value.trim().slice(0, 500), page: f.page.value.trim().slice(0, 20) })
      for (const k of Object.keys(f)) f[k].value = ''
      draw()
    })
    body.appendChild(add)
    this.dialog('Sources and citations', body, () => this.commitSources(list, style.value))
  }
  P.commitSources = function (list, style) {
    const tr = this.editor.state.tr.setDocAttribute('sources', list).setDocAttribute('citeStyle', style).setMeta(suggestKey, { skip: true })
    this.editor.view.dispatch(tr)
  }

  // ---- drawings ----------------------------------------------------------------------------------------------------------------
  P.drawingDialog = function (pos) {
    const old = typeof pos === 'number' ? this.editor.state.doc.nodeAt(pos) : null
    const attrs = old ? { ...old.attrs } : { w: 480, h: 280, shapes: [], alt: '' }
    const shapes = JSON.parse(JSON.stringify(attrs.shapes || []))
    const body = el('div', 'rd-fields')
    const tools = selectOf([['path', 'Pen'], ['line', 'Line'], ['rect', 'Rectangle'], ['ellipse', 'Ellipse'], ['text', 'Text']], 'path')
    tools.dataset.f = 'tool'
    const color = el('input')
    color.type = 'color'
    color.value = '#1a1a1a'
    color.dataset.f = 'color'
    const fillc = el('input')
    fillc.type = 'color'
    fillc.value = '#fff2cc'
    const fillOn = el('input')
    fillOn.type = 'checkbox'
    fillOn.dataset.f = 'fillon'
    const wid = el('input')
    wid.type = 'number'
    wid.min = '1'
    wid.max = '30'
    wid.value = '3'
    wid.dataset.f = 'width'
    const alt = el('input')
    alt.type = 'text'
    alt.value = attrs.alt || ''
    alt.dataset.f = 'alt'
    body.append(field('Tool', tools), field('Line color', color), field('Line width', wid), field('Fill shapes', fillOn), field('Fill color', fillc), field('Alt text', alt))
    const stage = el('div', 'rd-draw-stage')
    stage.style.width = attrs.w + 'px'
    stage.style.height = attrs.h + 'px'
    stage.dataset.f = 'stage'
    const show = (live) => {
      stage.textContent = ''
      stage.appendChild(drawingSvg({ ...attrs, shapes: live ? [...shapes, live] : shapes }))
    }
    show()
    let cur = null
    const pt = (ev) => {
      const r = stage.getBoundingClientRect()
      return [Math.round(((ev.clientX - r.left) / r.width) * attrs.w), Math.round(((ev.clientY - r.top) / r.height) * attrs.h)]
    }
    stage.addEventListener('pointerdown', (ev) => {
      ev.preventDefault()
      const [x, y] = pt(ev)
      const t = tools.value
      if (t === 'text') {
        const text = window.prompt('Text')
        if (text) {
          shapes.push({ t: 'text', x, y, text, c: color.value, size: 12 + (+wid.value || 3) * 2 })
          show()
        }
        return
      }
      cur = { t, c: color.value, w: +wid.value || 3, f: fillOn.checked && (t === 'rect' || t === 'ellipse') ? fillc.value : '', ...(t === 'path' ? { p: [[x, y]] } : { x, y, x2: x, y2: y }) }
      stage.setPointerCapture(ev.pointerId)
      show(cur)
    })
    stage.addEventListener('pointermove', (ev) => {
      if (!cur) return
      const [x, y] = pt(ev)
      if (cur.t === 'path') cur.p.push([x, y])
      else (cur.x2 = x), (cur.y2 = y)
      show(cur)
    })
    const end = () => {
      if (!cur) return
      shapes.push(cur)
      cur = null
      show()
    }
    stage.addEventListener('pointerup', end)
    stage.addEventListener('pointercancel', end)
    const row = el('div', 'rd-bm-row')
    const undo = el('button', 'ghost small', 'Undo')
    undo.type = 'button'
    undo.addEventListener('click', () => (shapes.pop(), show()))
    const clear = el('button', 'ghost small', 'Clear')
    clear.type = 'button'
    clear.addEventListener('click', () => (shapes.length = 0, show()))
    row.append(undo, clear)
    body.append(stage, row)
    this.dialog(old ? 'Edit drawing' : 'Drawing', body, () => {
      const next = { ...attrs, shapes, alt: alt.value.slice(0, 200) }
      if (old) this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(pos, undefined, next))
      else this.editor.chain().focus().insertContent({ type: 'drawing', attrs: next }).run()
    })
  }

  // ---- video: a YouTube address, a file, or a recording ----------------------------------------------------------------------------
  P.uploadMedia = async function (file) {
    const fd = new FormData()
    fd.append('file', file, file.name || 'video.webm')
    const r = await fetch(`/documents/${this.id}/files?json=1`, { method: 'POST', body: fd, credentials: 'same-origin', headers: { Accept: 'application/json' } })
    if (!r.ok) throw new Error('The video could not be saved')
    return r.json()
  }
  P.videoDialog = function () {
    const url = el('input')
    url.type = 'text'
    url.placeholder = 'https://www.youtube.com/watch?v=...'
    url.dataset.f = 'vurl'
    const file = el('input')
    file.type = 'file'
    file.accept = 'video/mp4,video/webm,video/ogg'
    file.dataset.f = 'vfile'
    const msg = el('p', 'muted small', '')
    const body = el('div', 'rd-fields')
    body.append(field('YouTube address', url), field('Or a video file', file), msg)
    this.dialog('Video', body, async () => {
      const yt = youtubeId(url.value)
      if (yt) return this.editor.chain().focus().insertContent({ type: 'video', attrs: { yt } }).run()
      if (file.files[0]) {
        try {
          const up = await this.uploadMedia(file.files[0])
          this.editor.chain().focus().insertContent({ type: 'video', attrs: { src: up.src } }).run()
        } catch (e) {
          this.setSaved(e.message)
        }
      }
    })
  }
  P.recordDialog = function () {
    const vid = el('video')
    vid.muted = true
    vid.autoplay = true
    vid.playsInline = true
    vid.dataset.f = 'preview'
    const msg = el('p', 'muted small', 'Allow the camera and microphone to record.')
    const start = el('button', 'ghost', 'Start recording')
    start.type = 'button'
    start.dataset.f = 'rec'
    const stop = el('button', 'ghost', 'Stop')
    stop.type = 'button'
    stop.disabled = true
    stop.dataset.f = 'stop'
    const body = el('div', 'rd-fields')
    body.append(vid, msg, start, stop)
    let stream = null
    let rec = null
    let blob = null
    const chunks = []
    const release = () => stream && stream.getTracks().forEach((t) => t.stop())
    start.addEventListener('click', async () => {
      try {
        stream = await navigator.mediaDevices.getUserMedia({ video: true, audio: true })
      } catch (_) {
        msg.textContent = 'The camera or microphone is not available.'
        return
      }
      vid.srcObject = stream
      rec = new MediaRecorder(stream)
      rec.ondataavailable = (e) => e.data.size && chunks.push(e.data)
      rec.onstop = () => {
        blob = new Blob(chunks, { type: rec.mimeType || 'video/webm' })
        release()
        vid.srcObject = null
        vid.muted = false
        vid.controls = true
        vid.src = URL.createObjectURL(blob)
        msg.textContent = 'Recorded. Apply puts it in the document.'
      }
      rec.start()
      start.disabled = true
      stop.disabled = false
      msg.textContent = 'Recording'
    })
    stop.addEventListener('click', () => {
      if (rec && rec.state !== 'inactive') rec.stop()
      stop.disabled = true
    })
    const d = this.dialog('Record a video', body, async () => {
      if (rec && rec.state !== 'inactive') rec.stop()
      await new Promise((r) => setTimeout(r, 400))
      if (!blob) return
      try {
        const up = await this.uploadMedia(new File([blob], 'recording.webm', { type: 'video/webm' }))
        this.editor.chain().focus().insertContent({ type: 'video', attrs: { src: up.src } }).run()
      } catch (e) {
        this.setSaved(e.message)
      }
    })
    d.addEventListener('close', release)
  }

  // ---- the @ menu --------------------------------------------------------------------------------------------------------------
  P.atMenuStart = function () {
    const s = this
    const menu = el('div', 'rd-atmenu')
    menu.hidden = true
    menu.setAttribute('role', 'listbox')
    s.host.appendChild(menu)
    let open = false
    let from = 0
    let items = []
    let at = 0
    let seq = 0
    const close = () => {
      open = false
      menu.hidden = true
    }
    const draw = () => {
      menu.textContent = ''
      items.forEach((it, i) => {
        const b = el('div', 'rd-atitem' + (i === at ? ' on' : ''), it.label)
        b.setAttribute('role', 'option')
        b.dataset.at = it.label
        b.addEventListener('mousedown', (ev) => {
          ev.preventDefault()
          choose(it)
        })
        menu.appendChild(b)
      })
      menu.hidden = !items.length
    }
    const choose = (it) => {
      const to = s.editor.state.selection.from
      s.editor.chain().focus().deleteRange({ from, to }).run()
      close()
      it.run()
    }
    const base = (q) => {
      const t = today()
      const out = []
      for (const p of s.people || []) out.push({ label: p.name, kind: 'p', run: () => s.editor.chain().focus().insertChip({ kind: 'person', label: p.name, value: p.id }).run() })
      out.push({ label: 'Today (' + t.text + ')', kind: 'd', run: () => s.insertDateChip() })
      out.push({ label: 'Date', kind: 'd', run: () => s.insertDateChip() })
      out.push({ label: 'Dropdown', kind: 'd', run: () => s.insertDropdownChip() })
      out.push({ label: 'Variable', kind: 'd', run: () => s.insertVariableChip() })
      out.push({ label: 'Place', kind: 'd', run: () => s.insertPlaceChip() })
      out.push({ label: 'Event', kind: 'd', run: () => s.insertEventChip() })
      out.push({ label: 'Link chip', kind: 'd', run: () => s.insertLinkChip() })
      out.push({ label: 'Meeting notes', kind: 'b', run: () => s.insertBlock('Meeting notes') })
      for (const n of [...Object.keys(BLOCKS).filter((x) => x !== 'Meeting notes'), ...customBlocks().map((b) => b.name)]) out.push({ label: n, kind: 'b', run: () => s.insertBlock(n) })
      out.push({ label: 'Drawing', kind: 'd', run: () => s.drawingDialog() })
      out.push({ label: 'Video', kind: 'd', run: () => s.videoDialog() })
      out.push({ label: 'Table of contents', kind: 'd', run: () => s.tocDialog(true) })
      out.push({ label: 'Cover image', kind: 'd', run: () => s.pickCover() })
      out.push({ label: 'Audio', kind: 'd', run: () => s.insertAudio() })
      return out.filter((x) => !q || x.label.toLowerCase().includes(q.toLowerCase()))
    }
    let timer = 0
    const refresh = (q) => {
      items = base(q).slice(0, 10)
      at = Math.min(at, Math.max(0, items.length - 1))
      draw()
      if (q.length >= 2) {
        clearTimeout(timer)
        const mine = ++seq
        timer = setTimeout(async () => {
          try {
            const r = await json(`/search/unified?source=docs&q=${encodeURIComponent(q)}`)
            if (mine !== seq || !open) return
            const found = []
            for (const ev of r.json.events || []) for (const g of ev.groups || []) for (const it of g.items || []) found.push(it)
            for (const f of found.slice(0, 5)) {
              const label = String(f.title || '').replace(/<[^>]+>/g, '')
              items.push({ label: 'File: ' + label, run: () => s.editor.chain().focus().insertChip({ kind: 'file', label, value: f.id, href: f.href }).run() })
            }
            draw()
          } catch (_) {
            /* the menu simply has no files */
          }
        }, 250)
      }
    }
    // looked at only when what was typed holds an "@", or while the menu is open
    s.editor.on('transaction', ({ transaction: tr }) => {
      if (!s.canEdit || s.mode === 'view') return
      if (!open) {
        let typed = false
        for (const st of tr.steps) if (st.slice && st.slice.content.textBetween(0, st.slice.content.size).includes('@')) typed = true
        if (!typed) return
      }
      const sel = s.editor.state.selection
      if (!sel.empty) return close()
      const $f = sel.$from
      if (!$f.parent.isTextblock) return close()
      const before = $f.parent.textBetween(Math.max(0, $f.parentOffset - 30), $f.parentOffset, '\0', '\0')
      const m = /(^|\s)@([\w .'-]{0,24})$/.exec(before)
      if (!m) return close()
      from = sel.from - m[2].length - 1
      if (!open) {
        open = true
        at = 0
        const c = s.editor.view.coordsAtPos(sel.from)
        const h = s.host.getBoundingClientRect()
        menu.style.left = Math.max(4, Math.min(c.left - h.left, h.width - 240)) + 'px'
        menu.style.top = c.bottom - h.top + 4 + 'px'
      }
      refresh(m[2])
    })
    s.pageEl.addEventListener(
      'keydown',
      (ev) => {
        if (!open || menu.hidden) return
        if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp') {
          ev.preventDefault()
          ev.stopPropagation()
          at = (at + (ev.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length
          draw()
        } else if (ev.key === 'Enter' || ev.key === 'Tab') {
          ev.preventDefault()
          ev.stopPropagation()
          if (items[at]) choose(items[at])
        } else if (ev.key === 'Escape') {
          ev.stopPropagation()
          close()
        }
      },
      true,
    )
    s.pageEl.addEventListener('dblclick', (ev) => {
      const b = ev.target.closest && ev.target.closest('.rd-sectionbreak')
      if (!b || !s.canEdit || s.mode === 'view') return
      const pos = s.editor.view.posAtDOM(b, 0)
      const node = s.editor.state.doc.nodeAt(pos) || s.editor.state.doc.nodeAt(pos - 1)
      const at = node && node.type.name === 'sectionBreak' ? pos : pos - 1
      const n2 = s.editor.state.doc.nodeAt(at)
      if (n2 && n2.type.name === 'sectionBreak') s.sectionDialog(at, n2)
    })
    s.pageEl.addEventListener('cover-action', (ev) => s.onCoverAction(ev))
    s.pageEl.addEventListener('equation-edit', (ev) => s.canEdit && s.mode !== 'view' && s.equationDialog(ev.detail.pos, ev.detail.node))
    s.pageEl.addEventListener('chip-edit', (ev) => s.canEdit && s.mode !== 'view' && s.chipEdit(ev.detail.pos, ev.detail.node))
    s.pageEl.addEventListener('drawing-edit', (ev) => {
      if (!s.canEdit || s.mode === 'view') return
      const pos = s.editor.view.posAtDOM(ev.target.closest('.rd-drawing'), 0)
      s.drawingDialog(pos)
    })
  }

  // ---- accessibility checker ---------------------------------------------------------------------------------------------------
  const lum = (hex) => {
    let h = hex.replace('#', '')
    if (h.length === 3) h = [...h].map((c) => c + c).join('')
    const v = [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
    return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]
  }
  // what the checker finds: { pos, what } in document order
  P.a11yFindings = function () {
    const out = []
    const doc = this.editor.state.doc
    let last = 0
    doc.descendants((n, pos) => {
      if (n.type.name === 'image' && !(n.attrs.alt || '').trim()) out.push({ pos, what: 'A picture has no alt text' })
      if (n.type.name === 'drawing' && !(n.attrs.alt || '').trim()) out.push({ pos, what: 'A drawing has no alt text' })
      if (n.type.name === 'heading') {
        if (!n.textContent.trim()) out.push({ pos, what: 'A heading is empty' })
        else if (last && n.attrs.level > last + 1) out.push({ pos, what: `Heading "${n.textContent.slice(0, 40)}" skips from level ${last} to ${n.attrs.level}` })
        last = n.attrs.level
      }
      if (n.type.name === 'table') {
        const first = n.firstChild && n.firstChild.firstChild
        if (!first || first.type.name !== 'tableHeader') out.push({ pos, what: 'A table has no header row' })
      }
      if (n.isText) {
        for (const m of n.marks) {
          if (m.type.name === 'link' && /^(click here|here|link|read more|more)$/i.test(n.text.trim())) out.push({ pos, what: `The link "${n.text.trim()}" does not say where it goes` })
          if (m.type.name === 'link' && /^https?:\/\//i.test(n.text.trim()) && n.text.length > 60) out.push({ pos, what: 'A very long web address is used as link text' })
          if (m.type.name === 'textStyle' && m.attrs.color && /^#[0-9a-f]{3,6}$/i.test(m.attrs.color)) {
            const l = lum(m.attrs.color)
            const ratio = 1.05 / (l + 0.05)
            if (ratio < 4.5) out.push({ pos, what: `Text "${n.text.slice(0, 30)}" has low contrast on white (${ratio.toFixed(1)} to 1, 4.5 is needed)` })
          }
        }
      }
      return true
    })
    return out
  }
  P.a11yDialog = function () {
    const found = this.a11yFindings()
    const body = el('div', 'rd-fields')
    if (!found.length) body.appendChild(el('p', '', 'No problems found: every picture has alt text, headings go in order, tables have header rows, links say where they go, and colors have enough contrast.'))
    for (const f of found.slice(0, 100)) {
      const b = el('button', 'ghost small rd-a11y-item', f.what)
      b.type = 'button'
      b.addEventListener('click', () => {
        const at = Math.min(f.pos, this.editor.state.doc.content.size)
        const dlg = body.closest('dialog')
        // the dialog puts the caret back where it was when it closes, so the jump happens after that
        dlg.addEventListener('close', () => {
          const d = this.editor.view.nodeDOM(at)
          if (d && d.scrollIntoView) d.scrollIntoView({ block: 'center' })
          const n = this.editor.state.doc.nodeAt(at)
          if (n && n.isAtom && !n.isText) this.editor.chain().focus().setNodeSelection(at).run()
          else this.editor.chain().focus().setTextSelection(Math.min(at + 1, this.editor.state.doc.content.size)).run()
        }, { once: true })
        dlg.close()
      })
      body.appendChild(b)
    }
    this.dialog(`Accessibility check: ${found.length} ${found.length === 1 ? 'issue' : 'issues'}`, body, () => {})
  }

  // ---- linked Sheets ranges and Slides slides ------------------------------------------------------------------------------------
  P.linkedDialog = function () {
    const q = el('input')
    q.type = 'text'
    q.placeholder = 'Search by name, or paste an address'
    q.dataset.f = 'lq'
    const results = el('div', 'rd-bm-list')
    const chosen = { kind: '', id: '', title: '' }
    const picked = el('p', 'muted small', 'Nothing chosen yet.')
    const range = el('input')
    range.type = 'text'
    range.placeholder = 'A1:D10'
    range.dataset.f = 'lrange'
    const tab = el('input')
    tab.type = 'text'
    tab.placeholder = 'Tab name (empty is the first)'
    tab.dataset.f = 'ltab'
    const view = selectOf([['table', 'A table'], ['chart', 'A chart']], 'table')
    view.dataset.f = 'lview'
    const n = el('input')
    n.type = 'number'
    n.min = '1'
    n.value = '1'
    n.dataset.f = 'lslide'
    const f1 = field('Range (sheets)', range)
    const f2 = field('Tab (sheets)', tab)
    const f3 = field('Show as (sheets)', view)
    const f4 = field('Slide number (decks)', n)
    const choose = (kind, id, title) => {
      Object.assign(chosen, { kind, id, title })
      picked.textContent = (kind === 'slide' ? 'Deck: ' : 'Sheet: ') + title
      for (const x of [f1, f2, f3]) x.hidden = kind === 'slide'
      f4.hidden = kind !== 'slide'
    }
    const fromHref = (href) => /^(?:https?:\/\/[^/]+)?\/(sheets|slides)\/([0-9a-f-]{36})/i.exec(href || '')
    let timer = 0
    q.addEventListener('input', () => {
      clearTimeout(timer)
      const m = fromHref(q.value.trim())
      if (m) return choose(m[1] === 'slides' ? 'slide' : 'sheet', m[2], q.value.trim())
      timer = setTimeout(async () => {
        if (q.value.trim().length < 2) return
        const r = await json(`/search/unified?source=docs&q=${encodeURIComponent(q.value.trim())}`)
        results.textContent = ''
        for (const ev of r.json.events || []) for (const g of ev.groups || []) for (const it of g.items || []) {
          const mm = fromHref(it.href)
          if (!mm) continue
          const title = String(it.title || '').replace(/<[^>]+>/g, '')
          const b = el('button', 'ghost small', (mm[1] === 'slides' ? 'Deck: ' : 'Sheet: ') + title)
          b.type = 'button'
          b.dataset.pick = title
          b.addEventListener('click', () => choose(mm[1] === 'slides' ? 'slide' : 'sheet', mm[2], title))
          results.appendChild(b)
        }
      }, 250)
    })
    const body = el('div', 'rd-fields')
    body.append(field('Sheet or deck', q), results, picked, f1, f2, f3, f4)
    this.dialog('Link a sheet range or a slide', body, () => {
      if (!chosen.id) return
      const attrs = { kind: chosen.kind, id: chosen.id, title: chosen.title.slice(0, 80), tab: tab.value.trim(), range: range.value.trim().toUpperCase(), n: String(Math.max(1, +n.value || 1)), view: view.value }
      if (chosen.kind === 'sheet' && !attrs.range) return this.setSaved('Give the range to show, such as A1:D10')
      this.editor.chain().focus().insertContent({ type: 'linked', attrs }).run()
    })
  }

  // ---- publish to the web, and limits for people who only view ------------------------------------------------------------------
  P.webDialog = async function () {
    const r = await json(`/documents/${this.id}/web`)
    if (r.status !== 200) return this.setSaved(r.json.error || 'Not available')
    const st = r.json
    const cb = (name, on) => {
      const x = el('input')
      x.type = 'checkbox'
      x.checked = !!on
      x.disabled = !st.canManage
      x.dataset.f = name
      return x
    }
    const pub = cb('published', st.published)
    const nd = cb('noDownload', st.noDownload)
    const nc = cb('noCopy', st.noCopy)
    const body = el('div', 'rd-fields')
    body.append(field('Anyone with the link can read it', pub), field('Viewers cannot download it', nd), field('Viewers cannot copy or print it', nc))
    const link = el('p', 'muted small')
    const show = (path) => {
      link.textContent = ''
      if (!path) return
      const a = el('a', '', window.location.origin + path)
      a.href = path
      a.target = '_blank'
      a.rel = 'noopener'
      a.dataset.f = 'weblink'
      link.append('Link: ', a)
    }
    show(st.path)
    body.appendChild(link)
    if (!st.canManage) body.appendChild(el('p', 'muted small', 'Only people who can edit this document change these.'))
    this.dialog('Publish to the web and sharing limits', body, async () => {
      if (!st.canManage) return
      const w = await post(`/documents/${this.id}/web`, { published: pub.checked, noDownload: nd.checked, noCopy: nc.checked })
      if (w.status !== 200) this.setSaved(w.json.error || 'Not saved')
    })
    return show
  }

  // what a viewer may do, from the owner's limits: the downloads and printing go, and so do copy, cut and the right-click menu
  P.applyViewerLimits = async function () {
    if (this.canEdit) return
    const r = await json(`/documents/${this.id}/web`)
    if (r.status !== 200) return
    if (r.json.noDownload) {
      for (const b of this.host.querySelectorAll('button')) if (/^(Download as|Print)/.test(b.title || '')) b.remove()
    }
    if (r.json.noCopy) {
      this.host.classList.add('rd-nocopy')
      for (const ev of ['copy', 'cut', 'contextmenu', 'dragstart']) this.host.addEventListener(ev, (e) => e.preventDefault())
      for (const b of this.host.querySelectorAll('button')) if (/^Print/.test(b.title || '')) b.remove()
    }
  }

  // ---- email the document, last edit, templates gallery, keyboard shortcuts --------------------------------------------------
  P.emailDialog = function () {
    const to = el('input')
    to.type = 'text'
    to.placeholder = 'ann@example.com, bob@example.com'
    to.dataset.f = 'to'
    const cc = el('input')
    cc.type = 'text'
    cc.dataset.f = 'cc'
    const subj = el('input')
    subj.type = 'text'
    subj.value = (document.querySelector('.pagetitle') || { textContent: '' }).textContent.trim()
    subj.dataset.f = 'subject'
    const msg = el('textarea')
    msg.rows = 4
    msg.dataset.f = 'message'
    const fmt = selectOf([['pdf', 'PDF'], ['docx', 'Word (.docx)'], ['odt', 'OpenDocument (.odt)'], ['rtf', 'Rich Text (.rtf)'], ['txt', 'Plain text (.txt)']], 'pdf')
    fmt.dataset.f = 'format'
    const note = el('p', 'muted small', '')
    const body = el('div', 'rd-fields')
    body.append(field('To', to), field('Cc', cc), field('Subject', subj), field('Message', msg), field('Send as', fmt), note)
    this.dialog('Email this document', body, async () => {
      this.setSaved('Sending')
      const r = await post(`/documents/${this.id}/email`, { to: to.value, cc: cc.value, subject: subj.value, message: msg.value, format: fmt.value })
      this.setSaved(r.status === 200 ? 'Sent' : r.json.error || 'Not sent')
    })
  }

  // who changed the document last, and when, in the status line
  P.lastEditStart = function () {
    const s = this
    const host = s.host.querySelector('.rd-status')
    if (!host) return
    const span = el('span', 'rd-lastedit muted small')
    host.insertBefore(span, host.firstChild)
    const ago = (t) => {
      const m = Math.round((Date.now() - new Date(t).getTime()) / 60000)
      if (m < 1) return 'just now'
      if (m < 60) return `${m} min ago`
      if (m < 1440) return `${Math.round(m / 60)} h ago`
      return new Date(t).toLocaleDateString()
    }
    const load = async () => {
      const r = await json(`/documents/${s.id}/last-edit`)
      if (r.status === 200 && r.json.by) span.textContent = `Last edit by ${r.json.by}, ${ago(r.json.at)}  `
    }
    load()
    let t = 0
    s.editor.on('update', () => {
      clearTimeout(t)
      t = setTimeout(load, 3000)
    })
    window.addEventListener('hearth:collab', () => setTimeout(load, 800))
  }

  const GALLERY = {
    'Blank document': '',
    'Meeting agenda': '# Meeting agenda\n\n**Date:** \n\n**Attendees:** \n\n## Topics\n\n1. \n2. \n3. \n\n## Decisions\n\n## Action items\n\n- [ ] \n',
    'Project proposal': '# Project proposal\n\n## Summary\n\n## Problem\n\n## Proposed work\n\n## Schedule and cost\n\n## Risks\n',
    'Report': '# Report title\n\n## Summary\n\n## Findings\n\n## Recommendations\n\n## Appendix\n',
    'Letter': 'Your name\nYour address\n\nDate\n\nRecipient\nAddress\n\nDear ,\n\n\n\nSincerely,\n\nYour name\n',
    'Resume': '# Your name\n\nEmail | Phone | City\n\n## Experience\n\n**Job title**, Company, Dates\n\n- \n\n## Education\n\n## Skills\n',
  }
  P.galleryDialog = async function () {
    const body = el('div', 'rd-gallery')
    const make = (title, preview, go) => {
      const c = el('button', 'rd-card ghost')
      c.type = 'button'
      c.dataset.tpl = title
      c.append(el('strong', '', title), el('pre', 'muted small', preview.slice(0, 160)))
      c.addEventListener('click', go)
      body.appendChild(c)
    }
    const create = async (title, md) => {
      const fd = new URLSearchParams({ kind: 'doc', title, body: md })
      const r = await fetch('/documents', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: fd, redirect: 'follow' })
      const m = /\/documents\/([0-9a-f-]{36})/.exec(r.url)
      if (m) window.location.href = '/write/' + m[1]
    }
    for (const [t, md] of Object.entries(GALLERY)) make(t, md || 'An empty page', () => create(t, md))
    const org = await json('/templates.json')
    for (const t of (org.json.templates || [])) make('Ours: ' + t.title, 'A template your organization keeps', async () => {
      const r = await fetch(`/templates/${t.id}/use`, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ kind: 'doc' }), redirect: 'follow' })
      const m = /\/(?:documents|write)\/([0-9a-f-]{36})/.exec(r.url)
      if (m) window.location.href = '/write/' + m[1]
    })
    this.dialog('Template gallery', body, () => {})
  }

  const SHORTCUTS = [
    ['Bold', 'Ctrl+B'], ['Italic', 'Ctrl+I'], ['Underline', 'Ctrl+U'], ['Strikethrough', 'Ctrl+Shift+X'], ['Superscript', 'Ctrl+.'], ['Subscript', 'Ctrl+,'],
    ['Undo', 'Ctrl+Z'], ['Redo', 'Ctrl+Y'], ['Link', 'Ctrl+K'], ['Find and replace', 'Ctrl+H'], ['Clear formatting', 'Ctrl+\\'],
    ['Align left', 'Ctrl+Shift+L'], ['Center', 'Ctrl+Shift+E'], ['Align right', 'Ctrl+Shift+R'], ['Justify', 'Ctrl+Shift+J'],
    ['Numbered list', 'Ctrl+Shift+7'], ['Bulleted list', 'Ctrl+Shift+8'], ['Checklist', 'Ctrl+Shift+9'], ['Increase indent', 'Ctrl+]'], ['Decrease indent', 'Ctrl+['],
    ['Page break', 'Ctrl+Enter'], ['Footnote', 'Ctrl+Alt+F'], ['Comment', 'Ctrl+Alt+M'], ['Compact controls', 'Ctrl+Shift+F'], ['Search the menus', 'Alt+/'], ['Voice typing', 'Ctrl+Shift+S'], ['Print', 'Ctrl+P'], ['This list', 'Ctrl+/'],
    ['Leave the editor', 'Ctrl+Shift+M, or Escape then Tab'],
    ['Save', 'Ctrl+S'], ['Open the documents list', 'Ctrl+O'], ['Find', 'Ctrl+F'], ['Find again, find previous', 'Ctrl+G, Ctrl+Shift+G'], ['Menu search', 'Alt+/, Alt+Z, Alt+Shift+Z'],
    ['Edit, suggest, view', 'Ctrl+Alt+Shift+Z, X, C'], ['Version history', 'Ctrl+Alt+Shift+H'], ['Spelling and grammar', 'Ctrl+Alt+X, F7'],
    ['Define', 'Ctrl+Shift+Y'], ['Word count', 'Ctrl+Shift+C'], ['Toggle a checkbox', 'Ctrl+Alt+Enter'], ['Menus', 'Alt+F, E, V, I, O (Format), T, H'], ['Strikethrough', 'Alt+Shift+5, Ctrl+Shift+X'], ['Input tools on or off', 'Ctrl+Shift+K'],
    ['Copy, paste text formatting', 'Ctrl+Alt+C, Ctrl+Alt+V'], ['Clear formatting', 'Ctrl+\\, Ctrl+Space'], ['Bigger, smaller text', 'Ctrl+Shift+., Ctrl+Shift+,'], ['Normal text, headings 1 to 6', 'Ctrl+Alt+0, Ctrl+Alt+1 to 6'],
    ['Move paragraph up, down', 'Ctrl+Shift+Up, Ctrl+Shift+Down'], ['Open link', 'Alt+Enter'], ['Picture alt text', 'Ctrl+Alt+Y'], ['Picture larger, smaller', 'Ctrl+Alt+K, Ctrl+Alt+J (B, W wide; I, Q tall)'],
    ['Rotate picture 15, 1 degrees', 'Alt+Left or Right, Alt+Shift+Left or Right'], ['Next, previous tab', 'Ctrl+Shift+Page Down, Ctrl+Shift+Page Up'], ['Comments', 'Ctrl+Alt+Shift+A'],
    ['Next, previous heading, picture, list, item, link, bookmark, comment, footnote, suggestion', 'Ctrl+Alt+N or P, then H, G, O, I, L, B, C, F, U (1 to 6 for a heading level)'],
    ['Select none', 'Ctrl+Alt+U then A'], ['Outline', 'Ctrl+Alt+A then H'], ['Header, footer', 'Ctrl+Alt+O then H, F'], ['Read selection, from cursor, location, formatting', 'Ctrl+Alt+A then X, R, L, F'],
    ['Table: next, previous table', 'Ctrl+Alt+Shift+N or P, then T'], ['Table: start, end, column, row moves', 'Ctrl+Alt+Shift+T then S, D, I, K, B, V, J, L, M, G, E'],
    ['Select list item, level', 'Ctrl+Alt+Shift+E then I, O'],
  ]
  P.shortcutsDialog = function () {
    const t = el('table', 'rd-keys')
    for (const [a, k] of SHORTCUTS) {
      const tr = el('tr')
      tr.append(el('td', '', a), el('td', '', k))
      t.appendChild(tr)
    }
    const body = el('div')
    body.appendChild(t)
    this.dialog('Keyboard shortcuts', body, () => {})
  }

  P.extrasStart = function () {
    this.lastEditStart()
    if (this.canEdit) this.dictStart()
    this.esignStart()
    this.host.addEventListener('keydown', (ev) => {
      if ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && !ev.altKey && ev.key === '/') {
        ev.preventDefault()
        this.shortcutsDialog()
      }
    })
    this.applyViewerLimits()
    this.loadBlocks()
    this.atMenuStart()
    this.tabsStart()
    this.linkCard()
    this.drawStyles()
    this.host.addEventListener('keydown', (ev) => {
      if (this.canEdit && this.mode !== 'view' && (ev.ctrlKey || ev.metaKey) && !ev.shiftKey && !ev.altKey && (ev.key === 'k' || ev.key === 'K')) {
        ev.preventDefault()
        this.linkDialog()
      }
    })
    this.editor.on('transaction', () => this.drawStyles())
    // a new, empty document takes the person's default styles the first time it is opened for editing
    const doc = this.editor.state.doc
    if (this.canEdit && !doc.attrs.styles && doc.childCount === 1 && doc.firstChild.content.size === 0) {
      this.useDefaultStyles()
      if (!doc.attrs.page) this.useDefaultPage()
    }
  }
}

// The controls for the features in extras.js: the link card and link dialog, bookmarks, the tab strip, list styles, document styles and the
// autocorrect preferences. installExtras(Session) puts them on the editor session, which owns the editor, the dialog helper and the page setup.
import { suggestKey } from './suggest.js'
import { WRAPS, cropOf } from './extras2.js'
import { headings } from './features.js'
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
    const body = el('div', 'rd-fields')
    body.append(field('Apply to', scope), field('Change the border', setB), field('Border width (px)', bw), field('Border style', bs), field('Border color', bc), field('Change the shading', setS), field('Shading color', sh), field('Remove the shading', noS))
    this.dialog('Table properties', body, () => {
      const patch = {}
      if (setB.checked) patch.border = { width: +bw.value || 0, style: bs.value, color: bc.value }
      if (noS.checked) patch.shade = null
      else if (setS.checked) patch.shade = sh.value
      if (Object.keys(patch).length) this.editor.chain().focus().setCellStyle(patch, scope.value === 'table').run()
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
    const rep = el('button', 'ghost small', 'Replace the picture')
    rep.type = 'button'
    rep.dataset.f = 'replace'
    rep.addEventListener('click', () => this.pickImage(true))
    const body = el('div', 'rd-fields')
    body.append(field('Width (% of the line)', width), field('Rotate (degrees)', rot), field('Text wrapping', wrap), field('Crop top (%)', ct), field('Crop right (%)', cr), field('Crop bottom (%)', cb), field('Crop left (%)', cl), field('Border width (px)', bw), field('Border color', bc), field('Alt text', alt), rep)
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

  P.extrasStart = function () {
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
    if (this.canEdit && !doc.attrs.styles && doc.childCount === 1 && doc.firstChild.content.size === 0) this.useDefaultStyles()
  }
}

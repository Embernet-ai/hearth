// Documents features that sit on top of the page and text model: list styles, bookmarks, document tabs, document styles and autocorrect.
// Everything here is part of the rich document (a node, an attribute or a decoration), so collaboration, history and export carry it like any other edit.
import { Extension, Node } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'

const uid = () => Math.random().toString(36).slice(2, 8)
export { uid }

// ---- A10: list styles and start-at -------------------------------------------------------------------------------------------
export const BULLETS = [
  ['disc', 'Disc', 'disc'],
  ['circle', 'Circle', 'circle'],
  ['square', 'Square', 'square'],
  ['dash', 'Dash', '"\u2013  "'],
  ['arrow', 'Arrow', '"\u2192  "'],
  ['check', 'Check mark', '"\u2713  "'],
]
export const NUMBERS = [
  ['decimal', '1. 2. 3.', 'decimal'],
  ['zero', '01. 02. 03.', 'decimal-leading-zero'],
  ['lower-alpha', 'a. b. c.', 'lower-alpha'],
  ['upper-alpha', 'A. B. C.', 'upper-alpha'],
  ['lower-roman', 'i. ii. iii.', 'lower-roman'],
  ['upper-roman', 'I. II. III.', 'upper-roman'],
]
const CSS = Object.fromEntries([...BULLETS, ...NUMBERS].map(([k, , v]) => [k, v]))
const ORDERED = new Set(NUMBERS.map((n) => n[0]))

export const ListStyle = Extension.create({
  name: 'listStyle',
  addGlobalAttributes() {
    return [
      {
        types: ['bulletList', 'orderedList'],
        attributes: {
          listStyle: {
            default: null,
            parseHTML: (el) => el.getAttribute('data-liststyle'),
            renderHTML: (a) => (a.listStyle && CSS[a.listStyle] ? { 'data-liststyle': a.listStyle, style: `list-style-type:${CSS[a.listStyle]}` } : {}),
          },
        },
      },
    ]
  },
  addCommands() {
    const listAt = (state) => {
      const { $from } = state.selection
      for (let d = $from.depth; d > 0; d--) {
        const n = $from.node(d)
        if (n.type.name === 'bulletList' || n.type.name === 'orderedList') return { node: n, pos: $from.before(d) }
      }
      return null
    }
    return {
      // Choose a style for the list the caret is in (the list must already be the right kind: a numbered style on a bulleted list is turned over first by the caller).
      setListStyle: (style) => ({ state, tr, dispatch }) => {
        const l = listAt(state)
        if (!l) return false
        if (dispatch) tr.setNodeMarkup(l.pos, undefined, { ...l.node.attrs, listStyle: style === 'disc' || style === 'decimal' ? null : style })
        return true
      },
      // Number the list from n ("restart numbering" is n = 1).
      setListStart: (n) => ({ state, tr, dispatch }) => {
        const l = listAt(state)
        if (!l || l.node.type.name !== 'orderedList') return false
        const start = Math.max(0, Math.min(9999, Math.round(+n) || 1))
        if (dispatch) tr.setNodeMarkup(l.pos, undefined, { ...l.node.attrs, start })
        return true
      },
    }
  },
})

// ---- B4: bookmarks -----------------------------------------------------------------------------------------------------------
// A bookmark is a small flag in the text. A link to it is a link whose address is "#bookmark=<id>"; a link to a heading is "#heading=<words>".
export const Bookmark = Node.create({
  name: 'bookmark',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    return {
      id: { default: null, parseHTML: (el) => el.getAttribute('data-bookmark'), renderHTML: (a) => ({ 'data-bookmark': a.id }) },
      name: { default: '', parseHTML: (el) => el.getAttribute('title') || '', renderHTML: (a) => ({ title: 'Bookmark: ' + a.name }) },
    }
  },
  parseHTML: () => [{ tag: 'span[data-bookmark]' }],
  renderHTML: ({ HTMLAttributes }) => ['span', { ...HTMLAttributes, class: 'rd-bookmark', contenteditable: 'false' }],
  renderMarkdown: () => '',
  addCommands() {
    return { insertBookmark: (name) => ({ commands }) => commands.insertContent({ type: this.name, attrs: { id: uid(), name: String(name || 'Bookmark').slice(0, 80) } }) }
  },
})

export function bookmarks(doc) {
  const out = []
  doc.descendants((n, pos) => {
    if (n.type.name === 'bookmark') out.push({ id: n.attrs.id, name: n.attrs.name, pos })
    return !n.isLeaf
  })
  return out
}

export const slug = (t) => String(t).toLowerCase().replace(/\s+/g, ' ').trim().slice(0, 80)

// where an internal address ("#bookmark=..", "#heading=..") points, as a position in the document, or -1
export function targetPos(doc, href) {
  const m = /^#(bookmark|heading)=(.*)$/.exec(href || '')
  if (!m) return -1
  const key = decodeURIComponent(m[2])
  let found = -1
  doc.descendants((n, pos) => {
    if (found >= 0) return false
    if (m[1] === 'bookmark' && n.type.name === 'bookmark' && n.attrs.id === key) found = pos
    if (m[1] === 'heading' && n.type.name === 'heading' && slug(n.textContent) === key) found = pos
    return !n.isLeaf
  })
  return found
}

// ---- B3: document tabs -------------------------------------------------------------------------------------------------------
// A tab starts at a marker block and runs to the next marker; what comes before the first marker is the first tab. Only the active tab's blocks are shown
// (the others are hidden by a decoration), so the document is still one run of blocks for editing together, history, search and export.
export const MAIN_TAB = 'main'
export const DocTab = Node.create({
  name: 'docTab',
  group: 'block',
  atom: true,
  selectable: false,
  addAttributes() {
    return {
      id: { default: null, parseHTML: (el) => el.getAttribute('data-tab'), renderHTML: (a) => ({ 'data-tab': a.id }) },
      title: { default: 'Untitled tab', parseHTML: (el) => el.getAttribute('data-title') || '', renderHTML: (a) => ({ 'data-title': a.title }) },
      parent: { default: '', parseHTML: (el) => el.getAttribute('data-parent') || '', renderHTML: (a) => (a.parent ? { 'data-parent': a.parent } : {}) },
    }
  },
  parseHTML: () => [{ tag: 'div[data-tab]' }],
  renderHTML: ({ HTMLAttributes }) => ['div', { ...HTMLAttributes, class: 'rd-tabmark', contenteditable: 'false' }],
  // a Markdown copy keeps each tab's name as a heading
  renderMarkdown: (n) => '# ' + (n.attrs.title || 'Untitled tab') + '\n\n',
})

export const tabsKey = new PluginKey('hearthTabs')

// the tabs of a document, in order: { id, title, parent, pos, from, to } where from..to is the range of blocks the tab owns
export function tabsOf(doc) {
  const list = [{ id: MAIN_TAB, title: '', parent: '', pos: -1, from: 0, to: doc.content.size }]
  let at = 0
  doc.forEach((n, off) => {
    if (n.type.name === 'docTab') {
      list[list.length - 1].to = off
      list.push({ id: n.attrs.id, title: n.attrs.title, parent: n.attrs.parent || '', pos: off, from: off, to: doc.content.size })
    }
    at = off
  })
  void at
  return list
}

function mentionsTab(tr) {
  for (const st of tr.steps) {
    const sl = st.slice
    if (!sl) continue
    let hit = false
    sl.content.descendants((n) => {
      if (n.type.name === 'docTab') hit = true
      return !hit
    })
    if (hit) return true
  }
  return false
}

export const Tabs = Extension.create({
  name: 'hearthTabs',
  addProseMirrorPlugins() {
    const build = (doc, active) => {
      const tabs = tabsOf(doc)
      if (tabs.length < 2) return { active: MAIN_TAB, has: false, deco: DecorationSet.empty }
      const cur = tabs.find((t) => t.id === active) || tabs[0]
      const ds = []
      doc.forEach((n, off) => {
        const hide = n.type.name === 'docTab' || off < cur.from || off >= cur.to
        // the marker of the shown tab stays out of sight too: the tab strip names it
        if (hide) ds.push(Decoration.node(off, off + n.nodeSize, { class: 'rd-tab-hidden', style: 'display:none' }))
      })
      return { active: cur.id, has: true, deco: DecorationSet.create(doc, ds) }
    }
    return [
      new Plugin({
        key: tabsKey,
        state: {
          init: (_c, st) => build(st.doc, MAIN_TAB),
          apply(tr, old, _o, ns) {
            const m = tr.getMeta(tabsKey)
            if (m && m.active) return build(ns.doc, m.active)
            if (!tr.docChanged) return old
            // a document with no tabs pays nothing per keystroke unless the edit brings a marker in
            if (!old.has && !mentionsTab(tr)) return old
            return build(ns.doc, old.active)
          },
        },
        props: { decorations: (st) => tabsKey.getState(st).deco },
      }),
    ]
  },
})

// ---- A12: document styles ----------------------------------------------------------------------------------------------------
export const STYLE_KEYS = ['p', 'title', 'subtitle', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6']
export const STYLE_NAMES = { p: 'Normal text', title: 'Title', subtitle: 'Subtitle', h1: 'Heading 1', h2: 'Heading 2', h3: 'Heading 3', h4: 'Heading 4', h5: 'Heading 5', h6: 'Heading 6' }
const SEL = { p: 'p:not([data-pstyle])', title: 'p[data-pstyle="title"]', subtitle: 'p[data-pstyle="subtitle"]', h1: 'h1', h2: 'h2', h3: 'h3', h4: 'h4', h5: 'h5', h6: 'h6' }
const FONT_OK = /^[\w .'-]{1,60}$/

// The styles a document carries as CSS for its page. Every value is checked so a hand-made document cannot put anything else into the sheet.
export function stylesCss(styles, scope) {
  if (!styles || typeof styles !== 'object') return ''
  let out = ''
  for (const k of STYLE_KEYS) {
    const s = styles[k]
    if (!s || typeof s !== 'object') continue
    const d = []
    if (typeof s.fontFamily === 'string' && FONT_OK.test(s.fontFamily)) d.push(`font-family:"${s.fontFamily}"`)
    if (typeof s.fontSize === 'string' && /^\d{1,3}(\.\d)?pt$/.test(s.fontSize)) d.push(`font-size:${s.fontSize}`)
    if (typeof s.color === 'string' && /^#[0-9a-f]{3,8}$/i.test(s.color)) d.push(`color:${s.color}`)
    if (typeof s.bold === 'boolean') d.push(`font-weight:${s.bold ? 700 : 400}`)
    if (typeof s.italic === 'boolean') d.push(`font-style:${s.italic ? 'italic' : 'normal'}`)
    if (typeof s.underline === 'boolean') d.push(`text-decoration:${s.underline ? 'underline' : 'none'}`)
    if (['left', 'center', 'right', 'justify'].includes(s.align)) d.push(`text-align:${s.align}`)
    if (typeof s.lineHeight === 'number' && s.lineHeight > 0 && s.lineHeight < 6) d.push(`line-height:${s.lineHeight}`)
    if (typeof s.spaceBefore === 'number' && s.spaceBefore >= 0 && s.spaceBefore < 200) d.push(`margin-top:${s.spaceBefore}pt`)
    if (typeof s.spaceAfter === 'number' && s.spaceAfter >= 0 && s.spaceAfter < 200) d.push(`margin-bottom:${s.spaceAfter}pt`)
    if (d.length) out += `${scope} .rd-doc ${SEL[k]}{${d.join(';')}}\n`
  }
  return out
}

// ---- A14: autocorrect --------------------------------------------------------------------------------------------------------
export const AUTO_DEFAULT = {
  quotes: true,
  capitalize: true,
  substitute: true,
  list: '(c)=\u00a9\n(r)=\u00ae\n(tm)=\u2122\n...=\u2026\n-->=\u2192\n<--=\u2190\n--=\u2014\n1/2=\u00bd\n1/4=\u00bc\n3/4=\u00be\n+/-=\u00b1\n!=\u2260',
}

export function autoPrefs() {
  try {
    const raw = JSON.parse(window.localStorage.getItem('hearth.docs.autocorrect') || 'null')
    if (raw && typeof raw === 'object') return { ...AUTO_DEFAULT, ...raw }
  } catch (_) {
    /* the defaults */
  }
  return { ...AUTO_DEFAULT }
}

function parseList(text) {
  const m = new Map()
  for (const line of String(text || '').split('\n')) {
    const i = line.indexOf('=')
    if (i > 0 && i < line.length - 1) m.set(line.slice(0, i), line.slice(i + 1))
  }
  return m
}

// the typed text a substitution may fire on: the word before the caret when a space or punctuation is typed
export function substitution(before, list) {
  const word = before.slice(before.search(/\S*$/))
  if (!word) return null
  let best = null
  for (const [k, v] of list) {
    const symbol = !/^[a-z0-9]/i.test(k)
    // a symbol entry ("...", "(c)") fires at the end of what was typed; a word entry ("teh") must be the whole word, in any case, and keeps a capital
    const hit = symbol ? word.endsWith(k) : word.toLowerCase() === k.toLowerCase()
    if (!hit || (best && best.k.length >= k.length)) continue
    const cap = !symbol && /^[A-Z]/.test(word) ? v.charAt(0).toUpperCase() + v.slice(1) : v
    best = { k, from: before.length - (symbol ? k.length : word.length), to: before.length, text: cap }
  }
  return best
}

export const AutoCorrect = Extension.create({
  name: 'hearthAutoCorrect',
  addProseMirrorPlugins() {
    let cached = null
    let cachedRaw = ''
    const prefs = () => {
      let raw = ''
      try {
        raw = window.localStorage.getItem('hearth.docs.autocorrect') || ''
      } catch (_) {
        /* none */
      }
      if (!cached || raw !== cachedRaw) {
        cachedRaw = raw
        const p = autoPrefs()
        cached = { ...p, map: parseList(p.list) }
      }
      return cached
    }
    return [
      new Plugin({
        key: new PluginKey('hearthAutoCorrect'),
        props: {
          // This runs for every typed character, so it does nothing at all unless the character is one of the few it reads.
          handleTextInput(view, from, to, text) {
            if (text.length !== 1 || !view.editable) return false
            const c = text
            const trigger = c === '"' || c === "'" || c === ' ' || c === '.' || c === ',' || c === ')' || c === '-' || c === '/'
            if (!trigger) return false
            const { state } = view
            const $from = state.doc.resolve(from)
            if (!$from.parent.isTextblock || $from.parent.type.spec.code) return false
            if ($from.marks().some((m) => m.type.name === 'code')) return false
            const p = prefs()
            const start = Math.max($from.start(), from - 40)
            const before = state.doc.textBetween(start, from, '\u0000', '\u0000')
            if ((c === '"' || c === "'") && p.quotes) {
              const prev = before.slice(-1)
              const open = prev === '' || /[\s([{\u2014\u2013\u201c\u2018]/.test(prev)
              const ch = c === '"' ? (open ? '\u201c' : '\u201d') : open ? '\u2018' : '\u2019'
              view.dispatch(state.tr.insertText(ch, from, to))
              return true
            }
            // A space ends a word: the word is looked up in the list and, when it opens a paragraph or a sentence, gets its capital. Nothing is changed while a word is
            // still being typed, so what a person (or a second person at the same spot) types is what lands, and the capital arrives with the space, as in Docs.
            if (c === ' ' && (p.substitute || p.capitalize)) {
              const ws = before.search(/\S*$/)
              const word = before.slice(ws)
              if (!word) return false
              const hit = p.substitute ? substitution(before, p.map) : null
              let from = ws
              let text = word
              if (hit) {
                from = hit.from
                text = hit.text
              }
              if (p.capitalize && from === ws && /^[a-z]/.test(text)) {
                const pre = before.slice(0, ws)
                const startOfPara = pre.length === 0 && start === $from.start()
                const afterStop = /[.!?]\s+$/.test(pre) && !/\b(e\.g|i\.e|etc|vs|mr|mrs|dr)\.\s+$/i.test(pre)
                if (startOfPara || afterStop) text = text.charAt(0).toUpperCase() + text.slice(1)
              }
              if (text === word && !hit) return false
              view.dispatch(state.tr.insertText(text + ' ', start + from, to))
              return true
            }
            if (p.substitute && c !== ' ') {
              // a ")" or "." fires at once when no longer entry still starts the same way
              const word = before + c
              const hit = c === ')' || c === '.' ? substitution(word, p.map) : null
              if (hit && ![...p.map.keys()].some((k) => k.length > word.length - hit.from && k.startsWith(word.slice(hit.from)))) {
                view.dispatch(state.tr.insertText(hit.text, start + hit.from, to))
                return true
              }
            }
            return false
          },
        },
      }),
    ]
  },
})

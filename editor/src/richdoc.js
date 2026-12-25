// The Documents editor: a ProseMirror document written as JSON, edited by several people at once. The page holds
// <div data-richdoc="<document id>" data-edit="1|0">; this draws the toolbar, the page and the status line into it.
//
// Editing together is the prosemirror-collab model against internal/collab Rich: steps go up with the revision they were written
// against, a 409 "behind" means fetch what was missed, rebase, send again. The server's revision counts edits; prosemirror-collab
// counts steps, so the two are kept apart (rev here, collab version inside the plugin).
import { Editor } from '@tiptap/core'
import { Step } from '@tiptap/pm/transform'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { Extension } from '@tiptap/core'
import { collab, sendableSteps, receiveTransaction } from 'prosemirror-collab'
import * as store from './offline.js'
import { markdownToRich, richToMarkdown } from './convert.js'
import { richExtensions } from './rich-ext.js'
import { SuggestPlugin, suggestKey, suggestions, resolve as resolveSuggestions } from './suggest.js'
import { headings, findState, findSet, findStep, replaceOne, replaceAll } from './features.js'
import { pageOf, PAPER, PAGE_DEFAULT } from './layout-nodes.js'

import { TYPES as PARA_TYPES, snap, cleanTabs, stopsOf, LEADERS } from './indent.js'
import { Marks, marksKey } from './marks.js'
import { installExtras } from './extras-ui.js'
import { installParaFormat } from './parafmt.js'
import { installPageNumbers } from './pagenum.js'
import { installCover } from './cover.js'
import { installFonts, myFonts, WEIGHTS } from './fonts.js'
import { installToc } from './tocopts.js'
import { installPictures } from './pictures.js'
import { installCommentX } from './commentx.js'
import { installEditors } from './editors.js'
import { installPictureSearch } from './picsearch.js'
import { installPanels } from './panels.js'
import { installEsign } from './esign.js'
import { installAssist, composePlugin, composeOn } from './assist.js'
import { installTools3 } from './tools3.js'
import { installChords } from './chords.js'
import { cleanPastedHTML } from './paste.js'
import { LayoutPlugin, layoutState, geometry, redraw, GAP, rectOf, zoomOf } from './pages.js'

// the zoom menu's levels; a wheel notch moves one step
const ZOOM_STEPS = [0.25, 0.5, 0.75, 0.9, 1, 1.25, 1.5, 2, 3, 4]

const carets = new PluginKey('hearthCarets')
const Carets = Extension.create({
  name: 'hearthCarets',
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: carets,
        state: {
          init: () => DecorationSet.empty,
          apply(tr, set) {
            const list = tr.getMeta(carets)
            if (list) {
              const size = tr.doc.content.size
              const ds = []
              for (const p of list) {
                const a = Math.max(0, Math.min(p.from, size)), b = Math.max(0, Math.min(p.to, size))
                if (a !== b) ds.push(Decoration.inline(Math.min(a, b), Math.max(a, b), { class: 'rd-sel', style: `background:${p.color}33` }))
                const w = document.createElement('span')
                w.className = 'rd-caret'
                w.style.borderColor = p.color
                const f = document.createElement('span')
                f.className = 'rd-caret-flag'
                f.style.background = p.color
                f.style.color = flagText(p.color)
                f.textContent = p.name
                w.appendChild(f)
                ds.push(Decoration.widget(b, w, { side: 1, key: 'c' + p.id }))
              }
              return DecorationSet.create(tr.doc, ds)
            }
            return set.map(tr.mapping, tr.doc)
          },
        },
        props: { decorations: (state) => carets.getState(state) },
      }),
    ]
  },
})

// the name flag takes the text colour that reads on the person's colour (white or black, whichever has the better contrast)
function flagText(c) {
  const m = /^#?([0-9a-f]{6})$/i.exec(String(c || ''))
  if (!m) return '#fff'
  const v = [0, 2, 4].map((i) => parseInt(m[1].slice(i, i + 2), 16) / 255).map((x) => (x <= 0.03928 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4)))
  const L = 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]
  return 1.05 / (L + 0.05) >= (L + 0.05) / 0.05 ? '#fff' : '#000'
}

const SIZES = [8, 9, 10, 11, 12, 14, 18, 24, 30, 36, 48, 60, 72, 96]

// The JSON of a document, written once per block. A save sends the whole document, and on a long one turning every block back into JSON and text
// was a few milliseconds of every few keystrokes; a block that has not changed is the same object it was, so its text is kept and reused.
const blockJSON = new WeakMap()
function docJSONString(doc) {
  const parts = []
  doc.forEach((c) => {
    let t = blockJSON.get(c)
    if (t === undefined) {
      t = JSON.stringify(c.toJSON())
      blockJSON.set(c, t)
    }
    parts.push(t)
  })
  let head = '{"type":"doc"'
  for (const _ in doc.attrs) {
    head += ',"attrs":' + JSON.stringify(doc.attrs)
    break
  }
  return head + (parts.length ? ',"content":[' + parts.join(',') + ']' : '') + '}'
}

// after a long document opens, its blocks are turned into text a few at a time while nobody is typing, so the first save does not have to do all of them at once
export function warmJSON(doc, alive) {
  const kids = []
  doc.forEach((c) => kids.push(c))
  let i = 0
  const step = () => {
    if (!alive()) return
    const t0 = performance.now()
    while (i < kids.length && performance.now() - t0 < 6) {
      if (!blockJSON.has(kids[i])) blockJSON.set(kids[i], JSON.stringify(kids[i].toJSON()))
      i++
    }
    if (i < kids.length) setTimeout(step, 20)
  }
  setTimeout(step, 200)
}

function json(url, body, raw) {
  const opt = { credentials: 'same-origin', headers: { Accept: 'application/json' } }
  if (body !== undefined) {
    opt.method = 'POST'
    opt.headers['Content-Type'] = 'application/json'
    opt.body = raw ? body : JSON.stringify(body)
  }
  return fetch(url, opt).then((r) => {
    // The sign-in has ended: the server answers 401, or an older server redirects and fetch follows it to the sign-in page. A page of HTML read as an
    // answer left the heartbeat asking every 4 seconds with nobody told, and an edit sent into it was lost. Say so once, and let the caller stop.
    if (r.status === 401 || r.redirected) {
      signInAgain()
      return { status: 401, json: { error: 'your sign-in has ended; sign in again' } }
    }
    return r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j }))
  })
}

// One line across the top with a way back in that returns to this page, however many calls find the sign-in over.
function signInAgain() {
  if (document.getElementById('hearth-signin-again')) return
  const bar = document.createElement('div')
  bar.id = 'hearth-signin-again'
  bar.setAttribute('role', 'alert')
  bar.style.cssText = 'position:fixed;top:0;left:0;right:0;z-index:2147483000;padding:.6rem 1rem;background:#1f2933;color:#fff;text-align:center;font:14px system-ui,sans-serif'
  bar.append('Your sign-in ended, so editing has paused. ')
  const a = document.createElement('a')
  a.href = '/login?next=' + encodeURIComponent(location.pathname + location.search)
  a.textContent = 'Sign in again to keep editing'
  a.style.cssText = 'color:#fff;font-weight:600;text-decoration:underline'
  bar.append(a)
  document.body.insertBefore(bar, document.body.firstChild)
}

export class Session {
  constructor(host, id, canEdit) {
    this.host = host
    this.id = id
    this.canEdit = canEdit
    this.rev = 0
    this.client = 'c' + Math.random().toString(36).slice(2, 10)
    this.sending = false
    this.again = false
    this.dead = false
    this.me = ''
    this.peers = []
    this.names = {}
    this.mode = 'edit'
  }

  myName() {
    return this.names[this.me] || 'Someone'
  }

  async start() {
    let r
    try {
      r = await json(`/collab/${this.id}/open`)
    } catch (e) {
      r = { status: 0, json: {} }
    }
    const cached = await store.load(this.id)
    const down = r.status !== 200 && (r.status === 0 || r.status >= 500) && cached
    let doc
    if (r.status === 200 && r.json.format === 'rich' && !(cached && cached.steps && cached.steps.length && this.canEdit)) {
      this.rev = r.json.rev
      doc = JSON.parse(r.json.body)
      this.fresh = { rev: r.json.rev, body: r.json.body, title: r.json.title }
    } else if (cached && (down || (r.status === 200 && r.json.format === 'rich'))) {
      // no connection, or edits made with none that have not gone up yet: open what this device kept, put the edits back, and catch up with the server
      this.rev = cached.rev
      doc = JSON.parse(cached.body)
      this.pending = cached.steps || []
      this.pinned = !!cached.pinned
      if (down) r = { status: 200, json: { title: cached.title } }
      this.fromDevice = !!down
    } else if (r.status !== 200) {
      if (r.status === 0 || r.status === 503) throw new Error('you are offline and this document was not kept on this device')
      throw new Error(r.json.error || 'cannot open')
    } else {
      // The first time an older document is opened it becomes a rich one, and what it said stays in its history.
      const conv = markdownToRich(r.json.body || '')
      if (this.canEdit) {
        const c = await json(`/collab/${this.id}/convert`, { body: conv, version: r.json.version })
        // somebody opened it first: open it again, now it is rich
        if (c.status === 409 && !this.retried) {
          this.retried = true
          return this.start()
        }
        if (c.status !== 200) throw new Error(c.json.error || 'cannot convert')
        this.rev = c.json.rev
      } else {
        this.rev = r.json.rev
      }
      doc = conv
    }
    this.title = r.json.title
    this.build(doc)
    this.base = this.editor.state.doc
    this.baseRev = this.rev
    if (this.fresh) this.deviceCopy(this.fresh)
    window.addEventListener('online', (this.onOnline = () => this.backOnline()))
    window.addEventListener('offline', (this.onOffline = () => this.goneOffline()))
    window.addEventListener('pagehide', (this.onHide = () => this.persist()))
    document.addEventListener('visibilitychange', (this.onVis = () => document.visibilityState === 'hidden' && (this.persist(), this.flush())))
    // a tab closed while an edit has not reached the server asks the person to stay; the edit is also kept on this device first
    window.addEventListener('beforeunload', (this.onClose = (ev) => {
      if (this.dead || !this.canEdit || !this.editor || !sendableSteps(this.editor.state)) return
      this.persist()
      ev.preventDefault()
      ev.returnValue = ''
    }))
    window.addEventListener('hearth:collab', (this.onLive = (ev) => this.live(ev.detail || {})))
    this.beat = setInterval(() => this.ping(), 4000)
    this.ping()
    window.addEventListener('beforeprint', (this.onBefore = () => this.beforePrint()))
    window.addEventListener('afterprint', (this.onAfter = () => this.afterPrint()))
  }

  build(doc) {
    const s = this
    const el = document.createElement('div')
    el.className = 'rd-page'
    s.host.querySelector('.rd-zin').appendChild(el)
    s.pageEl = el
    const editor = new Editor({
      element: el,
      editable: s.canEdit,
      extensions: [
        ...richExtensions(),
        Carets,
        Marks,
        Extension.create({ name: 'hearthSuggest', addProseMirrorPlugins: () => [SuggestPlugin(() => ({ by: s.me, name: s.myName() }), () => s.mode)] }),
        Extension.create({
          name: 'hearthLayout',
          addProseMirrorPlugins: () => [
            LayoutPlugin({
              canEdit: () => s.canEdit && s.mode !== 'view',
              setBar: (kind, which, v) => s.setPage({ [kind]: { [which]: v } }),
              setFootnote: (pos, v) => s.setFootnote(pos, v),
              setSectionBar: (pos, kind, v) => s.setSectionAttrs(pos, { [kind]: v }),
              onLayout: () => {
                s.status()
                s.applyPage()
                s.drawLines()
                s.drawVRuler()
                s.drawWatermark()
              },
            }),
          ],
        }),
        Extension.create({ name: 'hearthCompose', priority: 1000, addProseMirrorPlugins: () => [composePlugin(s)] }),
        Extension.create({
          name: 'hearthCollab',
          addProseMirrorPlugins: () => [collab({ version: 0, clientID: s.client })],
        }),
      ],
      content: doc,
      editorProps: {
        transformPastedHTML: (h) => cleanPastedHTML(h),
        handlePaste: (_v, ev) => {
          const fs = [...(ev.clipboardData ? ev.clipboardData.files : [])].filter((f) => f.type.startsWith('image/'))
          if (!fs.length || !s.canEdit) return false
          s.addImages(fs)
          return true
        },
        handleDrop: (_v, ev) => {
          const fs = [...(ev.dataTransfer ? ev.dataTransfer.files : [])].filter((f) => f.type.startsWith('image/'))
          if (!fs.length || !s.canEdit) return false
          ev.preventDefault()
          s.addImages(fs)
          return true
        },
        attributes: { class: 'rd-doc', spellcheck: 'true', 'aria-label': 'Document', role: 'textbox', 'aria-multiline': 'true' },
      },
      onTransaction: () => {
        s.applyPage()
        s.drawMarkers()
        s.status()
        s.toolbarState()
        s.schedule()
        s.suggestSoon()
      },
      onSelectionUpdate: () => {
        s.caretMoved()
        s.drawMarkers()
      },
    })
    s.editor = editor
    editor.on('selectionUpdate', () => s.toolbarState())
  }

  schedule() {
    if (this.dead || !this.editor) return
    // a save goes up 120 ms after the last key, and at the latest two and a half seconds after the first one nobody has sent yet: a person typing is not
    // interrupted every few keys by the whole document being turned into text and posted
    const now = performance.now()
    if (!this.dirtySince) this.dirtySince = now
    clearTimeout(this.timer)
    this.timer = setTimeout(() => {
      this.timer = null
      this.dirtySince = 0
      this.flush()
    }, now - this.dirtySince > 2500 ? 0 : 120)
  }

  async flush() {
    const s = this
    if (s.dead || s.sending || !s.canEdit) return
    const sendable = sendableSteps(s.editor.state)
    if (!sendable) return
    s.sending = true
    s.setSaved('Saving')
    let r
    try {
      r = await json(
        `/collab/${s.id}/ops`,
        `{"base":${JSON.stringify(s.rev)},"op":{"client":${JSON.stringify(s.client)},"steps":${JSON.stringify(sendable.steps.map((x) => x.toJSON()))},"doc":${docJSONString(s.editor.state.doc)}}}`,
        true,
      )
    } catch (e) {
      s.sending = false
      s.keepOffline()
      setTimeout(() => s.flush(), 1500)
      return
    }
    s.sending = false
    if (r.status === 409 && r.json.behind) {
      await s.pull()
      return s.flush()
    }
    if (r.status === 429 || r.status >= 500) {
      // told to slow down, or the server is busy: keep what is typed and try again in a moment
      s.keepOffline()
      setTimeout(() => s.flush(), 1500)
      return
    }
    if (r.status === 401) {
      s.keepOffline() // what was typed stays on this device until signing in again
      s.setSaved('Sign in again to save')
      return
    }
    if (r.status !== 200) {
      s.setSaved(r.json.error || 'Not saved')
      return
    }
    const op = r.json.op
    const steps = op.steps.map((j) => Step.fromJSON(s.editor.schema, j))
    s.editor.view.dispatch(receiveTransaction(s.editor.state, steps, steps.map(() => s.client)))
    s.rev = r.json.rev
    s.advance(steps, s.rev)
    s.setSaved(sendableSteps(s.editor.state) ? 'Saving' : 'Saved')
    s.deviceCopySoon()
    // what was typed while that edit was on its way goes up as one edit after a short wait, not one request per key
    if (sendableSteps(s.editor.state)) s.schedule()
    else if (s.again) {
      s.again = false
      s.pull()
    }
  }

  async pull() {
    const s = this
    if (s.pulling || s.dead) {
      s.again = true
      return
    }
    s.pulling = true
    try {
      let r
      try {
        r = await json(`/collab/${s.id}/ops?since=${s.rev}`)
      } catch (_) {
        return
      }
      if (r.status !== 200) return
      s.me = r.json.me || s.me
      for (const o of r.json.ops || []) {
        if (o.rev !== s.rev + 1) continue
        const steps = (o.op.steps || []).map((j) => Step.fromJSON(s.editor.schema, j))
        s.editor.view.dispatch(receiveTransaction(s.editor.state, steps, steps.map(() => o.op.client)))
        s.rev = o.rev
        s.advance(steps, s.rev)
      }
      if ((r.json.ops || []).length) s.deviceCopySoon()
    } finally {
      s.pulling = false
    }
    if (s.again) {
      s.again = false
      s.pull()
    }
  }

  // ---- no signal: what is kept on this device (offline.js) ----
  // base is the document as the server has it at baseRev (the server's steps applied to it as they arrive), so what is kept on the device is always
  // that document plus the edits on top of it that have not gone up.
  advance(steps, rev) {
    if (!this.base) return
    try {
      let d = this.base
      for (const st of steps) {
        const a = st.apply(d)
        if (a.failed) throw new Error('step failed')
        d = a.doc
      }
      this.base = d
      this.baseRev = rev
    } catch (_) {
      this.base = null
    }
  }

  deviceCopy(fresh) {
    if (this.dead || !this.base) return
    const body = fresh && fresh.rev === this.baseRev ? fresh.body : docJSONString(this.base)
    const sendable = this.editor ? sendableSteps(this.editor.state) : null
    store.save(this.id, { rev: this.baseRev, body, title: this.title, steps: sendable ? sendable.steps.map((x) => x.toJSON()) : [], pinned: !!this.pinned })
  }

  deviceCopySoon() {
    if (this.copyTimer || this.dead) return
    this.copyTimer = setTimeout(() => {
      this.copyTimer = null
      if (typeof requestIdleCallback === 'function') requestIdleCallback(() => this.deviceCopy(), { timeout: 4000 })
      else this.deviceCopy()
    }, 20000)
  }

  persist() {
    if (this.canEdit && this.editor && !this.dead && sendableSteps(this.editor.state)) this.deviceCopy()
  }

  keepOffline() {
    this.setSaved(store.offline() ? 'Offline: your changes are kept on this device' : 'Retrying: your changes are kept on this device')
    this.persist()
  }

  goneOffline() {
    this.setSaved('Offline: your changes are kept on this device')
    this.persist()
  }

  backOnline() {
    if (this.dead) return
    this.setSaved(sendableSteps(this.editor.state) ? 'Back online: saving' : 'Back online')
    this.flush()
    this.pull()
  }

  // edits made with no signal, put back on top of the copy they were made against; the server's later steps are then fetched and the two meet
  restorePending() {
    const st = this.pending
    this.pending = null
    if (this.fromDevice) this.setSaved('Offline: opened from this device')
    if (!st || !st.length || !this.canEdit) return this.pull()
    try {
      const tr = this.editor.state.tr
      for (const j of st) tr.step(Step.fromJSON(this.editor.schema, j))
      this.editor.view.dispatch(tr)
    } catch (_) {
      this.setSaved('Edits kept on this device could not be put back')
      return
    }
    this.setSaved('Saving the changes made offline')
    this.pull().then(() => this.flush())
  }

  togglePinned() {
    this.pinned = !this.pinned
    this.deviceCopy()
    this.setSaved(this.pinned ? 'Available offline' : 'No longer pinned for offline')
  }

  live(d) {
    if (d.name === 'presence') return this.showPeers(d.peers || [])
    if (d.name === 'collab' && d.comments) this.loadComments()
    if (d.name === 'collab' && d.rev > this.rev) this.pull()
  }

  caretMoved() {
    if (this.moved || this.dead) return
    this.moved = setTimeout(() => {
      this.moved = null
      this.ping()
    }, 350)
  }

  async ping() {
    if (this.dead) return
    const sel = this.editor ? [this.editor.state.selection.anchor, this.editor.state.selection.head] : [0, 0]
    try {
      const r = await json(`/collab/${this.id}/presence`, { sel })
      if (r.status === 401) {
        clearInterval(this.beat) // the sign-in is over: no more beats until the page is signed in again
        return
      }
      if (r.status === 200) {
        this.me = r.json.me || this.me
        this.showPeers(r.json.peers || [])
        if (r.json.rev > this.rev) this.pull()
      }
    } catch (e) {
      /* the next beat tries again */
    }
  }

  // the peers and the saved note live in the header once chrome.js has built it
  bar() {
    return this.host.querySelector('.rd-bar') || document.querySelector('.hc-head .rd-bar') || document.createElement('div')
  }

  showPeers(peers) {
    for (const p of peers) this.names[p.id] = p.name
    const list = peers.filter((p) => p.id !== this.me && p.sel && p.sel.length === 2).map((p) => ({ id: p.id, name: p.name, color: p.color, from: p.sel[0], to: p.sel[1] }))
    this.editor.view.dispatch(this.editor.state.tr.setMeta(carets, list).setMeta('addToHistory', false))
    const chips = this.bar().querySelector('.rd-peers')
    chips.textContent = ''
    for (const p of peers.filter((q) => q.id !== this.me)) {
      const c = document.createElement('span')
      c.className = 'rd-chip'
      c.style.borderColor = p.color
      c.textContent = p.name
      chips.appendChild(c)
    }
  }

  setSaved(t) {
    const el = this.bar().querySelector('.rd-saved')
    if (el) el.textContent = t
  }

  // The status line counts every word of the document, which reads the whole text. On a long document that is most of what a keystroke cost
  // (DOCSPEED 2026-12-19: 15 of 33 ms of script per key on a 60,000 word file), so a long document counts when typing pauses and a short one counts at once.
  status() {
    if (!this.editor) return
    // the page count shows as soon as it changes; the words are counted when typing pauses
    const ls = layoutState(this.editor.state)
    const pages = ls && ls.paged ? ls.total : 0
    if (!this.statusShown || pages !== this.statusPages || this.editor.state.doc.content.size <= 20000) {
      this.statusPages = pages
      this.statusNow()
      return
    }
    const now = performance.now()
    if (!this.statusSince) this.statusSince = now
    clearTimeout(this.statusTimer)
    if (now - this.statusSince > 1500) {
      this.statusNow()
      return
    }
    this.statusTimer = setTimeout(() => this.statusNow(), 250)
  }

  statusNow() {
    clearTimeout(this.statusTimer)
    this.statusSince = 0
    this.statusShown = true
    if (!this.editor || this.dead || this.editor.isDestroyed) return
    const el = this.host.querySelector('.rd-count')
    if (!el) return
    const doc = this.editor.state.doc
    const cc = {
      words: () => (this.counted && this.counted.doc === doc ? this.counted.w : this.count(doc).w),
      characters: () => (this.counted && this.counted.doc === doc ? this.counted.c : this.count(doc).c),
    }
    const ls = layoutState(this.editor.state)
    const pages = ls && ls.paged ? `, ${ls.total} ${ls.total === 1 ? 'page' : 'pages'}` : ''
    const { from, to, empty } = this.editor.state.selection
    if (empty) {
      el.textContent = `${cc.words()} words, ${cc.characters()} characters${pages}`
      return
    }
    // with words selected the status counts the selection against the whole document, the way Docs does
    const picked = this.editor.state.doc.textBetween(from, to, ' ', ' ')
    const w = (picked.match(/\S+/g) || []).length
    el.textContent = `${w} of ${cc.words()} words, ${picked.length} of ${cc.characters()} characters${pages}`
  }

  count(doc) {
    const cc = this.editor.storage.characterCount
    this.counted = { doc, w: cc.words(), c: cc.characters() }
    return this.counted
  }

  // ---- page setup: the document carries it, so everybody editing sees a change at once ----
  page() {
    return pageOf(this.editor.state.doc)
  }

  setPage(patch) {
    if (!this.canEdit || this.mode === 'view' || !this.editor) return
    const cur = this.page()
    const next = { ...cur, ...patch }
    for (const k of ['header', 'footer']) if (patch[k]) next[k] = { ...cur[k], ...patch[k] }
    this.editor.view.dispatch(this.editor.state.tr.setDocAttribute('page', next).setMeta(suggestKey, { skip: true }))
  }

  // a section break's own header, footer or page numbering
  setSectionAttrs(pos, patch) {
    const n = this.editor.state.doc.nodeAt(pos)
    if (!n || n.type.name !== 'sectionBreak') return
    this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(pos, undefined, { ...n.attrs, ...patch }))
  }

  setFootnote(pos, text) {
    if (!this.canEdit || this.mode === 'view') return
    const node = this.editor.state.doc.nodeAt(pos)
    if (!node || node.type.name !== 'footnote') return
    this.editor.view.dispatch(this.editor.state.tr.setNodeMarkup(pos, undefined, { text }).setMeta(suggestKey, { skip: true }))
  }

  // The page's size, margins and color go to the page element as CSS, and the ruler follows.
  applyPage() {
    const el = this.pageEl
    if (!el || !this.editor) return
    const ls = layoutState(this.editor.state)
    if (!ls) return
    if (this.pageRaw === ls.raw && this.pagedWas === ls.paged && this.pageDone) return
    this.pageDone = true
    this.pagedWas = ls.paged
    this.pageRaw = ls.raw
    const p = ls.page
    const g = geometry(p)
    el.classList.toggle('rd-paged', ls.paged)
    el.classList.toggle('rd-pageless', !ls.paged)
    const set = (k, v) => el.style.setProperty(k, v)
    set('--rd-w', g.W + 'px')
    set('--rd-h', g.H + 'px')
    set('--rd-mt', g.MT + 'px')
    set('--rd-mb', g.MB + 'px')
    set('--rd-ml', g.ML + 'px')
    set('--rd-mr', g.MR + 'px')
    if (p.color) set('--rd-color', p.color)
    else el.style.removeProperty('--rd-color')
    this.host.dataset.pages = ls.paged ? 'on' : 'off'
    this.drawRuler()
  }

  drawRuler() {
    const r = this.host.querySelector('.rd-ruler')
    if (!r || !this.editor) return
    const ls = layoutState(this.editor.state)
    r.hidden = !ls.paged || this.rulerOff
    if (r.hidden) return
    const g = geometry(ls.page)
    r.style.width = g.W + 'px'
    r.style.setProperty('--rd-ml', g.ML + 'px')
    r.style.setProperty('--rd-mr', g.MR + 'px')
    r.textContent = ''
    this.markKey = null
    const mk = (cls, left, text) => {
      const n = document.createElement('span')
      n.className = cls
      n.style.left = left + 'px'
      if (text !== undefined) n.textContent = text
      return n
    }
    const inches = Math.floor((g.W - g.ML - g.MR) / 96)
    for (let k = 1; k <= inches; k++) r.appendChild(mk('rd-ruler-n', g.ML + k * 96, String(k)))
    for (let k = 1; k <= Math.floor(g.ML / 96); k++) r.appendChild(mk('rd-ruler-n', g.ML - k * 96, String(k)))
    const handle = (side) => {
      const h = document.createElement('span')
      h.className = 'rd-ruler-h rd-ruler-' + side
      h.style.left = (side === 'l' ? g.ML : g.W - g.MR) + 'px'
      h.title = side === 'l' ? 'Left margin, drag to change' : 'Right margin, drag to change'
      h.setAttribute('role', 'slider')
      h.setAttribute('aria-label', h.title)
      h.setAttribute('aria-valuenow', ((side === 'l' ? g.ML : g.MR) / 96).toFixed(2))
      h.tabIndex = 0
      const commit = (px) => {
        const inch = Math.max(0, Math.min(Math.round((px / 96) * 20) / 20, (g.W - 96) / 96 - (side === 'l' ? g.MR : g.ML) / 96))
        this.setPage(side === 'l' ? { ml: inch } : { mr: inch })
      }
      h.addEventListener('pointerdown', (ev) => {
        if (!this.canEdit || this.mode === 'view') return
        ev.preventDefault()
        h.setPointerCapture(ev.pointerId)
        const x0 = rectOf(r).left
        const at = (e) => (side === 'l' ? e.clientX / zoomOf(r) - x0 : g.W - (e.clientX / zoomOf(r) - x0))
        const move = (e) => {
          const px = Math.max(0, Math.min(at(e), g.W - 96 - (side === 'l' ? g.MR : g.ML)))
          h.style.left = (side === 'l' ? px : g.W - px) + 'px'
          this.pageEl.style.setProperty(side === 'l' ? '--rd-ml' : '--rd-mr', px + 'px')
        }
        const up = (e) => {
          h.removeEventListener('pointermove', move)
          h.removeEventListener('pointerup', up)
          commit(Math.max(0, at(e)))
        }
        h.addEventListener('pointermove', move)
        h.addEventListener('pointerup', up)
      })
      h.addEventListener('keydown', (ev) => {
        if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return
        ev.preventDefault()
        const cur = (side === 'l' ? g.ML : g.MR) / 96
        const dir = (ev.key === 'ArrowRight' ? 1 : -1) * (side === 'l' ? 1 : -1)
        commit((cur + dir * 0.05) * 96)
      })
      return h
    }
    r.appendChild(handle('l'))
    r.appendChild(handle('r'))
    this.drawMarkers()
  }

  // The indent markers and tab stops of the paragraph the caret is in, drawn on the ruler. First line on top, left indent below it, right indent at the right margin;
  // a click on the lower edge of the ruler adds a tab stop, a stop is dragged to move it and dragged off the ruler (or double clicked) to remove it.
  drawMarkers() {
    const r = this.host && this.host.querySelector('.rd-ruler')
    if (!r || !this.editor || r.hidden) return
    const ls = layoutState(this.editor.state)
    const g = geometry(ls.page)
    const $f = this.editor.state.selection.$from
    const node = $f.parent
    if (!PARA_TYPES.includes(node.type.name)) return
    const edit = this.canEdit && this.mode !== 'view'
    const a = node.attrs
    const key = JSON.stringify([a.indent, a.firstLine, a.rightIndent, a.tabs, this.tabKind, this.tabLeader, edit, g.W, g.ML, g.MR])
    if (key === this.markKey && r.querySelector('.rd-ruler-ind')) return
    this.markKey = key
    for (const n of r.querySelectorAll('.rd-ruler-ind')) n.remove()
    const ind = typeof a.indent === 'number' ? a.indent : 0
    const first = typeof a.firstLine === 'number' ? a.firstLine : ind
    const right = typeof a.rightIndent === 'number' ? a.rightIndent : 0
    const tabs = stopsOf(a.tabs)
    const cw = (g.W - g.ML - g.MR) / 96
    const apply = (attrs) => this.editor.commands.setParaFormat(attrs)
    const X = (inch) => g.ML + inch * 96
    const make = (cls, inch, title, side) => {
      const m = document.createElement('span')
      m.className = 'rd-ruler-ind ' + cls
      m.style.left = (side === 'r' ? g.W - g.MR - inch * 96 : X(inch)) + 'px'
      m.title = title
      m.setAttribute('role', 'slider')
      m.setAttribute('aria-label', title)
      m.setAttribute('aria-valuenow', inch.toFixed(2))
      m.tabIndex = edit ? 0 : -1
      return m
    }
    const drag = (m, move, done, off) => {
      if (!edit) return
      m.addEventListener('pointerdown', (ev) => {
        ev.preventDefault()
        ev.stopPropagation()
        m.setPointerCapture(ev.pointerId)
        const x0 = rectOf(r).left
        const at = (e) => (e.clientX / zoomOf(r) - x0 - g.ML) / 96
        const mv = (e) => {
          const v = move(at(e), e)
          if (v !== undefined) m.style.left = v + 'px'
        }
        const up = (e) => {
          m.removeEventListener('pointermove', mv)
          m.removeEventListener('pointerup', up)
          const rr = r.getBoundingClientRect()
          done(at(e), e.clientY < rr.top - 24 || e.clientY > rr.bottom + 24)
        }
        m.addEventListener('pointermove', mv)
        m.addEventListener('pointerup', up)
      })
      m.addEventListener('keydown', (ev) => {
        if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return
        ev.preventDefault()
        off((ev.key === 'ArrowRight' ? 1 : -1) / 16)
      })
    }
    const clampI = (v) => Math.max(0, Math.min(snap(v), cw - right - 0.25))
    // the left indent moves the whole paragraph and takes the first line with it
    const li = make('rd-ruler-li', ind, 'Left indent, drag to change')
    drag(li, (v) => X(clampI(v)), (v) => {
      const n = clampI(v)
      apply({ indent: n || null, firstLine: n + (first - ind) < 0 ? 0 : n + (first - ind) || null })
    }, (d) => {
      const n = clampI(ind + d)
      apply({ indent: n || null, firstLine: Math.max(0, n + (first - ind)) || null })
    })
    const fl = make('rd-ruler-fl', first, 'First line indent, drag to change')
    drag(fl, (v) => X(Math.max(0, Math.min(snap(v), cw - right - 0.25))), (v) => {
      const n = Math.max(0, Math.min(snap(v), cw - right - 0.25))
      apply({ firstLine: n === ind ? null : n })
    }, (d) => {
      const n = Math.max(0, Math.min(snap(first + d), cw - right - 0.25))
      apply({ firstLine: n === ind ? null : n })
    })
    const ri = make('rd-ruler-ri', right, 'Right indent, drag to change', 'r')
    drag(ri, (v) => {
      const n = Math.max(0, Math.min(snap(cw - v), cw - Math.max(ind, first) - 0.25))
      return g.W - g.MR - n * 96
    }, (v) => {
      const n = Math.max(0, Math.min(snap(cw - v), cw - Math.max(ind, first) - 0.25))
      apply({ rightIndent: n || null })
    }, (d) => {
      const n = Math.max(0, Math.min(snap(right - d), cw - Math.max(ind, first) - 0.25))
      apply({ rightIndent: n || null })
    })
    r.append(fl, li, ri)
    // the kind a new tab stop gets, picked at the left end of the ruler
    const kind = this.tabKind || 'left'
    const kb = document.createElement('button')
    kb.type = 'button'
    kb.className = 'rd-ruler-ind rd-ruler-kind'
    kb.textContent = kind === 'left' ? 'L' : kind === 'center' ? 'C' : 'R'
    kb.title = 'New tab stops are ' + kind + ' stops, click to change'
    kb.setAttribute('aria-label', kb.title)
    kb.addEventListener('click', () => {
      this.tabKind = kind === 'left' ? 'center' : kind === 'center' ? 'right' : 'left'
      this.markKey = null
      this.drawMarkers()
    })
    r.appendChild(kb)
    // the leader a new tab stop gets: nothing, dots, dashes or a line, picked beside the kind
    const lead = this.tabLeader || 'none'
    const lb = document.createElement('button')
    lb.type = 'button'
    lb.className = 'rd-ruler-ind rd-ruler-leader'
    lb.textContent = lead === 'none' ? '\u2423' : lead === 'dots' ? '\u2026' : lead === 'dashes' ? '--' : '__'
    lb.title = 'New tab stops have ' + (lead === 'none' ? 'no leader' : lead === 'line' ? 'a line' : lead) + ', click to change. Shift and click a tab stop changes its own leader.'
    lb.setAttribute('aria-label', lb.title)
    lb.addEventListener('click', () => {
      this.tabLeader = LEADERS[(LEADERS.indexOf(lead) + 1) % LEADERS.length]
      this.markKey = null
      this.drawMarkers()
    })
    r.appendChild(lb)
    const put = (list) => apply({ tabs: list })
    for (const t of tabs) {
      const m = make('rd-ruler-tab rd-ruler-tab-' + t.k, t.p, t.k[0].toUpperCase() + t.k.slice(1) + ' tab stop at ' + t.p.toFixed(2) + ' in, drag to move, drag off the ruler or double click to remove')
      drag(m, (v) => X(Math.max(0.0625, Math.min(snap(v), cw))), (v, away) => {
        const rest = tabs.filter((x) => x !== t)
        put(away ? rest : [...rest, { p: Math.max(0.0625, Math.min(snap(v), cw)), k: t.k, l: t.l }])
      }, (d) => put([...tabs.filter((x) => x !== t), { p: Math.max(0.0625, snap(t.p + d)), k: t.k, l: t.l }]))
      m.addEventListener('dblclick', () => edit && put(tabs.filter((x) => x !== t)))
      m.addEventListener('click', (ev) => {
        if (!edit || !ev.shiftKey) return
        const l = LEADERS[(LEADERS.indexOf(t.l || 'none') + 1) % LEADERS.length]
        put([...tabs.filter((x) => x !== t), { p: t.p, k: t.k, l }])
      })
      m.addEventListener('keydown', (ev) => {
        if (edit && (ev.key === 'Delete' || ev.key === 'Backspace')) {
          ev.preventDefault()
          put(tabs.filter((x) => x !== t))
        }
      })
      r.appendChild(m)
    }
    if (edit && !r.dataset.tabClick) {
      r.dataset.tabClick = '1'
      // a click on the lower half of the bare ruler sets a tab stop there
      r.addEventListener('pointerdown', (ev) => {
        if (ev.target !== r) return
        const rr = r.getBoundingClientRect()
        const kz = zoomOf(r)
        if (ev.clientY < rr.top + rr.height / 2) return
        const gg = geometry(layoutState(this.editor.state).page)
        const v = snap((ev.clientX - rr.left) / kz / 96 - gg.ML / 96)
        if (v <= 0 || v > (gg.W - gg.ML - gg.MR) / 96) return
        const cur = this.editor.state.selection.$from.parent.attrs.tabs
        this.editor.commands.setParaFormat({ tabs: [...(cleanTabs(cur) || []), { p: v, k: this.tabKind || 'left', l: this.tabLeader || 'none' }] })
      })
    }
  }

  // paragraph marks and tabs drawn in the margin color, for seeing how a document is built
  toggleMarks() {
    const on = !this.pageEl.classList.contains('rd-np')
    this.pageEl.classList.toggle('rd-np', on)
    this.host.dataset.marks = on ? 'on' : 'off'
    if (!this.marksScroll) {
      this.marksScroll = true
      let t = null
      this.host.querySelector('.rd-scroll').addEventListener('scroll', () => {
        if (t || this.host.dataset.marks !== 'on') return
        t = setTimeout(() => {
          t = null
          this.markSpaces(true)
        }, 120)
      })
    }
    this.markSpaces(on)
  }

  // spaces and line breaks are marked for the part of the document on screen and a little either side
  markSpaces(on) {
    const v = this.editor.view
    const size = v.state.doc.content.size
    let from = 0
    let to = size
    if (on) {
      const sc = this.host.querySelector('.rd-scroll').getBoundingClientRect()
      const pr = v.dom.getBoundingClientRect()
      const x = pr.left + pr.width / 2
      const a = v.posAtCoords({ left: x, top: Math.max(sc.top + 4, 0) })
      const b = v.posAtCoords({ left: x, top: Math.min(sc.bottom - 4, window.innerHeight - 2) })
      from = a ? a.pos - 1500 : 0
      to = b ? b.pos + 1500 : size
    }
    v.dispatch(v.state.tr.setMeta(marksKey, { on, from, to }).setMeta('addToHistory', false))
  }

  // The vertical ruler stands beside every sheet: the top and bottom margins are shaded and dragged, the inches count down the page from the top margin.
  drawVRuler() {
    const pageEl = this.pageEl
    if (!pageEl || !this.editor) return
    let layer = pageEl.querySelector(':scope > .rd-vr')
    const ls = layoutState(this.editor.state)
    if (!ls || !ls.paged || this.rulerOff) {
      if (layer) layer.remove()
      return
    }
    const g = geometry(ls.page)
    const edit = this.canEdit && this.mode !== 'view'
    // The strips depend on the page setup, not on how many pages there are. Only the strips near what is on screen are drawn (a long document has a
    // hundred and more, and the browser paints and layers every one of them again on each key), and the rest are drawn as the page is scrolled to them.
    const key = JSON.stringify([g.H, g.MT, g.MB, edit])
    if (!layer) {
      layer = document.createElement('div')
      layer.className = 'rd-vr'
      layer.setAttribute('aria-label', 'Vertical ruler')
      pageEl.appendChild(layer)
    }
    if (layer.dataset.key !== key) {
      layer.dataset.key = key
      layer.textContent = ''
    }
    layer.dataset.pages = String(ls.total)
    const mk = (cls, top, h, text) => {
      const n = document.createElement('span')
      n.className = cls
      n.style.top = top + 'px'
      if (h !== undefined) n.style.height = h + 'px'
      if (text !== undefined) n.textContent = text
      return n
    }
    const inner = g.H - g.MT - g.MB
    const build = (k) => {
      const strip = document.createElement('div')
      strip.className = 'rd-vr-page'
      strip.style.top = k * (g.H + GAP) + 'px'
      strip.style.height = g.H + 'px'
      strip.append(mk('rd-vr-shade', 0, g.MT), mk('rd-vr-shade', g.H - g.MB, g.MB))
      for (let i = 1; i <= Math.floor(inner / 96); i++) strip.appendChild(mk('rd-vr-n', g.MT + i * 96 - 6, undefined, String(i)))
      const handle = (side) => {
        const h = document.createElement('span')
        h.className = 'rd-vr-h rd-vr-' + side
        h.style.top = (side === 't' ? g.MT : g.H - g.MB) + 'px'
        h.title = side === 't' ? 'Top margin, drag to change' : 'Bottom margin, drag to change'
        h.setAttribute('role', 'slider')
        h.setAttribute('aria-label', h.title)
        h.setAttribute('aria-valuenow', ((side === 't' ? g.MT : g.MB) / 96).toFixed(2))
        h.tabIndex = edit ? 0 : -1
        const room = (side === 't' ? g.MB : g.MT) + 96
        const commit = (px) => {
          const inch = Math.max(0, Math.min(Math.round((px / 96) * 20) / 20, (g.H - room) / 96))
          this.setPage(side === 't' ? { mt: inch } : { mb: inch })
        }
        if (edit) {
          h.addEventListener('pointerdown', (ev) => {
            ev.preventDefault()
            h.setPointerCapture(ev.pointerId)
            const y0 = rectOf(strip).top
            const kz = zoomOf(strip)
            const at = (e) => (side === 't' ? e.clientY / kz - y0 : g.H - (e.clientY / kz - y0))
            const move = (e) => {
              const px = Math.max(0, Math.min(at(e), g.H - room))
              h.style.top = (side === 't' ? px : g.H - px) + 'px'
            }
            const up = (e) => {
              h.removeEventListener('pointermove', move)
              h.removeEventListener('pointerup', up)
              commit(Math.max(0, at(e)))
            }
            h.addEventListener('pointermove', move)
            h.addEventListener('pointerup', up)
          })
          h.addEventListener('keydown', (ev) => {
            if (ev.key !== 'ArrowUp' && ev.key !== 'ArrowDown') return
            ev.preventDefault()
            const cur = (side === 't' ? g.MT : g.MB) / 96
            const d = (ev.key === 'ArrowDown' ? 1 : -1) * (side === 't' ? 1 : -1) * 0.05
            commit(Math.max(0, (cur + d) * 96))
          })
        }
        return h
      }
      strip.append(handle('t'), handle('b'))
      strip.dataset.k = String(k)
      return strip
    }
    const scroller = pageEl.closest('.rd-scroll')
    const sync = () => {
      if (!layer.isConnected) return
      const total = +layer.dataset.pages
      let from = 0
      let to = total - 1
      if (total > 10 && scroller) {
        const z = zoomOf(pageEl)
        const off = (scroller.getBoundingClientRect().top - pageEl.getBoundingClientRect().top) / z
        const pitch = g.H + GAP
        from = Math.max(0, Math.floor(off / pitch) - 2)
        to = Math.min(total - 1, Math.floor((off + scroller.clientHeight / z) / pitch) + 2)
      }
      for (const c of [...layer.children]) if (+c.dataset.k < from || +c.dataset.k > to) c.remove()
      const have = new Set([...layer.children].map((c) => +c.dataset.k))
      for (let k = from; k <= to; k++) if (!have.has(k)) layer.appendChild(build(k))
    }
    layer.sync = sync
    sync()
    if (scroller && !scroller.dataset.vrScroll) {
      scroller.dataset.vrScroll = '1'
      let frame = 0
      scroller.addEventListener(
        'scroll',
        () => {
          if (frame) return
          frame = requestAnimationFrame(() => {
            frame = 0
            const l = pageEl.querySelector(':scope > .rd-vr')
            if (l && l.sync) l.sync()
          })
        },
        { passive: true },
      )
    }
  }

  toggleRuler() {
    this.rulerOff = !this.rulerOff
    this.drawRuler()
    this.drawVRuler()
  }

  // ---- zoom, full screen and compact controls: how one person sees the page, kept on this browser, never in the document ----
  zoomValue() {
    const v = this.zoomMode
    if (v === 'fit') {
      const ls = layoutState(this.editor.state)
      const natural = ls && ls.paged ? geometry(ls.page).W : 832
      const room = this.host.querySelector('.rd-scroll').clientWidth - 32
      return Math.max(0.25, Math.min(3, Math.round((room / natural) * 100) / 100))
    }
    return typeof v === 'number' ? v : 1
  }

  setZoom(v) {
    this.zoomMode = v === 'fit' ? 'fit' : Math.max(0.25, Math.min(4, Math.round(v * 100) / 100))
    try {
      window.localStorage.setItem('hearth.docs.zoom', String(this.zoomMode))
    } catch (_) {}
    this.applyZoom()
  }

  // Ctrl+wheel and a trackpad pinch zoom the page itself, never the browser's page, and the point under the pointer stays under it
  zoomAt(next, clientX, clientY) {
    const scroll = this.host.querySelector('.rd-scroll')
    const zin = this.host.querySelector('.rd-zin')
    if (!scroll || !zin) return
    const z0 = this.zoomValue()
    const r0 = zin.getBoundingClientRect()
    const u = (clientX - r0.left) / z0
    const v = (clientY - r0.top) / z0
    this.setZoom(next)
    const z1 = this.zoomValue()
    const r1 = zin.getBoundingClientRect()
    scroll.scrollLeft += r1.left + u * z1 - clientX
    scroll.scrollTop += r1.top + v * z1 - clientY
  }

  wheelZoomStart() {
    const scroll = this.host.querySelector('.rd-scroll')
    if (!scroll) return
    scroll.addEventListener(
      'wheel',
      (ev) => {
        if (!ev.ctrlKey && !ev.metaKey) return
        ev.preventDefault()
        const z = this.zoomValue()
        // a mouse wheel notch moves one menu step; a pinch sends many small deltas and zooms smoothly
        const notch = ev.deltaMode !== 0 || Math.abs(ev.deltaY) >= 50
        if (notch) {
          const steps = ZOOM_STEPS
          const next = ev.deltaY < 0 ? steps.find((x) => x > z + 0.001) : [...steps].reverse().find((x) => x < z - 0.001)
          if (next) this.zoomAt(next, ev.clientX, ev.clientY)
        } else {
          const next = Math.max(0.25, Math.min(4, z * Math.exp(-ev.deltaY * 0.01)))
          if (Math.round(next * 100) !== Math.round(z * 100)) this.zoomAt(next, ev.clientX, ev.clientY)
        }
      },
      { passive: false },
    )
    scroll.addEventListener('scroll', () => this.pinRuler(), { passive: true })
    // Safari reports a pinch as gesture events
    let base = 1
    scroll.addEventListener('gesturestart', (ev) => {
      ev.preventDefault()
      base = this.zoomValue()
    })
    scroll.addEventListener('gesturechange', (ev) => {
      ev.preventDefault()
      this.zoomAt(Math.max(0.25, Math.min(4, base * ev.scale)), ev.clientX, ev.clientY)
    })
    scroll.addEventListener('gestureend', (ev) => ev.preventDefault())
  }

  stepZoom(dir) {
    const steps = ZOOM_STEPS
    const z = this.zoomValue()
    const next = dir > 0 ? steps.find((x) => x > z + 0.001) : [...steps].reverse().find((x) => x < z - 0.001)
    if (next) this.setZoom(next)
  }

  applyZoom() {
    const zoom = this.host.querySelector('.rd-zoom')
    const zin = this.host.querySelector('.rd-zin')
    if (!zoom || !zin || !this.editor) return
    const z = this.zoomValue()
    const sel = this.host.querySelector('.rd-zoomsel')
    if (sel) {
      const pct = String(Math.round(z * 100))
      for (const o of [...sel.options]) if (o.dataset.live) o.remove()
      if (this.zoomMode !== 'fit' && ![...sel.options].some((o) => o.value === pct)) {
        const o = document.createElement('option')
        o.value = pct
        o.textContent = pct + '%'
        o.dataset.live = '1'
        sel.appendChild(o)
      }
      sel.value = this.zoomMode === 'fit' ? 'fit' : pct
    }
    if (this.zoomObs) {
      this.zoomObs.disconnect()
      this.zoomObs = null
    }
    if (z === 1) {
      zoom.removeAttribute('style')
      zin.removeAttribute('style')
      delete zin.dataset.z
      delete this.host.dataset.zoom
    } else {
      const ls = layoutState(this.editor.state)
      const natural = ls && ls.paged ? geometry(ls.page).W : 832
      zin.dataset.z = String(z)
      this.host.dataset.zoom = String(Math.round(z * 100))
      zin.style.width = natural + 'px'
      zin.style.transform = `scale(${z})`
      zin.style.transformOrigin = '0 0'
      zoom.style.width = natural * z + 'px'
      zoom.style.margin = '0 auto'
      zoom.style.position = 'relative'
      const fit = () => (zoom.style.height = zin.offsetHeight * z + 'px')
      fit()
      this.zoomObs = new ResizeObserver(fit)
      this.zoomObs.observe(zin)
    }
    this.pinRuler()
    redraw(this.editor.view)
    this.drawLines()
  }

  // The ruler stays at the top of the window while the page scrolls. Sticky positioning measures in the page's own units, so inside a scaled page
  // it sits the zoom too far down; zoomed, the ruler is moved by hand by the part of the page scrolled off, in the page's units.
  pinRuler() {
    const scroll = this.host.querySelector('.rd-scroll')
    const zin = this.host.querySelector('.rd-zin')
    const ruler = this.host.querySelector('.rd-ruler')
    if (!scroll || !zin || !ruler) return
    const z = this.zoomValue()
    if (z === 1) {
      ruler.style.position = ''
      ruler.style.top = ''
      return
    }
    ruler.style.position = 'relative'
    const off = (scroll.getBoundingClientRect().top - zin.getBoundingClientRect().top) / z
    ruler.style.top = Math.max(0, Math.round(off)) + 'px'
  }

  fullScreen() {
    const d = document
    if (d.fullscreenElement) d.exitFullscreen()
    else if (this.host.requestFullscreen) this.host.requestFullscreen().catch(() => {})
  }

  compact() {
    const on = this.host.dataset.compact !== 'on'
    this.host.dataset.compact = on ? 'on' : 'off'
    this.host.classList.toggle('rd-compact', on)
    const b = this.host.querySelector('.rd-compactbtn')
    if (b) b.setAttribute('aria-pressed', on ? 'true' : 'false')
  }

  // ---- Make a copy: a new document with the same words and page setup, opened in the editor ----
  async makeCopy() {
    this.setSaved('Making a copy')
    try {
      const doc = this.editor.state.doc.toJSON()
      const r = await fetch('/documents', { method: 'POST', credentials: 'same-origin', body: new URLSearchParams({ kind: 'doc', title: 'Copy of ' + (this.title || 'Untitled'), body: 'x' }) })
      const nid = (/\/(?:documents|write)\/([0-9a-f-]{36})/.exec(r.url) || [])[1]
      if (!nid) throw new Error('no copy')
      const o = await fetch(`/collab/${nid}/open`, { credentials: 'same-origin' }).then((x) => x.json())
      const c = await json(`/collab/${nid}/convert`, { body: doc, version: o.version })
      if (c.status !== 200) throw new Error('not saved')
      window.location.href = '/write/' + nid
    } catch (e) {
      this.setSaved('The copy could not be made')
    }
  }

  // ---- special characters and emoji ----
  specialCharsDialog() {
    const sets = [
      ['Symbols', '© ® ™ § ¶ † ‡ • ◦ ‣ … ‰ ′ ″ ° ¡ ¿ « » ‹ › “ ” ‘ ’ „ ‚ № ℗ ℠ ☎ ✓ ✔ ✗ ✘ ★ ☆ ♠ ♣ ♥ ♦ ♪ ♫ ☀ ☁ ☂ ☃ ✉ ✂ ✈ ⚠ ⚡ ⚙'],
      ['Arrows', '← ↑ → ↓ ↔ ↕ ↖ ↗ ↘ ↙ ⇐ ⇑ ⇒ ⇓ ⇔ ⇕ ↩ ↪ ↺ ↻ ⟵ ⟶ ⟷ ➔ ➜ ➤ ▲ ▶ ▼ ◀ △ ▷ ▽ ◁'],
      ['Math', '± × ÷ = ≠ ≈ ≡ ≤ ≥ < > ∞ √ ∑ ∏ ∫ ∂ ∆ ∇ ∈ ∉ ∩ ∪ ⊂ ⊃ ⊆ ⊇ ∧ ∨ ¬ ∀ ∃ ∅ ∝ ∠ ⊥ ‖ ½ ⅓ ⅔ ¼ ¾ ⅛ ⅜ ⅝ ⅞ ² ³ ¹ ⁰ ⁿ ₀ ₁ ₂ ₃'],
      ['Currency', '$ € £ ¥ ¢ ₹ ₽ ₩ ₪ ₫ ₺ ₴ ₦ ₱ ฿ ₿ ¤'],
      ['Greek', 'Α Β Γ Δ Ε Ζ Η Θ Ι Κ Λ Μ Ν Ξ Ο Π Ρ Σ Τ Υ Φ Χ Ψ Ω α β γ δ ε ζ η θ ι κ λ μ ν ξ ο π ρ σ τ υ φ χ ψ ω'],
      ['Latin', 'À Á Â Ã Ä Å Æ Ç È É Ê Ë Ì Í Î Ï Ð Ñ Ò Ó Ô Õ Ö Ø Ù Ú Û Ü Ý Þ ß à á â ã ä å æ ç è é ê ë ì í î ï ð ñ ò ó ô õ ö ø ù ú û ü ý þ ÿ Œ œ Š š Ž ž'],
      ['Emoji', '😀 😃 😄 😁 😆 😅 😂 🙂 😉 😊 😍 😘 😎 🤔 😐 😴 😢 😭 😡 👍 👎 👏 🙌 🙏 💪 👀 🎉 🎂 🔥 ✨ 💡 ⭐ ❤ 💔 ✅ ❌ ❓ ❗ 📌 📎 📅 📈 📉 🔧 🔨 ⚙ 🏭 🚚 ✈ 🌎 ☕ 🍕'],
    ]
    const body = document.createElement('div')
    body.className = 'rd-chars'
    const q = document.createElement('input')
    q.type = 'search'
    q.placeholder = 'Search a group: arrows, math, emoji'
    q.setAttribute('aria-label', 'Search the groups of characters')
    body.appendChild(q)
    const grid = document.createElement('div')
    grid.className = 'rd-chars-grid'
    body.appendChild(grid)
    const dlg = this.dialog('Insert special characters', body, () => {})
    const hasApply = dlg.querySelector('.rd-dialog-row button')
    if (hasApply) hasApply.textContent = 'Done'
    const draw = () => {
      grid.textContent = ''
      const term = q.value.trim().toLowerCase()
      for (const [name, chars] of sets) {
        if (term && !name.toLowerCase().includes(term)) continue
        const h = document.createElement('div')
        h.className = 'rd-chars-h muted small'
        h.textContent = name
        grid.appendChild(h)
        const row = document.createElement('div')
        row.className = 'rd-chars-row'
        for (const ch of chars.split(' ')) {
          const b = document.createElement('button')
          b.type = 'button'
          b.className = 'ghost rd-char'
          b.textContent = ch
          b.title = 'Insert ' + ch + ' (U+' + ch.codePointAt(0).toString(16).toUpperCase().padStart(4, '0') + ')'
          b.addEventListener('click', () => this.editor.chain().insertContent(ch).run())
          row.appendChild(b)
        }
        grid.appendChild(row)
      }
    }
    q.addEventListener('input', draw)
    draw()
    q.focus()
  }

  // ---- paint format: copy how the words look and put it on the next words selected ----
  paintFormat() {
    if (this.paint) {
      this.paint = null
      this.host.dataset.paint = 'off'
      return
    }
    const st = this.editor.state
    const $f = st.selection.$from
    const marks = (st.storedMarks || $f.marks()).map((m) => m.toJSON())
    const keep = ['textAlign', 'lineHeight', 'indent', 'firstLine', 'rightIndent', 'spaceBefore', 'spaceAfter', 'dir', 'keepNext', 'keepLines', 'singles', 'pb', 'pshade', 'ppad']
    const attrs = {}
    for (const k of keep) if ($f.parent.attrs[k] !== undefined) attrs[k] = $f.parent.attrs[k]
    this.paint = { marks, attrs }
    this.host.dataset.paint = 'on'
    this.setSaved('Paint format: select the words to format')
    const done = () => {
      if (!this.paint || this.editor.state.selection.empty) return
      const { from, to } = this.editor.state.selection
      const p = this.paint
      this.paint = null
      this.host.dataset.paint = 'off'
      const ch = this.editor.chain().focus().setTextSelection({ from, to }).unsetAllMarks()
      for (const m of p.marks) if (m.type !== 'comment' && !String(m.type).startsWith('suggest')) ch.setMark(m.type, m.attrs || {})
      ch.setParaFormat(p.attrs).run()
      this.editor.off('selectionUpdate', done)
    }
    this.editor.on('selectionUpdate', done)
  }

  setDirection(d) {
    this.editor.chain().focus().setParaFormat({ dir: d }).run()
  }

  // ---- watermark: a word across every sheet, saved in the page setup ----
  watermarkDialog() {
    const body = document.createElement('div')
    body.className = 'rd-fields'
    const l = document.createElement('label')
    l.className = 'rd-field'
    const t = document.createElement('span')
    t.textContent = 'Watermark text (empty takes it away)'
    const inp = document.createElement('input')
    inp.type = 'text'
    inp.maxLength = 60
    inp.value = this.page().watermark || ''
    inp.dataset.f = ''
    l.append(t, inp)
    body.appendChild(l)
    this.dialog('Watermark', body, () => this.setPage({ watermark: inp.value.trim() }))
  }

  drawWatermark() {
    const pageEl = this.pageEl
    if (!pageEl || !this.editor) return
    let layer = pageEl.querySelector(':scope > .rd-wm')
    const ls = layoutState(this.editor.state)
    const text = ls && ls.paged && ls.page.watermark
    if (!text) {
      if (layer) layer.remove()
      return
    }
    const g = geometry(ls.page)
    const key = JSON.stringify([text, ls.total, g.W, g.H])
    if (layer && layer.dataset.key === key) return
    if (!layer) {
      layer = document.createElement('div')
      layer.className = 'rd-wm'
      layer.setAttribute('aria-hidden', 'true')
      pageEl.insertBefore(layer, pageEl.firstChild)
    }
    layer.dataset.key = key
    layer.textContent = ''
    for (let k = 0; k < ls.total; k++) {
      const s = document.createElement('div')
      s.className = 'rd-wm-page'
      s.style.top = k * (g.H + GAP) + 'px'
      s.style.height = g.H + 'px'
      s.style.width = g.W + 'px'
      const w = document.createElement('span')
      w.textContent = text
      w.style.fontSize = Math.max(40, Math.min(160, Math.floor((g.W * 0.9) / Math.max(4, text.length) / 0.62))) + 'px'
      s.appendChild(w)
      layer.appendChild(s)
    }
  }

  // ---- line numbers: a number beside every line of text, in the margin, drawn from where the lines really fall ----
  lineNumbersDialog() {
    const p = this.page()
    const body = document.createElement('div')
    body.className = 'rd-fields'
    const mk = (label, input) => {
      const l = document.createElement('label')
      l.className = 'rd-field'
      const t = document.createElement('span')
      t.textContent = label
      l.append(t, input)
      body.appendChild(l)
      return input
    }
    const on = document.createElement('input')
    on.type = 'checkbox'
    on.checked = p.lines.on
    mk('Show line numbers', on)
    const restart = document.createElement('select')
    for (const [v, t] of [['continue', 'Continue throughout the document'], ['page', 'Restart on each page'], ['section', 'Restart on each section']]) {
      const o = document.createElement('option')
      o.value = v
      o.textContent = t
      restart.appendChild(o)
    }
    restart.value = p.lines.restart
    mk('Numbering', restart)
    const scope = document.createElement('select')
    for (const [v, t] of [['document', 'Whole document'], ['section', 'This section only']]) {
      const o = document.createElement('option')
      o.value = v
      o.textContent = t
      scope.appendChild(o)
    }
    scope.value = p.lines.scope
    mk('Apply to', scope)
    if (p.view === 'pageless') {
      const n = document.createElement('p')
      n.className = 'muted small'
      n.textContent = 'Line numbers show on pages, not in a pageless document.'
      body.appendChild(n)
    }
    on.dataset.f = ''
    restart.dataset.f = ''
    scope.dataset.f = ''
    this.dialog('Line numbers', body, () => this.setPage({ lines: { on: on.checked, restart: restart.value, scope: scope.value, section: scope.value === 'section' ? this.sectionAtCaret() : 0 } }))
  }

  // the section the caret sits in: a run of top-level blocks that are all columns or all not columns, counted from the top of the page
  sectionAtCaret() {
    const root = this.editor.view.dom
    let at
    try {
      at = this.editor.view.domAtPos(this.editor.state.selection.from).node
    } catch (e) {
      return 0
    }
    if (at.nodeType === 3) at = at.parentElement
    let sec = 0
    let was = null
    for (const c of root.children) {
      if (c.classList.contains('rd-pgw')) continue
      const isCols = c.classList.contains('rd-columns')
      if (was !== null && (isCols || was)) sec++
      was = isCols
      if (c === at || c.contains(at)) return sec
    }
    return 0
  }

  drawLines() {
    if (this.linesTimer || !this.editor) return
    this.linesTimer = setTimeout(() => {
      this.linesTimer = null
      if (!this.dead && this.editor && !this.editor.isDestroyed) this.paintLines()
    }, 120)
  }

  paintLines() {
    const pageEl = this.pageEl
    let layer = pageEl.querySelector(':scope > .rd-lines')
    const ls = layoutState(this.editor.state)
    if (!ls || !ls.paged || !ls.page.lines || !ls.page.lines.on) {
      if (layer) layer.remove()
      return
    }
    const root = this.editor.view.dom
    if (!layer) {
      layer = document.createElement('div')
      layer.className = 'rd-lines'
      layer.setAttribute('aria-hidden', 'true')
      pageEl.appendChild(layer)
    }
    const restart = ls.page.lines.restart
    const origin = rectOf(pageEl)
    // a page ends at each spacer, so a line is on the page after as many spacers as sit above it
    const ends = [...root.querySelectorAll('.rd-pgw')].filter((w) => !w.classList.contains('rd-pgtop') && !w.classList.contains('rd-pgend')).map((w) => rectOf(w).bottom)
    const pageAt = (y) => ends.reduce((a, b) => (y >= b - 1 ? a + 1 : a), 0)
    // a section is a run of top-level blocks that are all columns or all not columns
    const sections = new Map()
    let sec = 0
    let was = null
    for (const c of root.children) {
      if (c.classList.contains('rd-pgw')) continue
      const isCols = c.classList.contains('rd-columns')
      if (was !== null && (isCols || was)) sec++
      was = isCols
      sections.set(c, sec)
    }
    const blocks = [...root.querySelectorAll('p, h1, h2, h3, h4, h5, h6')].filter((b) => !b.closest('.rd-pgw, table, .rd-fnl'))
    const rng = document.createRange()
    const frag = document.createDocumentFragment()
    let n = 0
    let lastPage = -1
    let lastSec = -1
    const k = zoomOf(root)
    for (const b of blocks) {
      const rects = []
      const tw = document.createTreeWalker(b, NodeFilter.SHOW_TEXT, { acceptNode: (t) => (t.parentElement.closest('.rd-pgw, [contenteditable="false"]') ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT) })
      for (let t = tw.nextNode(); t; t = tw.nextNode()) {
        rng.selectNodeContents(t)
        for (const r of rng.getClientRects()) if (r.width > 0 && r.height > 0) rects.push({ top: r.top / k, bottom: r.bottom / k })
      }
      const lines = []
      if (!rects.length) {
        const r = rectOf(b)
        if (r.height > 0) lines.push({ top: r.top, h: Math.min(r.height, 40) })
      } else {
        rects.sort((a, c) => a.top - c.top)
        for (const r of rects) {
          const last = lines[lines.length - 1]
          const mid = (r.top + r.bottom) / 2
          if (last && mid < last.top + last.h && mid > last.top) {
            last.h = Math.max(last.h, r.bottom - last.top)
          } else lines.push({ top: r.top, h: r.bottom - r.top })
        }
      }
      let top = b
      while (top.parentElement && top.parentElement !== root) top = top.parentElement
      const sid = sections.get(top) || 0
      if (ls.page.lines.scope === 'section' && sid !== ls.page.lines.section) continue
      for (const l of lines) {
        const pg = pageAt(l.top)
        if ((restart === 'page' && pg !== lastPage) || (restart === 'section' && sid !== lastSec)) n = 0
        lastPage = pg
        lastSec = sid
        n++
        const d = document.createElement('div')
        d.className = 'rd-ln'
        d.textContent = String(n)
        d.style.top = l.top - origin.top + 'px'
        d.style.height = l.h + 'px'
        d.style.lineHeight = l.h + 'px'
        frag.appendChild(d)
      }
    }
    layer.textContent = ''
    layer.appendChild(frag)
  }

  togglePages() {
    const p = this.page()
    this.setPage({ view: p.view === 'pages' ? 'pageless' : 'pages' })
  }

  // a footnote at the caret, then the cursor goes to its text at the foot of the page
  addFootnote() {
    this.editor.chain().focus().insertFootnote('').run()
    let tries = 0
    const go = () => {
      const n = footnoteCount(this.editor.state.doc, this.editor.state.selection.from)
      const box = this.host.querySelector(`.rd-fnl-item[data-fn="${n}"] .rd-fn-text`)
      if (box) box.click()
      else if (tries++ < 20) setTimeout(go, 60)
    }
    setTimeout(go, 60)
  }

  // ---- files: download, import, print ----
  async download(format) {
    if (!this.editor) return
    this.setSaved('Making the file')
    let r
    try {
      r = await fetch(`/documents/${this.id}/export/${format}`, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(this.editor.state.doc.toJSON()) })
    } catch (e) {
      this.setSaved('The file could not be made')
      return
    }
    if (!r.ok) {
      this.setSaved('The file could not be made')
      return
    }
    const name = (/filename="([^"]+)"/.exec(r.headers.get('Content-Disposition') || '') || [])[1] || 'document.' + format
    const url = URL.createObjectURL(await r.blob())
    const a = document.createElement('a')
    a.href = url
    a.download = name
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
    this.setSaved('Downloaded ' + name)
  }

  // A file becomes a new document; the browser follows the redirect to it.
  pickImport() {
    const i = document.createElement('input')
    i.type = 'file'
    i.accept = '.docx,.odt,.rtf,.epub,.pdf,.html,.htm,.md,.markdown,.txt'
    i.addEventListener('change', async () => {
      if (!i.files.length) return
      this.setSaved('Importing ' + i.files[0].name)
      const fd = new FormData()
      fd.append('file', i.files[0])
      try {
        const r = await fetch('/documents/import', { method: 'POST', body: fd, credentials: 'same-origin' })
        if (r.ok && /\/write\//.test(r.url)) {
          window.location.href = r.url
          return
        }
        this.setSaved('That file could not be imported')
      } catch (e) {
        this.setSaved('That file could not be imported')
      }
    })
    i.click()
  }

  // The page setup as CSS for the browser's own print: paper size, margins, and the header and footer in the page margins, with the page
  // number and count where the words say {page} and {pages}.
  printCSS() {
    const p = this.page()
    const g = geometry(p)
    const cssStr = (t) => {
      const parts = []
      for (const piece of String(t || '').split(/(\{pages?\})/i)) {
        if (/^\{page\}$/i.test(piece)) parts.push('counter(page)')
        else if (/^\{pages\}$/i.test(piece)) parts.push('counter(pages)')
        else if (piece) parts.push('"' + piece.replace(/[\\"]/g, '\\$&').replace(/[\r\n]+/g, ' ') + '"')
      }
      return parts.length ? parts.join(' ') : '""'
    }
    const box = (kind, b, text) => {
      const pos = { left: kind + '-left', center: kind + '-center', right: kind + '-right' }[b.align]
      const slot = kind === 'top' ? 'top' : 'bottom'
      const name = { left: '@' + slot + '-left', center: '@' + slot + '-center', right: '@' + slot + '-right' }[b.align]
      return pos ? `${name} { content: ${cssStr(text)}; font: 9pt Arial, sans-serif; color: #5f6368; }` : ''
    }
    const rules = (hdr, ftr) => box('top', p.header, hdr) + ' ' + box('bottom', p.footer, ftr)
    let css = `@page { size: ${g.W}px ${g.H}px; margin: ${g.MT}px ${g.MR}px ${g.MB}px ${g.ML}px; ${rules(p.header.text, p.footer.text)} }\n`
    if (p.header.diffFirst || p.footer.diffFirst) css += `@page :first { ${rules(p.header.diffFirst ? p.header.first : p.header.text, p.footer.diffFirst ? p.footer.first : p.footer.text)} }\n`
    if (p.header.oddEven || p.footer.oddEven) css += `@page :left { ${rules(p.header.oddEven ? p.header.even : p.header.text, p.footer.oddEven ? p.footer.even : p.footer.text)} }\n`
    return css
  }

  beforePrint() {
    if (!this.editor || this.printing) return
    this.printing = true
    const st = document.createElement('style')
    st.id = 'rd-print-page'
    st.textContent = this.printCSS()
    document.head.appendChild(st)
    const notes = footnotesOf(this.editor.state.doc)
    if (notes.length && this.pageEl) {
      const sec = document.createElement('section')
      sec.className = 'rd-print-notes'
      const h = document.createElement('h3')
      h.textContent = 'Notes'
      sec.appendChild(h)
      notes.forEach((t, i) => {
        const l = document.createElement('div')
        l.textContent = `${i + 1}. ${t}`
        sec.appendChild(l)
      })
      this.pageEl.appendChild(sec)
    }
  }

  afterPrint() {
    this.printing = false
    const st = document.getElementById('rd-print-page')
    if (st) st.remove()
    for (const n of this.host.querySelectorAll('.rd-print-notes')) n.remove()
  }

  print() {
    this.beforePrint()
    window.print()
  }

  dialog(title, body, apply, okLabel) {
    const d = document.createElement('dialog')
    d.className = 'rd-dialog'
    d.setAttribute('aria-label', title)
    // not a <form>: Hearth's page script takes over every form submit on a page
    const f = document.createElement('div')
    const h = document.createElement('h2')
    h.textContent = title
    f.appendChild(h)
    f.appendChild(body)
    const row = document.createElement('div')
    row.className = 'row rd-dialog-row'
    const ok = document.createElement('button')
    ok.type = 'button'
    ok.textContent = okLabel || 'Apply'
    const no = document.createElement('button')
    no.type = 'button'
    no.className = 'ghost'
    no.textContent = 'Cancel'
    no.addEventListener('click', () => d.close())
    row.append(ok, no)
    f.appendChild(row)
    const done = () => {
      apply()
      d.close()
    }
    ok.addEventListener('click', done)
    f.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' && ev.target.tagName === 'INPUT' && ev.target.type !== 'checkbox') {
        ev.preventDefault()
        done()
      }
    })
    d.appendChild(f)
    // the caret goes back where it was, so the next thing typed lands where the person was working
    const was = this.editor.state.selection
    d.addEventListener('close', () => {
      d.remove()
      const size = this.editor.state.doc.content.size
      this.editor.chain().focus().setTextSelection({ from: Math.min(was.from, size), to: Math.min(was.to, size) }).run()
    })
    this.host.appendChild(d)
    d.showModal()
    return d
  }

  pageSetupDialog() {
    const p = this.page()
    const body = document.createElement('div')
    body.className = 'rd-fields'
    const field = (label, input) => {
      const l = document.createElement('label')
      l.className = 'rd-field'
      const t = document.createElement('span')
      t.textContent = label
      l.append(t, input)
      body.appendChild(l)
      return input
    }
    const sel = (opts, v) => {
      const x = document.createElement('select')
      for (const [val, text] of opts) {
        const o = document.createElement('option')
        o.value = val
        o.textContent = text
        x.appendChild(o)
      }
      x.value = v
      return x
    }
    const numIn = (v) => {
      const x = document.createElement('input')
      x.type = 'number'
      x.step = '0.05'
      x.min = '0'
      x.value = String(v)
      return x
    }
    const view = field('View', sel([['pages', 'Pages'], ['pageless', 'Pageless']], p.view))
    const size = field('Paper size', sel([...Object.entries(PAPER).map(([k, v]) => [k, v.name]), ['custom', 'Custom size']], p.size))
    const w = field('Width (in)', numIn(p.w))
    const h = field('Height (in)', numIn(p.h))
    const orient = field('Orientation', sel([['portrait', 'Portrait'], ['landscape', 'Landscape']], p.orient))
    const mt = field('Top margin (in)', numIn(p.mt))
    const mb = field('Bottom margin (in)', numIn(p.mb))
    const ml = field('Left margin (in)', numIn(p.ml))
    const mr = field('Right margin (in)', numIn(p.mr))
    const color = field('Page color', Object.assign(document.createElement('input'), { type: 'color', value: p.color || '#ffffff' }))
    const theme = document.createElement('input')
    theme.type = 'checkbox'
    theme.checked = !p.color
    field('Use the theme color', theme)
    const start = field('Start page numbers at', Object.assign(numIn(p.start), { step: '1' }))
    for (const n of [view, size, w, h, orient, mt, mb, ml, mr, color, theme, start]) n.dataset.f = ''
    const sync = () => {
      const c = size.value === 'custom'
      w.disabled = h.disabled = !c
      if (!c) {
        w.value = PAPER[size.value].w
        h.value = PAPER[size.value].h
      }
    }
    size.addEventListener('change', sync)
    sync()
    const fromFields = () => ({
      view: view.value,
      size: size.value,
      w: +w.value,
      h: +h.value,
      orient: orient.value,
      mt: +mt.value,
      mb: +mb.value,
      ml: +ml.value,
      mr: +mr.value,
      color: theme.checked ? '' : color.value,
    })
    const d = this.dialog('Page setup', body, () => this.setPage({ ...fromFields(), start: Math.round(+start.value) }))
    // Set as default: the next new document opens with these sheets, as in Google Docs
    const def = document.createElement('button')
    def.type = 'button'
    def.className = 'ghost'
    def.textContent = 'Set as default'
    def.addEventListener('click', () => {
      try {
        window.localStorage.setItem('hearth.docs.defaultPage', JSON.stringify(fromFields()))
        this.setPage({ ...fromFields(), start: Math.round(+start.value) })
      } catch (_) {
        /* the browser refused: nothing is saved */
      }
      d.close()
    })
    d.querySelector('.rd-dialog-row').appendChild(def)
  }

  // a new, empty document takes the page setup the person saved with Set as default
  useDefaultPage() {
    try {
      const v = JSON.parse(window.localStorage.getItem('hearth.docs.defaultPage') || 'null')
      if (v && typeof v === 'object') this.setPage(v)
    } catch (_) {
      /* none saved */
    }
  }

  headerFooterDialog() {
    const p = this.page()
    const body = document.createElement('div')
    body.className = 'rd-fields'
    const note = document.createElement('p')
    note.className = 'muted small'
    note.textContent = 'Write {page} where the page number goes and {pages} for the number of pages.'
    body.appendChild(note)
    const field = (label, input) => {
      const l = document.createElement('label')
      l.className = 'rd-field'
      const t = document.createElement('span')
      t.textContent = label
      l.append(t, input)
      body.appendChild(l)
      return input
    }
    const text = (v) => Object.assign(document.createElement('input'), { type: 'text', value: v, maxLength: 500 })
    const check = (v) => Object.assign(document.createElement('input'), { type: 'checkbox', checked: v })
    const align = (v) => {
      const x = document.createElement('select')
      for (const a of ['left', 'center', 'right']) x.appendChild(Object.assign(document.createElement('option'), { value: a, textContent: a[0].toUpperCase() + a.slice(1) }))
      x.value = v
      return x
    }
    const got = {}
    for (const k of ['header', 'footer']) {
      const T = k[0].toUpperCase() + k.slice(1)
      got[k] = {
        text: field(T, text(p[k].text)),
        align: field(T + ' alignment', align(p[k].align)),
        diffFirst: field('Different first page', check(p[k].diffFirst)),
        first: field(T + ' on the first page', text(p[k].first)),
        oddEven: field('Different odd and even pages', check(p[k].oddEven)),
        even: field(T + ' on even pages', text(p[k].even)),
        show: field('Show the ' + k, check(!p[k].off)),
        margin: field(T + (k === 'header' ? ' margin from the top (in)' : ' margin from the bottom (in)'), Object.assign(document.createElement('input'), { type: 'number', min: '0', max: '5', step: '0.05', value: String(p[k].margin) })),
      }
      got[k].margin.dataset.f = k + '-margin'
      got[k].show.dataset.f = k + '-show'
    }
    // the margins can be for one section only: the one the cursor is in, found by the section breaks before it
    let sec = -1
    this.editor.state.doc.descendants((n, pos) => {
      if (n.type.name === 'sectionBreak' && pos < this.editor.state.selection.from) sec = pos
      return n.type.name !== 'sectionBreak'
    })
    let scope = null
    if (sec >= 0) {
      scope = field('Apply the margins to', Object.assign(document.createElement('select'), { innerHTML: '<option value="doc">The whole document</option><option value="section">This section</option>' }))
      scope.dataset.f = 'margin-scope'
    }
    this.dialog('Headers, footers and page numbers', body, () => {
      const out = {}
      const secAttrs = {}
      for (const k of ['header', 'footer']) {
        const g = got[k]
        const m = Math.max(0, Math.min(5, +g.margin.value || 0))
        out[k] = { text: g.text.value, align: g.align.value, diffFirst: g.diffFirst.checked, first: g.first.value, oddEven: g.oddEven.checked, even: g.even.value, off: !g.show.checked }
        if (scope && scope.value === 'section') secAttrs[k === 'header' ? 'hmargin' : 'fmargin'] = m
        else out[k].margin = m
      }
      this.setPage(out)
      if (Object.keys(secAttrs).length) this.setSectionAttrs(sec, secAttrs)
    })
  }

  // the quick ways to a page number: it goes where Docs puts it, and any words already there stay
  pageNumber(kind, align) {
    const b = this.page()[kind]
    const text = /\{page\}/i.test(b.text) ? b.text : (b.text ? b.text + '  ' : '') + '{page}'
    this.setPage({ [kind]: { text, align, off: false } })
  }

  columnsDialog() {
    const body = document.createElement('div')
    body.className = 'rd-fields'
    let cur = { count: 2, gap: 0.5, line: false }
    const { $from } = this.editor.state.selection
    for (let d = $from.depth; d > 0; d--) if ($from.node(d).type.name === 'columns') cur = $from.node(d).attrs
    const field = (label, input) => {
      const l = document.createElement('label')
      l.className = 'rd-field'
      const t = document.createElement('span')
      t.textContent = label
      l.append(t, input)
      body.appendChild(l)
      return input
    }
    const count = field('Columns', Object.assign(document.createElement('select'), { innerHTML: '<option value="1">1</option><option value="2">2</option><option value="3">3</option>' }))
    count.value = String(cur.count)
    const gap = field('Spacing between columns (in)', Object.assign(document.createElement('input'), { type: 'number', step: '0.05', min: '0.1', max: '2', value: String(cur.gap) }))
    const line = field('Line between columns', Object.assign(document.createElement('input'), { type: 'checkbox', checked: !!cur.line }))
    this.dialog('Columns', body, () => this.editor.chain().focus().setColumns(+count.value, { gap: Math.min(2, Math.max(0.1, +gap.value || 0.5)), line: line.checked }).run())
  }

  toolbarState() {
    if (!this.editor) return
    const tb = this.host.querySelector('.rd-toolbar')
    if (!tb) return
    const e = this.editor
    for (const b of tb.querySelectorAll('[data-active]')) {
      const cut = b.dataset.active.indexOf(':')
      const name = cut < 0 ? b.dataset.active : b.dataset.active.slice(0, cut)
      const attrs = cut < 0 ? '' : b.dataset.active.slice(cut + 1)
      b.setAttribute('aria-pressed', String(attrs ? e.isActive(name, JSON.parse(attrs)) : e.isActive(name)))
    }
    const head = tb.querySelector('[data-style]')
    if (head) {
      let v = 'p'
      for (let i = 1; i <= 6; i++) if (e.isActive('heading', { level: i })) v = 'h' + i
      const ps = e.getAttributes('paragraph').pstyle
      if (ps && v === 'p') v = ps
      head.value = v
    }
    const ff = tb.querySelector('[data-font]')
    if (ff) ff.value = e.getAttributes('textStyle').fontFamily || ''
    const sp = tb.querySelector('[data-spacing]')
    if (sp) {
      const lh = e.state.selection.$from.parent.attrs.lineHeight
      sp.value = lh && [...sp.options].some((o) => o.value === String(lh)) ? String(lh) : ''
    }
    const fs = tb.querySelector('[data-size]')
    if (fs) fs.value = (e.getAttributes('textStyle').fontSize || '').replace('pt', '')
  }

  outlineSoon() {
    if (this.outlineTimer) return
    this.outlineTimer = setTimeout(() => {
      this.outlineTimer = null
      this.outline()
    }, 300)
  }

  outline() {
    const el = this.host.querySelector('.rd-outline')
    if (!el || !this.editor) return
    el.textContent = ''
    const t = document.createElement('div')
    t.className = 'rd-outline-title'
    t.textContent = 'Outline'
    el.appendChild(t)
    const hs = headings(this.editor.state.doc, true)
    if (!hs.length) {
      const p = document.createElement('div')
      p.className = 'muted small'
      p.textContent = 'Headings you add appear here.'
      el.appendChild(p)
      return
    }
    for (const h of hs) {
      const a = document.createElement('a')
      a.href = '#'
      a.className = 'rd-ol-' + h.level
      a.textContent = h.text
      a.addEventListener('click', (ev) => {
        ev.preventDefault()
        const d = this.editor.view.nodeDOM(h.pos)
        if (d && d.scrollIntoView) d.scrollIntoView({ block: 'start', behavior: 'smooth' })
      })
      if (this.canEdit) {
        // Docs: the x on a line takes that heading out of the outline; Add to document outline puts it back
        const row = document.createElement('div')
        row.className = 'rd-ol-row'
        const x = document.createElement('button')
        x.type = 'button'
        x.className = 'ghost small rd-ol-x'
        x.textContent = '\u00d7'
        x.title = 'Remove from outline'
        x.setAttribute('aria-label', 'Remove from outline')
        x.addEventListener('click', () => this.editor.chain().focus().command(({ tr, state }) => { const n = state.doc.nodeAt(h.pos); if (!n) return false; tr.setNodeMarkup(h.pos, undefined, { ...n.attrs, outline: h.added ? null : 'off' }); return true }).run())
        row.append(a, x)
        el.appendChild(row)
      } else el.appendChild(a)
    }
  }

  // Docs, Format: put the paragraph or heading at the caret in the outline, or back in it after it was removed
  addToOutline() {
    this.editor.chain().focus().command(({ tr, state }) => {
      const $f = state.selection.$from
      const n = $f.parent
      if (n.type.name !== 'heading' && n.type.name !== 'paragraph') return false
      tr.setNodeMarkup($f.before(), undefined, { ...n.attrs, outline: n.type.name === 'heading' ? null : 'on' })
      return true
    }).run()
  }

  toggleOutline() {
    const el = this.host.querySelector('.rd-outline')
    el.hidden = !el.hidden
    for (const b of this.host.querySelectorAll('[data-active="outline-toggle"]')) b.setAttribute('aria-pressed', String(!el.hidden))
  }


  // ---- comments on selected words ----
  async loadComments() {
    const r = await json(`/comments/${this.id}`)
    if (r.status !== 200) return
    this.threads = r.json.comments || []
    this.me = r.json.me || this.me
    this.people = r.json.people || []
    this.away = r.json.away || {}
    this.drawComments()
  }

  toggleComments(show) {
    const el = this.host.querySelector('.rd-comments')
    el.hidden = show === undefined ? !el.hidden : !show
    for (const b of this.host.querySelectorAll('[data-active="comments-toggle"]')) b.setAttribute('aria-pressed', String(!el.hidden))
  }

  startComment() {
    const sel = this.editor.state.selection
    if (sel.empty) {
      this.setSaved('Select the words to comment on first')
      return
    }
    this.pendingSel = { from: sel.from, to: sel.to, quote: this.editor.state.doc.textBetween(sel.from, sel.to, ' ').slice(0, 200) }
    this.toggleComments(true)
    this.drawComments()
    const t = this.host.querySelector('.rd-new-comment textarea')
    if (t) t.focus()
  }

  async postComment(body) {
    const p = this.pendingSel
    if (!p || !body.trim()) return
    const mark = (crypto.randomUUID && crypto.randomUUID()) || 'c' + Date.now().toString(36)
    const r = await json(`/comments/${this.id}`, { anchor_kind: 'doc', anchor: { mark, quote: p.quote }, body })
    if (r.status !== 200) {
      this.setSaved(r.json.error || 'The comment was not saved')
      return
    }
    this.pendingSel = null
    // someone who may comment but not edit leaves the text alone: the comment keeps the words it was made on
    if (!this.canEdit) return this.loadComments()
    const size = this.editor.state.doc.content.size
    this.editor.chain().setTextSelection({ from: Math.min(p.from, size), to: Math.min(p.to, size) }).setMark('comment', { id: mark }).run()
    await this.loadComments()
  }

  // find the words a comment was made on when the text carries no mark for it, and select them
  selectQuote(quote) {
    if (!quote) return
    let hit = null
    this.editor.state.doc.descendants((node, pos) => {
      if (hit || !node.isTextblock) return !hit
      const i = node.textContent.indexOf(quote.slice(0, 80))
      if (i >= 0) hit = { from: pos + 1 + i, to: pos + 1 + i + Math.min(quote.length, 80) }
      return false
    })
    if (hit) {
      this.editor.chain().focus().setTextSelection(hit).scrollIntoView().run()
    }
  }

  async actOn(cid, body) {
    const r = await json(`/comments/${this.id}/${cid}`, body)
    if (r.status !== 200) this.setSaved(r.json.error || 'Not saved')
    await this.loadComments()
  }

  // a comment's words, with each @Name of a person in the organization shown as a name
  drawBody(el, text) {
    const names = (this.people || []).map((p) => p.name).sort((a, b) => b.length - a.length)
    let rest = String(text)
    while (rest) {
      let at = -1, hit = ''
      for (let i = rest.indexOf('@'); i >= 0 && at < 0; i = rest.indexOf('@', i + 1)) {
        for (const n of names) {
          const end = i + 1 + n.length
          if (rest.slice(i + 1, end).toLowerCase() === n.toLowerCase() && !/[\p{L}\p{N}_]/u.test(rest.charAt(end))) { at = i; hit = rest.slice(i, end); break }
        }
      }
      if (at < 0) { el.appendChild(document.createTextNode(rest)); return }
      if (at > 0) el.appendChild(document.createTextNode(rest.slice(0, at)))
      const b = document.createElement('b')
      b.className = 'rd-mention'
      b.textContent = hit
      el.appendChild(b)
      rest = rest.slice(at + hit.length)
    }
  }

  // typing @ in a comment box lists the people of the organization; choosing one writes their name and the person is told when it is sent
  mentionable(input, host) {
    const box = document.createElement('div')
    box.className = 'rd-mention-list'
    box.setAttribute('role', 'listbox')
    box.hidden = true
    host.appendChild(box)
    const close = () => { box.hidden = true; box.textContent = '' }
    const refresh = () => {
      const upto = input.value.slice(0, input.selectionStart == null ? input.value.length : input.selectionStart)
      const m = /(^|\s)@([^@\n]{0,40})$/.exec(upto)
      if (!m) return close()
      const q = m[2].toLowerCase()
      const list = (this.people || []).filter((p) => p.id !== this.me && p.name.toLowerCase().includes(q)).slice(0, 6)
      box.textContent = ''
      if (!list.length) return close()
      for (const p of list) {
        const o = document.createElement('button')
        o.type = 'button'
        o.className = 'ghost small rd-mention-opt'
        o.setAttribute('role', 'option')
        o.textContent = p.name
        o.addEventListener('mousedown', (ev) => ev.preventDefault())
        o.addEventListener('click', () => {
          const at = upto.length - m[2].length - 1
          input.value = input.value.slice(0, at) + '@' + p.name + ' ' + input.value.slice(upto.length)
          close()
          input.focus()
        })
        box.appendChild(o)
      }
      box.hidden = false
    }
    input.addEventListener('input', refresh)
    input.addEventListener('keyup', (ev) => { if (ev.key === 'Escape') close() })
    input.addEventListener('blur', () => setTimeout(close, 150))
  }

  // the emoji on one comment: each with its count and who gave it, pressed again to take yours off, and a button to add one
  drawReactions(x, btn2) {
    const row = document.createElement('div')
    row.className = 'rd-reacts'
    for (const r of x.reactions || []) {
      const b = document.createElement('button')
      b.type = 'button'
      b.className = 'ghost small rd-react' + (r.mine ? ' rd-react-mine' : '')
      b.setAttribute('aria-pressed', String(!!r.mine))
      b.title = (r.names || []).join(', ')
      b.setAttribute('aria-label', `${r.emoji} ${r.count}: ${(r.names || []).join(', ')}`)
      b.textContent = r.emoji + ' ' + r.count
      b.addEventListener('click', () => this.actOn(x.id, { do: 'react', emoji: r.emoji }))
      row.appendChild(b)
    }
    const add = btn2('+', () => {
      pick.hidden = !pick.hidden
    })
    add.className += ' rd-react-add'
    add.title = 'Add a reaction'
    add.setAttribute('aria-label', 'Add a reaction')
    row.appendChild(add)
    const pick = document.createElement('span')
    pick.className = 'rd-react-pick'
    pick.hidden = true
    for (const e of ['\u{1F44D}', '\u{2764}\u{FE0F}', '\u{1F389}', '\u{1F602}', '\u{1F440}', '\u{2705}', '\u{1F64F}', '\u{1F914}']) {
      const b = document.createElement('button')
      b.type = 'button'
      b.className = 'ghost small'
      b.textContent = e
      b.setAttribute('aria-label', 'React with ' + e)
      b.addEventListener('click', () => this.actOn(x.id, { do: 'react', emoji: e }))
      pick.appendChild(b)
    }
    row.appendChild(pick)
    return row
  }

  drawComments() {
    const el = this.host.querySelector('.rd-comments')
    if (!el) return
    if (!this.threads) this.threads = []
    el.textContent = ''
    const h = document.createElement('div')
    h.className = 'rd-outline-title'
    h.textContent = 'Comments'
    el.appendChild(h)
    const mk = (tag, cls, text) => {
      const n = document.createElement(tag)
      if (cls) n.className = cls
      if (text !== undefined) n.textContent = text
      return n
    }
    const btn2 = (label, fn) => {
      const b = mk('button', 'ghost small', label)
      b.type = 'button'
      b.addEventListener('click', fn)
      return b
    }
    if (this.pendingSel) {
      const f = mk('div', 'rd-new-comment')
      f.appendChild(mk('div', 'rd-quote', '\u201c' + this.pendingSel.quote + '\u201d'))
      const t = document.createElement('textarea')
      t.rows = 3
      t.placeholder = 'Comment, or @ to name someone'
      t.setAttribute('aria-label', 'Comment')
      f.appendChild(t)
      this.mentionable(t, f)
      const row = mk('div', 'row')
      row.appendChild(btn2('Comment', () => this.postComment(t.value)))
      row.appendChild(btn2('Cancel', () => { this.pendingSel = null; this.drawComments() }))
      f.appendChild(row)
      el.appendChild(f)
    }
    const roots = this.threads.filter((c) => !c.parent_id && c.anchor_kind === 'doc')
    const done = new Set(roots.filter((c) => c.resolved_at).map((c) => c.anchor.mark))
    for (const m of this.host.querySelectorAll('.rd-comment')) m.classList.toggle('rd-comment-done', done.has(m.dataset.comment))
    // search, filter by state, and minimize (Docs, View, Comments): the filter keeps what is typed and chosen across redraws
    const cq = (this.cfind || '').trim().toLowerCase(), cs = this.cstate || 'all'
    const textOf = (c) => [((c.anchor && c.anchor.quote) || ''), c.body || '', c.author_name || '', c.assignee_name || '', ...this.threads.filter((x) => x.parent_id === c.id).flatMap((x) => [x.body || '', x.author_name || ''])].join(' ').toLowerCase()
    const keep = (c) => (!cq || textOf(c).includes(cq)) && (cs !== 'mine' || (c.assignee_id && c.assignee_id === this.me))
    if (roots.length) {
      const bar = mk('div', 'rd-cfilter')
      const q = document.createElement('input')
      q.type = 'search'
      q.placeholder = 'Search comments'
      q.setAttribute('aria-label', 'Search comments')
      q.value = this.cfind || ''
      q.dataset.f = 'comment-search'
      q.addEventListener('input', () => { this.cfind = q.value; this.drawComments(); const n = this.host.querySelector('[data-f="comment-search"]'); if (n) { n.focus(); n.setSelectionRange(n.value.length, n.value.length) } })
      const st = document.createElement('select')
      st.className = 'rd-select'
      st.setAttribute('aria-label', 'Show comments')
      st.dataset.f = 'comment-state'
      for (const [v, t] of [['all', 'All comments'], ['open', 'Open only'], ['resolved', 'Resolved only'], ['mine', 'Assigned to me']]) {
        const o = document.createElement('option')
        o.value = v
        o.textContent = t
        if (v === cs) o.selected = true
        st.appendChild(o)
      }
      st.addEventListener('change', () => { this.cstate = st.value; this.drawComments() })
      const mn = btn2(this.cmin ? 'Expand comments' : 'Minimize comments', () => { this.cmin = !this.cmin; this.drawComments() })
      mn.dataset.f = 'comment-minimize'
      bar.append(q, st, mn)
      el.appendChild(bar)
    }
    const stateOk = (c) => (cs === 'open' ? !c.resolved_at : cs === 'resolved' ? !!c.resolved_at : true)
    const open = roots.filter((c) => !c.resolved_at && keep(c) && stateOk(c)), closed = roots.filter((c) => c.resolved_at && keep(c) && stateOk(c))
    if (!roots.length && !this.pendingSel) el.appendChild(mk('div', 'muted small', 'Select words and press Comment.'))
    else if (roots.length && !open.length && !closed.length) el.appendChild(mk('div', 'muted small', 'No comment matches.'))
    const draw = (c, isDone) => {
      const t = mk('div', 'rd-thread' + (isDone ? ' rd-thread-done' : '') + (this.cmin ? ' rd-thread-min' : ''))
      t.dataset.thread = c.id
      t.tabIndex = 0
      t.addEventListener('click', () => { if (this.cmin && t.classList.contains('rd-thread-min')) t.classList.remove('rd-thread-min') })
      // with a thread focused: R replies, J and K step to the next and previous thread, E resolves or reopens it, U leaves it
      t.addEventListener('keydown', (ev) => {
        if (ev.target !== t || ev.ctrlKey || ev.metaKey || ev.altKey) return
        const all = [...el.querySelectorAll('.rd-thread')], i = all.indexOf(t)
        const k = ev.key.toLowerCase()
        if (k === 'r') { const r = t.querySelector('input[aria-label="Reply"]'); if (r) { ev.preventDefault(); t.classList.remove('rd-thread-min'); r.focus() } }
        else if (k === 'j' && all[i + 1]) { ev.preventDefault(); all[i + 1].focus() }
        else if (k === 'k' && all[i - 1]) { ev.preventDefault(); all[i - 1].focus() }
        else if (k === 'e' && this.canEdit) { ev.preventDefault(); this.actOn(c.id, { do: isDone ? 'reopen' : 'resolve' }) }
        else if (k === 'u') { ev.preventDefault(); t.blur(); this.editor.commands.focus() }
      })
      const q = mk('div', 'rd-quote', '\u201c' + ((c.anchor && c.anchor.quote) || '') + '\u201d')
      q.addEventListener('click', () => {
        const m = this.host.querySelector(`.rd-comment[data-comment="${c.anchor.mark}"]`)
        if (m) return m.scrollIntoView({ block: 'center', behavior: 'smooth' })
        this.selectQuote((c.anchor && c.anchor.quote) || '')
      })
      t.appendChild(q)
      const all = [c, ...this.threads.filter((x) => x.parent_id === c.id)]
      for (const x of all) {
        const m = mk('div', 'rd-msg')
        m.appendChild(mk('b', '', x.author_name || 'Someone'))
        m.appendChild(mk('span', 'muted small', ' ' + new Date(x.created_at).toLocaleString()))
        const bd = mk('div', 'rd-cbody')
        this.drawBody(bd, x.body)
        m.appendChild(bd)
        m.appendChild(this.drawReactions(x, btn2))
        t.appendChild(m)
      }
      if (c.assignee_name) t.appendChild(mk('div', 'rd-assigned small', 'Assigned to ' + c.assignee_name))
      const row = mk('div', 'row')
      const rep = document.createElement('input')
      rep.type = 'text'
      rep.placeholder = 'Reply, or @ to name someone'
      rep.setAttribute('aria-label', 'Reply')
      rep.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' && rep.value.trim()) {
          json(`/comments/${this.id}`, { parent_id: c.id, body: rep.value }).then(() => this.loadComments())
        }
      })
      t.appendChild(rep)
      this.mentionable(rep, t)
      const note = mk('div', 'rd-assist-note muted small')
      note.setAttribute('aria-live', 'polite')
      row.appendChild(btn2('Draft a reply', () => this.draftReply(c, rep, note)))
      row.appendChild(btn2(isDone ? 'Reopen' : 'Resolve', () => this.actOn(c.id, { do: isDone ? 'reopen' : 'resolve' })))
      const sel = document.createElement('select')
      sel.className = 'rd-select'
      sel.setAttribute('aria-label', 'Assign to')
      const none = document.createElement('option')
      none.value = ''
      none.textContent = 'Assign to'
      sel.appendChild(none)
      for (const p of this.people || []) {
        const o = document.createElement('option')
        o.value = p.id
        o.textContent = p.name
        if (p.id === c.assignee_id) o.selected = true
        sel.appendChild(o)
      }
      sel.addEventListener('change', () => this.actOn(c.id, { do: 'assign', assignee_id: sel.value }))
      row.appendChild(sel)
      row.appendChild(btn2('Delete', () => this.actOn(c.id, { do: 'delete' })))
      t.appendChild(row)
      t.appendChild(note)
      return t
    }
    for (const c of open) el.appendChild(draw(c, false))
    if (closed.length) {
      el.appendChild(mk('div', 'rd-outline-title', 'Resolved'))
      for (const c of closed) el.appendChild(draw(c, true))
    }
  }

  // ---- Editing, Suggesting, Viewing ----
  setMode(mode) {
    if (!this.canEdit && mode !== 'view') mode = 'view'
    this.mode = mode
    this.editor.setEditable(mode !== 'view')
    redraw(this.editor.view)
    this.host.dataset.mode = mode
    for (const sel of this.host.querySelectorAll('[data-mode-select]')) sel.value = mode
    this.setSaved(mode === 'suggest' ? 'Suggesting: your changes are proposals' : mode === 'view' ? 'Viewing' : '')
    if (mode === 'suggest') this.toggleSuggestions(true)
  }

  toggleSuggestions(show) {
    const el = this.host.querySelector('.rd-suggest')
    el.hidden = show === undefined ? !el.hidden : !show
    for (const b of this.host.querySelectorAll('[data-active="suggest-toggle"]')) b.setAttribute('aria-pressed', String(!el.hidden))
    this.drawSuggestions()
  }

  suggestSoon() {
    if (this.sugTimer) return
    this.sugTimer = setTimeout(() => {
      this.sugTimer = null
      this.drawSuggestions()
    }, 250)
  }

  drawSuggestions() {
    const el = this.host.querySelector('.rd-suggest')
    if (!el || el.hidden || !this.editor) return
    const list = suggestions(this.editor.state.doc)
    el.textContent = ''
    const mk = (tag, cls, text) => {
      const n = document.createElement(tag)
      if (cls) n.className = cls
      if (text !== undefined) n.textContent = text
      return n
    }
    const b = (label, fn, cls) => {
      const x = mk('button', 'ghost small' + (cls ? ' ' + cls : ''), label)
      x.type = 'button'
      x.addEventListener('click', fn)
      return x
    }
    el.appendChild(mk('div', 'rd-outline-title', 'Suggestions'))
    if (!list.length) {
      el.appendChild(mk('div', 'muted small', this.mode === 'suggest' ? 'Type or delete and your changes appear here.' : 'No suggestions. Switch to Suggesting to propose changes.'))
      return
    }
    const v = () => this.editor.view
    if (this.canEdit) {
      const row = mk('div', 'row')
      row.appendChild(b('Accept all', () => resolveSuggestions(v(), 'accept', () => true), 'rd-accept-all'))
      row.appendChild(b('Reject all', () => resolveSuggestions(v(), 'reject', () => true), 'rd-reject-all'))
      el.appendChild(row)
    }
    const people = new Map()
    for (const s of list) people.set(s.by, s.name || this.names[s.by] || 'Someone')
    if (this.canEdit && people.size > 1) {
      for (const [id, name] of people) {
        const row = mk('div', 'row small')
        row.appendChild(mk('span', 'muted', name + ': '))
        row.appendChild(b('Accept', () => resolveSuggestions(v(), 'accept', (s) => s.by === id)))
        row.appendChild(b('Reject', () => resolveSuggestions(v(), 'reject', (s) => s.by === id)))
        el.appendChild(row)
      }
    }
    for (const s of list) {
      const t = mk('div', 'rd-thread rd-sug-item')
      t.dataset.sug = s.id
      t.style.borderLeft = `3px solid ${s.color}`
      const who = people.get(s.by)
      t.appendChild(mk('div', 'small', (s.kind === 'insert' ? 'Add' : 'Delete') + ' by ' + who + (s.at ? ', ' + new Date(s.at).toLocaleString() : '')))
      const q = mk('div', 'rd-quote' + (s.kind === 'delete' ? ' rd-quote-del' : ''), '\u201c' + s.text.slice(0, 160) + '\u201d')
      q.addEventListener('click', () => {
        const m = this.host.querySelector(`[data-sug="${s.id}"]`)
        if (m && m.scrollIntoView) m.scrollIntoView({ block: 'center', behavior: 'smooth' })
      })
      t.appendChild(q)
      if (this.canEdit) {
        const row = mk('div', 'row')
        row.appendChild(b('Accept', () => resolveSuggestions(v(), 'accept', (x) => x.id === s.id), 'rd-accept'))
        row.appendChild(b('Reject', () => resolveSuggestions(v(), 'reject', (x) => x.id === s.id), 'rd-reject'))
        t.appendChild(row)
      }
      el.appendChild(t)
    }
  }

  // The document as it is now, saved under a name the history can be searched by.
  async nameVersion() {
    const name = window.prompt('Name this version', '')
    if (!name || !name.trim()) return
    await this.flush()
    const r = await fetch(`/documents/${this.id}/versions`, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/x-www-form-urlencoded' }, body: 'name=' + encodeURIComponent(name.trim()) })
    this.setSaved(r.ok ? `Saved as "${name.trim()}"` : 'The version was not saved')
  }

  // A version from the history put back as one more edit, so anybody typing at the time sees it arrive and nothing is lost.
  async restoreFromHistory() {
    const m = /[?&]restore=(\d+)/.exec(window.location.search)
    if (!m || !this.canEdit) return
    const r = await json(`/documents/${this.id}/versions/${m[1]}/json`)
    if (r.status !== 200) {
      this.setSaved('That version could not be read')
      return
    }
    const doc = r.json.format === 'rich' ? JSON.parse(r.json.body) : markdownToRich(r.json.body || '')
    const node = this.editor.state.schema.nodeFromJSON(doc)
    const tr = this.editor.state.tr.replaceWith(0, this.editor.state.doc.content.size, node.content).setMeta(suggestKey, { skip: true })
    this.editor.view.dispatch(tr)
    this.setSaved(`Restored version ${m[1]}`)
    window.history.replaceState(null, '', window.location.pathname)
  }

  openFind() {
    this.findEl.hidden = false
    const i = this.findEl.querySelector('.rd-find-in')
    const sel = this.editor.state.selection
    if (!sel.empty && sel.to - sel.from < 80) i.value = this.editor.state.doc.textBetween(sel.from, sel.to)
    i.focus()
    i.select()
    i.dispatchEvent(new Event('input'))
  }

  closeFind() {
    this.findEl.hidden = true
    findSet(this.editor.view, { term: '', matches: [] })
    this.editor.commands.focus()
  }

  async addImages(files) {
    for (const f of files) {
      if (!/^image\/(png|jpeg|gif|webp)$/.test(f.type)) continue
      try {
        const up = await uploadImage(this.id, f)
        this.editor.chain().focus().setImage({ src: up.src, alt: f.name.replace(/\.[^.]+$/, '') }).run()
      } catch (err) {
        this.setSaved(err.message)
      }
    }
  }

  // replace: the picture that is selected keeps its size, crop, rotation and wrap and takes the new file
  async replaceImage(f) {
    if (!f || !/^image\/(png|jpeg|gif|webp)$/.test(f.type)) return
    try {
      const up = await uploadImage(this.id, f)
      this.editor.chain().focus().updateAttributes('image', { src: up.src, ratio: null }).run()
    } catch (err) {
      this.setSaved(err.message)
    }
  }

  pickImage(replace) {
    const i = document.createElement('input')
    i.type = 'file'
    i.accept = 'image/png,image/jpeg,image/gif,image/webp'
    i.multiple = !replace
    i.addEventListener('change', () => (replace ? this.replaceImage(i.files[0]) : this.addImages([...i.files])))
    i.click()
  }

  stop() {
    this.dead = true
    clearInterval(this.beat)
    window.removeEventListener('hearth:collab', this.onLive)
    window.removeEventListener('online', this.onOnline)
    window.removeEventListener('offline', this.onOffline)
    window.removeEventListener('pagehide', this.onHide)
    document.removeEventListener('visibilitychange', this.onVis)
    window.removeEventListener('beforeunload', this.onClose)
    window.removeEventListener('beforeprint', this.onBefore)
    window.removeEventListener('afterprint', this.onAfter)
    this.editor && this.editor.destroy()
  }
}

// the text of every footnote in the document, in order
function footnotesOf(doc) {
  const out = []
  doc.descendants((node) => {
    if (node.type.name === 'footnote') out.push(node.attrs.text || '')
    return !node.isLeaf
  })
  return out
}

// which footnote of the document the caret has just passed: the number its text carries at the foot of the page
function footnoteCount(doc, pos) {
  let n = 0
  let at = 0
  doc.descendants((node, p) => {
    if (node.type.name === 'footnote') {
      n++
      if (p < pos) at = n
    }
    return !node.isLeaf
  })
  return at || n
}

// A picture goes to the document's files and comes back as an address the page can show.
// an encrypted document keeps its pictures inside its own ciphertext, so a picture there never goes to the server's file store
let imageSink = null
export function setImageSink(f) {
  imageSink = f
}
async function uploadImage(id, file) {
  if (imageSink) return imageSink(file)
  const fd = new FormData()
  fd.append('file', file, file.name || 'picture.png')
  const r = await fetch(`/documents/${id}/files?json=1`, { method: 'POST', body: fd, credentials: 'same-origin', headers: { Accept: 'application/json' } })
  if (!r.ok) throw new Error('The picture could not be saved')
  return r.json()
}

installExtras(Session)
installParaFormat(Session)
installPageNumbers(Session)
installCover(Session)
installFonts(Session)
installToc(Session)
installPictures(Session)
installCommentX(Session)
installEditors(Session)
installPictureSearch(Session)
installPanels(Session)
installEsign(Session)
installAssist(Session)
installChords(Session)
installTools3(Session)

function btn(label, title, cmd, active) {
  const b = document.createElement('button')
  b.type = 'button'
  b.className = 'ghost small'
  b.innerHTML = label
  b.title = title
  b.setAttribute('aria-label', title)
  if (active) {
    b.dataset.active = active
    b.setAttribute('aria-pressed', 'false')
  }
  b.addEventListener('mousedown', (ev) => ev.preventDefault())
  b.addEventListener('click', cmd)
  return b
}
function select(cls, title, options, onChange) {
  const el = document.createElement('select')
  el.className = 'rd-select'
  el.title = title
  el.setAttribute('aria-label', title)
  el.setAttribute(cls, '')
  for (const [v, t] of options) {
    const o = document.createElement('option')
    o.value = v
    o.textContent = t
    el.appendChild(o)
  }
  el.addEventListener('change', () => onChange(el.value))
  return el
}

// small line icons for the table bar: a grid, with a plus, minus or arrows where the action is
const svg = (inner) => `<svg viewBox="0 0 18 18" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">${inner}</svg>`
const GRID = '<rect x="2" y="2" width="14" height="14" rx="1"/><path d="M2 9h14M9 2v14" opacity=".45"/>'
const ICON = {
  rowAbove: svg('<rect x="2" y="8" width="14" height="8" rx="1"/><path d="M9 2v4M7 4h4"/>'),
  rowBelow: svg('<rect x="2" y="2" width="14" height="8" rx="1"/><path d="M9 12v4M7 14h4"/>'),
  colLeft: svg('<rect x="8" y="2" width="8" height="14" rx="1"/><path d="M2 9h4M4 7v4"/>'),
  colRight: svg('<rect x="2" y="2" width="8" height="14" rx="1"/><path d="M12 9h4M14 7v4"/>'),
  delRow: svg('<rect x="2" y="5" width="14" height="8" rx="1"/><path d="M6 9h6"/>'),
  delCol: svg('<rect x="5" y="2" width="8" height="14" rx="1"/><path d="M9 6v6" opacity="0"/><path d="M7 9h4"/>'),
  merge: svg('<rect x="2" y="2" width="14" height="14" rx="1"/><path d="M6 9h6M8 7l-2 2 2 2M10 7l2 2-2 2"/>'),
  split: svg('<rect x="2" y="2" width="14" height="14" rx="1"/><path d="M9 2v14M5 9h2M11 9h2"/>'),
  header: svg('<rect x="2" y="2" width="14" height="14" rx="1"/><path d="M2 7h14M2 7V2h14v5" stroke-width="2.4"/>'),
  delTable: svg(GRID + '<path d="M6 6l6 6M12 6l-6 6"/>'),
}

export function toolbar(s) {
  // at phone width the three lists carry short labels so none is cut off
  const small = window.matchMedia && window.matchMedia('(max-width: 640px)').matches
  const e = () => s.editor.chain().focus()
  const tb = document.createElement('div')
  tb.className = 'rd-toolbar'
  tb.setAttribute('role', 'toolbar')
  tb.setAttribute('aria-label', 'Formatting')
  const add = (...els) => els.forEach((x) => tb.appendChild(x))
  const sep = () => {
    const x = document.createElement('span')
    x.className = 'rd-sep'
    return x
  }
  const mode = select('data-mode-select', 'Editing mode', [['edit', 'Editing'], ['suggest', 'Suggesting'], ['view', 'Viewing']], (v) => s.setMode(v))
  mode.value = 'edit'
  // Alt+/ in the Font box searches the fonts; it is the menu search anywhere else
  const fontBox = select('data-font', 'Font', [['', small ? 'Font' : 'Default font'], ...myFonts().map((f) => [f, f])], (v) => (v ? e().setFontFamily(v).run() : e().unsetFontFamily().run()))
  fontBox.addEventListener('keydown', (ev) => {
    if (ev.altKey && (ev.code === 'Slash' || ev.key === '/')) {
      ev.preventDefault()
      ev.stopPropagation()
      s.fontSearch()
    }
  })
  add(
    mode,
    sep(),
    btn('&#8630;', 'Undo (Ctrl+Z)', () => e().undo().run()),
    btn('&#8631;', 'Redo (Ctrl+Y)', () => e().redo().run()),
    sep(),
    select('data-style', 'Paragraph style', [['p', small ? 'Normal' : 'Normal text'], ['title', 'Title'], ['subtitle', 'Subtitle'], ...[1, 2, 3, 4, 5, 6].map((n) => ['h' + n, small ? 'H' + n : 'Heading ' + n])], (v) => (v === 'p' ? e().setParagraph().setParaFormat({ pstyle: null }).run() : v === 'title' || v === 'subtitle' ? e().setParagraph().setParaFormat({ pstyle: v }).run() : e().setParaFormat({ pstyle: null }).toggleHeading({ level: +v[1] }).run())),
    fontBox,
    select('data-spacing', 'Line spacing', [['', 'Spacing'], ['1', 'Single'], ['1.15', '1.15'], ['1.5', '1.5'], ['2', 'Double'], ['2.5', '2.5'], ['3', 'Triple']], (v) => e().setParaFormat({ lineHeight: v ? +v : null }).run()),
    btn('1', 'Line spacing: single', () => e().setParaFormat({ lineHeight: null }).run()),
    btn('1.15', 'Line spacing: 1.15', () => e().setParaFormat({ lineHeight: 1.15 }).run()),
    btn('1.5', 'Line spacing: 1.5', () => e().setParaFormat({ lineHeight: 1.5 }).run()),
    btn('2', 'Line spacing: double', () => e().setParaFormat({ lineHeight: 2 }).run()),
    btn('Custom', 'Custom spacing', () => s.spacingDialog()),
    btn('Keep', 'Keep with next', () => e().setParaFormat({ keepNext: s.editor.getAttributes('paragraph').keepNext || s.editor.getAttributes('heading').keepNext ? null : true }).run()),
    btn('Lines', 'Keep lines together', () => e().setParaFormat({ keepLines: s.editor.getAttributes('paragraph').keepLines || s.editor.getAttributes('heading').keepLines ? null : true }).run()),
    btn('Single', 'Prevent single lines', () => e().setParaFormat({ singles: s.editor.getAttributes('paragraph').singles || s.editor.getAttributes('heading').singles ? null : true }).run()),
    btn('Border', 'Paragraph borders and shading', () => s.paraBorderDialog()),
    btn('Reset', 'Reset borders and color', () => s.resetParaBorders()),
    btn('+', 'Add space before paragraph', () => e().setParaFormat({ spaceBefore: 12 }).run()),
    btn('-', 'Remove space before paragraph', () => e().setParaFormat({ spaceBefore: null }).run()),
    btn('+', 'Add space after paragraph', () => e().setParaFormat({ spaceAfter: 12 }).run()),
    btn('-', 'Remove space after paragraph', () => e().setParaFormat({ spaceAfter: null }).run()),
    select('data-size', 'Font size', [['', 'Size'], ...SIZES.map((n) => [String(n), String(n)])], (v) => (v ? e().setFontSize(v + 'pt').run() : e().unsetFontSize().run())),
    sep(),
    btn('<b>B</b>', 'Bold (Ctrl+B)', () => e().toggleBold().run(), 'bold'),
    btn('<i>I</i>', 'Italic (Ctrl+I)', () => e().toggleItalic().run(), 'italic'),
    btn('<u>U</u>', 'Underline (Ctrl+U)', () => e().toggleUnderline().run(), 'underline'),
    btn('<s>S</s>', 'Strikethrough (Ctrl+Shift+X)', () => e().toggleStrike().run(), 'strike'),
    btn('Small caps', 'Small caps', () => e().toggleSmallCaps().run(), 'smallCaps'),
    btn('Aa', 'Capitalization: lowercase', () => e().changeCase('lower').run()),
    btn('AA', 'Capitalization: UPPERCASE', () => e().changeCase('upper').run()),
    btn('Ab', 'Capitalization: Title Case', () => e().changeCase('title').run()),
    btn('A&#8943;A', 'Letter spacing', () => s.letterSpacingDialog()),
    ...WEIGHTS.map(([w, n]) => btn(n, 'Font weight: ' + n, () => s.setWeight(w))),
    btn('Find font', 'Search fonts (Alt+/ in the Font box)', () => s.fontSearch()),
    btn('More fonts', 'More fonts', () => s.moreFonts()),
    btn('x<sup>2</sup>', 'Superscript (Ctrl+.)', () => e().toggleSuperscript().run(), 'superscript'),
    btn('x<sub>2</sub>', 'Subscript (Ctrl+,)', () => e().toggleSubscript().run(), 'subscript'),
    sep(),
  )
  const color = document.createElement('input')
  color.type = 'color'
  color.title = 'Text color'
  color.setAttribute('aria-label', 'Text color')
  color.className = 'rd-color'
  color.value = '#000000'
  color.addEventListener('input', () => e().setColor(color.value).run())
  const hl = document.createElement('input')
  hl.type = 'color'
  hl.title = 'Highlight color'
  hl.setAttribute('aria-label', 'Highlight color')
  hl.className = 'rd-color'
  hl.value = '#ffff00'
  hl.addEventListener('input', () => e().setHighlight({ color: hl.value }).run())
  add(
    color,
    hl,
    btn('Clear', 'Clear formatting (Ctrl+\\)', () => e().unsetAllMarks().clearNodes().run()),
    sep(),
    btn('&#8676;', 'Align left (Ctrl+Shift+L)', () => e().setTextAlign('left').run(), 'textAlign:{"textAlign":"left"}'),
    btn('&#8801;', 'Center (Ctrl+Shift+E)', () => e().setTextAlign('center').run(), 'textAlign:{"textAlign":"center"}'),
    btn('&#8677;', 'Align right (Ctrl+Shift+R)', () => e().setTextAlign('right').run(), 'textAlign:{"textAlign":"right"}'),
    btn('&#9776;', 'Justify (Ctrl+Shift+J)', () => e().setTextAlign('justify').run(), 'textAlign:{"textAlign":"justify"}'),
    sep(),
    btn('&bull;&#8239;&#8801;', 'Bulleted list (Ctrl+Shift+8)', () => e().toggleBulletList().run(), 'bulletList'),
    btn('1.&#8239;&#8801;', 'Numbered list (Ctrl+Shift+7)', () => e().toggleOrderedList().run(), 'orderedList'),
    btn('&#9745;', 'Checklist (Ctrl+Shift+9)', () => e().toggleTaskList().run(), 'taskList'),
    btn('&rarr;', 'Increase indent (Ctrl+], or Tab in a list)', () => (s.editor.isActive('listItem') ? e().sinkListItem('listItem').run() : e().changeIndent(0.5).run())),
    btn('&larr;', 'Decrease indent (Ctrl+[, or Shift+Tab in a list)', () => (s.editor.isActive('listItem') ? e().liftListItem('listItem').run() : e().changeIndent(-0.5).run())),
    sep(),
    btn('Link', 'Insert link (Ctrl+K)', () => s.linkDialog(), 'link'),
    btn('Date chip', 'Insert a date chip', () => s.insertDateChip()),
    btn('Dropdown chip', 'Insert a dropdown chip', () => s.insertDropdownChip()),
    btn('Variable chip', 'Insert a variable chip', () => s.insertVariableChip()),
    btn('Place chip', 'Insert a place chip', () => s.insertPlaceChip()),
    btn('Event chip', 'Insert an event from your calendar', () => s.insertEventChip()),
    btn('Link chip', 'Insert a chip for a GitHub, Jira, Asana, Salesforce or Drive item', () => s.insertLinkChip()),
    btn('Equation', 'Insert an equation', () => s.equationDialog()),
    btn('Blocks', 'Building blocks', () => s.blocksDialog()),
    btn('Caption', 'Caption the paragraph: Figure or Table', () => s.captionDialog()),
    btn('Cross-ref', 'Insert a cross-reference to a caption', () => s.crossRefDialog()),
    btn('Sources', 'Sources and citations', () => s.sourcesDialog()),
    btn('Bibliography', 'Insert the bibliography', () => e().insertBibliography().run()),
    btn('Linked', 'Link a Sheets range or a Slides slide', () => s.linkedDialog()),
    btn('Drawing', 'Insert a drawing', () => s.drawingDialog()),
    btn('Video', 'Insert a video', () => s.videoDialog()),
    btn('Audio', 'Insert audio narration', () => s.insertAudio()),
    btn('Record', 'Record a video into the document', () => s.recordDialog()),
    btn('Email', 'Email this document', () => s.emailDialog()),
    btn('Gallery', 'Template gallery', () => s.galleryDialog()),
    btn('Keys', 'Keyboard shortcuts (Ctrl+/)', () => s.shortcutsDialog()),
    btn('Spelling', 'Spelling and grammar check, and your dictionary', () => s.spellingDialog()),
    btn('Translate', 'Translate document', () => s.translateDialog()),
    btn('Write', 'Help me write', () => s.assistPanel()),
    (() => {
      const b = btn('Compose', 'Smart Compose', () => s.toggleCompose(), 'compose-toggle')
      b.setAttribute('aria-pressed', String(composeOn()))
      return b
    })(),
    (() => {
      const b = btn('Voice', 'Voice typing (Ctrl+Shift+S)', () => s.toggleVoice(), 'voice-toggle')
      b.setAttribute('aria-pressed', 'false')
      return b
    })(),
    btn('Define', 'Define the selected word', () => s.definePanel()),
    btn('Generate', 'Generate an image', () => s.imagePanel()),
    btn('Web pictures', 'Search the web for pictures', () => s.pictureSearch()),
    btn('Sheet', 'Sheet from a prompt', () => s.makeFromPrompt()),
    btn('Slides', 'Presentation from a prompt', () => s.makeFromPrompt()),
    btn('Listen', 'Listen to this tab', () => s.listenPanel(false)),
    btn('Listen summary', 'Listen to document summary', () => s.listenPanel(true)),
    btn('Notes', 'Notes beside the document', () => s.notesPanel()),
    btn('Meeting notes', 'Meeting notes from a calendar event', () => s.meetingNotesPanel()),
    btn('Meet', 'Meet beside the document', () => s.meetPanel()),
    btn('eSignature', 'Request signatures (eSignature)', () => s.esignPanel()),
    btn('Signature field', 'Insert a signature field', () => s.insertSignField('signature')),
    btn('Initials field', 'Insert an initials field', () => s.insertSignField('initials')),
    btn('Name field', 'Insert a name field', () => s.insertSignField('name')),
    btn('Text field', 'Insert a text field for a signer', () => s.insertSignField('text')),
    btn('Date signed field', 'Insert a date signed field', () => s.insertSignField('date')),
    btn('Web', 'Publish to the web and sharing limits', () => s.webDialog()),
    btn('Accessibility', 'Accessibility checker', () => s.a11yDialog()),
    btn('Bookmark', 'Insert a bookmark', () => s.bookmarkDialog()),
    btn('Tab', 'Add a document tab', () => s.addTab('')),
    btn('List style', 'List style and start at', () => s.listStyleDialog()),
    btn('Styles', 'Paragraph styles: update to match, defaults', () => s.stylesDialog()),
    btn('Preferences', 'Autocorrect preferences', () => s.autocorrectDialog()),
    btn('Image', 'Insert image', () => s.pickImage()),
    btn('Outline', 'Show or hide the outline', () => s.toggleOutline(), 'outline-toggle'),
    btn('Comment', 'Comment on the selected words (Ctrl+Alt+M)', () => s.startComment()),
    btn('Comments', 'Show or hide the comments', () => s.toggleComments(), 'comments-toggle'),
    btn('Suggestions', 'Show or hide the suggestions', () => s.toggleSuggestions(), 'suggest-toggle'),
    btn('Find', 'Find and replace (Ctrl+H)', () => s.openFind()),
    btn('Name version', 'Save the document as a named version', () => s.nameVersion()),
    btn('History', 'Version history', () => { window.location.href = `/documents/${s.id}/history` }),
    btn('Activity', 'Activity on this document', () => { window.location.href = `/documents/${s.id}/activity` }),
    btn('Fold', 'Collapse all headings (pageless)', () => e().foldAll(0, true).run()),
    btn('Unfold', 'Expand all headings (pageless)', () => e().foldAll(0, false).run()),
    btn('Outline+', 'Add to document outline', () => s.addToOutline()),
    btn('Contents', 'Insert a table of contents', () => s.tocDialog(true)),
    btn('Contents options', 'Table of contents options', () => s.tocDialog(false)),
    btn('Page setup', 'Page setup', () => s.pageSetupDialog()),
    btn('Import', 'Import a file as a new document', () => s.pickImport()),
    btn('Print', 'Print (Ctrl+P)', () => s.print()),
    btn('.docx', 'Download as Word (.docx)', () => s.download('docx')),
    btn('.odt', 'Download as OpenDocument (.odt)', () => s.download('odt')),
    btn('.rtf', 'Download as Rich Text (.rtf)', () => s.download('rtf')),
    btn('.epub', 'Download as EPUB (.epub)', () => s.download('epub')),
    btn('.html', 'Download as web page (.html)', () => s.download('html')),
    btn('.md', 'Download as Markdown (.md)', () => s.download('md')),
    btn('.txt', 'Download as plain text (.txt)', () => s.download('txt')),
    btn('.pdf', 'Download as PDF (.pdf)', () => s.download('pdf')),
    btn('Pages', 'Switch between pages and pageless', () => s.togglePages()),
    btn('Zoom in', 'Zoom in', () => s.stepZoom(1)),
    btn('Zoom out', 'Zoom out', () => s.stepZoom(-1)),
    btn('Fit', 'Zoom to fit the width', () => s.setZoom('fit')),
    btn('100%', 'Zoom to 100%', () => s.setZoom(1)),
    btn('Full', 'Full screen', () => s.fullScreen()),
    btn('Finder', 'Search the menus (Alt+/)', () => s.finder && s.finder()),
    btn('Make a copy', 'Make a copy', () => s.makeCopy()),
    btn('Editors', 'Show editors on the selected words', () => s.showEditors()),
    btn('Camera', 'Take a photo', () => s.cameraPicture()),
    btn('Cover', 'Insert a cover image', () => s.pickCover()),
    btn('Draw cover', 'Draw a cover image', () => s.drawCover()),
    btn('No cover', 'Remove the cover image', () => s.removeCover()),
    btn('Style', 'Writing style and sources', () => s.assistPanel()),
    btn('Improve', 'Improve the document', () => s.assistPanel()),
    btn('Paste style', 'Paste and match my writing style', () => s.pasteMatchStyle()),
    btn('Offline', 'Keep available offline', () => s.togglePinned()),
    btn('Special', 'Special characters and emoji', () => s.specialCharsDialog()),
    btn('Paint', 'Paint format', () => s.paintFormat()),
    btn('LTR', 'Text direction: left to right', () => s.setDirection('ltr')),
    btn('RTL', 'Text direction: right to left', () => s.setDirection('rtl')),
    btn('Watermark', 'Watermark', () => s.watermarkDialog()),
    btn('Leader none', 'Tab leader: none', () => e().setTabLeader('none').run()),
    btn('Leader dots', 'Tab leader: dots', () => e().setTabLeader('dots').run()),
    btn('Leader dashes', 'Tab leader: dashes', () => e().setTabLeader('dashes').run()),
    btn('Leader line', 'Tab leader: line', () => e().setTabLeader('line').run()),
    btn('Compact', 'Compact controls (Ctrl+Shift+F)', () => s.compact()),
    btn('Lines', 'Line numbers', () => s.lineNumbersDialog()),
    btn('Ruler', 'Show or hide the ruler', () => s.toggleRuler()),
    btn('&para;', 'Show or hide non-printing characters', () => s.toggleMarks()),
    btn('Headers', 'Headers, footers and page numbers', () => s.headerFooterDialog()),
    btn('Numbers', 'Page numbers', () => s.pageNumbersDialog()),
    btn('No numbers', 'Remove page numbers', () => s.removePageNumbers()),
    btn('Count', 'Page count', () => s.insertPageCount()),
    btn('No header', 'Remove header', () => s.setBarShown('header', false)),
    btn('No footer', 'Remove footer', () => s.setBarShown('footer', false)),
    btn('Header on', 'Insert header', () => s.setBarShown('header', true)),
    btn('Footer on', 'Insert footer', () => s.setBarShown('footer', true)),
    btn('No. top', 'Page number, top right', () => s.pageNumber('header', 'right')),
    btn('No. bottom', 'Page number, bottom center', () => s.pageNumber('footer', 'center')),
    btn('Footnote', 'Insert footnote (Ctrl+Alt+F)', () => s.addFootnote()),
    btn('Page break', 'Insert page break (Ctrl+Enter)', () => e().insertPageBreak().run()),
    btn('Section break', 'Insert section break (next page)', () => e().insertSectionBreak().run()),
    btn('Col. break', 'Insert column break', () => e().insertColumnBreak().run()),
    btn('1 col', 'One column', () => e().setColumns(1).run()),
    btn('2 col', 'Two columns', () => e().setColumns(2).run()),
    btn('3 col', 'Three columns', () => e().setColumns(3).run()),
    btn('Columns', 'Column spacing and line', () => s.columnsDialog()),
    btn('25%', 'Picture width 25%', () => e().updateAttributes('image', { width: '25%' }).run()),
    btn('50%', 'Picture width 50%', () => e().updateAttributes('image', { width: '50%' }).run()),
    btn('100%', 'Picture width 100%', () => e().updateAttributes('image', { width: '100%' }).run()),
    btn('Alt', 'Describe the picture for screen readers', () => {
      const a = s.editor.getAttributes('image')
      const t = window.prompt('Describe the picture', a.alt || '')
      if (t !== null) e().updateAttributes('image', { alt: t }).run()
    }),
    btn('&#8213;', 'Horizontal line', () => e().setHorizontalRule().run()),
    btn('&ldquo;&rdquo;', 'Quote', () => e().toggleBlockquote().run(), 'blockquote'),
    btn('&lt;/&gt;', 'Code block', () => e().toggleCodeBlock().run(), 'codeBlock'),
    sep(),
    btn('Table', 'Insert table', () => e().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()),
    btn(ICON.rowAbove, 'Insert row above', () => e().addRowBefore().run()),
    btn(ICON.rowBelow, 'Add row below', () => e().addRowAfter().run()),
    btn(ICON.colLeft, 'Insert column left', () => e().addColumnBefore().run()),
    btn(ICON.colRight, 'Add column right', () => e().addColumnAfter().run()),
    btn(ICON.delRow, 'Delete row', () => e().deleteRow().run()),
    btn(ICON.delCol, 'Delete column', () => e().deleteColumn().run()),
    btn(ICON.merge, 'Merge cells', () => e().mergeCells().run()),
    btn(ICON.split, 'Split cell', () => e().splitCell().run()),
    btn(ICON.header, 'Toggle header row', () => e().toggleHeaderRow().run()),
    btn(ICON.delTable, 'Delete table', () => e().deleteTable().run()),
    btn('Borders', 'Table borders and shading', () => s.tableStyleDialog()),
    btn('Sort A-Z', 'Sort the table by this column, A to Z', () => e().sortTable('asc').run()),
    btn('Sort Z-A', 'Sort the table by this column, Z to A', () => e().sortTable('desc').run()),
    btn('Even cols', 'Distribute columns evenly', () => e().distributeColumns().run()),
    btn('Even rows', 'Distribute rows evenly', () => e().distributeRows().run()),
    btn('Pin', 'Pin the header row', () => e().togglePinHeader().run()),
    btn('Row up', 'Move row up', () => e().moveRow('up').run()),
    btn('Row down', 'Move row down', () => e().moveRow('down').run()),
    btn('Col left', 'Move column left', () => e().moveColumn('left').run()),
    btn('Col right', 'Move column right', () => e().moveColumn('right').run()),
    btn('Picture', 'Picture options: crop, rotate, wrap, border', () => s.imageDialog()),
    btn('Rotate', 'Rotate the picture 90 degrees', () => s.rotateImage(90)),
    btn('Copy pictures', 'Copy the pictures in the selection (up to 50)', () => s.copyPictures()),
  )
  return tb
}

// The controls toolbar() makes are laid out the way Docs does: a menu bar, one compact row of icons, and a bar for tables that shows only inside one.
// Every control keeps its title, shortcut and behavior; the menus only decide where it sits.
export function arrange(flat, s) {
  const HC = window.HearthChrome
  const el = HC.el
  const pool = new Map()
  for (const n of flat.querySelectorAll('button, select, input')) {
    const k = n.tagName === 'SELECT' ? '#' + [...n.attributes].map((a) => a.name).find((a) => a.startsWith('data-')) : n.type === 'color' ? '#' + n.title : n.title
    pool.set(k, n)
  }
  const all = new Map(pool)
  const take = (k) => {
    const n = pool.get(k)
    pool.delete(k)
    return n
  }
  const root = el('div', 'rd-toolbar rd-tools hc-chrome')
  const menubar = el('div', 'hc-menubar')
  const kit = HC.menus({ canEdit: () => true })
  // a control the editor made, as a menu row: the name and the shortcut are in its title
  const nodeRow = (panel, n, path) => {
    if (!n) return
    if (n.tagName === 'SELECT') return kit.selSub(panel, (n.getAttribute('data-hc-name') || n.getAttribute('aria-label') || n.title || '').replace(/\s*\(.*\)$/, ''), n, path)
    if (n.tagName === 'INPUT') return kit.node(panel, n, (n.title || '').replace(/\s*\(.*\)$/, ''), '', path)
    const [label, key] = HC.split(n.getAttribute('data-hc-name') ? n.getAttribute('data-hc-name') : n.title)
    return kit.row(panel, label, key || n.getAttribute('data-tipkey') || '', () => n.click(), true, path)
  }
  // a second way to a toolbar control: a row that presses it
  const proxy = (panel, k, path, label) => {
    const n = all.get(k)
    if (!n) return
    const [l, key] = HC.split(k)
    kit.row(panel, label || l, key, () => n.click(), true, path)
  }
  if (s.sealedMode) {
    // an encrypted document is closed to everything that needs the server to read it, so those controls are not offered
    const BLOCKED = ['Import a file', 'Download as Word', 'Download as OpenDocument', 'Download as Rich Text', 'Download as EPUB', 'Download as PDF', 'Activity on this document', 'Version history', 'Save the document as a named version', 'Make a copy', 'Keep available offline', 'Email this document', 'Publish to the web', 'Template gallery', 'Translate', 'Help me write', 'Smart Compose', 'Voice typing', '@audio', 'Notes beside', 'Meeting notes', 'Meet beside', 'Request signatures', 'Generate an image', 'Sheet from a prompt', 'Presentation from a prompt', 'Insert audio', 'Record a video', 'Link a Sheets range', 'Insert an event from your calendar', 'Insert a chip for a GitHub', 'Show or hide the comments', 'Show or hide the suggestions', 'Insert a signature field', 'Insert an initials field', 'Insert a name field', 'Insert a text field for a signer', 'Insert a date signed field', 'Building blocks', 'Comment', 'Suggestions', 'Listen', 'Define the selected word', '.docx', '.pdf', 'Email']
    for (const k of [...pool.keys()]) if (BLOCKED.some((b) => k.startsWith(b))) pool.delete(k)
    for (const k of [...all.keys()]) if (BLOCKED.some((b) => k.startsWith(b))) all.delete(k)
    s.blockedMenu = BLOCKED
  }
  const menus = [
    ['File', ['Import a file as a new document', '|', 'Download as Word (.docx)', 'Download as OpenDocument (.odt)', 'Download as Rich Text (.rtf)', 'Download as EPUB (.epub)', 'Download as web page (.html)', 'Download as Markdown (.md)', 'Download as plain text (.txt)', 'Download as PDF (.pdf)', '|', 'Save the document as a named version', 'Version history', 'Show editors on the selected words', 'Activity on this document', '|', 'Make a copy', 'Keep available offline', 'Keep available offline', 'Email this document', 'Publish to the web and sharing limits', '|', 'Template gallery', '|', 'Page setup', 'Print (Ctrl+P)']],
    ['Edit', ['Find and replace (Ctrl+H)', '|', 'Clear formatting (Ctrl+\\)', 'Paint format', 'Paste and match my writing style', '|', 'Copy the pictures in the selection (up to 50)']],
    ['View', ['Show or hide the outline', 'Show or hide the comments', 'Show or hide the suggestions', '|', 'Switch between pages and pageless', 'Collapse all headings (pageless)', 'Expand all headings (pageless)', 'Show or hide the ruler', 'Show or hide non-printing characters', '|', 'Zoom in', 'Zoom out', 'Zoom to fit the width', 'Zoom to 100%', '|', 'Full screen', 'Compact controls (Ctrl+Shift+F)']],
    ['Insert', ['Take a photo', 'Insert a cover image', 'Draw a cover image', 'Remove the cover image', '|', 'Add to document outline', 'Insert table', 'Insert a table of contents', 'Table of contents options', '|', 'Insert a bookmark', 'Add a document tab', '|', 'Insert a date chip', 'Insert a dropdown chip', 'Insert a variable chip', 'Insert a place chip', 'Insert an event from your calendar', 'Insert a chip for a GitHub, Jira, Asana, Salesforce or Drive item', 'Insert an equation', 'Building blocks', '|', 'Caption the paragraph: Figure or Table', 'Insert a cross-reference to a caption', 'Sources and citations', 'Insert the bibliography', '|', 'Insert a drawing', 'Generate an image', 'Sheet from a prompt', 'Presentation from a prompt', 'Search the web for pictures', 'Link a Sheets range or a Slides slide', 'Insert a video', 'Record a video into the document', 'Insert audio narration', '|', 'Insert footnote (Ctrl+Alt+F)', 'Insert page break (Ctrl+Enter)', 'Insert section break (next page)', 'Insert column break', '|', 'Headers, footers and page numbers', 'Page numbers', 'Page number, top right', 'Page number, bottom center', 'Page count', 'Remove page numbers', '|', 'Insert header', 'Insert footer', 'Remove header', 'Remove footer', '|', 'Horizontal line', 'Quote', 'Code block', '|', 'Insert a signature field', 'Insert an initials field', 'Insert a name field', 'Insert a text field for a signer', 'Insert a date signed field', '|', 'Special characters and emoji', 'Watermark', '|', 'Describe the picture for screen readers', 'Picture options: crop, rotate, wrap, border', 'Rotate the picture 90 degrees']],
    ['Format', ['List style and start at', 'Paragraph styles: update to match, defaults', '|', 'One column', 'Two columns', 'Three columns', 'Column spacing and line', '|', 'Line spacing: single', 'Line spacing: 1.15', 'Line spacing: 1.5', 'Line spacing: double', 'Custom spacing', 'Add space before paragraph', 'Remove space before paragraph', 'Add space after paragraph', 'Remove space after paragraph', '|', 'Keep with next', 'Keep lines together', 'Prevent single lines', 'Paragraph borders and shading', 'Reset borders and color', '|', 'Strikethrough (Ctrl+Shift+X)', 'Small caps', 'Capitalization: lowercase', 'Capitalization: UPPERCASE', 'Capitalization: Title Case', 'Letter spacing', '@weight', 'Search fonts (Alt+/ in the Font box)', 'More fonts', 'Superscript (Ctrl+.)', 'Subscript (Ctrl+,)', '|', 'Increase indent (Ctrl+], or Tab in a list)', 'Decrease indent (Ctrl+[, or Shift+Tab in a list)', '|', 'Text direction: left to right', 'Text direction: right to left', '|', 'Tab leader: none', 'Tab leader: dots', 'Tab leader: dashes', 'Tab leader: line', '|', 'Picture width 25%', 'Picture width 50%', 'Picture width 100%']],
    ['Tools', ['Spelling and grammar check, and your dictionary', 'Translate document', 'Help me write', 'Writing style and sources', 'Improve the document', 'Smart Compose', 'Voice typing (Ctrl+Shift+S)', 'Define the selected word', '@audio', '|', 'Notes beside the document', 'Meeting notes from a calendar event', 'Meet beside the document', 'Request signatures (eSignature)', '|', 'Keyboard shortcuts (Ctrl+/)', 'Accessibility checker', 'Autocorrect preferences', 'Line numbers', 'Search the menus (Alt+/)']],
    ['Extensions', []],
  ]
  let scripts = null
  const EXTRA = {
    Extensions: (p, path) => {
      if (!window.HearthScripts) return
      scripts = window.HearthScripts.attach({ docId: s.id, kind: 'doc', canEdit: s.canEdit, getTab: () => '', getSelection: () => { const ed = s.editor; if (!ed || !ed.state) return ''; const { from, to } = ed.state.selection; return JSON.stringify({ from, to }) } })
      scripts.buildMenu(kit, p, path)
    },
    Tools: (p, path) => {
      kit.row(p, 'Input tools', 'Ctrl+Shift+K', () => { if (window.HearthInput) window.HearthInput.openPanel(null) }, false, path)
    },
    Edit: (p, path) => {
      proxy(p, 'Undo (Ctrl+Z)', path)
      proxy(p, 'Redo (Ctrl+Y)', path)
      kit.sep(p)
    },
    Format: (p, path) => {
      for (const k of ['Bold (Ctrl+B)', 'Italic (Ctrl+I)', 'Underline (Ctrl+U)', 'Strikethrough (Ctrl+Shift+X)', 'Superscript (Ctrl+.)', 'Subscript (Ctrl+,)']) proxy(p, k, path)
      kit.sep(p)
      kit.sub(p, 'Align and indent', (sp, q) => {
        for (const k of ['Align left (Ctrl+Shift+L)', 'Center (Ctrl+Shift+E)', 'Align right (Ctrl+Shift+R)', 'Justify (Ctrl+Shift+J)']) proxy(sp, k, q)
        kit.sep(sp)
        proxy(sp, 'Increase indent (Ctrl+], or Tab in a list)', q, 'Increase indent')
        proxy(sp, 'Decrease indent (Ctrl+[, or Shift+Tab in a list)', q, 'Decrease indent')
      }, path)
      kit.sub(p, 'Bullets and numbering', (sp, q) => {
        for (const k of ['Bulleted list (Ctrl+Shift+8)', 'Numbered list (Ctrl+Shift+7)', 'Checklist (Ctrl+Shift+9)']) proxy(sp, k, q)
      }, path)
      kit.sep(p)
    },
    Insert: (p, path) => {
      proxy(p, 'Insert image', path, 'Image')
      proxy(p, 'Insert link (Ctrl+K)', path, 'Link')
      proxy(p, 'Comment on the selected words (Ctrl+Alt+M)', path, 'Comment')
      kit.sep(p)
    },
  }
  const toolsPanel = { p: null, path: 'Tools' }
  if (s.sealedMode) for (const m of menus) m[1] = m[1].filter((x) => x === '|' || !s.blockedMenu.some((b) => x.startsWith(b)))
  const menuDefs = menus.map(([name, keys]) => [
    name,
    (p, path) => {
      if (EXTRA[name]) EXTRA[name](p, path)
      if (name === 'Tools') { toolsPanel.p = p; toolsPanel.path = path }
      for (const k of keys) {
        if (k === '|') kit.sep(p)
        // Docs puts reading aloud under Tools, Audio
        else if (k === '@weight') {
          kit.sub(p, 'Font weight', (sp, q) => {
            for (const [, n] of WEIGHTS) nodeRow(sp, take('Font weight: ' + n), q)
          }, path)
        }
        else if (k === '@audio') {
          kit.sub(p, 'Audio', (sp, q) => {
            nodeRow(sp, take('Listen to this tab'), q)
            nodeRow(sp, take('Listen to document summary'), q)
          }, path)
        }
        else nodeRow(p, take(k), path)
      }
    },
  ])
  kit.mount(menubar, menuDefs, { f: 0, e: 1, v: 2, i: 3, o: 4, t: 5, n: 6 })
  s.finder = () => kit.openFinder(kit.findBtn)
  // ---- the toolbar: flat icons, styled dropdowns, a tooltip with the key ----
  const tb = HC.toolbar('Formatting')
  const sep = () => tb.appendChild(HC.sep())
  // a toolbar button for a control: restyle the node if no menu took it, else press it from a new button
  const tbBtn = (k, icon, opt) => {
    let n = pool.get(k)
    if (n) {
      take(k)
      HC.flat(n, { icon, ...(opt || {}) })
      tb.appendChild(n)
      return n
    }
    n = all.get(k)
    if (!n) return null
    const [name, key] = HC.split(k)
    const b = HC.btn({ icon, tip: name, key, run: () => n.click() })
    b.setAttribute('data-hc-name', name)
    if (n.dataset.active) b.dataset.active = n.dataset.active
    tb.appendChild(b)
    return b
  }
  const selBtn = (k, o) => {
    const n = take(k)
    if (!n) return null
    tb.appendChild(n)
    return HC.adopt(n, o)
  }
  tbBtn('Undo (Ctrl+Z)', 'undo')
  tbBtn('Redo (Ctrl+Y)', 'redo')
  tbBtn('Print (Ctrl+P)', 'print')
  tbBtn('Paint format', 'paint')
  const zsel = s.host.querySelector('.rd-zoomsel')
  if (zsel) {
    const lbl = zsel.closest('.rd-zoomlbl')
    tb.appendChild(zsel)
    HC.adopt(zsel, { tip: 'Zoom', width: '5.2rem' })
    if (lbl) lbl.hidden = true
  }
  sep()
  selBtn('#data-style', { tip: 'Styles', width: '7.4rem', skipFirst: false })
  sep()
  selBtn('#data-font', { tip: 'Font', width: '7.8rem', fontFace: true })
  sep()
  const sz = take('#data-size')
  if (sz) {
    tb.appendChild(sz)
    tb.appendChild(HC.stepper(sz, { tip: 'Font size', start: 11 }).el)
  }
  sep()
  tbBtn('Bold (Ctrl+B)', 'bold')
  tbBtn('Italic (Ctrl+I)', 'italic')
  tbBtn('Underline (Ctrl+U)', 'underline')
  for (const [k, icon, tip] of [['#Text color', 'textcolor', 'Text color'], ['#Highlight color', 'highlight', 'Highlight color']]) {
    const n = take(k)
    if (n) tb.appendChild(HC.color(n, { icon, tip }))
  }
  sep()
  tbBtn('Insert link (Ctrl+K)', 'link')
  tbBtn('Comment on the selected words (Ctrl+Alt+M)', 'comment')
  tbBtn('Insert image', 'image')
  tbBtn('Listen to this tab', 'audio')
  sep()
  tbBtn('Align left (Ctrl+Shift+L)', 'alignl')
  tbBtn('Center (Ctrl+Shift+E)', 'alignc')
  tbBtn('Align right (Ctrl+Shift+R)', 'alignr')
  tbBtn('Justify (Ctrl+Shift+J)', 'justify')
  selBtn('#data-spacing', { tip: 'Line and paragraph spacing', icon: 'spacing', skipFirst: false })
  sep()
  tbBtn('Checklist (Ctrl+Shift+9)', 'checklist')
  tbBtn('Bulleted list (Ctrl+Shift+8)', 'ul')
  tbBtn('Numbered list (Ctrl+Shift+7)', 'ol')
  tbBtn('Decrease indent (Ctrl+[, or Shift+Tab in a list)', 'outdent')
  tbBtn('Increase indent (Ctrl+], or Tab in a list)', 'indent')
  tbBtn('Clear formatting (Ctrl+\\)', 'clear')
  // the mode (Editing, Suggesting, Viewing) sits in the header, on the right, where Docs puts it
  const modeSel = take('#data-mode-select')
  if (modeSel) {
    s.modeHost = el('span', 'hc-mode')
    s.modeHost.appendChild(modeSel)
    HC.adopt(modeSel, { tip: 'Editing mode', width: '7.2rem', cls: 'hc-dd-mode' })
  }
  // the table bar: only inside one
  const ctx = HC.toolbar('Table')
  ctx.classList.add('hc-tb-ctx')
  ctx.hidden = true
  const TI = { 'Table borders and shading': 'borders', 'Sort the table by this column, A to Z': 'sortaz', 'Sort the table by this column, Z to A': 'sortza', 'Distribute columns evenly': 'evencols', 'Distribute rows evenly': 'evenrows', 'Pin the header row': 'pin', 'Move row up': 'moverowup', 'Move row down': 'moverowdown', 'Move column left': 'movecolleft', 'Move column right': 'movecolright' }
  for (const k of ['Add row below', 'Add column right', 'Delete row', 'Delete column', 'Merge cells', 'Split cell', 'Toggle header row', 'Table borders and shading', 'Sort the table by this column, A to Z', 'Sort the table by this column, Z to A', 'Distribute columns evenly', 'Distribute rows evenly', 'Pin the header row', 'Move row up', 'Move row down', 'Move column left', 'Move column right', 'Delete table']) {
    const n = pool.get(k)
    if (!n) continue
    take(k)
    HC.flat(n, TI[k] ? { icon: TI[k] } : {})
    ctx.appendChild(n)
  }
  // whatever the menus did not name stays reachable under Tools
  if (toolsPanel.p) for (const n of pool.values()) nodeRow(toolsPanel.p, n, toolsPanel.path)
  s.editor.on('selectionUpdate', () => { ctx.hidden = !s.editor.isActive('table') })
  s.editor.on('transaction', () => { ctx.hidden = !s.editor.isActive('table') })
  root.appendChild(menubar)
  root.appendChild(tb)
  root.appendChild(ctx)
  HC.fit(tb)
  return root
}

// the title edited where it is, the small actions beside it, Share on the right (chrome.js)
function docHeader(host, id) {
  const HC = window.HearthChrome
  const head = document.querySelector('.write-head')
  if (!HC || !head || head.classList.contains('hc-head-old')) return
  const form = head.querySelector('form')
  const input = form && form.querySelector('input[name=title]')
  const h1 = head.querySelector('h1')
  const bar = HC.header(head, { home: { href: '/documents', tip: 'All documents' }, form, input, title: h1 && h1.textContent, right: [...(host.hearthRichdoc && host.hearthSession && host.hearthSession.modeHost ? [host.hearthSession.modeHost] : []), HC.iconLink('history', 'Version history', '/documents/' + id + '/history')], share: { href: '/documents/' + id, tip: 'Share, comments and people' } })
  const rb = host.querySelector('.rd-bar')
  if (rb) bar.querySelector('.hc-head-right').prepend(rb)
}

export function findBar(s) {
  const bar = document.createElement('div')
  bar.className = 'rd-find-bar'
  bar.hidden = true
  bar.setAttribute('role', 'search')
  bar.innerHTML = '<input type="search" class="rd-find-in" placeholder="Find" aria-label="Find"><input type="text" class="rd-repl-in" placeholder="Replace with" aria-label="Replace with"><label class="small"><input type="checkbox" class="rd-find-case"> Match case</label><label class="small"><input type="checkbox" class="rd-find-re"> Regex</label><button type="button" class="ghost small" data-f="prev" aria-label="Previous match">&uarr;</button><button type="button" class="ghost small" data-f="next" aria-label="Next match">&darr;</button><button type="button" class="ghost small" data-f="one">Replace</button><button type="button" class="ghost small" data-f="all">Replace all</button><span class="rd-find-n muted small" aria-live="polite"></span><button type="button" class="ghost small" data-f="close" aria-label="Close find">&times;</button>'
  const q = (c) => bar.querySelector(c)
  const refresh = () => {
    const st = findState(s.editor.state)
    q('.rd-find-n').textContent = st.term ? (st.matches.length ? `${st.index + 1} of ${st.matches.length}` : 'No matches') : ''
  }
  const apply = () => {
    findSet(s.editor.view, { term: q('.rd-find-in').value, matchCase: q('.rd-find-case').checked, regex: q('.rd-find-re').checked, index: 0 })
    refresh()
  }
  q('.rd-find-in').addEventListener('input', apply)
  q('.rd-find-case').addEventListener('change', apply)
  q('.rd-find-re').addEventListener('change', apply)
  q('.rd-find-in').addEventListener('keydown', (ev) => {
    if (ev.key === 'Enter') {
      ev.preventDefault()
      findStep(s.editor.view, ev.shiftKey ? -1 : 1)
      refresh()
    }
    if (ev.key === 'Escape') s.closeFind()
  })
  bar.addEventListener('click', (ev) => {
    const f = ev.target.closest('[data-f]')
    if (!f) return
    const v = s.editor.view
    const k = f.dataset.f
    if (k === 'next') findStep(v, 1)
    if (k === 'prev') findStep(v, -1)
    if (k === 'one') {
      replaceOne(v, q('.rd-repl-in').value)
      findStep(v, 1)
    }
    if (k === 'all') replaceAll(v, q('.rd-repl-in').value)
    if (k === 'close') s.closeFind()
    refresh()
  })
  s.editor.on('transaction', refresh)
  s.findEl = bar
  // Ctrl+F and Ctrl+H inside the editor open this instead of the browser's find
  s.host.addEventListener('keydown', (ev) => {
    if ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && (ev.key === 'f' || ev.key === 'h')) {
      ev.preventDefault()
      s.openFind()
    }
  })
  return bar
}

// A reader who cannot edit still gets the outline and find.
export function viewBar(s) {
  const b = document.createElement('div')
  b.className = 'rd-toolbar'
  b.appendChild(btn('Outline', 'Show or hide the outline', () => s.toggleOutline(), 'outline-toggle'))
  if (s.canComment) {
    b.appendChild(btn('Comments', 'Show or hide the comments', () => s.toggleComments(), 'comments-toggle'))
    b.appendChild(btn('Comment', 'Comment on the selected words (Ctrl+Alt+M)', () => s.startComment()))
  }
  b.appendChild(btn('Suggestions', 'Show or hide the suggestions', () => s.toggleSuggestions(), 'suggest-toggle'))
  b.appendChild(btn('Find', 'Find (Ctrl+F)', () => s.openFind()))
  b.appendChild(btn('Translate', 'Translate document', () => s.translateDialog()))
  b.appendChild(btn('Listen', 'Listen to this tab', () => s.listenPanel(false)))
  b.appendChild(btn('.docx', 'Download as Word (.docx)', () => s.download('docx')))
  b.appendChild(btn('.pdf', 'Download as PDF (.pdf)', () => s.download('pdf')))
  b.appendChild(btn('Print', 'Print (Ctrl+P)', () => s.print()))
  return b
}

export function mount(host, opts = {}) {
  if (host.hearthRichdoc) return
  host.hearthRichdoc = true
  const id = opts.id || host.dataset.richdoc
  const canEdit = opts.canEdit !== undefined ? opts.canEdit : host.dataset.edit === '1'
  const canComment = host.dataset.comment === '1'
  host.classList.add('rd')
  host.innerHTML = '<div class="rd-bar"><span class="rd-peers"></span><span class="rd-saved muted small" role="status" aria-live="polite"></span></div><div class="rd-body"><aside class="rd-outline" aria-label="Outline" hidden></aside><div class="rd-scroll"><div class="rd-zoom"><div class="rd-zin"></div></div></div><aside class="rd-comments" aria-label="Comments" hidden></aside><aside class="rd-suggest" aria-label="Suggestions" hidden></aside></div><div class="rd-status muted small"><span class="rd-count"></span><span class="rd-viewctl"><label class="rd-zoomlbl">Zoom <select class="rd-zoomsel" aria-label="Zoom"><option value="fit">Fit width</option><option value="50">50%</option><option value="75">75%</option><option value="90">90%</option><option value="100">100%</option><option value="125">125%</option><option value="150">150%</option><option value="200">200%</option><option value="300">300%</option></select></label><button type="button" class="ghost small rd-compactbtn" aria-pressed="false" title="Compact controls (Ctrl+Shift+F)">Controls</button></span></div>'
  const s = opts.factory ? opts.factory(host, id, canEdit) : new Session(host, id, canEdit)
  s.canComment = canComment
  host.hearthSession = s
  s.start()
    .then(() => {
      if (canEdit) host.insertBefore(arrange(toolbar(s), s), host.querySelector('.rd-body'))
      if (opts.header) opts.header(host, s)
      else docHeader(host, id)
      host.insertBefore(findBar(s), host.querySelector('.rd-body'))
      const ruler = document.createElement('div')
      ruler.className = 'rd-ruler'
      ruler.setAttribute('aria-label', 'Ruler')
      const zin = host.querySelector('.rd-zin')
      zin.insertBefore(ruler, zin.firstChild)
      s.pageDone = false
      s.applyPage()
      try {
        const z = window.localStorage.getItem('hearth.docs.zoom')
        s.zoomMode = z === 'fit' ? 'fit' : parseFloat(z) > 0 ? parseFloat(z) : 1
      } catch (_) {
        s.zoomMode = 1
      }
      host.querySelector('.rd-zoomsel').addEventListener('change', (ev) => s.setZoom(ev.target.value === 'fit' ? 'fit' : +ev.target.value / 100))
      host.querySelector('.rd-compactbtn').addEventListener('click', () => s.compact())
      window.addEventListener('resize', () => s.zoomMode === 'fit' && s.applyZoom())
      s.applyZoom()
      s.wheelZoomStart()
      s.drawLines()
      if (!canEdit) host.insertBefore(viewBar(s), host.querySelector('.rd-body'))
      s.extrasStart()
      s.chordsStart()
      if (!opts.sealed) s.assistFloatStart()
      s.outline()
      s.editor.on('update', () => s.outlineSoon())
      if (!opts.sealed) {
        s.loadComments()
        s.restoreFromHistory()
      }
      const ex = /[?&]export=([a-z]+)/.exec(window.location.search)
      if (ex) {
        window.history.replaceState(null, '', window.location.pathname)
        setTimeout(() => s.download(ex[1]), 400)
      }
      // Ctrl+Shift+F works from anywhere on the page, because with the controls put away focus may be on nothing in particular
      document.addEventListener('keydown', (ev) => {
        if (s.host.isConnected && (ev.ctrlKey || ev.metaKey) && ev.shiftKey && !ev.altKey && (ev.key === 'f' || ev.key === 'F')) {
          ev.preventDefault()
          s.compact()
        }
      })
      s.host.addEventListener('keydown', (ev) => {
        if (canEdit && (ev.ctrlKey || ev.metaKey) && ev.shiftKey && !ev.altKey && (ev.key === 's' || ev.key === 'S')) {
          ev.preventDefault()
          s.toggleVoice()
        }
        if ((ev.ctrlKey || ev.metaKey) && ev.altKey && (ev.key === 'm' || ev.key === 'M')) {
          ev.preventDefault()
          s.startComment()
        }
        if (canEdit && (ev.ctrlKey || ev.metaKey) && ev.altKey && (ev.key === 'f' || ev.key === 'F')) {
          ev.preventDefault()
          s.addFootnote()
        }
      })
      // Ctrl+Enter is a page break here; the editor would otherwise read it as a line break, so this listens first
      s.host.addEventListener(
        'keydown',
        (ev) => {
          if (canEdit && s.mode !== 'view' && (ev.ctrlKey || ev.metaKey) && !ev.shiftKey && !ev.altKey && ev.key === 'Enter' && s.editor.view.hasFocus()) {
            ev.preventDefault()
            ev.stopPropagation()
            s.editor.chain().focus().insertPageBreak().run()
          }
        },
        true,
      )
      s.status()
      s.toolbarState()
      s.restorePending()
      if (s.canEdit) warmJSON(s.editor.state.doc, () => !s.dead && s.editor && !s.editor.isDestroyed)
    })
    .catch((err) => {
      host.querySelector('.rd-scroll').textContent = 'This document could not be opened: ' + err.message
    })
}

function scan() {
  document.querySelectorAll('[data-richdoc]').forEach(mount)
}
document.addEventListener('hearth:load', scan)
window.addEventListener('load', scan)
window.HearthRichdoc = { mount, markdownToRich, richToMarkdown }

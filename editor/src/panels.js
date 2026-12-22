// The side panels of the Documents editor that sit beside the page: notes (Hearth's own notes, the Keep sidebar of Google Docs), meeting notes made from a
// calendar event, the video meeting beside the document, and the person's own dictionary with the spelling check. None of this runs while someone types:
// the spelling pass waits for 800 ms of quiet and paints with the CSS highlight API, so the text itself is never touched.
import nspell from 'nspell'

const post = (url, body) => fetch(url, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))
const json = (url) => fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))
const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}
const gbtn = (label, fn, title) => {
  const b = el('button', 'ghost small', label)
  b.type = 'button'
  if (title) b.title = title
  b.addEventListener('click', fn)
  return b
}
// where the page's scripts and dictionaries live, read once while the bundle runs
const BASE = ((document.currentScript && document.currentScript.src) || '').replace(/[^/]*$/, '') || '/static/'

export function installPanels(Session) {
  const P = Session.prototype

  // a panel beside the page, one open at a time among these, closed by its own button
  P.sidePanel = function (key, title, fill) {
    const body = this.host.querySelector('.rd-body')
    let a = body.querySelector(`.rd-side[data-side="${key}"]`)
    for (const o of body.querySelectorAll('.rd-side')) if (o !== a) o.hidden = true
    if (a && !a.hidden) {
      a.hidden = true
      return
    }
    if (!a) {
      a = el('aside', 'rd-side rd-comments')
      a.dataset.side = key
      a.setAttribute('aria-label', title)
      body.appendChild(a)
    }
    a.hidden = false
    a.textContent = ''
    const head = el('div', 'row')
    head.append(el('b', 'rd-outline-title', title), gbtn('Close', () => (a.hidden = true), 'Close this panel'))
    a.appendChild(head)
    fill(a)
  }

  // ---- notes beside the document ---------------------------------------------------------------------------------------
  P.notesPanel = function () {
    this.sidePanel('notes', 'Notes', async (a) => {
      const draw = async () => {
        for (const x of a.querySelectorAll('.rd-notes-list, .rd-note-new')) x.remove()
        const nf = el('div', 'rd-note-new')
        const t = el('textarea')
        t.rows = 3
        t.placeholder = 'A new note'
        t.setAttribute('aria-label', 'A new note')
        t.dataset.f = 'note-text'
        const row = el('div', 'row')
        row.append(
          gbtn('Save note', async () => {
            const r = await post(`/documents/${this.id}/notes`, { text: t.value })
            this.setSaved(r.status === 200 ? 'Note saved' : r.json.error || 'Not saved')
            if (r.status === 200) draw()
          }),
          gbtn('Save the selection as a note', async () => {
            const sel = this.editor.state.selection
            const text = this.editor.state.doc.textBetween(sel.from, sel.to, '\n')
            if (!text.trim()) return this.setSaved('Select some words first')
            const r = await post(`/documents/${this.id}/notes`, { text })
            this.setSaved(r.status === 200 ? 'Note saved' : r.json.error || 'Not saved')
            if (r.status === 200) draw()
          }),
        )
        nf.append(t, row)
        a.appendChild(nf)
        const list = el('div', 'rd-notes-list')
        a.appendChild(list)
        const r = await json(`/documents/${this.id}/notes.json`)
        const notes = (r.json && r.json.notes) || []
        if (!notes.length) list.appendChild(el('div', 'muted small', 'No notes yet. Notes are shared with the Notes app.'))
        for (const n of notes) {
          const c = el('div', 'rd-note')
          c.dataset.note = n.id
          c.append(el('strong', '', n.title), el('div', 'muted small', (n.body || '').slice(0, 240)))
          const rr = el('div', 'row')
          rr.append(
            gbtn('Add to document', () => this.insertPlain(n.body || n.title), 'Put this note into the document at the cursor'),
            gbtn('Open', () => window.open('/documents/' + n.id, '_blank', 'noopener')),
          )
          c.appendChild(rr)
          list.appendChild(c)
        }
      }
      draw()
    })
  }

  // text into the document at the cursor, one paragraph per blank-line block
  P.insertPlain = function (text) {
    const paras = String(text).replace(/\r/g, '').split(/\n{2,}/).map((p) => p.replace(/\n/g, ' ').trim()).filter(Boolean)
    if (!paras.length || !this.canEdit) return
    this.editor.chain().focus().insertContent(paras.map((t) => ({ type: 'paragraph', content: [{ type: 'text', text: t }] }))).run()
  }

  // ---- meeting notes from a calendar event -----------------------------------------------------------------------------
  P.meetingNotesPanel = function () {
    this.sidePanel('events', 'Meeting notes', async (a) => {
      const list = el('div', 'rd-events')
      a.appendChild(list)
      const r = await json(`/documents/${this.id}/events.json`)
      const evs = (r.json && r.json.events) || []
      if (r.status !== 200) return list.appendChild(el('div', 'muted small', (r.json && r.json.error) || 'The calendar could not be read'))
      if (!evs.length) list.appendChild(el('div', 'muted small', 'No events on your calendar in the next two weeks.'))
      if (r.json.linked) {
        const l = el('div', 'muted small', 'This document holds the notes of an event on your calendar.')
        list.appendChild(l)
      }
      for (const e of evs) {
        const c = el('div', 'rd-event')
        c.dataset.event = e.id
        c.append(el('strong', '', e.title), el('div', 'muted small', new Date(e.starts).toLocaleString() + (e.place ? ', ' + e.place : '')))
        const row = el('div', 'row')
        if (e.doc) row.appendChild(gbtn('Open the notes', () => (window.location.href = '/write/' + e.doc)))
        else
          row.appendChild(
            gbtn('Make meeting notes', async () => {
              const m = await post(`/documents/${this.id}/meeting-notes`, { event_id: e.id })
              if (m.status === 200) window.location.href = m.json.url
              else this.setSaved(m.json.error || 'The notes were not made')
            }),
          )
        c.appendChild(row)
        list.appendChild(c)
      }
    })
  }

  // ---- the video meeting beside the document ---------------------------------------------------------------------------
  P.meetPanel = function () {
    this.sidePanel('meet', 'Meet', async (a) => {
      const r = await json(`/documents/${this.id}/meet.json`)
      if (!(r.json && r.json.on)) {
        a.appendChild(el('div', 'muted small', 'Video meetings are not set up yet. An admin installs the Video meetings app from the Store, and this panel then starts a call beside the document.'))
        return
      }
      const go = gbtn('Start or join a meeting for this document', async () => {
        const m = await post(`/documents/${this.id}/meet`, {})
        if (m.status !== 200) return this.setSaved(m.json.error || 'The meeting did not start')
        go.remove()
        const f = el('iframe', 'rd-meet-frame')
        f.src = m.json.url
        f.title = 'Meeting'
        f.setAttribute('allow', 'camera; microphone; display-capture; fullscreen')
        f.style.cssText = 'width:100%;height:60vh;border:0'
        a.appendChild(f)
      })
      a.appendChild(go)
    })
  }

  // ---- the person's dictionary and the spelling check ------------------------------------------------------------------
  const WORD = /[A-Za-z][A-Za-z'\u2019]*/g
  let speller = null
  let loading = null
  const loadSpeller = () => {
    if (speller) return Promise.resolve(speller)
    if (!loading) {
      loading = Promise.all([fetch(BASE + 'spell/en_US.aff').then((r) => r.text()), fetch(BASE + 'spell/en_US.dic').then((r) => r.text())]).then(([aff, dic]) => {
        speller = nspell({ aff, dic })
        return speller
      })
    }
    return loading
  }

  P.dictStart = async function () {
    const s = this
    s.mine = new Map()
    s.ignored = new Set()
    s.verdict = new Map()
    const r = await json('/dictionary.json')
    for (const w of (r.json && r.json.words) || []) s.mine.set(w.toLowerCase(), w)
    // our own checker paints the underlines, so the browser's would underline the person's own words
    s.editor.view.dom.setAttribute('spellcheck', 'false')
    let t = 0
    const later = () => {
      clearTimeout(t)
      t = setTimeout(() => (window.requestIdleCallback ? window.requestIdleCallback(() => s.spellPass(), { timeout: 2000 }) : s.spellPass()), 800)
    }
    s.editor.on('update', later)
    s.host.querySelector('.rd-scroll').addEventListener('scroll', later, { passive: true })
    later()
    s.editor.view.dom.addEventListener('contextmenu', (ev) => s.spellMenu(ev))
  }

  P.isWrong = function (sp, w) {
    const lw = w.toLowerCase().replace(/\u2019/g, "'")
    if (w.length < 2 || (w === w.toUpperCase() && w.length <= 6) || this.mine.has(lw) || this.ignored.has(lw)) return false
    let v = this.verdict.get(lw)
    if (v === undefined) {
      v = !sp.correct(w.replace(/\u2019/g, "'")) && !sp.correct(lw)
      this.verdict.set(lw, v)
    }
    return v
  }

  // every misspelled word in the page as a DOM range, for the highlight and for the check dialog
  // near=true looks only at the blocks on screen and a screen either side of them, which is all the underlines need and keeps a very long document quick to type in;
  // the dialog looks at everything
  P.misspellings = async function (near) {
    const sp = await loadSpeller()
    const out = []
    const root = this.editor.view.dom
    const scopes = []
    if (near) {
      const h = window.innerHeight
      for (const c of root.children) {
        const r = c.getBoundingClientRect()
        if (r.bottom > -h && r.top < 2 * h) scopes.push(c)
        else if (r.top >= 2 * h) break
      }
    } else scopes.push(root)
    for (const scope of scopes) this.scanSpelling(sp, scope, out)
    return out
  }

  P.scanSpelling = function (sp, root, out) {
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      if (n.parentElement && n.parentElement.closest('code, pre, .rd-nospell')) continue
      const text = n.nodeValue
      WORD.lastIndex = 0
      for (let m = WORD.exec(text); m; m = WORD.exec(text)) {
        if (this.isWrong(sp, m[0])) out.push({ word: m[0], node: n, at: m.index })
        if (out.length >= 5000) return out
      }
    }
    return out
  }

  P.spellPass = async function () {
    if (!window.CSS || !CSS.highlights || typeof Highlight === 'undefined' || !this.host.isConnected) return
    const bad = (await this.misspellings(true)).slice(0, 300)
    const hl = new Highlight()
    for (const b of bad) {
      const r = document.createRange()
      r.setStart(b.node, b.at)
      r.setEnd(b.node, b.at + b.word.length)
      hl.add(r)
    }
    CSS.highlights.set('rd-misspelled', hl)
    this.host.dataset.misspelled = String(bad.length)
  }

  P.addWord = async function (word) {
    const r = await post('/dictionary', { word })
    if (r.status === 200) {
      this.mine.set(word.toLowerCase(), word)
      this.spellPass()
    } else this.setSaved((r.json && r.json.error) || 'The word was not kept')
    return r.status === 200
  }

  // the browser's own right-click menu is replaced on a misspelled word by suggestions and Add to dictionary
  P.spellMenu = async function (ev) {
    if (!this.canEdit) return
    const pos = document.caretPositionFromPoint ? document.caretPositionFromPoint(ev.clientX, ev.clientY) : null
    if (!pos || pos.offsetNode.nodeType !== 3) return
    const text = pos.offsetNode.nodeValue
    WORD.lastIndex = 0
    let hit = null
    for (let m = WORD.exec(text); m; m = WORD.exec(text)) if (pos.offset >= m.index && pos.offset <= m.index + m[0].length) hit = m
    if (!hit) return
    const sp = await loadSpeller()
    if (!this.isWrong(sp, hit[0])) return
    ev.preventDefault()
    const old = document.querySelector('.rd-spellmenu')
    if (old) old.remove()
    const menu = el('div', 'rd-spellmenu')
    menu.style.cssText = `position:fixed;left:${ev.clientX}px;top:${ev.clientY}px;z-index:60;background:var(--panel,#fff);border:1px solid var(--line,#d0d4da);border-radius:.4rem;padding:.3rem;display:flex;flex-direction:column;gap:.15rem`
    const node = pos.offsetNode
    const from = hit.index
    for (const sug of sp.suggest(hit[0]).slice(0, 5)) {
      menu.appendChild(
        gbtn(sug, () => {
          menu.remove()
          const r = document.createRange()
          r.setStart(node, from)
          r.setEnd(node, from + hit[0].length)
          const a = this.editor.view.posAtDOM(r.startContainer, r.startOffset)
          const b = this.editor.view.posAtDOM(r.endContainer, r.endOffset)
          this.editor.chain().focus().insertContentAt({ from: a, to: b }, sug).run()
        }),
      )
    }
    menu.append(
      gbtn('Add to dictionary', async () => {
        menu.remove()
        await this.addWord(hit[0])
      }),
      gbtn('Ignore', () => {
        menu.remove()
        this.ignored.add(hit[0].toLowerCase())
        this.spellPass()
      }),
    )
    menu.dataset.f = 'spell-menu'
    document.body.appendChild(menu)
    const close = () => {
      menu.remove()
      document.removeEventListener('click', close, true)
    }
    setTimeout(() => document.addEventListener('click', close, true), 0)
  }

  // Tools, Spelling and grammar: step through the misspellings, and keep the dictionary
  P.spellingDialog = async function () {
    const body = el('div', 'rd-spelling')
    const bad = await this.misspellings()
    const seen = new Set()
    const list = el('div', 'rd-spell-list')
    const uniq = bad.filter((b) => !seen.has(b.word.toLowerCase()) && seen.add(b.word.toLowerCase()))
    if (!uniq.length) list.appendChild(el('div', 'muted small', 'No spelling mistakes found.'))
    const sp = await loadSpeller()
    for (const b of uniq.slice(0, 80)) {
      const row = el('div', 'row rd-spell-row')
      row.dataset.word = b.word
      row.append(el('strong', '', b.word), el('span', 'muted small', sp.suggest(b.word).slice(0, 3).join(', ')))
      row.append(
        gbtn('Add to dictionary', async () => {
          if (await this.addWord(b.word)) row.remove()
        }),
        gbtn('Ignore', () => {
          this.ignored.add(b.word.toLowerCase())
          this.spellPass()
          row.remove()
        }),
      )
      list.appendChild(row)
    }
    body.appendChild(list)
    body.appendChild(el('h3', '', 'Your dictionary'))
    const mine = el('div', 'rd-mine')
    const draw = () => {
      mine.textContent = ''
      const words = [...this.mine.values()].sort()
      if (!words.length) mine.appendChild(el('div', 'muted small', 'No words yet.'))
      for (const w of words) {
        const row = el('div', 'row')
        row.dataset.mine = w
        row.append(el('span', '', w), gbtn('Remove', async () => {
          await post('/dictionary', { word: w, remove: true })
          this.mine.delete(w.toLowerCase())
          this.verdict.clear()
          this.spellPass()
          draw()
        }))
        mine.appendChild(row)
      }
    }
    draw()
    const inp = el('input')
    inp.type = 'text'
    inp.placeholder = 'Add a word'
    inp.setAttribute('aria-label', 'Add a word to your dictionary')
    inp.dataset.f = 'dict-word'
    const add = gbtn('Add', async () => {
      if (inp.value.trim() && (await this.addWord(inp.value.trim()))) {
        inp.value = ''
        draw()
      }
    })
    add.dataset.f = 'dict-add'
    body.append(mine, el('div', 'row'))
    body.lastChild.append(inp, add)
    this.grammarSection(body)
    this.dialog('Spelling and grammar', body, () => {})
  }
}

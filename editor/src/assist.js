// The assistant inside the Documents editor, the way Docs has it: Tools, Translate document (a translated copy in a language you pick); Help me write
// beside the page, with Refine on a selection (Rephrase, Shorten, Elaborate, More formal, More casual, Bulletize, Summarize) and Insert, Replace, Try again;
// Insert, Generate an image; Tools, Listen to this tab and Listen to document summary; and a drafted reply in a comment thread. Everything goes to the model
// the company connected to Hearth's assistant, over Hearth's own server: nothing is sent to an outside service. With no model connected each of these says so
// in plain words and the rest of the editor carries on.
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { markdownToRich } from './convert.js'
import { Reader, narrationInfo, savedNarrator, saveNarrator } from './narrate.js'
import { cleanRate, cleanSize, cleanColor, readTime } from './listen.js'
import { installPlayer } from './player.js'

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
const field = (label, input) => {
  const l = el('label', 'rd-field')
  l.append(el('span', '', label), input)
  return l
}

export const REFINE = [
  ['rephrase', 'Rephrase'],
  ['shorten', 'Shorten'],
  ['elaborate', 'Elaborate'],
  ['formal', 'More formal'],
  ['casual', 'More casual'],
  ['bulletize', 'Bulletize'],
  ['summarize', 'Summarize'],
  ['match', 'Match my writing style'],
]
// who the Improve document pass writes for; "Someone else" is typed
export const PERSONAS = ['Plant manager', 'Maintenance technician', 'Engineer', 'Executive', 'New hire', 'Auditor', 'Customer']
const STYLE_KEY = 'hearth.writingstyle'
export const savedStyle = () => {
  try {
    return JSON.parse(window.localStorage.getItem(STYLE_KEY) || 'null')
  } catch (_) {
    return null
  }
}
const saveStyle = (v) => {
  try {
    if (v) window.localStorage.setItem(STYLE_KEY, JSON.stringify(v))
    else window.localStorage.removeItem(STYLE_KEY)
  } catch (_) { /* a browser that keeps nothing forgets it */ }
}
const NO_MODEL = 'No assistant model is connected to Hearth. An admin connects one under Settings, Assistant, or installs Hearth with Private AI.'

export function installAssist(Session) {
  installPlayer(Session)
  const P = Session.prototype

  // whether a model is connected, what it can draw, and the languages Translate offers
  P.assistInfo = async function (fresh) {
    if (!this.assistCache || fresh) {
      const r = await json(`/documents/${this.id}/assist.json`)
      this.assistCache = r.status === 200 ? r.json : { on: false, message: NO_MODEL, images: false, languages: [] }
    }
    return this.assistCache
  }

  P.toggleCompose = function () {
    const on = !composeOn()
    try {
      window.localStorage.setItem('hearth.compose', on ? '1' : '0')
    } catch (_) { /* a browser that keeps nothing keeps it on */ }
    this.setSaved(on ? 'Smart Compose is on' : 'Smart Compose is off')
    for (const b of this.host.querySelectorAll('[data-active="compose-toggle"]')) b.setAttribute('aria-pressed', String(on))
  }

  P.documentText = function () {
    return this.editor.state.doc.textBetween(0, this.editor.state.doc.content.size, '\n\n', ' ')
  }

  // ---- Tools, Translate document -----------------------------------------------------------------------------------
  P.translateDialog = async function () {
    const info = await this.assistInfo(true)
    const body = el('div', 'rd-fields')
    if (!info.on) {
      body.appendChild(el('p', 'rd-assist-off', info.message || NO_MODEL))
      return this.dialog('Translate document', body, () => {}, 'OK')
    }
    const title = el('input')
    title.type = 'text'
    title.dataset.f = 'translate-name'
    const lang = document.createElement('select')
    lang.dataset.f = 'translate-language'
    for (const l of info.languages) {
      const o = el('option', '', l.name)
      o.value = l.code
      lang.appendChild(o)
    }
    const mine = (navigator.language || 'en').toLowerCase()
    const pick = info.languages.find((l) => l.code.toLowerCase() === mine) || info.languages.find((l) => l.code.toLowerCase() === mine.split('-')[0] && l.code !== 'en') || info.languages.find((l) => l.code === 'es')
    if (pick) lang.value = pick.code
    const base = (this.title || document.title || 'Untitled').replace(/\s*\|.*$/, '')
    let edited = false
    const sync = () => {
      if (!edited) title.value = `${base} (${lang.options[lang.selectedIndex].textContent})`
    }
    title.addEventListener('input', () => (edited = true))
    lang.addEventListener('change', sync)
    sync()
    body.append(field('Name', title), field('Language', lang), el('p', 'muted small', 'A translated copy opens in a new tab. The original stays as it is.'))
    this.dialog(
      'Translate document',
      body,
      async () => {
        this.setSaved('Translating the document')
        const r = await post(`/documents/${this.id}/translate`, { title: title.value, language: lang.value })
        if (r.status !== 200) return this.setSaved(r.json.error || 'The translation did not finish')
        this.setSaved('Translated to ' + r.json.language)
        if (!window.open(r.json.url, '_blank')) window.location.href = r.json.url
      },
      'Translate',
    )
  }

  // ---- Help me write, and Refine ------------------------------------------------------------------------------------
  // where the text goes: the selection when there is one, else the caret
  P.assistTarget = function () {
    const { from, to } = this.editor.state.selection
    return { from, to, text: from === to ? '' : this.editor.state.doc.textBetween(from, to, '\n') }
  }

  // Replace swaps the selection; Insert puts the answer on its own paragraph(s) below the selection, or at the caret when nothing is selected
  P.assistPut = function (text, range, replace) {
    const ed = this.editor
    const doc = markdownToRich(text)
    const blocks = doc && doc.content ? doc.content : []
    const single = blocks.length === 1 && blocks[0].type === 'paragraph' && blocks[0].content
    if (replace) return ed.chain().focus().insertContentAt({ from: range.from, to: range.to }, single ? blocks[0].content : blocks.length ? blocks : text).run()
    if (range.from === range.to) return ed.chain().focus().insertContentAt(range.to, single ? blocks[0].content : blocks.length ? blocks : text).run()
    const after = ed.state.doc.resolve(range.to).after()
    ed.chain().focus().insertContentAt(after, blocks.length ? blocks : [{ type: 'paragraph', content: [{ type: 'text', text }] }]).run()
  }

  // Insert, Sheet from a prompt and Presentation from a prompt: the Help me write panel, ready for the prompt
  P.makeFromPrompt = function () {
    this.assistPanel()
  }

  P.assistPanel = function (action) {
    const open = this.host.querySelector('.rd-side[data-side="assist"]')
    if (open && !open.hidden && action) open.hidden = true // a Refine pick draws the panel again for the new selection
    return this.sidePanel('assist', 'Help me write', async (a) => {
      const info = await this.assistInfo(true)
      if (!info.on) return a.appendChild(el('p', 'rd-assist-off', info.message || NO_MODEL))
      const range = this.assistTarget()
      const sel = el('div', 'muted small', range.text ? `Selected: ${range.text.slice(0, 120)}${range.text.length > 120 ? '\u2026' : ''}` : 'Nothing selected. Say what to write, or select words to refine.')
      const prompt = el('textarea')
      prompt.rows = 3
      prompt.dataset.f = 'assist-prompt'
      prompt.placeholder = range.text ? 'How should this change? Or leave empty and pick a refine below.' : 'Help me write: a short intro for this report'
      prompt.setAttribute('aria-label', 'Help me write')
      const out = el('div', 'rd-assist-out')
      out.setAttribute('aria-live', 'polite')
      let last = null
      const history = []
      // the writing style and the sources, both chosen from the person's own documents
      const style = savedStyle()
      const styleSel = el('select')
      styleSel.dataset.f = 'assist-style'
      styleSel.appendChild(Object.assign(el('option'), { value: '', textContent: 'No writing style chosen' }))
      const sourcesBox = el('div', 'rd-assist-sources')
      sourcesBox.dataset.f = 'assist-sources'
      json(`/documents/${this.id}/assist/sources.json`).then((r) => {
        const list = (r.json && r.json.documents) || []
        for (const d of list) {
          styleSel.appendChild(Object.assign(el('option'), { value: d.id, textContent: d.title || 'Untitled' }))
          const lb = el('label', 'rd-assist-src')
          const cb = Object.assign(el('input'), { type: 'checkbox', value: d.id })
          lb.append(cb, el('span', '', d.title || 'Untitled'))
          sourcesBox.appendChild(lb)
        }
        if (!list.length) sourcesBox.appendChild(el('span', 'muted small', 'You have no other documents to write from.'))
        if (style && list.some((d) => d.id === style.id)) styleSel.value = style.id
      })
      // mail from the person's own inbox, and web pages they name: both are read by Hearth's server and handed to the model as sources
      const mailBox = el('div', 'rd-assist-mail')
      mailBox.dataset.f = 'assist-mail'
      json(`/documents/${this.id}/assist/mail.json`).then((r) => {
        const msgs = (r.json && r.json.messages) || []
        for (const m of msgs.slice(0, 15)) {
          const lb = el('label', 'rd-assist-src')
          const cb = Object.assign(el('input'), { type: 'checkbox', value: String(m.uid) })
          lb.append(cb, el('span', '', (m.subject || '(no subject)') + ' \u2014 ' + (m.from || '')))
          mailBox.appendChild(lb)
        }
        if (!msgs.length) mailBox.appendChild(el('span', 'muted small', 'No mail to write from.'))
      })
      const webBox = el('textarea')
      webBox.rows = 2
      webBox.dataset.f = 'assist-web'
      webBox.placeholder = 'Web page addresses, one per line (up to 3)'
      webBox.setAttribute('aria-label', 'Web page addresses')
      styleSel.addEventListener('change', () => saveStyle(styleSel.value ? { id: styleSel.value, title: styleSel.selectedOptions[0].textContent } : null))
      const persona = el('select')
      persona.dataset.f = 'assist-persona'
      for (const x of PERSONAS) persona.appendChild(Object.assign(el('option'), { value: x, textContent: x }))
      persona.appendChild(Object.assign(el('option'), { value: '*', textContent: 'Someone else' }))
      const personaOther = el('input')
      personaOther.type = 'text'
      personaOther.dataset.f = 'assist-persona-other'
      personaOther.placeholder = 'Who is it for?'
      personaOther.hidden = true
      persona.addEventListener('change', () => (personaOther.hidden = persona.value !== '*'))
      const run = async (act, label, extra) => {
        const cur = this.assistTarget()
        const r2 = cur.text ? cur : range
        out.textContent = ''
        out.appendChild(el('div', 'muted small', 'Working on it\u2026'))
        const style = savedStyle()
        const chosen = [...sourcesBox.querySelectorAll('input:checked')].map((x) => x.value).slice(0, 5)
        const res = await post(`/documents/${this.id}/assist`, { action: act, prompt: extra && extra.prompt !== undefined ? extra.prompt : prompt.value, text: extra && extra.text !== undefined ? extra.text : r2.text || (act === 'summarize' ? this.documentText() : ''), context: this.documentText().slice(0, 12000), styleDoc: style ? style.id : '', sourceDocs: chosen, persona: persona.value === '*' ? personaOther.value : persona.value, mailUIDs: [...mailBox.querySelectorAll('input:checked')].map((x) => +x.value).slice(0, 3), web: webBox.value.split(/\s+/).filter((x) => /^https?:\/\//i.test(x)).slice(0, 3), search: !!(extra && extra.search) })
        out.textContent = ''
        if (res.status !== 200) return out.appendChild(el('p', 'rd-assist-off', res.json.error || 'The assistant could not answer'))
        last = { act, label, range: extra && extra.whole ? { from: 0, to: this.editor.state.doc.content.size, text: this.documentText() } : r2, text: res.json.text }
        last.whole = !!(extra && extra.whole)
        last.extra = extra
        history.push({ label: label || act, text: res.json.text })
        showResult()
      }
      // the answer: a preview that opens to the whole of it, with a thumb to rate it, a follow-up ask, and Try again
      const showResult = () => {
        out.textContent = ''
        const box = el('div', 'rd-assist-text')
        box.dataset.f = 'assist-result'
        const long = last.text.length > 420
        let open = !long
        const paint = () => {
          box.textContent = open ? last.text : last.text.slice(0, 420) + '\u2026'
          more.textContent = open ? 'View less' : 'View more'
        }
        const more = gbtn('View more', () => { open = !open; paint() })
        more.dataset.f = 'assist-more'
        more.hidden = !long
        const row = el('div', 'row')
        const r2 = last.range
        // with words selected the answer belongs to them; with none it goes where the caret is now, not where it was when the panel opened
        row.append(gbtn('Insert', () => this.assistPut(last.text, last.range.text ? last.range : this.assistTarget(), false), 'Put this below the selection, or at the caret'))
        if (last.whole) {
          row.append(gbtn('Replace the document', () => this.assistPut(last.text, { from: 0, to: this.editor.state.doc.content.size, text: '' }, true), 'Swap the whole document for the improved one'))
        } else if (r2.text) {
          row.append(
            gbtn('Replace selection', () => {
              const r = last.range
              const size = this.editor.state.doc.content.size
              if (r.to > size || this.editor.state.doc.textBetween(r.from, r.to, '\n') !== r.text) return this.setSaved('The words changed since you asked. Select them again.')
              this.assistPut(last.text, r, true)
            }, 'Swap the selected words for this'),
          )
        }
        const up = gbtn('Good answer', () => rate(1), 'This answer helped')
        const down = gbtn('Poor answer', () => rate(-1), 'This answer missed')
        up.dataset.f = 'assist-up'
        down.dataset.f = 'assist-down'
        const rate = (v) => {
          last.rating = last.rating === v ? 0 : v
          up.setAttribute('aria-pressed', String(last.rating === 1))
          down.setAttribute('aria-pressed', String(last.rating === -1))
        }
        const again = gbtn('Try again with search', () => run(last.act, last.label, { ...(last.extra || {}), search: true }), 'Look the words up on the web first, then write from what is found')
        again.dataset.f = 'assist-search'
        row.append(gbtn('Try again', () => run(last.act, last.label, last.extra), 'Ask again for a different answer'), again, up, down, gbtn('Discard', () => (out.textContent = '')))
        const follow = el('input')
        follow.type = 'text'
        follow.dataset.f = 'assist-follow'
        follow.placeholder = 'Follow up: make it shorter, add a table, mention the deadline'
        follow.setAttribute('aria-label', 'Follow up')
        const fgo = gbtn('Send', () => {
          if (!follow.value.trim()) return
          run('refine', 'Follow up', { prompt: follow.value, text: last.text, whole: last.act === 'improve' })
        })
        fgo.dataset.f = 'assist-follow-go'
        follow.addEventListener('keydown', (ev) => ev.key === 'Enter' && fgo.click())
        const hist = el('div', 'rd-assist-hist')
        if (history.length > 1) {
          hist.appendChild(el('div', 'muted small', 'Earlier answers'))
          history.slice(0, -1).reverse().forEach((h) => {
            const b = gbtn(h.label + ': ' + h.text.slice(0, 40), () => { last = { ...last, text: h.text }; showResult() })
            b.dataset.f = 'assist-hist-item'
            hist.appendChild(b)
          })
          const clear = gbtn('Clear history', () => { history.length = 0; out.textContent = '' })
          clear.dataset.f = 'assist-clear'
          hist.appendChild(clear)
        }
        paint()
        out.append(box, more, row, el('div', 'row').appendChild(follow).parentNode, el('div', 'row').appendChild(fgo).parentNode, hist)
      }
      const go = gbtn('Create', () => run(range.text && prompt.value.trim() ? 'refine' : 'write'), 'Write it')
      go.classList.add('primary')
      const refine = el('div', 'rd-assist-refine')
      refine.setAttribute('role', 'group')
      refine.setAttribute('aria-label', 'Refine the selected text')
      for (const [k, t] of REFINE) {
        const b = gbtn(t, () => run(k, t))
        b.dataset.refine = k
        if (!range.text && k !== 'summarize') b.disabled = true
        if (k === 'match' && !savedStyle()) b.title = 'Choose a writing style below first'
        refine.appendChild(b)
      }
      // a whole Sheet or Slides file from the same prompt: the model writes the table or the outline, Hearth files it as the person (K34)
      const makeOut = el('div', 'rd-assist-out')
      makeOut.setAttribute('aria-live', 'polite')
      const make = async (kind) => {
        if (!prompt.value.trim()) {
          makeOut.textContent = ''
          return makeOut.appendChild(el('p', 'rd-assist-off', kind === 'sheet' ? 'Say what the sheet is for, then press Sheet.' : 'Say what the presentation is about, then press Slides.'))
        }
        makeOut.textContent = ''
        makeOut.appendChild(el('div', 'muted small', 'Making the ' + (kind === 'sheet' ? 'sheet' : 'presentation') + '\u2026'))
        const res = await post(`/documents/${this.id}/make`, { kind, prompt: prompt.value })
        makeOut.textContent = ''
        if (res.status !== 200) return makeOut.appendChild(el('p', 'rd-assist-off', res.json.error || 'The assistant could not make it'))
        const link = el('a', '', res.json.title)
        link.href = res.json.url
        link.target = '_blank'
        link.rel = 'noopener'
        const row = el('div', 'row')
        row.append(gbtn('Insert link in the document', () => this.editor.chain().focus().insertContent({ type: 'text', text: res.json.title, marks: [{ type: 'link', attrs: { href: res.json.url } }] }).run(), 'Put a link to the new file at the caret'))
        makeOut.append(el('div', 'muted small', 'Made and filed under your name: '), link, row)
      }
      const makeRow = el('div', 'rd-assist-refine')
      makeRow.setAttribute('role', 'group')
      makeRow.setAttribute('aria-label', 'Make a file from the prompt')
      const mkSheet = gbtn('Sheet', () => make('sheet'), 'Make a Sheet from this prompt')
      mkSheet.dataset.make = 'sheet'
      const mkDeck = gbtn('Slides', () => make('deck'), 'Make a Slides presentation from this prompt')
      mkDeck.dataset.make = 'deck'
      makeRow.append(mkSheet, mkDeck)
      // the refine buttons follow the selection, so words selected after the panel opened can be refined too
      if (this.assistSync) this.editor.off('selectionUpdate', this.assistSync)
      this.assistSync = () => {
        const r = this.assistTarget()
        sel.textContent = r.text ? `Selected: ${r.text.slice(0, 120)}${r.text.length > 120 ? '\u2026' : ''}` : 'Nothing selected. Say what to write, or select words to refine.'
        for (const b of refine.querySelectorAll('button')) b.disabled = !r.text && b.dataset.refine !== 'summarize'
      }
      this.editor.on('selectionUpdate', this.assistSync)
      const imp = gbtn('Improve document', () => run('improve', 'Improve document', { text: this.documentText(), whole: true }), 'Rewrite the whole document with what you say above and the persona')
      imp.dataset.f = 'assist-improve'
      a.append(
        sel,
        prompt,
        el('div', 'row').appendChild(go).parentNode,
        el('div', 'rd-outline-title', 'Writing style'),
        field('Match the style of', styleSel),
        el('div', 'rd-outline-title', 'Write from these documents'),
        sourcesBox,
        el('div', 'rd-outline-title', 'Write from your mail'),
        mailBox,
        el('div', 'rd-outline-title', 'Write from web pages'),
        webBox,
        el('div', 'rd-outline-title', 'Refine'),
        refine,
        el('div', 'rd-outline-title', 'Improve the whole document'),
        field('For', persona),
        personaOther,
        el('div', 'row').appendChild(imp).parentNode,
        out,
        el('div', 'rd-outline-title', 'Make a file from the prompt'),
        makeRow,
        makeOut,
      )
      if (action && range.text) run(action)
      else if (action === 'summarize') run('summarize')
      else prompt.focus()
    })
  }

  // Edit, Paste and match my writing style: what is on the clipboard goes through the style sample the person chose, then into the document
  P.pasteMatchStyle = async function () {
    const info = await this.assistInfo(true)
    if (!info.on) return this.setSaved(info.message || NO_MODEL)
    const st = savedStyle()
    if (!st) return this.assistPanel()
    let clip = ''
    try {
      clip = await navigator.clipboard.readText()
    } catch (_) {
      return this.setSaved('This browser did not let the page read the clipboard. Allow it, or paste and use Match my writing style.')
    }
    if (!clip.trim()) return this.setSaved('The clipboard is empty.')
    this.setSaved('Matching your style\u2026')
    const res = await post(`/documents/${this.id}/assist`, { action: 'match', text: clip, styleDoc: st.id })
    if (res.status !== 200) return this.setSaved(res.json.error || 'The assistant could not answer')
    this.assistPut(res.json.text, this.assistTarget(), true)
    this.setSaved('Pasted in your style')
  }

  // a small Refine button that floats by a selection, as in Docs
  P.assistFloatStart = function () {
    const s = this
    if (!s.canEdit) return
    const b = el('button', 'rd-refine-float', 'Refine')
    b.type = 'button'
    b.hidden = true
    b.title = 'Refine the selected text with the assistant'
    b.addEventListener('mousedown', (ev) => ev.preventDefault())
    const menu = el('div', 'rd-refine-menu')
    menu.hidden = true
    menu.setAttribute('role', 'menu')
    for (const [k, t] of REFINE) {
      const m = gbtn(t, () => {
        menu.hidden = true
        s.assistPanel(k)
      })
      m.setAttribute('role', 'menuitem')
      menu.appendChild(m)
    }
    const more = gbtn('Custom\u2026', () => {
      menu.hidden = true
      s.assistPanel()
    })
    menu.appendChild(more)
    b.addEventListener('click', () => (menu.hidden = !menu.hidden))
    const scroll = s.host.querySelector('.rd-scroll')
    scroll.style.position = scroll.style.position || 'relative'
    scroll.append(b, menu)
    const place = () => {
      const { from, to } = s.editor.state.selection
      const show = s.canEdit && s.mode !== 'view' && from !== to && s.editor.view.hasFocus() && !s.editor.isActive('table')
      b.hidden = !show
      if (!show) menu.hidden = true
      if (!show) return
      try {
        const c = s.editor.view.coordsAtPos(to)
        const r = scroll.getBoundingClientRect()
        const x = c.left - r.left + scroll.scrollLeft
        const y = c.bottom - r.top + scroll.scrollTop + 6
        b.style.left = menu.style.left = Math.max(4, x) + 'px'
        b.style.top = y + 'px'
        menu.style.top = y + 30 + 'px'
      } catch (_) {
        b.hidden = true
      }
    }
    const statusBtn = gbtn('Help me write', () => s.assistPanel(), 'Help me write: the assistant writes and refines beside the page')
    statusBtn.classList.add('rd-assistbtn')
    const vc = s.host.querySelector('.rd-viewctl')
    if (vc) vc.prepend(statusBtn)
    s.editor.on('selectionUpdate', place)
    s.editor.on('blur', () => setTimeout(() => !menu.matches(':hover') && (b.hidden = true), 150))
  }

  // ---- Insert, Generate an image --------------------------------------------------------------------------------------
  P.imagePanel = function () {
    return this.sidePanel('image', 'Generate an image', async (a) => {
      const info = await this.assistInfo(true)
      if (!info.on) return a.appendChild(el('p', 'rd-assist-off', info.message || NO_MODEL))
      if (!info.images) return a.appendChild(el('p', 'rd-assist-off', 'No picture model is connected. An admin names one for the assistant\u2019s model server (the chart\u2019s assistant.imageModel), and this panel then draws pictures from words.'))
      const prompt = el('textarea')
      prompt.rows = 3
      prompt.dataset.f = 'image-prompt'
      prompt.placeholder = 'Describe the picture: the subject, the setting, the background'
      prompt.setAttribute('aria-label', 'Describe the picture')
      const grid = el('div', 'rd-assist-grid')
      const say = el('div', 'muted small')
      say.setAttribute('aria-live', 'polite')
      const draw = async (n) => {
        const p = prompt.value.trim()
        if (!p) return say.replaceChildren('Describe the picture first.')
        for (let i = 0; i < n; i++) {
          say.textContent = `Drawing ${i + 1} of ${n}\u2026`
          const r = await post(`/documents/${this.id}/assist/image`, { prompt: p })
          if (r.status !== 200) return say.replaceChildren(r.json.error || 'The model could not draw that')
          const src = `data:${r.json.type};base64,${r.json.data}`
          const fig = el('button', 'rd-assist-pick')
          fig.type = 'button'
          fig.title = 'Insert this picture'
          const img = el('img')
          img.src = src
          img.alt = p
          fig.appendChild(img)
          // the picture is turned into a file from its own bytes: the page may not fetch a data address
          const bytes = Uint8Array.from(atob(r.json.data), (c) => c.charCodeAt(0))
          fig.addEventListener('click', async () => {
            const ext = (r.json.type.split('/')[1] || 'png').replace('jpeg', 'jpg')
            try {
              await this.addImages([new File([bytes], `${p.slice(0, 80)}.${ext}`, { type: r.json.type })])
            } catch (e) {
              say.textContent = 'The picture could not be added to the document.'
            }
          })
          grid.appendChild(fig)
        }
        say.textContent = 'Click a picture to put it in the document.'
      }
      const row = el('div', 'row')
      row.append(gbtn('Create', () => { grid.textContent = ''; draw(3) }), gbtn('View more', () => draw(3), 'Draw three more'))
      a.append(prompt, row, say, grid)
      prompt.focus()
    })
  }

  // ---- Tools, Audio: Listen to this tab / Listen to document summary, and Insert, Audio ---------------------------------------
  // With a speech model connected the narrators below read it from Hearth's own server; without one the voices on this device do. Either way
  // the words go nowhere else.
  P.listenPanel = function (summary) {
    return this.sidePanel('listen', summary ? 'Listen to document summary' : 'Listen to this tab', async (a) => {
      const narr = await narrationInfo(this.id, true)
      if (!narr.speech && !window.speechSynthesis) return a.appendChild(el('p', 'rd-assist-off', 'This browser has no speech voices and no speech model is connected, so it cannot read the document aloud. Another browser on this device may.'))
      let text = this.documentText()
      if (!text.trim()) return a.appendChild(el('p', 'muted small', 'The document is empty, so there is nothing to listen to.'))
      if (summary) {
        const info = await this.assistInfo(true)
        if (!info.on) return a.appendChild(el('p', 'rd-assist-off', info.message || NO_MODEL))
        a.appendChild(el('div', 'muted small', 'Summarizing\u2026'))
        const r = await post(`/documents/${this.id}/assist`, { action: 'summarize', text: text.slice(0, 20000) })
        a.lastChild.remove()
        if (r.status !== 200) return a.appendChild(el('p', 'rd-assist-off', r.json.error || 'The assistant could not summarize it'))
        text = r.json.text
        const shown = el('div', 'rd-assist-text', text)
        shown.dataset.f = 'listen-summary'
        a.appendChild(shown)
      }
      if (this.reader) this.reader.stop()
      let floater = null
      const status = el('div', 'muted small')
      status.setAttribute('aria-live', 'polite')
      status.dataset.f = 'listen-status'
      const reader = new Reader(this.id, {
        narrator: savedNarrator(),
        onState: (s, d) => {
          status.textContent = { loading: 'Getting the voice ready\u2026', playing: d && d.of > 1 ? `Reading part ${d.part} of ${d.of}` : 'Reading', paused: 'Paused', done: 'Finished', stopped: 'Stopped', error: d || 'The voice stopped' }[s] || ''
          if (floater) floater.state(s, status.textContent)
        },
      })
      this.reader = reader
      const speed = document.createElement('select')
      speed.setAttribute('aria-label', 'Speed')
      for (const v of [0.75, 1, 1.25, 1.5, 2]) { const o = el('option', '', v + 'x'); o.value = v; speed.appendChild(o) }
      speed.value = '1'
      speed.addEventListener('change', () => reader.setRate(+speed.value))
      const vsel = document.createElement('select')
      vsel.setAttribute('aria-label', narr.speech ? 'Narrator' : 'Voice')
      vsel.dataset.f = 'listen-voice'
      if (narr.speech) {
        for (const n of narr.narrators) { const o = el('option', '', `${n.name}, ${n.style.toLowerCase()}`); o.value = n.id; vsel.appendChild(o) }
        vsel.value = reader.narrator && narr.narrators.some((n) => n.id === reader.narrator) ? reader.narrator : narr.narrators[0].id
        reader.narrator = vsel.value
        vsel.addEventListener('change', () => { saveNarrator(vsel.value); if (reader.state === 'playing' || reader.state === 'paused') { reader.narrator = vsel.value; reader.start(text) } else reader.narrator = vsel.value })
      } else {
        const synth = window.speechSynthesis
        const loadVoices = () => {
          vsel.textContent = ''
          for (const v of synth.getVoices()) { const o = el('option', '', `${v.name} (${v.lang})`); o.value = v.voiceURI; vsel.appendChild(o) }
          reader.voice = synth.getVoices().find((v) => v.voiceURI === vsel.value) || null
        }
        loadVoices()
        synth.addEventListener && synth.addEventListener('voiceschanged', loadVoices)
        vsel.addEventListener('change', () => { reader.voice = synth.getVoices().find((v) => v.voiceURI === vsel.value) || null })
        if (!synth.getVoices().length) status.textContent = 'This device has no voices installed yet.'
      }
      // Play also floats the player over the page, so it can be moved out of the way and stays while the panel is closed
      const playNow = () => {
        reader.narrator = narr.speech ? vsel.value : reader.narrator
        if (!floater) floater = this.floatPlayer(reader, playNow)
        floater.show()
        if (reader.state === 'paused') reader.resume()
        else reader.start(text)
      }
      const row = el('div', 'row')
      row.append(
        gbtn('Play', () => playNow()),
        gbtn('Pause', () => reader.pause()),
        gbtn('Stop', () => reader.stop()),
      )
      a.append(row, field(narr.speech ? 'Narrator' : 'Voice', vsel), field('Speed', speed), status)
    })
  }

  // Insert, Audio: a Listen button with the words it reads. Select words first and they become the narration; with nothing selected the button
  // comes with a line to type over. The narrator is the reader's own choice unless one is named here.
  P.insertAudio = async function () {
    const e = this.editor
    let { from, to, empty } = e.state.selection
    // with the caret in an audio button the dialog edits that button
    let at = -1
    let cur = null
    const $f = e.state.selection.$from
    for (let d = $f.depth; d > 0; d--) if ($f.node(d).type.name === 'listen') { at = $f.before(d); cur = $f.node(d); break }
    const picked = cur ? cur.textContent : empty ? '' : e.state.doc.textBetween(from, to, ' ').trim()
    const info = await narrationInfo(this.id, true)
    const body = el('div', 'rd-fields')
    const words = document.createElement('textarea')
    words.rows = 4
    words.value = picked
    words.placeholder = 'What the button reads aloud'
    words.dataset.f = 'audio-text'
    const who = document.createElement('select')
    who.dataset.f = 'audio-narrator'
    const none = el('option', '', 'Each reader\'s own choice')
    none.value = ''
    who.appendChild(none)
    for (const n of info.narrators) { const o = el('option', '', `${n.name}, ${n.style.toLowerCase()}`); o.value = n.id; who.appendChild(o) }
    if (cur) who.value = cur.attrs.narrator || ''
    const speed = document.createElement('select')
    speed.dataset.f = 'audio-speed'
    for (const v of [0.75, 1, 1.25, 1.5, 2]) { const o = el('option', '', v + 'x'); o.value = String(v); speed.appendChild(o) }
    speed.value = String(cur ? cleanRate(cur.attrs.rate) : 1)
    const size = document.createElement('select')
    size.dataset.f = 'audio-size'
    for (const [k, t] of [['s', 'Small'], ['m', 'Medium'], ['l', 'Large']]) { const o = el('option', '', t); o.value = k; size.appendChild(o) }
    size.value = cur ? cleanSize(cur.attrs.size) : 'm'
    const color = document.createElement('input')
    color.type = 'color'
    color.dataset.f = 'audio-color'
    color.value = (cur && cleanColor(cur.attrs.color)) || '#3b6fd1'
    const plain = document.createElement('input')
    plain.type = 'checkbox'
    plain.dataset.f = 'audio-color-default'
    plain.checked = !(cur && cleanColor(cur.attrs.color))
    const pl = el('label', 'rd-field')
    pl.append(plain, el('span', '', 'Use the standard button color'))
    const time = el('div', 'muted small')
    time.dataset.f = 'audio-time'
    time.setAttribute('aria-live', 'polite')
    const redraw = () => (time.textContent = words.value.trim() ? 'Time to read: ' + readTime(words.value, +speed.value) : '')
    words.addEventListener('input', redraw)
    speed.addEventListener('change', redraw)
    redraw()
    body.append(field('Narration', words), info.speech ? field('Narrator', who) : el('p', 'muted small', 'No speech model is connected, so each reader hears the voice on their own device.'), field('Speed', speed), field('Button size', size), field('Button color', color), pl, time)
    this.dialog(cur ? 'Edit audio' : 'Insert audio', body, () => {
      const t = words.value.trim()
      if (!t) return
      const attrs = { narrator: who.value || '', rate: cleanRate(+speed.value), size: size.value, color: plain.checked ? '' : color.value }
      if (cur) {
        const tr = e.state.tr.setNodeMarkup(at, undefined, attrs)
        if (t !== cur.textContent) tr.replaceWith(at + 1, at + 1 + cur.content.size, e.state.schema.text(t))
        e.view.dispatch(tr)
        return
      }
      const node = { type: 'listen', attrs, content: [{ type: 'text', text: t }] }
      const c = e.chain().focus()
      if (!empty) c.deleteRange({ from, to })
      c.insertContent([node, { type: 'text', text: ' ' }]).run()
    }, cur ? 'Apply' : 'Insert')
    setTimeout(() => words.focus(), 0)
  }

  // ---- a drafted reply in a comment thread -------------------------------------------------------------------------------
  P.draftReply = async function (c, input, note) {
    const info = await this.assistInfo(true)
    note.textContent = ''
    if (!info.on) { note.textContent = info.message || NO_MODEL; return }
    note.textContent = 'Drafting a reply\u2026'
    const thread = [c, ...this.threads.filter((x) => x.parent_id === c.id)].map((x) => ({ author: x.author_name || 'Someone', body: x.body }))
    const r = await post(`/documents/${this.id}/assist/reply`, { quote: (c.anchor && c.anchor.quote) || '', thread, instruction: input.value.trim(), context: this.documentText().slice(0, 12000) })
    if (r.status !== 200) { note.textContent = r.json.error || 'The assistant could not draft a reply'; return }
    note.textContent = 'Drafted. Read it, change it if you like, and press Enter to reply.'
    input.value = r.json.text
    input.focus()
  }
}

// ---- Smart Compose: the next few words in grey at the end of what you are typing; Tab or the right arrow takes them, anything else drops them. -----------
// It asks the company's own assistant model after a pause in typing, only at the end of a paragraph, only while the person can edit, and only when a
// model is connected. Turned on for everyone; Tools, Smart Compose switches it off for this browser.
export const composeOn = () => {
  try {
    return window.localStorage.getItem('hearth.compose') !== '0'
  } catch (_) {
    return true
  }
}
const composeKey = new PluginKey('hearthCompose')
export function composePlugin(s) {
  let timer = null
  let ctl = null
  let stamp = 0
  const clear = () => {
    if (timer) clearTimeout(timer)
    timer = null
    if (ctl) ctl.abort()
    ctl = null
  }
  const ask = async (view) => {
    const { state } = view
    const sel = state.selection
    if (!sel.empty || !s.canEdit || s.mode === 'view' || !composeOn()) return
    const $f = sel.$from
    if ($f.parent.type.name !== 'paragraph' || $f.parentOffset !== $f.parent.content.size || $f.parent.textContent.trim().length < 12) return
    const info = await s.assistInfo()
    if (!info.on) return
    const mine = ++stamp
    const before = state.doc.textBetween(Math.max(0, $f.start() - 1200), sel.from, '\n\n', ' ')
    ctl = new AbortController()
    let r
    try {
      r = await fetch(`/documents/${s.id}/assist`, { method: 'POST', credentials: 'same-origin', signal: ctl.signal, headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'complete', text: before }) })
    } catch (_) {
      return
    }
    if (mine !== stamp || !r.ok) return
    const j = await r.json().catch(() => ({}))
    const text = String(j.text || '').trim()
    if (!text || view.state.selection.from !== sel.from || view.state.doc !== state.doc) return
    view.dispatch(view.state.tr.setMeta(composeKey, { text, pos: sel.from }))
  }
  return new Plugin({
    key: composeKey,
    state: {
      init: () => null,
      apply: (tr, v) => {
        const m = tr.getMeta(composeKey)
        if (m) return m
        // typing, moving the caret or any other change drops the suggestion
        return tr.docChanged || tr.selectionSet ? null : v
      },
    },
    props: {
      decorations(state) {
        const v = composeKey.getState(state)
        if (!v) return null
        const w = document.createElement('span')
        w.className = 'rd-ghost'
        w.setAttribute('aria-hidden', 'true')
        const lead = /\s$/.test(state.doc.textBetween(Math.max(0, v.pos - 1), v.pos)) || /^[.,;:!?)]/.test(v.text) ? '' : ' '
        w.textContent = lead + v.text
        return DecorationSet.create(state.doc, [Decoration.widget(v.pos, w, { side: 1, key: 'compose' })])
      },
      handleKeyDown(view, ev) {
        const v = composeKey.getState(view.state)
        if (v && v.pos === view.state.selection.from && (ev.key === 'Tab' || ev.key === 'ArrowRight') && !ev.shiftKey && !ev.ctrlKey && !ev.metaKey && !ev.altKey) {
          const lead = /\s$/.test(view.state.doc.textBetween(Math.max(0, v.pos - 1), v.pos)) || /^[.,;:!?)]/.test(v.text) ? '' : ' '
          view.dispatch(view.state.tr.insertText(lead + v.text, v.pos))
          ev.preventDefault()
          return true
        }
        if (v && ev.key === 'Escape') {
          view.dispatch(view.state.tr.setMeta(composeKey, null).setSelection(view.state.selection))
          return false
        }
        return false
      },
    },
    view: () => ({
      update: (view, prev) => {
        if (view.state.doc === prev.doc && view.state.selection.eq(prev.selection)) return
        clear()
        if (!composeOn()) return
        timer = setTimeout(() => ask(view), 900)
      },
      destroy: clear,
    }),
  })
}

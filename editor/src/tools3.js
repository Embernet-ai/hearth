// Tools in Documents that Docs has and this editor was missing: Grammar suggestions (inside Spelling and grammar), Voice typing and Define.
// Grammar runs in the browser on rules written here. Voice typing sends a few seconds of microphone audio at a time to the company's own speech-to-text
// model over Hearth's server, and keeps none of it. Define asks the model the company connected to Hearth's assistant.
import { check } from './grammar.js'
import { joinWindow, stable, ringPush, windowSeconds, MAX_WINDOW_SEC, OVERLAP_SEC } from './voicejoin.js'

const post = (url, body) => fetch(url, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))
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

// Spoken punctuation, as Docs takes it: "comma", "period", "question mark", "new line", "new paragraph"
export function spoken(text) {
  return text
    .replace(/\s*\b(new paragraph)\b[.,]?\s*/gi, '\n\n')
    .replace(/\s*\b(new line)\b[.,]?\s*/gi, '\n')
    // these four close a sentence, so they only count at the end of what was heard: "the period of the lease" stays as said
    .replace(/\s+\b(period|full stop)\b[.,]?\s*$/gi, '.')
    .replace(/\s+\bquestion mark\b[.,]?\s*$/gi, '?')
    .replace(/\s+\bexclamation (point|mark)\b[.,]?\s*$/gi, '!')
    .replace(/\s+\bcomma\b[.,]?/gi, ',')
    .replace(/\s+\bcolon\b[.,]?/gi, ':')
    .replace(/\s+\bsemicolon\b[.,]?/gi, ';')
}

// encodeWav writes mono samples (-1 to 1) as a 16-bit PCM WAV file, which a whisper.cpp server reads as it is
export function encodeWav(samples, rate) {
  const buf = new ArrayBuffer(44 + samples.length * 2)
  const v = new DataView(buf)
  const str = (o, s) => { for (let i = 0; i < s.length; i++) v.setUint8(o + i, s.charCodeAt(i)) }
  str(0, 'RIFF'); v.setUint32(4, 36 + samples.length * 2, true); str(8, 'WAVE'); str(12, 'fmt ')
  v.setUint32(16, 16, true); v.setUint16(20, 1, true); v.setUint16(22, 1, true); v.setUint32(24, rate, true); v.setUint32(28, rate * 2, true); v.setUint16(32, 2, true); v.setUint16(34, 16, true)
  str(36, 'data'); v.setUint32(40, samples.length * 2, true)
  for (let i = 0; i < samples.length; i++) v.setInt16(44 + i * 2, Math.max(-1, Math.min(1, samples[i])) * 0x7fff, true)
  return new Uint8Array(buf)
}

// resample mono samples from one rate to 16 kHz, the rate a speech-to-text model wants
export function to16k(samples, rate) {
  if (rate === 16000) return samples
  const n = Math.floor((samples.length * 16000) / rate)
  const out = new Float32Array(n)
  const step = rate / 16000
  for (let i = 0; i < n; i++) {
    const x = i * step
    const j = Math.floor(x)
    const f = x - j
    out[i] = samples[j] * (1 - f) + (samples[Math.min(j + 1, samples.length - 1)] || 0) * f
  }
  return out
}

const STEP_MS = 3000 // and a new one goes every three, so every word is in three or four pieces and none falls between

// the grammar suggestions for every paragraph: where each one sits in the document, so Fix lands on the right words
export function grammarIssues(doc) {
  const out = []
  doc.descendants((node, pos) => {
    if (!node.isTextblock) return
    const text = node.textBetween(0, node.content.size, '\n', '\ufffc')
    for (const g of check(text)) out.push({ ...g, from: pos + 1 + g.start, to: pos + 1 + g.end, was: text.slice(g.start, g.end), around: text.slice(Math.max(0, g.start - 24), Math.min(text.length, g.end + 24)) })
  })
  return out
}

export function installTools3(Session) {
  const P = Session.prototype

  // the section Spelling and grammar shows under the misspelled words
  P.grammarSection = function (body) {
    const wrap = el('div', 'rd-grammar')
    wrap.dataset.f = 'grammar'
    body.appendChild(el('h3', '', 'Grammar suggestions'))
    body.appendChild(wrap)
    const ignored = (this.grammarIgnored = this.grammarIgnored || new Set())
    const draw = () => {
      wrap.textContent = ''
      const list = grammarIssues(this.editor.state.doc).filter((g) => !ignored.has(g.rule + '|' + g.was))
      if (!list.length) return wrap.appendChild(el('div', 'muted small', 'No grammar suggestions.'))
      for (const g of list.slice(0, 60)) {
        const row = el('div', 'row rd-grammar-row')
        row.dataset.rule = g.rule
        const what = el('span', '')
        what.append(el('strong', '', g.message), el('span', 'muted small', '  \u201c' + g.around + '\u201d'))
        row.append(
          what,
          gbtn('Fix', () => {
            const cur = this.editor.state.doc
            if (g.to > cur.content.size || cur.textBetween(g.from, g.to, '\n', '\ufffc') !== g.was) return this.setSaved('The words changed since the check. Run it again.')
            this.editor.chain().focus().insertContentAt({ from: g.from, to: g.to }, g.fix).run()
            draw()
          }, 'Apply this suggestion'),
          gbtn('Ignore', () => {
            ignored.add(g.rule + '|' + g.was)
            draw()
          }),
        )
        wrap.appendChild(row)
      }
    }
    draw()
  }

  // ---- Voice typing --------------------------------------------------------------------------------------------------
  P.voiceOn = function () {
    return !!this.voice
  }

  P.toggleVoice = async function () {
    if (!this.canEdit) return
    if (this.voice) return this.stopVoice()
    const info = await this.assistInfo(true)
    if (!info.on || !info.transcribe) return this.setSaved(!info.on ? info.message : 'No speech-to-text model is connected to Hearth. An admin names one under Settings, Assistant.')
    const AC = window.AudioContext || window.webkitAudioContext
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia || !AC) return this.setSaved('This browser cannot use the microphone.')
    let stream
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true })
    } catch (_) {
      return this.setSaved('Voice typing needs the microphone. Allow it for this site and try again.')
    }
    const actx = new AC()
    const src = actx.createMediaStreamSource(stream)
    const proc = actx.createScriptProcessor(4096, 1, 1)
    const mute = actx.createGain()
    mute.gain.value = 0
    const v = (this.voice = { stream, actx, src, proc, mute, ring: { chunks: [], len: 0 }, total: 0, sent: 0, prev: '', chain: Promise.resolve(), alive: true })
    proc.onaudioprocess = (ev) => {
      const d = new Float32Array(ev.inputBuffer.getChannelData(0))
      v.total += d.length
      // nothing older than one window is ever needed again
      ringPush(v.ring, d, Math.round(actx.sampleRate * MAX_WINDOW_SEC))
    }
    src.connect(proc)
    proc.connect(mute)
    mute.connect(actx.destination)
    this.setSaved('Voice typing is on: speak, and the words land at the cursor')
    this.voiceButtons(true)
    v.timer = setInterval(() => this.voiceWindow(false), STEP_MS)
  }

  // voiceWindow sends the last eight seconds heard. Pieces go one at a time and in order, and each answer is typed after the words the one before it already typed.
  P.voiceWindow = function (last) {
    const v = this.voice
    if (!v) return
    // one piece is with the model at a time: when it is slower than the microphone the next window waits for it and then covers everything unsent
    if (v.busy && !last) return
    const rate = v.actx.sampleRate
    const fresh = v.total - v.sent
    if (fresh < rate * (last ? 0.4 : 1.5)) return
    let all = new Float32Array(v.ring.len)
    let at = 0
    for (const c of v.ring.chunks) {
      all.set(c, at)
      at += c.length
    }
    // past the longest window the oldest unsent sound cannot be sent: that is said in the console and on the page, never silently
    if (fresh / rate + OVERLAP_SEC > MAX_WINDOW_SEC) {
      v.skipped = (v.skipped || 0) + (fresh / rate + OVERLAP_SEC - MAX_WINDOW_SEC)
      console.warn('voice typing: the model is slower than the microphone, so about ' + Math.round(v.skipped) + ' seconds of the oldest sound were skipped')
      this.setSaved('Voice typing is behind your speech: the model is too slow, so the oldest words are skipped')
    }
    const win = all.subarray(Math.max(0, all.length - Math.round(rate * windowSeconds(fresh / rate))))
    // the new audio alone decides whether anyone spoke, so a silent stretch sends nothing and asks the model for nothing
    const tail = win.subarray(Math.max(0, win.length - fresh))
    let sum = 0
    for (let i = 0; i < tail.length; i++) sum += tail[i] * tail[i]
    v.sent = v.total
    if (Math.sqrt(sum / Math.max(1, tail.length)) < 0.006) return
    const wav = new Blob([encodeWav(to16k(win, rate), 16000)], { type: 'audio/wav' })
    v.busy = true
    v.chain = v.chain.then(() => this.voiceSend(wav, last)).catch(() => {}).then(() => { v.busy = false })
  }

  P.voiceSend = async function (blob, last) {
    const v = this.voice || this.voiceEnding
    if (!v) return
    const r = await fetch(`/documents/${this.id}/assist/transcribe`, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': blob.type || 'audio/wav' }, body: blob })
    const j = await r.json().catch(() => ({}))
    if (r.status !== 200) {
      this.stopVoice(true)
      return this.setSaved(j.error || 'Voice typing stopped: the model could not hear it')
    }
    const heard = (j.text || '').trim()
    if (!heard) return
    v.full = heard
    this.voiceType(v, stable(heard, last))
  }

  // voiceType types the words of one window's stable text that the windows before it have not typed
  P.voiceType = function (v, kept) {
    const add = joinWindow(v.prev, kept)
    v.prev = kept
    const text = spoken(add.trim())
    if (!text) return
    const { state } = this.editor
    const before = state.doc.textBetween(Math.max(0, state.selection.from - 1), state.selection.from, '\n')
    const lead = before && !/[\s\n(]/.test(before) && !/^[.,;:!?)\n]/.test(text) ? ' ' : ''
    this.editor.chain().focus().insertContent(lead + text).run()
  }

  // stopping sends what was heard since the last piece, types its answer, and only then lets go of the microphone
  P.stopVoice = async function (failed) {
    const v = this.voice
    if (!v) return
    clearInterval(v.timer)
    if (!failed) this.voiceWindow(true)
    v.alive = false
    this.voice = null
    this.voiceEnding = v
    this.voiceButtons(false)
    try {
      v.proc.disconnect()
      v.src.disconnect()
      v.mute.disconnect()
    } catch (_) { /* already apart */ }
    for (const t of v.stream.getTracks()) t.stop()
    v.actx.close().catch(() => {})
    if (!failed) {
      await v.chain
      // the last window's own last words are typed now, when no window after it will hear them
      if (v.full && stable(v.full, true) !== v.prev) this.voiceType(v, stable(v.full, true))
    }
    this.voiceEnding = null
    this.setSaved('Voice typing is off')
  }

  P.voiceButtons = function (on) {
    for (const b of this.host.querySelectorAll('[data-active="voice-toggle"]')) b.setAttribute('aria-pressed', String(on))
  }

  // ---- Define --------------------------------------------------------------------------------------------------------
  P.definePanel = function () {
    const { from, to } = this.editor.state.selection
    let word = from === to ? '' : this.editor.state.doc.textBetween(from, to, ' ').trim()
    if (!word) {
      const $p = this.editor.state.doc.resolve(from)
      const t = $p.parent.textBetween(0, $p.parent.content.size, ' ', '\ufffc')
      const at = $p.parentOffset
      const re = /[\p{L}\p{N}'\u2019-]+/gu
      for (let m = re.exec(t); m; m = re.exec(t)) if (at >= m.index && at <= m.index + m[0].length) word = m[0]
    }
    const context = word && from !== to ? this.editor.state.doc.textBetween(Math.max(0, from - 160), Math.min(this.editor.state.doc.content.size, to + 160), ' ') : ''
    this.sidePanel('define', 'Define', async (a) => {
      const info = await this.assistInfo(true)
      if (!info.on) return a.appendChild(el('p', 'rd-assist-off', info.message))
      const inp = el('input')
      inp.type = 'text'
      inp.value = word
      inp.placeholder = 'A word or phrase'
      inp.dataset.f = 'define-word'
      inp.setAttribute('aria-label', 'Word to define')
      const out = el('div', 'rd-assist-out')
      out.setAttribute('aria-live', 'polite')
      const run = async () => {
        const w = inp.value.trim()
        if (!w) return
        out.textContent = ''
        out.appendChild(el('div', 'muted small', 'Looking it up\u2026'))
        const r = await post(`/documents/${this.id}/assist`, { action: 'define', text: w, context })
        out.textContent = ''
        if (r.status !== 200) return out.appendChild(el('p', 'rd-assist-off', r.json.error || 'The assistant could not answer'))
        const box = el('div', 'rd-assist-text')
        box.dataset.f = 'define-result'
        box.textContent = r.json.text
        out.appendChild(box)
      }
      inp.addEventListener('keydown', (e) => e.key === 'Enter' && (e.preventDefault(), run()))
      const go = gbtn('Define', run, 'Look this word up')
      go.classList.add('primary')
      go.dataset.f = 'define-go'
      const row = el('div', 'row')
      row.append(inp, go)
      a.append(row, out)
      if (word) run()
      else inp.focus()
    })
  }
}

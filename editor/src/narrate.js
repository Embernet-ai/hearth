// Reading aloud for Documents, shared by Tools, Audio, Listen and the Listen buttons Insert, Audio puts in the text. With a speech model
// connected to Hearth's assistant the words are spoken by one of seven named narrators and come back from Hearth's own server as audio; with
// none, the voices on the person's own device read them. Either way only one thing reads at a time, and Stop, Pause and Speed work the same.

const json = (url) => fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))

const KEY = 'hearth.narrator'
const infoCache = new Map()

// what the document's server can do: speech on or off, and the narrators on offer
export async function narrationInfo(docId, fresh) {
  if (!infoCache.has(docId) || fresh) {
    const r = await json(`/documents/${docId}/assist.json`)
    const j = r.status === 200 ? r.json : {}
    infoCache.set(docId, { speech: !!j.speech, narrators: j.narrators || [] })
  }
  return infoCache.get(docId)
}

export const savedNarrator = () => {
  try {
    return localStorage.getItem(KEY) || ''
  } catch (_) {
    return ''
  }
}
export const saveNarrator = (id) => {
  try {
    localStorage.setItem(KEY, id)
  } catch (_) {}
}

// text split into pieces a model reads in one go: whole sentences, never more than max characters
export function pieces(text, max) {
  const parts = String(text).match(/[^.!?\n]+[.!?]*\s*/g) || [String(text)]
  const out = []
  let cur = ''
  const push = () => {
    if (cur.trim()) out.push(cur.trim())
    cur = ''
  }
  for (let p of parts) {
    while (p.length > max) {
      const at = p.lastIndexOf(' ', max)
      const cut = at > 40 ? at : max
      if ((cur + p.slice(0, cut)).length > max) push()
      cur += p.slice(0, cut)
      push()
      p = p.slice(cut)
    }
    if ((cur + p).length > max) push()
    cur += p
  }
  push()
  return out
}

let current = null // the one reader that is reading now

// A Reader reads text in order. start(text) begins, pause() and resume() hold and go on, stop() ends it, and onState tells the page
// what it is doing: 'loading', 'playing', 'paused', 'done', 'stopped' or 'error' with a message.
export class Reader {
  constructor(docId, opts) {
    this.docId = docId
    this.narrator = (opts && opts.narrator) || ''
    this.rate = (opts && opts.rate) || 1
    this.voice = null // a device voice, used only when no speech model is connected
    this.onState = (opts && opts.onState) || (() => {})
    this.gen = 0
    this.audio = null
    this.state = 'idle'
  }
  set(state, detail) {
    this.state = state
    this.onState(state, detail)
  }
  async start(text) {
    if (current && current !== this) current.stop()
    current = this
    const gen = ++this.gen
    this.halt()
    const info = await narrationInfo(this.docId)
    if (gen !== this.gen) return
    const n = pieces(text, info.speech ? 400 : 220)
    if (!n.length) return this.set('error', 'There is nothing to read.')
    if (info.speech) return this.viaModel(n, gen)
    return this.viaDevice(n, gen)
  }
  halt() {
    if (this.audio) {
      this.audio.pause()
      this.audio.src = ''
      this.audio = null
    }
    if (window.speechSynthesis) window.speechSynthesis.cancel()
  }
  async fetchPiece(text) {
    const r = await fetch(`/documents/${this.docId}/assist/speech`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', Accept: 'audio/*,application/json' },
      body: JSON.stringify({ text, narrator: this.narrator }),
    })
    if (!r.ok) {
      const j = await r.json().catch(() => ({}))
      throw new Error(j.error || 'The speech model could not read it')
    }
    return URL.createObjectURL(await r.blob())
  }
  async viaModel(n, gen) {
    this.set('loading')
    let next = this.fetchPiece(n[0])
    for (let i = 0; i < n.length; i++) {
      let url
      try {
        url = await next
      } catch (e) {
        if (gen === this.gen) this.set('error', e.message)
        return
      }
      if (gen !== this.gen) return URL.revokeObjectURL(url)
      next = i + 1 < n.length ? this.fetchPiece(n[i + 1]) : null
      if (next) next.catch(() => {})
      const a = new Audio(url)
      a.playbackRate = this.rate
      this.audio = a
      const ended = new Promise((res) => {
        a.onended = () => res(true)
        a.onerror = () => res(false)
      })
      try {
        await a.play()
      } catch (e) {
        if (gen === this.gen) this.set('error', 'The browser would not play the audio. Press Play again.')
        return
      }
      this.set('playing', { part: i + 1, of: n.length })
      const ok = await ended
      URL.revokeObjectURL(url)
      if (gen !== this.gen) return
      if (!ok) return this.set('error', 'The audio could not be played')
    }
    this.audio = null
    this.set('done')
  }
  viaDevice(n, gen) {
    const synth = window.speechSynthesis
    if (!synth) return this.set('error', 'This browser has no speech voices, and no speech model is connected, so it cannot read aloud.')
    let i = 0
    const say = () => {
      if (gen !== this.gen) return
      if (i >= n.length) return this.set('done')
      const u = new SpeechSynthesisUtterance(n[i])
      u.rate = this.rate
      if (this.voice) u.voice = this.voice
      u.onend = () => {
        if (gen === this.gen) {
          i++
          say()
        }
      }
      u.onerror = (ev) => {
        if (gen === this.gen && ev.error !== 'canceled' && ev.error !== 'interrupted') this.set('error', 'The voice stopped')
      }
      this.set('playing', { part: i + 1, of: n.length })
      synth.speak(u)
    }
    say()
  }
  pause() {
    if (this.audio) this.audio.pause()
    else if (window.speechSynthesis) window.speechSynthesis.pause()
    this.set('paused')
  }
  resume() {
    if (this.audio) this.audio.play().catch(() => {})
    else if (window.speechSynthesis) window.speechSynthesis.resume()
    this.set('playing')
  }
  setRate(r) {
    this.rate = r
    if (this.audio) this.audio.playbackRate = r
  }
  stop() {
    this.gen++
    this.halt()
    if (current === this) current = null
    this.set('stopped')
  }
}

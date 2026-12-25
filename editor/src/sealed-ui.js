// The encrypted document page (K36): keys unlocked in this tab, the text sealed here before it is sent, a banner that says plainly what changes,
// and the share and key dialogs. The cryptography is in sealed-crypto.js; the server side is internal/web/sealedpage.go.
import { Session, mount, setImageSink } from './richdoc.js'
import { richToMarkdown } from './convert.js'
import { createAccount, unlockWithPassphrase, unlockWithRecovery, passphraseWrap, sealDocument, openDocument, unb64, fingerprint } from './sealed-crypto.js'

// LOCAL is Halyard: the file is on this computer, people are known by their key card, and there is no server, search or assistant to speak of
let LOCAL = false
let unlocked = null // { keys, me } while this tab is unlocked
let keyRecord = null

const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}

async function api(url, body) {
  const o = { credentials: 'same-origin', headers: { Accept: 'application/json' } }
  if (body !== undefined) {
    o.method = 'POST'
    o.headers['Content-Type'] = 'application/json'
    o.body = JSON.stringify(body)
  }
  const r = await fetch(url, o)
  const j = await r.json().catch(() => ({}))
  return { status: r.status, json: j }
}

// ---- a modal that asks for something and answers with it ----
function modal(title, build) {
  return new Promise((resolve) => {
    const back = el('div', 'sealed-back')
    const box = el('div', 'sealed-box')
    box.setAttribute('role', 'dialog')
    box.setAttribute('aria-modal', 'true')
    box.setAttribute('aria-label', title)
    box.appendChild(el('h2', '', title))
    const done = (v) => {
      back.remove()
      resolve(v)
    }
    build(box, done)
    back.appendChild(box)
    document.body.appendChild(back)
    const first = box.querySelector('input, button')
    if (first) first.focus()
  })
}

function field(box, label, type, name) {
  const l = el('label', 'sealed-field')
  l.appendChild(el('span', '', label))
  const i = el('input')
  i.type = type
  i.name = name
  i.autocomplete = type === 'password' ? 'off' : 'off'
  l.appendChild(i)
  box.appendChild(l)
  return i
}

const WHAT_CHANGES_LOCAL = [
  'The file holds only scrambled text, so nothing else on this computer can read inside it, search included.',
  'Word, PDF and other exports are off. Download as Markdown, a web page or text runs here in the window, and Print makes a PDF.',
  'Share by adding the key card of each person, then send them the .hsealed file. Each person opens it with their own passphrase.',
  'Only one person edits a copy of the file at a time.',
  'If you lose your passphrase and your recovery key, nobody can open the file for you.',
]

const WHAT_CHANGES = [
  'Hearth search cannot read inside it, and the name shows as Encrypted document in lists.',
  'The assistant, translate, listen, email, e-signature and publish to the web are off, because each needs the server to read the text.',
  'Download and print run in your browser. Word and PDF files made by the server are off.',
  'Comments and the activity list on the details page are not encrypted, so keep private text out of them.',
  'One person saves at a time. If two people edit at once, the second is asked which copy to keep.',
  'If you lose your passphrase and your recovery key, nobody can open the document for you, not Hearth and not an admin.',
]

async function loadRecord() {
  const r = await api('/sealed/keys.json')
  if (r.status !== 200) throw new Error((r.json && r.json.error) || 'could not load your encryption keys')
  keyRecord = r.json
  return r.json
}

function newPassphrase(box) {
  const a = field(box, 'Encryption passphrase', 'password', 'pass')
  const b = field(box, 'Type it again', 'password', 'pass2')
  const err = el('p', 'sealed-err')
  box.appendChild(err)
  return { a, b, err, ok() {
    if (a.value.length < 12) return (err.textContent = 'Use at least 12 characters. A few ordinary words in a row is a strong choice.'), false
    if (a.value !== b.value) return (err.textContent = 'The two do not match.'), false
    return true
  } }
}

async function setup() {
  const made = await modal('Set up encryption', (box, done) => {
    box.appendChild(el('p', '', LOCAL ? 'Encrypted documents are locked on this computer before they are saved. Choose a passphrase that only you know. Halyard never sends it anywhere.' : 'Encrypted documents are locked on this device before they reach Hearth. Choose a passphrase that only you know. Hearth never sees it.'))
    const p = newPassphrase(box)
    const row = el('div', 'sealed-row')
    const go = el('button', 'primary', 'Make my keys')
    go.type = 'button'
    const no = el('button', 'ghost', 'Cancel')
    no.type = 'button'
    no.onclick = () => done(null)
    go.onclick = async () => {
      if (!p.ok()) return
      go.disabled = true
      go.textContent = 'Making keys'
      try {
        done(await createAccount(p.a.value))
      } catch (e) {
        p.err.textContent = e.message
        go.disabled = false
      }
    }
    row.append(go, no)
    box.appendChild(row)
  })
  if (!made) return null
  const ok = await modal('Keep your recovery key', (box, done) => {
    box.appendChild(el('p', '', 'This key opens your encryption keys if you forget your passphrase. Write it down or store it in a safe place. ' + (LOCAL ? 'Halyard' : 'Hearth') + ' does not keep it and cannot show it again.'))
    box.appendChild(el('pre', 'sealed-rk', made.recoveryKey))
    const l = el('label', 'sealed-check')
    const c = el('input')
    c.type = 'checkbox'
    l.append(c, el('span', '', ' I have saved my recovery key'))
    box.appendChild(l)
    const go = el('button', 'primary', 'Finish')
    go.type = 'button'
    go.onclick = async () => {
      if (!c.checked) return
      const r = await api('/sealed/keys', made.record)
      if (r.status !== 200) {
        box.appendChild(el('p', 'sealed-err', (r.json && r.json.error) || 'could not save your keys'))
        return
      }
      done(true)
    }
    box.appendChild(go)
  })
  if (!ok) return null
  return { keys: made.keys }
}

async function unlock(rec) {
  const r = await unlockBox(rec)
  return r === 'recover' ? recover(rec) : r
}

function unlockBox(rec) {
  return modal('Unlock your encrypted documents', (box, done) => {
    box.appendChild(el('p', '', LOCAL ? 'Enter your encryption passphrase. It stays in this window and is never sent anywhere.' : 'Enter your encryption passphrase. It stays in this browser tab and is never sent to Hearth.'))
    const p = field(box, 'Passphrase', 'password', 'pass')
    const err = el('p', 'sealed-err')
    box.appendChild(err)
    const go = el('button', 'primary', 'Unlock')
    go.type = 'button'
    const attempt = async () => {
      go.disabled = true
      go.textContent = 'Unlocking'
      try {
        done({ keys: await unlockWithPassphrase(rec.keys, p.value) })
      } catch (e) {
        err.textContent = e.message
        go.disabled = false
        go.textContent = 'Unlock'
      }
    }
    go.onclick = attempt
    p.addEventListener('keydown', (ev) => ev.key === 'Enter' && attempt())
    const row = el('div', 'sealed-row')
    const rec1 = el('button', 'ghost', 'I forgot it')
    rec1.type = 'button'
    rec1.onclick = () => done('recover')
    const cancel = el('button', 'ghost', 'Cancel')
    cancel.type = 'button'
    cancel.onclick = () => done(null)
    row.append(go, rec1, cancel)
    box.appendChild(row)
  })
}

// recover opens the keys with the recovery key and sets a new passphrase, or starts over when both are lost.
async function recover(rec) {
  const r = await modal('Recover your keys', (box, done) => {
    box.appendChild(el('p', '', 'Type your recovery key, then choose a new passphrase. Your documents stay as they are.'))
    const k = field(box, 'Recovery key', 'text', 'rk')
    const p = newPassphrase(box)
    const go = el('button', 'primary', 'Recover')
    go.type = 'button'
    go.onclick = async () => {
      if (!p.ok()) return
      try {
        const keys = await unlockWithRecovery(rec.keys, k.value)
        const wrap = await passphraseWrap(keys, p.a.value)
        const res = await api('/sealed/keys/passphrase', { pass_wrap: wrap })
        if (res.status !== 200) throw new Error((res.json && res.json.error) || 'could not save the new passphrase')
        done({ keys })
      } catch (e) {
        p.err.textContent = e.message
      }
    }
    const lost = el('button', 'ghost', 'I lost both')
    lost.type = 'button'
    lost.onclick = () => done('lost')
    const cancel = el('button', 'ghost', 'Cancel')
    cancel.type = 'button'
    cancel.onclick = () => done(null)
    const row = el('div', 'sealed-row')
    row.append(go, lost, cancel)
    box.appendChild(row)
  })
  return r === 'lost' ? startOver() : r
}

async function startOver() {
  const sure = await modal('Start over with new keys', (box, done) => {
    box.appendChild(el('p', '', 'This makes new keys. Documents that only you could open stay locked forever, because nobody else holds a key to them, ' + (LOCAL ? 'Halyard' : 'Hearth') + ' included. Documents shared with other people stay readable by them, and they can share them with your new keys.'))
    const row = el('div', 'sealed-row')
    const go = el('button', 'primary', 'Make new keys')
    go.type = 'button'
    go.onclick = () => done(true)
    const no = el('button', 'ghost', 'Cancel')
    no.type = 'button'
    no.onclick = () => done(false)
    row.append(go, no)
    box.appendChild(row)
  })
  if (!sure) return null
  const made = await modal('Choose a new passphrase', (box, done) => {
    const p = newPassphrase(box)
    const go = el('button', 'primary', 'Make my keys')
    go.type = 'button'
    go.onclick = async () => p.ok() && done(await createAccount(p.a.value))
    box.appendChild(go)
  })
  if (!made) return null
  const shown = await modal('Keep your new recovery key', (box, done) => {
    box.appendChild(el('pre', 'sealed-rk', made.recoveryKey))
    const l = el('label', 'sealed-check')
    const c = el('input')
    c.type = 'checkbox'
    l.append(c, el('span', '', ' I have saved my recovery key'))
    box.appendChild(l)
    const go = el('button', 'primary', 'Finish')
    go.type = 'button'
    go.onclick = async () => {
      if (!c.checked) return
      const r = await api('/sealed/keys/reset', made.record)
      if (r.status !== 200) return box.appendChild(el('p', 'sealed-err', (r.json && r.json.error) || 'could not save'))
      done(true)
    }
    box.appendChild(go)
  })
  return shown ? { keys: made.keys } : null
}

// ask is a small box with one text field: the name for a key card, or a key card pasted in.
function ask(title, hint, value, big) {
  return modal(title, (box, done) => {
    box.appendChild(el('p', '', hint))
    const f = el(big || value.length > 80 ? 'textarea' : 'input')
    f.value = value
    if (f.tagName === 'TEXTAREA') f.rows = 6
    f.style.width = '100%'
    box.appendChild(f)
    const row = el('div', 'sealed-row')
    const ok = el('button', 'primary', 'OK')
    ok.type = 'button'
    ok.onclick = () => done(f.value.trim())
    const no = el('button', 'ghost', 'Cancel')
    no.type = 'button'
    no.onclick = () => done(null)
    row.append(ok, no)
    box.appendChild(row)
  })
}

// keysReady returns the unlocked keys for this tab, asking for what is missing.
export async function keysReady() {
  if (unlocked) return unlocked
  const rec = await loadRecord()
  let got
  if (rec.setup) got = await setup()
  else got = await unlock(rec)
  if (!got) throw new Error('Encryption is locked. Reload the page to unlock it.')
  unlocked = { keys: got.keys, me: rec.me }
  if (!rec.setup) keyRecord = await loadRecord()
  else keyRecord = await loadRecord()
  return unlocked
}

window.addEventListener('pagehide', () => {
  unlocked = null
})

// ---- the session ----

const blocked = (url, id) => {
  const u = typeof url === 'string' ? url : url && url.url
  if (!u) return false
  const p = new URL(u, location.href).pathname
  return p.includes('/' + id) && !p.startsWith('/sealed/') ? true : /^\/(collab|comments|assist)\b/.test(p) || /^\/documents\/[^/]+\/(assist|translate|export|email|web|esign|files)/.test(p)
}

const MAX_PICTURE = 6 << 20

class SealedSession extends Session {
  constructor(host, id, canEdit) {
    super(host, id, canEdit)
    this.sealedMode = true
    this.rev = 0
    this.dek = null
    this.people = []
    this.saving = false
    this.pendingGrant = new Set()
    this.pendingRevoke = new Set()
  }

  async start() {
    const k = await keysReady()
    this.me = k.me
    const r = await api(`/sealed/${this.id}/data.json`)
    if (r.status !== 200) throw new Error((r.json && r.json.error) || 'cannot open')
    const d = r.json
    this.canEdit = !!d.can_edit
    this.people = d.people || []
    this.ownerId = d.owner
    this.rev = d.rev
    let doc = { type: 'doc', content: [{ type: 'paragraph' }] }
    this.title = 'Untitled encrypted document'
    if (d.envelope) {
      const env = JSON.parse(d.envelope)
      const author = this.people.find((p) => p.id === env.author)
      let opened
      try {
        opened = await openDocument({ docId: this.id, envelope: env, me: k.me, keys: k.keys, authorSigPublic: author && author.sig_public ? unb64(author.sig_public) : null })
      } catch (e) {
        if (e.message === 'nokey') throw new Error('You do not have a key for this document yet. Ask the person who made it to share it with you again.')
        throw e
      }
      doc = opened.doc
      this.title = opened.title
      this.dek = opened.dek
      this.verified = opened.verified
      this.authorName = (author && author.name) || 'Someone'
    }
    this.names = Object.fromEntries(this.people.map((p) => [p.id, p.name]))
    const origFetch = window.fetch
    this.origFetch = origFetch
    window.fetch = (u, o) => (blocked(u, this.id) ? Promise.reject(new Error('This document is encrypted, and that feature needs to read its text outside this window.')) : origFetch.call(window, u, o))
    setImageSink(async (file) => {
      if (file.size > MAX_PICTURE) throw new Error('Pictures in an encrypted document can be up to 6 MB.')
      const src = await new Promise((res, rej) => {
        const f = new FileReader()
        f.onload = () => res(f.result)
        f.onerror = () => rej(new Error('That picture could not be read'))
        f.readAsDataURL(file)
      })
      return { src }
    })
    this.build(doc)
    this.base = this.editor.state.doc
    this.baseRev = this.rev
    this.setSaved(d.envelope ? 'Opened' : 'Encrypted on this device')
    window.addEventListener('pagehide', (this.onHide = () => this.flushNow()))
    if (this.verified === false && d.envelope) this.setSaved('Opened. The saver\u2019s signature could not be checked.')
  }

  destroy() {
    if (this.origFetch) window.fetch = this.origFetch
    setImageSink(null)
  }

  async assistInfo() {
    return { on: false, message: 'Encrypted documents are closed to the assistant, because it would have to read the text outside this window.', images: false, speech: false, transcribe: false, narrators: [], languages: [] }
  }

  bar() {
    return document.querySelector('.sealed-actions .rd-bar') || super.bar()
  }

  // saves: text stays on screen, then goes up sealed
  schedule() {
    if (this.dead || !this.editor || !this.canEdit) return
    clearTimeout(this.timer)
    this.setSaved('Changes not yet saved')
    this.timer = setTimeout(() => this.saveSealed(), 1500)
  }
  flush() {
    return this.saveSealed()
  }
  flushNow() {
    if (this.timer) this.saveSealed()
  }
  pull() {}
  ping() {}
  loadComments() {}
  deviceCopy() {}
  deviceCopySoon() {}
  persist() {}
  keepOffline() {}
  goneOffline() {
    this.setSaved('Offline: keep this page open, your changes save when you are back')
  }
  backOnline() {
    this.saveSealed()
  }
  restorePending() {}
  suggestSoon() {}
  toggleVoice() {}
  extrasStart() {
    // only what runs in the browser: the shortcut sheet, styles, tabs and link cards. Everything that asks the server about the text stays off.
    this.host.addEventListener('keydown', (ev) => {
      if ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && !ev.altKey && ev.key === '/') {
        ev.preventDefault()
        this.shortcutsDialog && this.shortcutsDialog()
      }
    })
    for (const f of ['tabsStart', 'linkCard', 'drawStyles']) {
      try {
        this[f] && this[f]()
      } catch (_) {
        /* a feature that needs the server stays off */
      }
    }
    this.editor.on('transaction', () => this.drawStyles && this.drawStyles())
  }

  holders() {
    const out = []
    for (const p of this.people) if (p.has_keys && (p.holds || this.pendingGrant.has(p.id)) && !this.pendingRevoke.has(p.id)) out.push({ id: p.id, kemPublic: p.kem_public })
    const mine = this.people.find((p) => p.id === this.me)
    if (!out.find((p) => p.id === this.me)) out.push({ id: this.me, kemPublic: keyRecord.keys.kem_public || (mine && mine.kem_public) })
    return out
  }

  async saveSealed(opts = {}) {
    clearTimeout(this.timer)
    this.timer = null
    if (this.dead || !this.canEdit || !this.editor) return
    if (this.saving) {
      this.again = true
      return
    }
    this.saving = true
    this.setSaved('Encrypting and saving')
    const k = await keysReady()
    try {
      const rekey = this.pendingRevoke.size > 0
      const rev = this.rev + 1
      const sealedOut = await sealDocument({ docId: this.id, rev, title: this.title, doc: this.editor.state.doc.toJSON(), dek: rekey ? null : this.dek, me: this.me, keys: k.keys, recipients: this.holders() })
      const r = await api(`/sealed/${this.id}/save`, { base: this.rev, envelope: sealedOut.envelope, grant: [...this.pendingGrant], revoke: [...this.pendingRevoke] })
      if (r.status === 200) {
        this.rev = r.json.rev
        this.dek = sealedOut.dek
        for (const p of this.people) {
          if (this.pendingGrant.has(p.id)) p.holds = true
          if (this.pendingRevoke.has(p.id)) p.holds = false
        }
        this.pendingGrant.clear()
        this.pendingRevoke.clear()
        this.setSaved('Saved, encrypted')
        if (opts.after) opts.after()
      } else if (r.status === 409) {
        this.conflict()
      } else {
        this.setSaved((r.json && r.json.error) || 'Not saved')
      }
    } catch (e) {
      this.setSaved('Not saved: ' + e.message)
    } finally {
      this.saving = false
      if (this.again) {
        this.again = false
        this.schedule()
      }
    }
  }

  // two people saved from the same revision: the person decides, and nothing is lost either way
  async conflict() {
    this.setSaved('Somebody saved a newer copy')
    const choice = await modal('Somebody saved a newer copy', (box, done) => {
      box.appendChild(el('p', '', 'Another person saved this document while you were typing. Encrypted documents are saved by one person at a time.'))
      const row = el('div', 'sealed-row')
      const mine = el('button', 'primary', 'Keep my copy')
      mine.type = 'button'
      mine.onclick = () => done('mine')
      const theirs = el('button', 'ghost', 'Load their copy')
      theirs.type = 'button'
      theirs.onclick = () => done('theirs')
      row.append(mine, theirs)
      box.append(row, el('p', 'sealed-note', 'Keeping mine saves your text over theirs. Their copy stays in the revision list.'))
    })
    const r = await api(`/sealed/${this.id}/data.json`)
    if (r.status !== 200) return
    this.rev = r.json.rev
    if (choice === 'mine') return this.saveSealed()
    window.location.reload()
  }

  // ---- title ----
  setTitle(t) {
    t = (t || '').trim() || 'Untitled encrypted document'
    if (t === this.title) return
    this.title = t
    this.schedule()
  }

  // ---- downloads happen here, never on the server ----
  async download(format) {
    const name = (this.title || 'document').replace(/[^\w .-]+/g, '_')
    let text
    let type = 'text/plain'
    if (format === 'md') text = richToMarkdown(this.editor.state.doc.toJSON())
    else if (format === 'html') {
      text = '<!doctype html><meta charset="utf-8"><title>' + this.title.replace(/</g, '&lt;') + '</title>' + this.editor.getHTML()
      type = 'text/html'
    } else if (format === 'txt') text = this.editor.getText()
    else {
      this.setSaved('Encrypted documents download as Markdown, web page or text. Print makes a PDF in your browser.')
      return
    }
    const url = URL.createObjectURL(new Blob([text], { type: type + ';charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = name + '.' + format
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
    this.setSaved('Downloaded ' + a.download + ' from your browser')
  }
}

// ---- header, banner, share and keys ----

function personRow(box, p, s, state) {
  const row = el('div', 'sealed-person')
  row.appendChild(el('strong', '', p.name || p.id))
  const note = !p.has_keys ? 'Needs to set up encryption' : p.holds || s.pendingGrant.has(p.id) ? 'Can open it' : 'Has keys, not shared yet'
  row.appendChild(el('span', 'muted small', ' ' + note + (p.fingerprint ? ' \u00b7 key ' + p.fingerprint.split(' ').slice(0, 2).join(' ') + '\u2026' : '')))
  return row
}

async function shareDialog(s) {
  const r = await api('/sealed/people.json')
  const all = (r.json && r.json.people) || []
  const byId = new Map(s.people.map((p) => [p.id, p]))
  for (const p of all) if (!byId.has(p.id)) s.people.push(Object.assign({ holds: false }, p)), byId.set(p.id, p)
  else Object.assign(byId.get(p.id), { has_keys: p.has_keys, kem_public: p.kem_public, sig_public: p.sig_public, fingerprint: p.fingerprint })
  await modal('Share this encrypted document', (box, done) => {
    box.appendChild(el('p', '', (LOCAL ? 'Add each person with their key card (Keys, Add a key card) first. ' : '') + 'Each person you add gets their own copy of the key, locked to their encryption keys on your ' + (LOCAL ? 'computer' : 'device') + '. Compare the key fingerprints in person or by phone if the document is sensitive.'))
    const list = el('div', 'sealed-people')
    const draw = () => {
      list.textContent = ''
      const mine = s.people.filter((p) => p.holds || s.pendingGrant.has(p.id))
      for (const p of mine) {
        const row = personRow(box, p, s)
        if (p.id !== s.me && p.id !== s.ownerId) {
          const rm = el('button', 'ghost small', 'Remove')
          rm.type = 'button'
          rm.onclick = () => {
            if (!s.pendingGrant.delete(p.id)) s.pendingRevoke.add(p.id)
            p.holds = false
            draw()
          }
          row.appendChild(rm)
        }
        list.appendChild(row)
      }
      if (s.pendingRevoke.size) list.appendChild(el('p', 'sealed-note', 'Removing someone makes a new key for everyone left. What they already read, they keep.'))
    }
    draw()
    box.appendChild(list)
    const sel = el('select')
    const add = () => {
      sel.textContent = ''
      const o0 = el('option', '', 'Add a person')
      o0.value = ''
      sel.appendChild(o0)
      for (const p of s.people) {
        if (p.id === s.me || p.holds || s.pendingGrant.has(p.id)) continue
        const o = el('option', '', p.name + (p.has_keys ? '' : ' (needs to set up encryption)'))
        o.value = p.id
        o.disabled = !p.has_keys
        sel.appendChild(o)
      }
    }
    add()
    sel.onchange = () => {
      const p = s.people.find((x) => x.id === sel.value)
      if (!p) return
      s.pendingGrant.add(p.id)
      s.pendingRevoke.delete(p.id)
      draw()
      add()
    }
    box.appendChild(sel)
    const row = el('div', 'sealed-row')
    const save = el('button', 'primary', 'Save sharing')
    save.type = 'button'
    save.onclick = async () => {
      save.disabled = true
      await s.saveSealed({ after: () => done(true) })
      if (s.pendingGrant.size === 0 && s.pendingRevoke.size === 0) done(true)
      else save.disabled = false
    }
    const cancel = el('button', 'ghost', 'Cancel')
    cancel.type = 'button'
    cancel.onclick = () => {
      s.pendingGrant.clear()
      s.pendingRevoke.clear()
      for (const p of s.people) p.holds = p.holds
      done(false)
    }
    row.append(save, cancel)
    box.appendChild(row)
  })
}

async function keysDialog(s) {
  await modal('Your encryption keys', (box, done) => {
    box.appendChild(el('p', '', 'Your fingerprint is how other people check that a key is really yours.'))
    box.appendChild(el('pre', 'sealed-rk', keyRecord.keys.fingerprint))
    box.appendChild(el('p', 'sealed-note', 'Algorithms: ML-KEM-1024 for key exchange, ML-DSA-87 for signatures, AES-256-GCM for the text.'))
    const row = el('div', 'sealed-row')
    const pw = el('button', 'ghost', 'Change passphrase')
    pw.type = 'button'
    pw.onclick = async () => {
      const k = await keysReady()
      const ok = await modal('Change your passphrase', (b2, d2) => {
        const p = newPassphrase(b2)
        const go = el('button', 'primary', 'Change it')
        go.type = 'button'
        go.onclick = async () => {
          if (!p.ok()) return
          const wrap = await passphraseWrap(k.keys, p.a.value)
          const r = await api('/sealed/keys/passphrase', { pass_wrap: wrap })
          if (r.status === 200) d2(true)
          else p.err.textContent = (r.json && r.json.error) || 'could not save'
        }
        b2.appendChild(go)
      })
      if (ok) keyRecord = await loadRecord()
    }
    if (LOCAL) {
      const copy = el('button', 'ghost', 'Copy my key card')
      copy.type = 'button'
      copy.onclick = async () => {
        const name = await ask('Your name on the key card', 'The name the people you send it to will see.', '')
        if (!name) return
        const card = JSON.stringify({ name, alg: keyRecord.keys.alg, kem_public: keyRecord.keys.kem_public, sig_public: keyRecord.keys.sig_public })
        try {
          await navigator.clipboard.writeText(card)
          copy.textContent = 'Copied, now send it to them'
        } catch (_) {
          await ask('Your key card', 'Copy this and send it to the person you share with.', card)
        }
      }
      const add = el('button', 'ghost', 'Add a key card')
      add.type = 'button'
      add.onclick = async () => {
        const text = await ask('Add a key card', 'Paste the key card the person sent you.', '', true)
        if (!text) return
        let c
        try {
          c = JSON.parse(text)
        } catch (_) {
          return copy.after(el('p', 'sealed-err', 'That is not a key card.'))
        }
        const r = await api('/sealed/cards', c)
        add.textContent = r.status === 200 ? 'Added ' + c.name : (r.json && r.json.error) || 'Could not add it'
      }
      row.append(copy, add)
    }
    const lock = el('button', 'ghost', 'Lock now')
    lock.type = 'button'
    lock.onclick = () => {
      unlocked = null
      window.location.reload()
    }
    const close = el('button', 'primary', 'Close')
    close.type = 'button'
    close.onclick = () => done(true)
    row.append(pw, lock, close)
    box.appendChild(row)
  })
}

function header(host, s) {
  const head = document.querySelector('.sealed-head')
  if (!head) return
  const title = head.querySelector('.sealed-title')
  if (title) {
    title.value = s.title
    title.disabled = !s.canEdit
    title.addEventListener('change', () => s.setTitle(title.value))
  }
  const rb = host.querySelector('.rd-bar')
  const right = head.querySelector('.sealed-actions')
  if (rb && right) right.prepend(rb)
  const bind = (sel, fn) => {
    const b = head.querySelector(sel)
    if (b) b.addEventListener('click', fn)
  }
  bind('.sealed-share', () => shareDialog(s))
  bind('.sealed-keys', () => keysDialog(s))
  bind('.sealed-revs', () => revisions(s))
  const banner = document.querySelector('.sealed-banner')
  if (banner) {
    banner.textContent = ''
    banner.appendChild(el('strong', '', LOCAL ? 'Encrypted on this computer. ' : 'Encrypted on your device. '))
    banner.appendChild(document.createTextNode(LOCAL ? 'The file holds only scrambled text. ' : 'Hearth\u2019s server only stores scrambled text. '))
    const d = el('details')
    d.appendChild(el('summary', '', 'What changes'))
    const ul = el('ul')
    for (const t of LOCAL ? WHAT_CHANGES_LOCAL : WHAT_CHANGES) ul.appendChild(el('li', '', t))
    d.appendChild(ul)
    banner.appendChild(d)
  }
}

async function revisions(s) {
  const r = await api(`/sealed/${s.id}/revisions.json`)
  const list = (r.json && r.json.revisions) || []
  await modal('Saved revisions', (box, done) => {
    box.appendChild(el('p', '', 'Hearth keeps an encrypted copy about every ten minutes of work, and each time the editor changes. Open one to read it here and bring it back.'))
    const ul = el('div', 'sealed-people')
    for (const v of list) {
      const row = el('div', 'sealed-person')
      row.appendChild(el('strong', '', 'Revision ' + v.rev))
      row.appendChild(el('span', 'muted small', ' saved by ' + ((s.names && s.names[v.saved_by]) || 'someone')))
      const open = el('button', 'ghost small', 'Bring this back')
      open.type = 'button'
      open.onclick = async () => {
        const k = await keysReady()
        const g = await api(`/sealed/${s.id}/revisions.json?rev=${v.rev}`)
        try {
          const o = await openDocument({ docId: s.id, envelope: g.json.envelope, me: s.me, keys: k.keys })
          s.editor.commands.setContent(o.doc)
          s.title = o.title
          s.schedule()
          done(true)
        } catch (e) {
          row.appendChild(el('span', 'sealed-err', ' ' + (e.message === 'nokey' ? 'You had no key for this one.' : e.message)))
        }
      }
      row.appendChild(open)
      ul.appendChild(row)
    }
    if (!list.length) ul.appendChild(el('p', 'muted', 'No earlier revisions yet.'))
    box.appendChild(ul)
    const close = el('button', 'primary', 'Close')
    close.type = 'button'
    close.onclick = () => done(false)
    box.appendChild(close)
  })
}

function scanSealed() {
  document.querySelectorAll('[data-sealed]').forEach((host) => {
    if (host.hearthRichdoc) return
    const id = host.dataset.sealed
    LOCAL = host.dataset.local === '1'
    mount(host, {
      id,
      canEdit: host.dataset.edit === '1',
      sealed: true,
      factory: (h, i, c) => new SealedSession(h, i, c),
      header,
    })
  })
}
document.addEventListener('hearth:load', scanSealed)
window.addEventListener('load', scanSealed)
window.HearthSealed = { fingerprint }

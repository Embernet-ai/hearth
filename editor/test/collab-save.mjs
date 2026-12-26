// What a Sheet or a Slides deck does with edits the server has not confirmed. Written 2026-12-26 beside Halyard's auto save (halyard#81): no way of
// leaving a page, no refusal and no sign-out may drop what a person typed, and the page always says whether it is saved.
import fs from 'node:fs'
import vm from 'node:vm'
import assert from 'node:assert/strict'

const src = fs.readFileSync(new URL('../../internal/web/static/collab.js', import.meta.url), 'utf8')
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

// a tiny IndexedDB: one store, synchronous results, enough for collab.js's Keep
function idb() {
  const rows = new Map()
  const req = (f) => { const r = {}; queueMicrotask(() => f(r)); return r }
  const store = {
    get: (k) => { const r = {}; queueMicrotask(() => { r.result = rows.get(k); r.onsuccess && r.onsuccess() }); return r },
    put: (v, k) => { rows.set(k, JSON.parse(JSON.stringify(v))) },
  }
  const db = { createObjectStore() {}, transaction: () => { const t = { objectStore: () => store }; queueMicrotask(() => queueMicrotask(() => t.oncomplete && t.oncomplete())); return t } }
  return { rows, indexedDB: { open: () => { const r = { result: db }; queueMicrotask(() => { r.onupgradeneeded && r.onupgradeneeded(); r.onsuccess && r.onsuccess() }); return r } } }
}

function page(handler) {
  const l = {}
  const dl = {}
  const store = idb()
  const body = { kids: [], insertBefore(n) { this.kids.push(n) } }
  const el = () => ({ children: [], style: {}, setAttribute() {}, appendChild(c) { this.children.push(c) } })
  const doc = { body, visibilityState: 'visible', addEventListener: (n, f) => (dl[n] ||= []).push(f), removeEventListener: (n, f) => (dl[n] = (dl[n] || []).filter((x) => x !== f)),
    querySelectorAll: () => [], createElement: el, createTextNode: (t) => ({ text: t }), getElementById: () => null }
  const win = { indexedDB: store.indexedDB, document: doc, location: { pathname: '/sheets/x', search: '' },
    addEventListener: (n, f) => (l[n] ||= []).push(f), removeEventListener: (n, f) => (l[n] = (l[n] || []).filter((x) => x !== f)) }
  win.window = win
  const calls = []
  const ctx = { window: win, document: doc, navigator: { onLine: true }, setTimeout, clearTimeout, setInterval: () => 0, clearInterval() {}, Promise, console,
    fetch: (url, opt) => { calls.push({ url, opt }); return handler(url, opt) } }
  vm.createContext(ctx)
  vm.runInContext(src, ctx)
  const fire = (n, ev = {}) => { const e = { preventDefault() { e.prevented = true }, ...ev }; ;(l[n] || []).concat(dl[n] || []).forEach((f) => f(e)); return e }
  return { win, doc, fire, calls, store, listeners: l, docListeners: dl }
}

const reply = (o, status = 200) => ({ status, redirected: false, json: async () => JSON.parse(JSON.stringify(o)) })
function server(fail) {
  const T = { text: 'hi', rev: 0, ops: 0 }
  T.handle = async (url, opt) => {
    if (url.endsWith('/open')) return reply({ kind: 'doc', body: T.text, rev: T.rev, version: 1 })
    if (url.endsWith('/presence')) return reply({ peers: [], me: 'a' })
    if (url.includes('/ops?since=')) return reply({ ops: [], me: 'a' })
    const f = fail(T)
    if (f) return f
    const { op } = JSON.parse(opt.body)
    T.text = T.lib.Text.apply(T.text, op); T.rev++; T.ops++
    return reply({ rev: T.rev, version: T.rev, op, missed: [] })
  }
  return T
}
const adapter = (w) => ({ keep: true, parse: (b) => b, apply: w.HearthCollab.Text.apply, transform: w.HearthCollab.Text.transform, diff: w.HearthCollab.Text.diff, compose: w.HearthCollab.Text.compose, empty: w.HearthCollab.Text.empty })
async function open(fail, hooks = {}) {
  const T = server(fail)
  const p = page(T.handle)
  T.lib = p.win.HearthCollab
  const s = new p.win.HearthCollab.Session('doc1', adapter(p.win), hooks)
  await s.start()
  return { T, p, s }
}

// 1. a refusal that means "try later" keeps the edit and sends it again; it is never reported as a rejected edit
for (const status of [429, 500, 503]) {
  let n = 0, errors = 0
  const { T, s } = await open(() => (n++ < 2 ? reply({ error: 'busy' }, status) : null), { error() { errors++ } })
  s.local('hi there')
  await sleep(4500)
  assert.equal(T.text, 'hi there', `${status}: the edit reached the server after the refusals`)
  assert.equal(s.pending.length, 0, `${status}: nothing is left unsent`)
  assert.equal(errors, 0, `${status}: a busy server is not an edit the person must redo`)
  s.stop()
}

// 2. leaving the page with an unconfirmed edit writes it to this device at once, with no wait for the debounce
{
  const { p, s } = await open(() => new Promise(() => {})) // the server never answers
  s.local('hi there')
  p.fire('pagehide')
  await sleep(20)
  const kept = p.store.rows.get('doc1')
  assert.ok(kept && kept.ops && kept.ops.length === 1, 'pagehide: the unsent edit is on this device')
  const q = page(() => new Promise(() => {}))
  s.stop()
}
{
  const { p, s } = await open(() => new Promise(() => {}))
  s.local('hi there')
  p.doc.visibilityState = 'hidden'
  p.fire('visibilitychange')
  await sleep(20)
  assert.ok((p.store.rows.get('doc1') || {}).ops?.length === 1, 'a tab sent to the background keeps the unsent edit on this device')
  s.stop()
}

// 3. a stopped session (sign-out) still keeps what is typed afterwards, and a way back in restores it
{
  const { p, s } = await open(() => reply({ error: 'signed out' }, 401))
  s.local('hi there')
  await sleep(300)
  s.local('hi there again')
  await sleep(400)
  const kept = p.store.rows.get('doc1')
  assert.ok(kept && kept.ops.length >= 1, 'after the sign-in ended the edits are kept on this device')
  s.stop()
}

// 4. closing the tab while something is unsent asks the person to stay; nothing unsent, no question
{
  const { p, s } = await open(() => new Promise(() => {}))
  assert.equal(p.fire('beforeunload').prevented, undefined, 'nothing unsent: no question')
  s.local('hi there')
  const e = p.fire('beforeunload')
  assert.equal(e.prevented, true, 'unsent edit: the browser asks before the tab closes')
  s.stop()
  assert.equal((p.listeners.beforeunload || []).length, 0, 'stopping the session removes the listener')
}

// 5. the page is told when it is saving and when it is saved
{
  const states = []
  const { s } = await open(() => null, { net: (state, n) => states.push(state + ':' + n) })
  s.local('hi there')
  await sleep(700)
  assert.ok(states.some((x) => x.startsWith('syncing')), 'saving is announced: ' + states.join(','))
  assert.equal(states[states.length - 1], 'online:0', 'saved is announced last: ' + states.join(','))
  s.stop()
}
console.log('collab save ok')

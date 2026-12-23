// A page whose sign-in has ended stops calling the server and says so once. Found live 2026-12-23: two closed documents asked
// for presence every 4 seconds for hours, because the redirect to the sign-in page was read as an answer and nobody was told.
import fs from 'node:fs'
import vm from 'node:vm'
import assert from 'node:assert/strict'

const src = fs.readFileSync(new URL('../../internal/web/static/collab.js', import.meta.url), 'utf8')
function page(answer) {
  const calls = []
  const made = {}
  const body = { kids: [], insertBefore(n) { this.kids.push(n) } }
  const el = (tag) => ({ tag, children: [], style: {}, setAttribute() {}, appendChild(c) { this.children.push(c) } })
  const doc = { body, addEventListener() {}, querySelectorAll: () => [], createElement: (t) => el(t), createTextNode: (t) => ({ text: t }),
    getElementById: (id) => body.kids.find((k) => k.id === id) || null }
  const cleared = []
  const win = { addEventListener() {}, removeEventListener() {}, document: doc, location: { pathname: '/documents/x', search: '' } }
  const ctx = { window: win, document: doc, setTimeout, clearTimeout, setInterval: () => 7, clearInterval: (i) => cleared.push(i), Promise, console,
    fetch: async (url) => { calls.push(url); return answer(url) } }
  win.window = win
  vm.createContext(ctx)
  vm.runInContext(src, ctx)
  return { win, calls, body, cleared }
}
const adapter = (w) => ({ parse: (b) => b, apply: w.HearthCollab.Text.apply, transform: w.HearthCollab.Text.transform, diff: w.HearthCollab.Text.diff, compose: w.HearthCollab.Text.compose, empty: w.HearthCollab.Text.empty })
const open = { status: 200, redirected: false, json: async () => ({ kind: 'doc', body: 'hi', rev: 0, version: 1 }) }
const html = () => { throw new SyntaxError('the sign-in page is not JSON') }

for (const [name, gone] of [
  ['401', () => ({ status: 401, redirected: false, json: async () => ({ error: 'signed out' }) })],
  ['redirect to the sign-in page', () => ({ status: 200, redirected: true, json: html })],
]) {
  const t = page((url) => (url.endsWith('/open') ? open : gone()))
  const s = new t.win.HearthCollab.Session('doc1', adapter(t.win), {})
  await s.start()
  await new Promise((r) => setTimeout(r, 20))
  const first = t.calls.length
  for (let i = 0; i < 6; i++) s.ping()
  await new Promise((r) => setTimeout(r, 20))
  assert.equal(t.calls.length, first, `${name}: once told, the session stops calling (${t.calls.length - first} more calls)`)
  assert.ok(t.cleared.includes(7), `${name}: the heartbeat is cleared`)
  assert.equal(t.body.kids.length, 1, `${name}: one prompt`)
  assert.equal(t.body.kids[0].id, 'hearth-signin-again')
  assert.ok(t.body.kids[0].children.some((c) => c.href === '/login?next=%2Fdocuments%2Fx'), `${name}: a way back in that returns to this page`)
  // a second document on the same page adds no second prompt
  const s2 = new t.win.HearthCollab.Session('doc2', adapter(t.win), {})
  s2.signedOut()
  assert.equal(t.body.kids.length, 1, `${name}: still one prompt`)
}
console.log('collab sign-out ok')

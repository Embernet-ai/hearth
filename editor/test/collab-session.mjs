// Two browsers type at once against a server that works the way internal/collab does. They end on the server's text.
import fs from 'node:fs'
import vm from 'node:vm'
import assert from 'node:assert/strict'

const src = fs.readFileSync(new URL('../../internal/web/static/collab.js', import.meta.url), 'utf8')
function browser(server, who) {
  const listeners = {}
  const win = {
    addEventListener(n, f) { (listeners[n] ||= []).push(f) }, removeEventListener(n, f) { listeners[n] = (listeners[n] || []).filter((x) => x !== f) },
    dispatch(n, detail) { (listeners[n] || []).forEach((f) => f({ detail })) },
  }
  const ctx = { window: win, document: { addEventListener() {}, querySelectorAll: () => [] }, setTimeout, clearTimeout, setInterval: () => 0, clearInterval() {}, Promise, console,
    fetch: (url, opt) => server.handle(who, url, opt) }
  win.window = win
  vm.createContext(ctx)
  vm.runInContext(src, ctx)
  return win
}
function fakeServer() {
  const T = { text: '' , rev: 0, log: [], wins: [] }
  let lib
  T.handle = async (who, url, opt) => {
    const out = (o, status = 200) => ({ status, json: async () => JSON.parse(JSON.stringify(o)) })
    if (url.endsWith('/open')) return out({ kind: 'doc', body: T.text, rev: T.rev, version: 1 })
    if (url.endsWith('/presence')) return out({ peers: [], me: who })
    if (url.includes('/ops?since=')) { const since = +url.split('since=')[1]; return out({ ops: T.log.filter((o) => o.rev > since), me: who }) }
    const { base, op } = JSON.parse(opt.body)
    const missed = T.log.filter((o) => o.rev > base)
    let o = op
    for (const m of missed) o = lib.Text.transform(o, m.op, true)
    T.text = lib.Text.apply(T.text, o); T.rev++
    T.log.push({ rev: T.rev, by: who, op: o })
    queueMicrotask(() => setTimeout(() => T.wins.forEach((w) => w.dispatch('hearth:collab', { name: 'collab', rev: T.rev })), 0))
    return out({ rev: T.rev, version: T.rev, op: o, missed })
  }
  T.lib = (l) => { lib = l }
  return T
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const server = fakeServer(); server.text = 'The quick brown fox'
const A = browser(server, 'a'), B = browser(server, 'b')
server.lib(A.HearthCollab = A.window.HearthCollab || null)
const make = async (win, who) => {
  const s = new win.HearthCollab.Session('doc1', { parse: (b) => b, apply: win.HearthCollab.Text.apply, transform: win.HearthCollab.Text.transform, diff: win.HearthCollab.Text.diff, compose: win.HearthCollab.Text.compose, empty: win.HearthCollab.Text.empty }, {})
  await s.start(); server.wins.push(win); return s
}
const sa = await make(A, 'a'), sb = await make(B, 'b')
server.lib(A.HearthCollab)
// both type before hearing from each other
sa.local('The quick brown fox jumps'); sb.local('A quick brown fox')
sa.local('The quick red fox jumps'); sb.local('A quick brown fox!')
await sleep(1500)
assert.equal(sa.model, server.text, 'a follows the server')
assert.equal(sb.model, server.text, 'b follows the server')
assert.ok(server.text.includes('red') && server.text.includes('jumps') && server.text.startsWith('A ') && server.text.endsWith('!'), server.text)
// many random concurrent bursts
let seed = 5; const rnd = (n) => (seed = (seed * 1103515245 + 12345) & 0x7fffffff) % n
for (let round = 0; round < 60; round++) {
  for (const s of [sa, sb]) {
    const m = s.model, p = rnd(m.length + 1), d = Math.min(rnd(3), m.length - p), ins = 'xyz'.slice(0, rnd(3))
    s.local(m.slice(0, p) + ins + m.slice(p + d))
  }
  if (round % 7 === 0) await sleep(40)
}
await sleep(2500)
assert.equal(sa.model, server.text); assert.equal(sb.model, server.text)
console.log('collab session: two browsers converge on the server text (' + server.rev + ' edits)')
process.exit(0)

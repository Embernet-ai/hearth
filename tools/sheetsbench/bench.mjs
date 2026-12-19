// Measures the Sheets page engine on the fixed 30,000 formula cell sample: the built in JavaScript engine, then the Go
// engine in WebAssembly through the same sheets.js the page loads, and checks that both give the same text in every cell.
//   GOOS=js GOARCH=wasm go build -o /tmp/sw/sheets.wasm ./cmd/sheetswasm
//   cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" /tmp/sw/ && node tools/sheetsbench/bench.mjs /tmp/sw "$PWD"
import fs from 'fs'; import vm from 'vm'
const dir = process.argv[2], repo = process.argv[3]
vm.runInThisContext(fs.readFileSync(dir + '/wasm_exec.js', 'utf8'))
globalThis.window = globalThis
globalThis.document = { currentScript: { src: 'file://' + dir + '/sheets.js' }, createElement() { return {} }, head: { appendChild(tag) { setTimeout(() => tag.onload(), 0) } } }
globalThis.fetch = async () => new Response(fs.readFileSync(dir + '/sheets.wasm'), { headers: { 'Content-Type': 'application/wasm' } })
vm.runInThisContext(fs.readFileSync(repo + '/internal/web/static/sheets.js', 'utf8'))
const S = globalThis.HearthSheets
function mk() {
  const g = S.emptyGrid(); g.rows = 10000
  for (let r = 1; r <= 10000; r++) {
    g.cells['A' + r] = { v: String(r) }
    g.cells['B' + r] = { v: '=A' + r + '*2' }
    g.cells['C' + r] = { v: r == 1 ? '=B1' : '=C' + (r - 1) + '+B' + r }
    g.cells['D' + r] = { v: '=IF(MOD(A' + r + ',2)=0,"even","odd")' }
  }
  return g
}
const ms = (t) => Number(process.hrtime.bigint() - t) / 1e6
function draw(ev) { const w = []; for (let r = 1; r <= 50; r++) for (const c of 'ABCD') w.push(c + r); if (ev.warm) ev.warm(w); let n = 0; for (let r = 1; r <= 50; r++) for (const c of 'ABCD') { n += S.text(ev.cell(c + r)).length } return n }
function full(ev, g) { if (ev.warm) ev.warm(Object.keys(g.cells)); for (const k in g.cells) ev.cell(k) }
const rows = []
// old engine, engine not loaded
{
  const g = mk()
  let t = process.hrtime.bigint(); const e1 = new S.Eval(g); full(e1, g); const fullMs = ms(t)
  t = process.hrtime.bigint(); const e2 = new S.Eval(g); draw(e2); const drawMs = ms(t)
  const g2 = S.apply(g, { t: 'set', cells: [{ c: 'A3', v: '99' }] })
  t = process.hrtime.bigint(); const e3 = new S.Eval(g2); draw(e3); const editMs = ms(t)
  globalThis.oldText = {}; for (const k in g.cells) oldText[k] = S.text(e1.cell(k))
  console.log('OLD js engine: full recalc', fullMs.toFixed(1), 'ms; open+draw', drawMs.toFixed(1), 'ms; edit+draw', editMs.toFixed(1), 'ms')
}
await new Promise((res) => S.loadEngine(res))
for (let i = 0; i < 3; i++) {
  const g = mk()
  let t = process.hrtime.bigint(); const e1 = new S.Eval(g); full(e1, g); const fullMs = ms(t)
  const gb = mk()
  t = process.hrtime.bigint(); const e2 = new S.Eval(gb); draw(e2); const drawMs = ms(t)
  const g2 = S.apply(gb, { t: 'set', cells: [{ c: 'A3', v: '99' }] })
  const applyMs = ms(t) - drawMs
  t = process.hrtime.bigint(); const e3 = new S.Eval(g2); const d = draw(e3); const editMs = ms(t)
  const ok = S.text(e3.cell('C50'))
  if (i === 0) { const chk = new S.Eval(g); chk.warm(Object.keys(g.cells)); for (const k in g.cells) if (S.text(chk.cell(k)) !== oldText[k]) { console.log('MISMATCH', k, S.text(chk.cell(k)), oldText[k]); process.exit(1) } console.log('both engines agree on all', Object.keys(g.cells).length, 'cells') }
  console.log('NEW go engine: full recalc', fullMs.toFixed(1), 'ms; open+draw', drawMs.toFixed(1), 'ms; edit+draw', editMs.toFixed(1), 'ms; C50 after edit', ok)
}

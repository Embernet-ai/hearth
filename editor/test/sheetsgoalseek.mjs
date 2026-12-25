// Goal seek of the Sheets page: the solver that finds the input a formula needs to reach a wanted value.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import vm from 'node:vm'
const ctx = { console, document: { currentScript: { src: 'file:///x/sheets.js' }, createElement() { return {} }, head: { appendChild() {} } } }
ctx.window = ctx; vm.createContext(ctx)
vm.runInContext(fs.readFileSync(new URL('../../internal/web/static/sheets.js', import.meta.url), 'utf8'), ctx)
const S = ctx.window.HearthSheets
const near = (a, b, e = 1e-6) => assert.ok(Math.abs(a - b) <= e, a + ' vs ' + b)
let r = S.goalSeek((x) => 3 * x + 5, 20, 0); assert.ok(r.ok); near(r.x, 5)
r = S.goalSeek((x) => x * x, 49, 1); assert.ok(r.ok); near(Math.abs(r.x), 7)
r = S.goalSeek((x) => 1000 * Math.pow(1 + x, 10), 2000, 0.01); assert.ok(r.ok); near(r.x, Math.pow(2, 0.1) - 1, 1e-8)
r = S.goalSeek((x) => 50000 * (1 - 0.2) + x * 0.3, 41000, 0); assert.ok(r.ok); near(r.x, 3333.3333333, 1e-4)
r = S.goalSeek((x) => 7, 9, 0); assert.ok(!r.ok); assert.match(r.why, /No solution/)
r = S.goalSeek((x) => NaN, 9, 0); assert.ok(!r.ok); assert.match(r.why, /does not give a number/)
r = S.goalSeek((x) => 4, 4, 12); assert.ok(r.ok); assert.equal(r.x, 12)
r = S.goalSeek((x) => 2 * x, 1e9, 0); assert.ok(r.ok); near(r.x, 5e8, 1e-2)
console.log('sheetsgoalseek: ok')

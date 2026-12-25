// Data cleanup helpers of the Sheets page: trim, split text to columns, remove duplicates.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import vm from 'node:vm'
const ctx = { console, document: { currentScript: { src: 'file:///x/sheets.js' }, createElement() { return {} }, head: { appendChild() {} } } }
ctx.window = ctx; vm.createContext(ctx)
vm.runInContext(fs.readFileSync(new URL('../../internal/web/static/sheets.js', import.meta.url), 'utf8'), ctx)
const S = ctx.window.HearthSheets
assert.equal(S.trimText('  a   b  '), 'a b')
assert.equal(S.trimText('a\u00a0\u00a0b'), 'a\u00a0\u00a0b')
assert.equal(S.detectSeparator(['a,b,c', 'x,y']), ',')
assert.equal(S.detectSeparator(['one two', 'three']), ' ')
assert.equal(S.detectSeparator(['solo']), '')
assert.deepEqual(Array.from(S.splitText('a,b,,c', ',')), ['a', 'b', '', 'c'])
assert.deepEqual(Array.from(S.splitText('a  b c', ' ')), ['a', 'b', 'c'])
assert.deepEqual(Array.from(S.uniqueRows([['h', 'k'], ['Ann', 'x'], ['ann', 'X'], ['Bob', 'x']], [0, 1], true)), [0, 1, 3])
assert.deepEqual(Array.from(S.uniqueRows([['a', '1'], ['a', '2']], [0], false)), [0])
console.log('sheetscleanup: ok')

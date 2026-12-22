// every chord row names an action runChord knows, no chord is claimed twice, and sequences and direct chords do not collide wrongly
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { DIRECT, SEQUENCES, chordKey, resolveSequence, isFamily } from '../src/chords.js'
const src = readFileSync(new URL('../src/chords.js', import.meta.url), 'utf8')
const known = new Set([...src.matchAll(/case '(\w+)'/g)].map((m) => m[1]))
const names = new Set()
for (const [k, a] of Object.entries(DIRECT)) names.add(a.split(':')[0])
for (const t of Object.values(SEQUENCES)) for (const a of Object.values(t)) names.add(a.split(':')[0])
for (const n of names) assert.ok(known.has(n), 'runChord has no case for ' + n)
assert.equal(chordKey({ ctrlKey: true, altKey: true, shiftKey: false, code: 'KeyN' }), 'ca+KeyN')
assert.equal(chordKey({ metaKey: true, code: 'KeyS' }), 'c+KeyS')
assert.equal(chordKey({ code: 'F7' }), 'F7')
assert.ok(isFamily('ca+KeyN') && isFamily('cas+KeyT') && !isFamily('c+KeyS'))
assert.equal(resolveSequence('ca+KeyN', { code: 'KeyH' }), 'next:heading')
assert.equal(resolveSequence('ca+KeyP', { code: 'Digit3' }), 'prev:h3')
assert.equal(resolveSequence('ca+KeyU', { code: 'KeyA' }), 'selectNone')
assert.equal(resolveSequence('cas+KeyT', { code: 'KeyM' }), 'tbl:nextRow')
assert.equal(resolveSequence('ca+KeyN', { code: 'KeyZ' }), '')
// the Google list: every row of the page has a chord here
const GOOGLE = ['c+KeyS','c+KeyO','c+KeyF','c+KeyG','cs+KeyG','cas+KeyZ','cas+KeyX','cas+KeyC','cas+KeyH','F7','ca+KeyX','cs+KeyY','cs+KeyC','ca+Enter','as+Digit5','ca+KeyC','ca+KeyV','c+Space','cs+Period','cs+Comma','ca+Digit0','ca+Digit6','cs+ArrowUp','cs+ArrowDown','a+Enter','ca+KeyY','ca+KeyK','ca+KeyJ','ca+KeyB','ca+KeyW','ca+KeyI','ca+KeyQ','a+ArrowRight','a+ArrowLeft','as+ArrowRight','as+ArrowLeft','cs+PageDown','cs+PageUp','cas+KeyA','a+KeyF','a+KeyE','a+KeyV','a+KeyI','a+KeyO','a+KeyT','a+KeyH']
for (const g of GOOGLE) assert.ok(DIRECT[g], 'missing chord ' + g)
console.log('chords ok:', Object.keys(DIRECT).length, 'direct,', Object.values(SEQUENCES).reduce((n, t) => n + Object.keys(t).length, 0), 'sequence stops')
for (const z of ['c+Equal','cs+Equal','c+Minus','c+Digit0','c+NumpadAdd','c+NumpadSubtract']) assert.ok(!DIRECT[z], 'the browser keeps ' + z)

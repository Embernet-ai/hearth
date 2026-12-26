// The movable player stays on screen and remembers where it was put.
import assert from 'node:assert/strict'
import { clampPos, savedPos, savePos } from '../src/player.js'

assert.deepEqual(clampPos(-50, -9, 300, 60, 1000, 800), { x: 0, y: 0 })
assert.deepEqual(clampPos(900, 790, 300, 60, 1000, 800), { x: 700, y: 740 }, 'the box stays wholly inside the window')
assert.deepEqual(clampPos(100.4, 200.6, 300, 60, 1000, 800), { x: 100, y: 201 })
assert.deepEqual(clampPos(10, 10, 2000, 2000, 1000, 800), { x: 0, y: 0 }, 'a box bigger than the window sits in the corner')
const mem = new Map(); const store = { getItem: (k) => (mem.has(k) ? mem.get(k) : null), setItem: (k, v) => mem.set(k, v) }
assert.equal(savedPos(store), null)
savePos({ x: 12, y: 34 }, store); assert.deepEqual(savedPos(store), { x: 12, y: 34 })
mem.set('hearth:player', '{"x":"a"}'); assert.equal(savedPos(store), null, 'a broken saved place is ignored')
mem.set('hearth:player', 'not json'); assert.equal(savedPos(store), null)
console.log('player ok')

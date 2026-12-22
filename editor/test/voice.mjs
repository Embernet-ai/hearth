// Voice typing: spoken punctuation becomes punctuation, and plain words are left as they are.
import assert from 'node:assert/strict'
import { spoken, encodeWav } from '../src/tools3.js'
assert.equal(spoken('hello comma world period'), 'hello, world.')
assert.equal(spoken('is it ready question mark'), 'is it ready?')
assert.equal(spoken('first line new line second line'), 'first line\nsecond line')
assert.equal(spoken('one new paragraph two'), 'one\n\ntwo')
assert.equal(spoken('the period of the lease'), 'the period of the lease')
const wav = encodeWav(new Float32Array([0, 0.5, -0.5, 1, -1]), 16000)
assert.equal(String.fromCharCode(...wav.slice(0, 4)), 'RIFF')
assert.equal(String.fromCharCode(...wav.slice(8, 12)), 'WAVE')
assert.equal(new DataView(wav.buffer).getUint32(24, true), 16000)
assert.equal(wav.length, 44 + 10)
assert.equal(new DataView(wav.buffer).getInt16(44 + 6, true), 32767)
console.log('voice: spoken punctuation is turned into punctuation')

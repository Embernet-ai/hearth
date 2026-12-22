// Voice typing: spoken punctuation becomes punctuation, and plain words are left as they are.
import assert from 'node:assert/strict'
import { spoken } from '../src/tools3.js'
assert.equal(spoken('hello comma world period'), 'hello, world.')
assert.equal(spoken('is it ready question mark'), 'is it ready?')
assert.equal(spoken('first line new line second line'), 'first line\nsecond line')
assert.equal(spoken('one new paragraph two'), 'one\n\ntwo')
assert.equal(spoken('the period of the lease'), 'the period of the lease')
console.log('voice: spoken punctuation is turned into punctuation')

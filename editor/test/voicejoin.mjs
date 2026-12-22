// Voice typing joins: overlapping windows of one sentence type the whole sentence once, with nothing lost and nothing said twice.
import assert from 'node:assert/strict'
import { newWords, joinWindow, overlap, windowRange, stable, ringPush, windowSeconds } from '../src/voicejoin.js'

assert.equal(newWords('', 'And so my fellow Americans'), 'And so my fellow Americans')
assert.equal(newWords('And so my fellow Americans ask not', 'fellow Americans, ask not what your country'), 'what your country')
assert.equal(newWords('ask not what your country can do', 'what your country can do for you'), 'for you')
assert.equal(newWords('one two three', 'one two three'), '')
assert.equal(newWords('hello there', 'completely different words'), 'completely different words')
// a model hears the overlap a little differently the second time
assert.equal(newWords('so my fellow americans ask not what your', 'fellow Americans ask not what you country can do'), 'country can do')

// replay: a sentence spoken at one word a half second, cut into 8 s windows every 4 s, each answered by a stand-in that writes the words in its window
const sentence = 'And so my fellow Americans ask not what your country can do for you ask what you can do for your country and the world will little note nor long remember what we say here'.split(' ')
const perSec = 2
let typed = ''
let prev = ''
const total = sentence.length / perSec
for (let t = 4; t < total + 4; t += 4) {
  const heard = Math.min(t, total)
  const [from, to] = windowRange(Math.round(heard * 1000), 1000, 8)
  const text = sentence.slice(Math.floor((from / 1000) * perSec), Math.ceil((to / 1000) * perSec)).join(' ')
  const add = newWords(prev, text)
  if (add) typed = (typed ? typed + ' ' : '') + add
  prev = text
}
assert.equal(typed, sentence.join(' '))

// the windows cover the last winSec seconds, and all of it while less has been heard
assert.deepEqual(windowRange(16000 * 5, 16000, 8), [0, 80000])
assert.deepEqual(windowRange(16000 * 20, 16000, 8), [16000 * 12, 16000 * 20])
// the end of a window is where the audio was cut, so a model writes half a word there; the last two words wait for the window after
assert.equal(stable('And so my fellow Americans ask not to', false), 'And so my fellow Americans ask')
assert.equal(stable('And so my fellow Americans ask not to', true), 'And so my fellow Americans ask not to')
assert.equal(stable('one two', false), '')
{
  // replay with the live finding: the 4 second window heard "ask not to", the 8 second window "ask not what your country can do for you."
  let prevKept = ''
  let typed = ''
  const windows = [['And so, my fellow Americans, ask not to', false], ['And so, my fellow Americans, ask not what your country can do for you.', true]]
  for (const [text, last] of windows) {
    const kept = stable(text, last)
    const add = newWords(prevKept, kept)
    if (add) typed = (typed ? typed + ' ' : '') + add
    prevKept = kept
  }
  assert.equal(typed, 'And so, my fellow Americans, ask not what your country can do for you.')
}
// the ring of microphone samples: after far more than a window has been heard it still holds a whole window (the live bug was that it kept one chunk)
{
  const ring = { chunks: [], len: 0 }
  const rate = 1000
  for (let i = 0; i < 100; i++) ringPush(ring, new Float32Array(100), rate * 8) // 10 seconds in 0.1 s chunks
  assert.ok(ring.len >= rate * 8 && ring.len < rate * 8 + 100, 'holds about 8 s, holds ' + ring.len)
  for (let i = 0; i < 1000; i++) ringPush(ring, new Float32Array(100), rate * 8) // 100 more seconds
  assert.ok(ring.len >= rate * 8 && ring.len < rate * 8 + 100, 'still holds about 8 s after 110 s, holds ' + ring.len)
  assert.equal(ring.chunks.reduce((n, c) => n + c.length, 0), ring.len)
}
// a window that opens on nothing the window before it said began mid-speech: its first word is dropped, and only then
assert.equal(joinWindow('one two three', 'xyz four five six'), 'four five six')
assert.equal(joinWindow('one two three', 'two three four five'), 'four five')
assert.equal(joinWindow('', 'xyz four five'), 'xyz four five')
// a window whose first words were misheard still lines up with what was typed, so nothing is typed twice
assert.equal(joinWindow("By nine o'clock the warehouse was busy and forklifts carried crates of bottled water canned soup and fresh tomatoes to the loading docks along the east wall a delivery", "The uplifts carried crates of bottled water, canned soup, and fresh tomatoes to the loading docks along the east wall. A delivery from the coast arrived late"), 'from the coast arrived late')
assert.equal(joinWindow('the lights over the loading bay flickered on the last truck pulled away', 'over the loading bay flickered on, the last truck pulled away, and the building grew quiet'), 'and the building grew quiet')
assert.equal(overlap('one two three four five six', 'nothing in common here at all friend').aligned, false)
assert.equal(joinWindow('one two three four five six', 'nothing in common here at all friend'), 'in common here at all friend')
// the window is the last ten seconds, grows to cover sound the model has not caught up with, and stops at thirty
assert.equal(windowSeconds(3), 10)
assert.equal(windowSeconds(8), 12)
assert.equal(windowSeconds(40), 30)
console.log('voicejoin: overlapping windows join into one sentence with nothing lost or said twice')

// Voice typing sends overlapping windows of what the microphone heard, so no word falls between two pieces. This file joins the answers:
// each window's text is compared with the one before it, and only the words that are new are typed.

const norm = (w) => w.toLowerCase().replace(/[^\p{L}\p{N}']+/gu, '')
const words = (s) => s.split(/\s+/).filter(Boolean)

// newWords answers the part of next that prev has not already said, as the words of next after the overlap. prev and next are the texts of two
// windows in order; the end of prev and the start of next are the same stretch of speech, so the longest run of words that closes prev and opens next
// is the overlap. When the two sentences differ a little in that stretch (a model hears it twice, not the same both times), the first two words of
// next are looked for in the end of prev and everything up to there is the overlap. With nothing in common the whole of next is new.
export function newWords(prev, next) {
  const a = words(prev)
  const b = words(next)
  if (!a.length) return b.join(' ')
  if (!b.length) return ''
  const na = a.map(norm)
  const nb = b.map(norm)
  const max = Math.min(na.length, nb.length, 24)
  for (let k = max; k >= 1; k--) {
    let same = true
    for (let i = 0; i < k; i++) {
      if (na[na.length - k + i] !== nb[i]) {
        same = false
        break
      }
    }
    if (same && (k >= 2 || nb[0].length > 3)) return b.slice(k).join(' ')
  }
  // the second window began a little earlier or later than the first heard it: find where its first words sit in the end of the first window's text
  if (nb.length >= 2) {
    const tail = Math.max(0, na.length - 24)
    for (let i = na.length - 2; i >= tail; i--) {
      if (na[i] === nb[0] && na[i + 1] === nb[1]) {
        // walk the words both windows heard alike, then let a word the first window wrote whole be written as pieces by the second ("your", then "you" "re")
        let m = 0
        while (i + m < na.length && m < nb.length && na[i + m] === nb[m]) m++
        let rest = na.slice(i + m).join('')
        let j = m
        while (j < nb.length && rest.length && rest.startsWith(nb[j])) {
          rest = rest.slice(nb[j].length)
          j++
        }
        return b.slice(j).join(' ')
      }
    }
  }
  return b.join(' ')
}

// windowRange is which samples the next window covers: the last winSec seconds heard so far (or all of it while it is shorter)
export function windowRange(total, rate, winSec) {
  const len = Math.min(total, Math.round(rate * winSec))
  return [total - len, total]
}

// stable is the part of one window's text worth typing before the window after it has been heard: the last two words of a window are where the audio was cut,
// so a model often writes half a word there ("ask not to" for "ask not what your country"). Those words are typed once the next window has heard them whole,
// or at the end when there is no next window.
export const HOLD = 2
export function stable(text, last) {
  const w = words(text)
  return last ? w.join(' ') : w.slice(0, Math.max(0, w.length - HOLD)).join(' ')
}

// ring keeps the newest samples of a microphone in chunks: ring.chunks holds at least maxSamples (or everything heard so far, while that is less) and drops
// whole chunks from the front once the rest still reaches maxSamples. ring.len is what the chunks hold now, never what was heard in all.
export function ringPush(ring, chunk, maxSamples) {
  ring.chunks.push(chunk)
  ring.len += chunk.length
  while (ring.chunks.length > 1 && ring.len - ring.chunks[0].length >= maxSamples) ring.len -= ring.chunks.shift().length
}

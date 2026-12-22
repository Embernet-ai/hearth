// Voice typing sends overlapping windows of what the microphone heard, so no word falls between two pieces. This file joins the answers:
// each window's text is compared with the one before it, and only the words that are new are typed.

const norm = (w) => w.toLowerCase().replace(/[^\p{L}\p{N}']+/gu, '')
const words = (s) => s.split(/\s+/).filter(Boolean)

// newWords answers the part of next that prev has not already said, as the words of next after the overlap. prev and next are the texts of two
// windows in order; the end of prev and the start of next are the same stretch of speech, so the longest run of words that closes prev and opens next
// is the overlap. When the two sentences differ a little in that stretch (a model hears it twice, not the same both times), the first two words of
// next are looked for in the end of prev and everything up to there is the overlap. With nothing in common the whole of next is new.
export function align(prev, next) {
  const a = words(prev)
  const b = words(next)
  if (!a.length) return { add: b.join(' '), aligned: true }
  if (!b.length) return { add: '', aligned: true }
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
    if (same && (k >= 2 || nb[0].length > 3)) return { add: b.slice(k).join(' '), aligned: true }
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
        return { add: b.slice(j).join(' '), aligned: true }
      }
    }
  }
  return { add: b.join(' '), aligned: false }
}

export function newWords(prev, next) {
  return align(prev, next).add
}

// overlap finds how many words at the front of next are the end of prev said again. A model rarely writes the same stretch twice alike (the first words of a
// window it hears mid-speech are often wrong, "forklifts" for "uplifts"), so this is not an exact match: for every place in the last words of prev it
// measures the edit distance between what is left of prev and a front part of next, and takes the longest overlap whose words are mostly alike.
export function overlap(prev, next) {
  const a = words(prev).map(norm)
  const b = words(next).map(norm)
  if (!a.length || !b.length) return { k: 0, aligned: false }
  const from = Math.max(0, a.length - 40)
  let best = { k: 0, cost: 0 }
  for (let s = from; s < a.length; s++) {
    const p = a.slice(s)
    // d[i][j]: edits between the first i words of p and the first j words of b
    let row = Array.from({ length: b.length + 1 }, (_, j) => j)
    for (let i = 1; i <= p.length; i++) {
      const nr = [i]
      for (let j = 1; j <= b.length; j++) nr[j] = Math.min(row[j] + 1, nr[j - 1] + 1, row[j - 1] + (p[i - 1] === b[j - 1] ? 0 : 1))
      row = nr
    }
    for (let k = 2; k <= b.length; k++) {
      const cost = row[k]
      const len = Math.max(p.length, k)
      // the end of prev is the end of the overlap: its last word is the word the overlap stops on, or the match is only the same stretch with new words glued on
      if (p[p.length - 1] !== b[k - 1]) continue
      // two words only count when they are the same words and long enough not to be a coincidence ("of the")
      if (k < 3 ? !(cost === 0 && p.length === 2 && p.join('').length >= 8) : p.length < 3 || cost > Math.floor(len * 0.34)) continue
      // the longest overlap wins; among equals the cheaper one
      if (k > best.k || (k === best.k && cost < best.cost)) best = { k, cost }
    }
  }
  return { k: best.k, aligned: best.k >= 2 }
}

// joinWindow is what gets typed for a window: the words of next after the overlap with prev. A window that overlaps nothing opened mid-speech, where a model
// most often mishears or invents its first word, so that word is dropped before the rest is typed.
export function joinWindow(prev, next) {
  const b = words(next)
  if (!words(prev).length) return b.join(' ')
  const o = overlap(prev, next)
  if (o.aligned) return b.slice(o.k).join(' ')
  return b.slice(1).join(' ')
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

// windowSeconds is how much sound the next window holds. Normally the last ten seconds; when the model is slower than the microphone and unsent sound has
// piled up, the window grows to cover all of it plus four seconds the one before had heard, up to thirty (a model's own limit).
export const WINDOW_SEC = 10
export const MAX_WINDOW_SEC = 30
export const OVERLAP_SEC = 4
export function windowSeconds(freshSec) {
  return Math.min(MAX_WINDOW_SEC, Math.max(WINDOW_SEC, freshSec + OVERLAP_SEC))
}

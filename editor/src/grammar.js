// Grammar suggestions for Documents, written here and run in the browser, so no words leave it. Each rule finds a mistake that is a mistake in
// every sentence it appears in; anything that depends on meaning is left to the writer. check(text) answers [{rule, start, end, message, fix}], where
// start and end are offsets into text and fix is what the span becomes.

const VOWEL_SOUND_EXCEPT = /^(uni|use|usu|uti|eu|ewe|one|once|ubiq)/i // starts with a vowel letter, sounds like a consonant: "a unit"
const SILENT_H = /^(hour|honest|honor|honour|heir)/i // starts with a consonant letter, sounds like a vowel: "an hour"

// whether "an" goes before the word, or null when it cannot be told from the spelling (an acronym such as FAQ or USB is read by its letters)
function needsAn(w) {
  if (/^[A-Z]{2,}$/.test(w)) return null
  if (SILENT_H.test(w)) return true
  if (!/^[aeiou]/i.test(w)) return false
  return !VOWEL_SOUND_EXCEPT.test(w)
}

const RULES = [
  {
    rule: 'repeat',
    re: /\b([A-Za-z]+)(\s+)\1\b/gi,
    skip: (m) => /^(had|that)$/i.test(m[1]), // "had had" and "that that" are sentences
    make: (m) => ({ message: `"${m[1]}" is repeated`, fix: m[1] }),
  },
  {
    rule: 'a-an',
    re: /\b(a|A|an|An)\s+([A-Za-z]+)/g,
    make: (m) => {
      const w = m[2]
      const an = needsAn(w)
      if (an === null || an === (m[1].toLowerCase() === 'an')) return null
      const cap = m[1][0] === 'A'
      const art = an ? (cap ? 'An' : 'an') : cap ? 'A' : 'a'
      return { message: `Use "${art.toLowerCase()}" before "${w}"`, fix: art + m[0].slice(m[1].length) }
    },
  },
  {
    rule: 'could-of',
    re: /\b(could|should|would|must|might)\s+of\b/gi,
    make: (m) => ({ message: `"${m[1]} have" is the verb here, not "${m[1]} of"`, fix: m[1] + ' have' }),
  },
  {
    rule: 'lowercase-i',
    re: /(^|[\s(])i(?=[\s,.;:!?)']|$)/g,
    make: (m) => ({ message: 'The word "I" is a capital', fix: m[1] + 'I' }),
  },
  {
    rule: 'space-before',
    re: /[A-Za-z0-9)]( +)([,.;:!?])(?=\s|$)/g,
    make: (m) => ({ message: `No space goes before "${m[2]}"`, fix: m[0].replace(/ +/, '') }),
  },
  {
    rule: 'double-space',
    re: /[A-Za-z0-9.,;:!?)]( {2,})(?=[A-Za-z0-9(])/g,
    make: (m) => ({ message: 'Two spaces in a row', fix: m[0].replace(/ +/, ' ') }),
  },
  {
    rule: 'a-lot',
    re: /\balot\b/gi,
    make: () => ({ message: '"A lot" is two words', fix: 'a lot' }),
  },
  {
    rule: 'capital-start',
    re: /(^|[.!?]\s+)([a-z])([a-z']*)/g,
    make: (m, text) => {
      const before = text.slice(0, m.index + m[1].length)
      // an abbreviation such as "e.g. the" or "approx. ten" is not a sentence end
      if (/(\b[A-Za-z]|\be\.g|\bi\.e|\betc|\bvs|\bapprox|\bno|\bfig|\bdr|\bmr|\bmrs|\bms|\binc|\bltd|\bst)\.\s+$/i.test(before) && /\./.test(m[1])) return null
      if (/\d\.\s+$/.test(before)) return null
      return { message: 'A sentence starts with a capital letter', fix: m[1] + m[2].toUpperCase() + m[3] }
    },
  },
]

export function check(text) {
  const out = []
  for (const r of RULES) {
    r.re.lastIndex = 0
    for (let m = r.re.exec(text); m; m = r.re.exec(text)) {
      if (m[0] === '') { r.re.lastIndex++; continue }
      if (r.skip && r.skip(m)) continue
      const made = r.make(m, text)
      if (!made) continue
      out.push({ rule: r.rule, start: m.index, end: m.index + m[0].length, message: made.message, fix: made.fix })
    }
  }
  out.sort((a, b) => a.start - b.start)
  // two rules never claim the same words: the first one in the text wins
  const kept = []
  for (const o of out) if (!kept.length || o.start >= kept[kept.length - 1].end) kept.push(o)
  return kept
}

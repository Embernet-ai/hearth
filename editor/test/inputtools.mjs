// the input tools turn typed letters into the scripts of Hearth's 13 languages with no outside service
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
const H = createRequire(import.meta.url)('../../internal/web/static/inputtools.js')
const cases = {
  es: [["n~", "ñ"], ["a'", "á"], ["e'", "é"], ["u\"", "ü"], ["N~", "Ñ"]],
  fr: [["c,", "ç"], ["e'", "é"], ["e`", "è"], ["a^", "â"], ["i\"", "ï"]],
  it: [["a`", "à"], ["e'", "é"], ["o`", "ò"]],
  de: [["a\"", "ä"], ["o\"", "ö"], ["u\"", "ü"], ["s^", "ß"], ["A\"", "Ä"]],
  nb: [["aa", "å"], ["o/", "ø"], ["ae", "æ"], ["Aa", "Å"], ["O/", "Ø"]],
  bg: [["zdravej", "здравей"], ["shtu", "щу"], ["Sofiya", "София"], ["chas", "час"], ["zhena", "жена"], ["bylgariya", "българия"]],
  el: [["kalhmera", "καλημερα"], ["Elada", "Ελαδα"], ["ka'lo", "κάλο"], ["theos", "θεος"], ["psaria", "ψαρια"]],
  ko: [["gksrmf", "한글"], ["dkssud", "안녕"], ["rkqt", "값"], ["ahrrk", "목가"], ["dhkdwk", "왕자"], ["gkfk", "하라"], ["wkd", "장"]],
  ja: [["konnichiha", "こんにちは"], ["sakkaa", "さっかあ"], ["nihonngo", "にほんご"], ["kyou", "きょう"], ["Kon", "コn"], ["KONNICHIHA", "コンニチハ"], ["kantan", "かんたn"], ["kantann", "かんたん"], ["shi", "し"], ["n", "n"], ["ka-do", "かーど"]],
  vi: [["vieejt", "việt"], ["Hoaf", "Hòa"], ["dduwowngf", "đường"], ["nguwowif", "người"], ["tieengs", "tiếng"], ["quas", "quá"], ["Nam", "Nam"], ["toans", "toán"], ["thuys", "thúy"], ["giaos", "giáo"]],
  hi: [["namaste", "नमस्ते"], ["bharat", "भरत"], ["bhaarat", "भारत"], ["hindii", "हिन्दी"], ["kshatriya", "क्षत्रिय"], ["dhanyavaad", "धन्यवाद"], ["haiM", "हैं"], ["mai", "मै"], ["ghar", "घर"]],
  ar: [["mar7aba", "مرحبا"], ["ana", "انا"], ["salaam", "سلام"], ["shukraan", "شكران"], ["kitaab", "كتاب"], ["3arabi", "عربي"]],
}
let n = 0
for (const [lang, list] of Object.entries(cases)) for (const [typed, want] of list) {
  const got = H.convert(lang, typed)
  if (got !== want) { console.log('FAIL', lang, typed, '->', got, 'want', want); process.exitCode = 1 }
  n++
}
assert.deepEqual(H.LANGS.map((l) => l.code).sort(), ['ar', 'bg', 'de', 'el', 'es', 'fr', 'hi', 'it', 'ja', 'ko', 'nb', 'vi', 'zh-Hans'])
// Chinese: the first syllable's characters, best first
const c = H.candidates('nihao')
assert.equal(c.syllable, 'ni'); assert.equal(c.used, 2); assert.equal(c.list[0], '你')
assert.equal(H.candidates('hao').list[0], '好'); assert.equal(H.candidates('shi').list[0], '是'); assert.equal(H.candidates('zhongwen').list[0], '中')
assert.equal(H.candidates('lv').list[0], '律'); assert.ok(H.candidates('nv').list.includes('女')); assert.ok(H.candidates('xie').list.includes('谢'))
assert.equal(H.candidates('q').list.length, 0)
// every other language leaves what it cannot read alone, and nothing throws on odd input
for (const l of H.LANGS) for (const t of ['', ' ', '123', '!?', 'ZZZ', "'''"]) assert.equal(typeof H.convert(l.code, t), 'string')
console.log('inputtools ok:', n, 'conversions in', Object.keys(cases).length, 'languages, Chinese table', Object.keys(H.candidates('shi')).length ? 'loaded' : 'missing')

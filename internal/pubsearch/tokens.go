// Package pubsearch is the public unified search: every canonical, indexable page of our public sites in one index, a read only
// query API the sites' search box calls, and the finder the staff unified search (internal/usearch) uses for its Public sites source.
//
// Words are split once, here, for the index and for the query, so every language indexes and matches the same way. Han, Kana and
// Hangul runs become overlapping two character tokens, because Postgres' 'simple' config does not segment them.
package pubsearch

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// foldAccents drops accents on Latin, Greek and Cyrillic letters only, so cafe finds café. Kana keep their dakuten and Devanagari
// and Arabic keep their marks, because there the mark is part of the letter.
func foldAccents(s string) string {
	// A transform chain keeps state between calls, so each call makes its own: Tokens runs on every crawl goroutine at once.
	chain := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	var b strings.Builder
	var run []rune
	flush := func() {
		if len(run) == 0 {
			return
		}
		chain.Reset()
		if f, _, err := transform.String(chain, string(run)); err == nil {
			b.WriteString(f)
		} else {
			b.WriteString(string(run))
		}
		run = run[:0]
	}
	for _, r := range s {
		if r > 127 && unicode.In(r, unicode.Latin, unicode.Greek, unicode.Cyrillic) {
			run = append(run, r)
			continue
		}
		flush()
		b.WriteRune(r)
	}
	flush()
	return b.String()
}

func isCJK(r rune) bool {
	// U+30FC is the prolonged sound mark, whose script is Common, and U+3005 and U+3031 to U+3035 repeat marks.
	return r == 0x30FC || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// Tokens splits text into lower case, accent folded words. A run of Han, Kana or Hangul characters yields every pair of neighbours
// (and the lone character when the run has one), so a word is found by its pairs.
func Tokens(text string) []string {
	text = foldAccents(norm.NFC.String(strings.ToLower(text)))
	var out []string
	var word []rune
	var cjk []rune
	flushWord := func() {
		if len(word) > 0 {
			out = append(out, string(word))
			word = word[:0]
		}
	}
	flushCJK := func() {
		switch {
		case len(cjk) == 1:
			out = append(out, string(cjk))
		case len(cjk) > 1:
			for i := 0; i+1 < len(cjk); i++ {
				out = append(out, string(cjk[i:i+2]))
			}
		}
		cjk = cjk[:0]
	}
	for _, r := range text {
		switch {
		case unicode.IsMark(r):
			// A mark belongs to the letter before it (a vowel sign, a dakuten that would not compose), never starts or ends a word.
			if len(cjk) == 0 {
				word = append(word, r)
			}
		case isCJK(r):
			flushWord()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			word = append(word, r)
		default:
			flushWord()
			flushCJK()
		}
	}
	flushWord()
	flushCJK()
	return out
}

// Join is the form stored in the *_tok columns.
func Join(text string) string { return strings.Join(Tokens(text), " ") }

// Query turns what a person typed into a tsquery string: every token must match, the last one as a prefix so the dropdown answers
// while a word is half typed. It is empty when there is nothing to look for. Tokens hold only letters and digits, so the string
// cannot carry tsquery syntax.
func Query(q string) string {
	toks := Tokens(q)
	if len(toks) == 0 {
		return ""
	}
	if len(toks) > 12 {
		toks = toks[:12]
	}
	parts := make([]string, len(toks))
	for i, t := range toks {
		parts[i] = "'" + t + "'"
	}
	parts[len(parts)-1] += ":*"
	return strings.Join(parts, " & ")
}

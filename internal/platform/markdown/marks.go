package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Underline, strikethrough and text size, written the same way in a chat message, a document and a comment:
//
//	++underlined++    ~~struck through~~    [size=large]bigger[/size]
//
// A mark opens only where a word could begin and closes only where one could end, so "C++ and C++" is just text. The sizes are
// SizeNames; anything else in [size=...] is left as it was typed. The chat client (ui/src/lib/chatfmt.ts) and the editor
// (editor/src/hearth-md.js) read and write exactly this, and Plain strips it for places that show a line of text (a push, a
// search hit, the channel list).

// SizeNames are the text sizes, smallest to largest. There is no name for the normal size: no mark, no size.
var SizeNames = []string{"tiny", "small", "large", "xlarge", "huge", "giant"}

// Placeholders: private-use runes that stand for a mark while the rest of inline formatting runs, so a link or an emphasis rule
// never sees a "+" or a bracket of ours. They are put back as tags by marksHTML. escapeBase (0xE000) holds the escapes.
const (
	markU       rune = 0xE100 // underline open, +1 close
	markS       rune = 0xE102 // strike open, +1 close
	markSize    rune = 0xE110 // size open, one per SizeNames entry
	markSizeEnd rune = 0xE120
	keepBase    rune = 0xF000 // regions kept out of mark matching (addresses, link targets)
)

var markTags = func() *strings.Replacer {
	p := []string{string(markU), "<u>", string(markU + 1), "</u>", string(markS), "<s>", string(markS + 1), "</s>", string(markSizeEnd), "</span>"}
	for i, n := range SizeNames {
		p = append(p, string(markSize+rune(i)), `<span class="sz sz-`+n+`">`)
	}
	return strings.NewReplacer(p...)
}()

// markStrip is the same placeholders removed, for Plain.
var markStrip = func() *strings.Replacer {
	p := []string{string(markU), "", string(markU + 1), "", string(markS), "", string(markS + 1), "", string(markSizeEnd), ""}
	for i := range SizeNames {
		p = append(p, string(markSize+rune(i)), "")
	}
	return strings.NewReplacer(p...)
}()

// markPlaceholders turns every mark in s into its placeholder. s is already HTML-escaped by inline, which leaves "+", "~" and
// brackets alone, so the markers are matched as typed.
func markPlaceholders(s string) string {
	if !strings.Contains(s, "++") && !strings.Contains(s, "~~") && !strings.Contains(s, "[size=") {
		return s
	}
	s, kept := keepRegions(s)
	s = pairMarks(s, "++", markU, markU+1)
	s = pairMarks(s, "~~", markS, markS+1)
	s = sizeMarks(s)
	for i, k := range kept {
		s = strings.Replace(s, string(keepBase+rune(i)), k, 1)
	}
	return s
}

// keepRegions hides what must reach the link rules untouched: a bare address, and the (target) of a [text](target) link.
func keepRegions(s string) (string, []string) {
	var kept []string
	var b strings.Builder
	for i := 0; i < len(s); {
		rest := s[i:]
		n := 0
		switch {
		case strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "https://"):
			for n < len(rest) && rest[n] != ' ' && rest[n] != '\t' && rest[n] != '\n' && rest[n] != '"' && rest[n] != '<' && rest[n] != '>' {
				n++
			}
		case strings.HasPrefix(rest, "]("):
			if e := strings.IndexByte(rest, ')'); e > 0 {
				n = e
			}
		}
		if n > 0 && len(kept) < 0x0F00 {
			kept = append(kept, rest[:n])
			b.WriteRune(keepBase + rune(len(kept)-1))
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), kept
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// pairMarks replaces balanced marker pairs with open and close. The opener must not follow a letter or digit and must be
// followed by something that is not a space; the closer must follow something that is not a space and not precede a letter or
// digit. An unmatched marker stays as text.
func pairMarks(s, marker string, open, close rune) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		at := strings.Index(s[i:], marker)
		if at < 0 {
			break
		}
		at += i
		afterOpen := at + len(marker)
		prev, _ := utf8.DecodeLastRuneInString(s[:at])
		next, _ := utf8.DecodeRuneInString(s[afterOpen:])
		if (at > 0 && isWordRune(prev)) || afterOpen >= len(s) || unicode.IsSpace(next) || strings.HasPrefix(s[afterOpen:], marker) {
			b.WriteString(s[i:afterOpen])
			i = afterOpen
			continue
		}
		end := -1
		for from := afterOpen; from < len(s); {
			e := strings.Index(s[from:], marker)
			if e < 0 {
				break
			}
			e += from
			before, _ := utf8.DecodeLastRuneInString(s[:e])
			after, _ := utf8.DecodeRuneInString(s[e+len(marker):])
			if e > afterOpen && !unicode.IsSpace(before) && (e+len(marker) >= len(s) || !isWordRune(after)) {
				end = e
				break
			}
			from = e + len(marker)
		}
		if end < 0 {
			b.WriteString(s[i:afterOpen])
			i = afterOpen
			continue
		}
		b.WriteString(s[i:at])
		b.WriteRune(open)
		b.WriteString(s[afterOpen:end])
		b.WriteRune(close)
		i = end + len(marker)
	}
	b.WriteString(s[i:])
	return b.String()
}

// sizeMarks turns [size=name]...[/size] into placeholders, only where the name is a size and a closer follows.
func sizeMarks(s string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		at := strings.Index(s[i:], "[size=")
		if at < 0 {
			break
		}
		at += i
		closeAt := strings.IndexByte(s[at:], ']')
		if closeAt < 0 {
			break
		}
		closeAt += at
		idx := -1
		for k, n := range SizeNames {
			if s[at+6:closeAt] == n {
				idx = k
			}
		}
		end := strings.Index(s[closeAt+1:], "[/size]")
		if idx < 0 || end < 0 {
			b.WriteString(s[i : at+6])
			i = at + 6
			continue
		}
		end += closeAt + 1
		b.WriteString(s[i:at])
		b.WriteRune(markSize + rune(idx))
		b.WriteString(sizeMarks(s[closeAt+1 : end]))
		b.WriteRune(markSizeEnd)
		i = end + len("[/size]")
	}
	b.WriteString(s[i:])
	return b.String()
}

// marksHTML puts the placeholders back as tags.
func marksHTML(s string) string { return markTags.Replace(s) }

// Plain is a line of text without Hearth's underline, strikethrough and size marks, for a place that cannot show them: a push,
// a notification, a search hit, the last message in the channel list. It strips only those marks; text the marks do not match
// is returned exactly as it was.
func Plain(s string) string {
	if !strings.Contains(s, "++") && !strings.Contains(s, "~~") && !strings.Contains(s, "[size=") {
		return s
	}
	return markStrip.Replace(markPlaceholders(s))
}

// PlainSnippet is Plain for a fragment cut out of a longer message, where a mark may have lost its other half: stray size tags
// go too.
func PlainSnippet(s string) string {
	s = Plain(s)
	for _, n := range SizeNames {
		s = strings.ReplaceAll(s, "[size="+n+"]", "")
	}
	return strings.ReplaceAll(s, "[/size]", "")
}

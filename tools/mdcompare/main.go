// mdcompare reads JSON lines {"id","kind","orig","back"} and says, for each, whether Hearth's own Markdown renderer draws the two
// the same. It is the other half of the dry run for converting documents to the rich editor (editor/test/dryrun.mjs): a document
// whose Markdown comes back written differently but draws identically lost nothing a reader sees. Reports ids and counts only.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/Embernet-ai/hearth/internal/platform/markdown"
)

type row struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Orig string `json:"orig"`
	Back string `json:"back"`
}

var tags = regexp.MustCompile(`<[^>]*>`)
var tokens = regexp.MustCompile(`[\p{L}\p{N}]+`)

var tagRe = regexp.MustCompile(`<(/?)([A-Za-z0-9]+)([^>]*)>`)
var urlRe = regexp.MustCompile(`https?://\S+`)
var markerRe = regexp.MustCompile(`(?m)^[ \t]*(?:#+[ \t]+)?\d+[.)][ \t]+`)
var blockTags = map[string]bool{"p": true, "li": true, "ul": true, "ol": true, "br": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "div": true, "blockquote": true, "tr": true, "td": true, "th": true, "pre": true, "hr": true, "table": true}

// words is what a reader reads off the drawn page: the words and numbers in order. Tags are gone; entities are turned into the characters they
// stand for (twice, because Hearth draws an entity written out in the text as typed); an address is not a word, so a link written out and a
// link written bare read the same; and a list marker at the start of a line ("1. ") is not a word, because a real list is numbered by the
// browser and a line that only looks like one is the same marker in plain text.
func words(h string) []string {
	var b strings.Builder
	last := 0
	for _, m := range tagRe.FindAllStringSubmatchIndex(h, -1) {
		b.WriteString(h[last:m[0]])
		last = m[1]
		if blockTags[strings.ToLower(h[m[4]:m[5]])] {
			b.WriteString("\n")
		} else {
			b.WriteString(" ")
		}
	}
	b.WriteString(h[last:])
	t := html.UnescapeString(html.UnescapeString(b.String()))
	t = markerRe.ReplaceAllString(t, "")
	return tokens.FindAllString(urlRe.ReplaceAllString(t, " "), -1)
}

func sameWords(a, b string) bool {
	x, y := words(a), words(b)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

var letters, digits = regexp.MustCompile(`[A-Za-z]`), regexp.MustCompile(`[0-9]`)

// shape is where two drawn pages first differ, with letters and digits flattened so a pattern can be counted without reading anyone's text.
func shape(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	cut := func(s string) string {
		lo, hi := max(0, i-12), min(len(s), i+24)
		return letters.ReplaceAllString(digits.ReplaceAllString(s[lo:hi], "9"), "a")
	}
	return strings.ReplaceAll(cut(a), "\n", " ") + "  =>  " + strings.ReplaceAll(cut(b), "\n", " ")
}

// lenient flattens the three known differences between how marked and Hearth's renderer read the same text, so what is left is a real
// change: underscores and asterisks inside a word (Hearth italicizes them, the editor keeps them as typed), a pipe table (Hearth
// draws the pipes as text, the editor makes a table), and an HTML entity written out in the text (Hearth shows it as typed, the
// editor shows the character).
var lenientRep = strings.NewReplacer("<em>", "", "</em>", "", "&amp;lt;", "&lt;", "&amp;gt;", "&gt;", "&amp;amp;", "&amp;", "&amp;nbsp;", " ", "_", "", "*", "", "|", "", "-", "", "\\", "", "\n", "", " ", "", "\r", "", "\t", "")

func lenient(h string) string { return lenientRep.Replace(h) }

func main() {
	why := len(os.Args) > 1 && os.Args[1] == "-why"
	shapes := map[string]int{}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	total, differ, real, lost := 0, 0, 0, 0
	var realIDs, lostIDs []string
	byKind := map[string][2]int{}
	var ids []string
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			fmt.Fprintln(os.Stderr, "bad line:", err)
			os.Exit(2)
		}
		total++
		k := byKind[r.Kind]
		k[0]++
		ha, hb := markdown.Render(r.Orig, markdown.Options{}), markdown.Render(r.Back, markdown.Options{})
		if !sameWords(ha, hb) {
			lost++
			lostIDs = append(lostIDs, r.ID)
			if why {
				x, y := words(ha), words(hb)
				i := 0
				for i < len(x) && i < len(y) && x[i] == y[i] {
					i++
				}
				fmt.Printf("LOSS %s kind=%s at word %d of %d/%d: %q => %q\n", r.ID[:8], r.Kind, i, len(x), len(y), x[max(0, i-1):min(len(x), i+4)], y[max(0, i-1):min(len(y), i+4)])
			}
		}
		if ha != hb {
			shapes[shape(ha, hb)]++
			differ++
			if lenient(ha) != lenient(hb) {
				real++
				realIDs = append(realIDs, r.ID)
			}
			k[1]++
			ids = append(ids, r.ID)
		}
		byKind[r.Kind] = k
	}
	kinds := make([]string, 0, len(byKind))
	for k := range byKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	fmt.Printf("words or numbers changed: %d\n", lost)
	fmt.Printf("compared %d, drawn differently %d, of those differing beyond the three known classes %d\n", total, differ, real)
	for _, k := range kinds {
		fmt.Printf("  %-14s %5d compared %5d drawn differently\n", k, byKind[k][0], byKind[k][1])
	}
	if len(os.Args) > 1 && os.Args[1] == "-words" {
		for _, id := range lostIDs {
			fmt.Println("WORDS", id)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-real" {
		for _, id := range realIDs {
			fmt.Println("REAL", id)
		}
		return
	}
	if why {
		type kv struct {
			k string
			n int
		}
		var l []kv
		for k, n := range shapes {
			l = append(l, kv{k, n})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].n > l[j].n })
		for i := 0; i < len(l) && i < 25; i++ {
			fmt.Printf("%4d  %s\n", l[i].n, l[i].k)
		}
		return
	}
	for _, id := range ids {
		fmt.Println("DIFF", id)
	}
}

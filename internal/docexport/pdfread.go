package docexport

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/ledongthuc/pdf"
)

// FromPDF reads a PDF that carries text (one made by a word processor, a browser or a printer driver, not a scan) into a document. A PDF has no paragraphs,
// only strings placed on a page, so the reader works them back out: strings on one baseline make a line, lines that sit close together in the same size make a
// paragraph, a line set larger than the body text is a heading, a line that starts with a bullet or a number is a list item, and bold and italic come from the
// font names. Pictures in a PDF are not read.
func FromPDF(data []byte) (res *Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			res, err = nil, fmt.Errorf("docexport: could not read this PDF (%v)", r)
		}
	}()
	rd, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("docexport: not a PDF: %w", err)
	}
	var lines []pdfLine
	pages := rd.NumPage()
	if pages > 2000 {
		return nil, fmt.Errorf("docexport: PDF has too many pages to open")
	}
	var pw, ph float64
	for i := 1; i <= pages; i++ {
		pg := rd.Page(i)
		if pg.V.IsNull() {
			continue
		}
		if i == 1 {
			if mb := pg.V.Key("MediaBox"); mb.Kind() == pdf.Array && mb.Len() == 4 {
				pw, ph = mb.Index(2).Float64()-mb.Index(0).Float64(), mb.Index(3).Float64()-mb.Index(1).Float64()
			}
		}
		base := map[string]string{}
		name := func(res string) string {
			if n, ok := base[res]; ok {
				return n
			}
			n := res
			func() {
				defer func() { _ = recover() }()
				if b := pg.Font(res).BaseFont(); b != "" {
					n = b + " " + res
				}
			}()
			base[res] = n
			return n
		}
		lines = append(lines, pageLines(pg.Content().Text, i, name)...)
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("docexport: this PDF has no text to read (a scanned PDF has only pictures)")
	}
	doc := &Node{Type: "doc"}
	if pw > 100 && ph > 100 {
		doc.Attrs = map[string]any{"page": pageAttrs(pw/72, ph/72, 1, 1, 1, 1, "")}
	}
	doc.Content = pdfBlocks(lines)
	return &Result{Doc: finish(doc)}, nil
}

type pdfRun struct {
	s            string
	bold, italic bool
}

type pdfLine struct {
	page      int
	y, x0, x1 float64
	size      float64
	runs      []pdfRun
	text      string
	boldAll   bool
}

func fontStyle(name string) (bold, italic bool) {
	n := strings.ToLower(name)
	bold = strings.Contains(n, "bold") || strings.Contains(n, "black") || strings.Contains(n, "heavy") || strings.Contains(n, "semibold")
	italic = strings.Contains(n, "italic") || strings.Contains(n, "oblique")
	// the fonts Hearth's own PDF export embeds are named utf8<family> with B, I or BI for the style
	if strings.HasPrefix(n, "utf8") {
		switch {
		case strings.HasSuffix(n, "bi"):
			bold, italic = true, true
		case strings.HasSuffix(n, "b"):
			bold = true
		case strings.HasSuffix(n, "i"):
			italic = true
		}
	}
	return
}

// pageLines puts the strings of one page into lines, top to bottom, left to right.
func pageLines(ts []pdf.Text, page int, fontName func(string) string) []pdfLine {
	var items []pdf.Text
	for _, t := range ts {
		if t.S == "" {
			continue
		}
		items = append(items, t)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if math.Abs(items[i].Y-items[j].Y) > 0.4*math.Max(items[i].FontSize, 1) {
			return items[i].Y > items[j].Y
		}
		return items[i].X < items[j].X
	})
	var out []pdfLine
	var cur *pdfLine
	var lastEnd float64
	for _, t := range items {
		size := t.FontSize
		if size <= 0 {
			size = 10
		}
		if cur == nil || math.Abs(cur.y-t.Y) > 0.4*size || t.X < cur.x0-1 && t.X < lastEnd-size {
			out = append(out, pdfLine{page: page, y: t.Y, x0: t.X, size: size})
			cur = &out[len(out)-1]
			lastEnd = t.X
		}
		s := t.S
		gap := t.X - lastEnd
		if len(cur.runs) > 0 && gap > 0.18*size && !strings.HasPrefix(s, " ") && !strings.HasSuffix(cur.runs[len(cur.runs)-1].s, " ") {
			s = " " + s
		}
		b, it := fontStyle(fontName(t.Font))
		if n := len(cur.runs); n > 0 && cur.runs[n-1].bold == b && cur.runs[n-1].italic == it {
			cur.runs[n-1].s += s
		} else {
			cur.runs = append(cur.runs, pdfRun{s: s, bold: b, italic: it})
		}
		if size > cur.size {
			cur.size = size
		}
		lastEnd = t.X + t.W
		cur.x1 = lastEnd
	}
	res := out[:0]
	for _, l := range out {
		var sb strings.Builder
		all := len(l.runs) > 0
		for _, r := range l.runs {
			sb.WriteString(r.s)
			if !r.bold && strings.TrimSpace(r.s) != "" {
				all = false
			}
		}
		l.text = strings.TrimSpace(sb.String())
		l.boldAll = all
		if l.text != "" {
			res = append(res, l)
		}
	}
	return res
}

var pdfBullet = regexp.MustCompile(`^([\x{2022}\x{25CF}\x{25E6}\x{25AA}\x{2023}\x{2043}\x{2219}\x{25AB}\x{F0B7}\x{F0A7}\-\x{2013}\x{2014}*]|\d{1,3}[.)])\s+`)

func (l pdfLine) marks(r pdfRun) []Mark {
	var m []Mark
	if r.bold && !l.boldAll {
		m = append(m, Mark{Type: "bold"})
	}
	if r.italic {
		m = append(m, Mark{Type: "italic"})
	}
	return m
}

func pdfBlocks(lines []pdfLine) []*Node {
	// the body size is the size most characters are set in
	weight := map[int]int{}
	for _, l := range lines {
		weight[int(math.Round(l.size*2))] += len(l.text)
	}
	body, best := 20, -1
	for k, w := range weight {
		if w > best || (w == best && k < body) {
			body, best = k, w
		}
	}
	bodySize := float64(body) / 2
	left := math.MaxFloat64
	for _, l := range lines {
		if l.x0 < left {
			left = l.x0
		}
	}
	var out []*Node
	type para struct {
		lines []pdfLine
		kind  string // p, h1..h3, li
		ord   bool
	}
	var paras []*para
	var cur *para
	for i, l := range lines {
		ratio := l.size / bodySize
		kind := "p"
		switch {
		case ratio >= 1.75 && len(l.text) < 160:
			kind = "h1"
		case ratio >= 1.4 && len(l.text) < 160:
			kind = "h2"
		case (ratio >= 1.15 || l.boldAll && ratio >= 1.0) && len(l.text) < 100 && !strings.HasSuffix(l.text, ".") && !strings.HasSuffix(l.text, ","):
			kind = "h3"
		}
		bm := pdfBullet.FindStringSubmatch(l.text)
		isItem := kind == "p" && bm != nil
		if isItem {
			kind = "li"
		}
		join := false
		if cur != nil && i > 0 {
			p := lines[i-1]
			gap := p.y - l.y
			sameBlock := p.page == l.page && gap > 0 && gap < 1.75*bodySize && math.Abs(p.size-l.size) < 0.5
			// a new line indented relative to the previous one, or a bullet, starts something new
			if sameBlock && kind == cur.kind && !isItem && kind != "h1" && kind != "h2" {
				join = true
			}
			if sameBlock && cur.kind == "li" && kind == "p" && l.x0 > left+bodySize*0.5 {
				join = true
				kind = "li"
			}
			if sameBlock && kind == "p" && cur.kind == "p" && l.x0 > p.x0+bodySize*1.2 && p.x1 < l.x1+1e9 && l.x0-p.x0 > bodySize*1.2 && p.x0 <= left+1 {
				// first-line indent of a new paragraph
				join = false
			}
		}
		if join {
			cur.lines = append(cur.lines, l)
			continue
		}
		cur = &para{lines: []pdfLine{l}, kind: kind}
		if bm != nil && kind == "li" {
			cur.ord = unicode.IsDigit(rune(bm[1][0]))
		}
		paras = append(paras, cur)
	}
	var list *Node
	var listOrd bool
	flush := func() { list = nil }
	for _, p := range paras {
		nodes := paraRuns(p.lines, p.kind == "li")
		switch p.kind {
		case "li":
			if list == nil || listOrd != p.ord {
				typ := "bulletList"
				if p.ord {
					typ = "orderedList"
				}
				list = &Node{Type: typ}
				listOrd = p.ord
				out = append(out, list)
			}
			list.Content = append(list.Content, &Node{Type: "listItem", Content: []*Node{{Type: "paragraph", Content: nodes}}})
		case "h1", "h2", "h3":
			flush()
			lvl := float64(p.kind[1] - '0')
			out = append(out, &Node{Type: "heading", Attrs: map[string]any{"level": lvl}, Content: stripMarks(nodes, "bold")})
		default:
			flush()
			out = append(out, &Node{Type: "paragraph", Content: nodes})
		}
	}
	return out
}

func stripMarks(ns []*Node, drop string) []*Node {
	for _, n := range ns {
		var keep []Mark
		for _, m := range n.Marks {
			if m.Type != drop {
				keep = append(keep, m)
			}
		}
		n.Marks = keep
	}
	return ns
}

// paraRuns joins the lines of a paragraph into text runs: a line that ends in a hyphen is joined to the next word, other line ends become a space.
func paraRuns(lines []pdfLine, item bool) []*Node {
	var nodes []*Node
	add := func(s string, m []Mark) {
		if s == "" {
			return
		}
		if n := len(nodes); n > 0 && marksEqual(nodes[n-1].Marks, m) {
			nodes[n-1].Text += s
			return
		}
		nodes = append(nodes, textNode(s, m))
	}
	for i, l := range lines {
		for j, r := range l.runs {
			s := r.s
			if i == 0 && j == 0 {
				s = strings.TrimLeft(s, " ")
				if item {
					s = pdfBullet.ReplaceAllString(s, "")
				}
			}
			if i > 0 && j == 0 {
				prev := nodes[len(nodes)-1]
				s = strings.TrimLeft(s, " ")
				if strings.HasSuffix(prev.Text, "-") && len(prev.Text) > 1 && len(s) > 0 && unicode.IsLower(rune(s[0])) && unicode.IsLetter(rune(prev.Text[len(prev.Text)-2])) {
					prev.Text = strings.TrimSuffix(prev.Text, "-")
				} else if !strings.HasSuffix(prev.Text, " ") {
					s = " " + s
				}
			}
			if i == len(lines)-1 && j == len(l.runs)-1 {
				s = strings.TrimRight(s, " ")
			}
			add(s, l.marks(r))
		}
	}
	if len(nodes) == 0 {
		return nil
	}
	return nodes
}

func marksEqual(a, b []Mark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type {
			return false
		}
	}
	return true
}

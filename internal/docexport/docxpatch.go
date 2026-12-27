package docexport

import (
	"encoding/xml"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// An edited paragraph is written from the document, so what the document has no place for (the anchor of a comment, a date or page number field, a tracked
// insertion or deletion, a bookmark, a section break, an endnote mark) would go with the old text. patchParagraph writes the edited paragraph from the document
// and puts those back where the words they sat on now are.

type xnode struct {
	name        string
	start, end  int // the whole element
	openEnd     int // the end of its start tag
	closeAt     int // the start of its end tag
	kids        []*xnode
	text        string
	attrs       map[string]string
	hasChildren bool
}

// parseTree reads one element, with where each element sits in x.
func parseTree(x string) *xnode {
	dec := xml.NewDecoder(strings.NewReader(x))
	dec.Strict = false
	var stack []*xnode
	var root *xnode
	for {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xnode{name: t.Name.Local, start: before, openEnd: int(dec.InputOffset()), attrs: map[string]string{}}
			for _, a := range t.Attr {
				n.attrs[a.Name.Local] = a.Value
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			n.end = int(dec.InputOffset())
			n.closeAt = before
			if n.end == n.openEnd { // <a/>
				n.closeAt = n.end
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		}
	}
	if root == nil || root.end == 0 {
		return nil
	}
	return root
}

func (n *xnode) child(name string) *xnode {
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (n *xnode) has(name string) bool {
	if n.name == name {
		return true
	}
	for _, k := range n.kids {
		if k.has(name) {
			return true
		}
	}
	return false
}

type anchor struct {
	at  int  // how many atoms come before it
	end bool // it holds to the content before it; otherwise to the content after it
	raw string
}

type paraScan struct {
	atoms   []string
	anchors []anchor
	fnRuns  map[int]string // the place of a footnote mark among the atoms, to the file's own run for it
	pPr     *xnode
}

const (
	atomBreak = "\x00br"
	atomPic   = "\x00dr"
	atomNote  = "\x00fn"
)

// scanSource reads the file's own paragraph: the text it has as atoms, and each thing that sits between the atoms. False when the paragraph holds something this does not know how to keep in place.
func scanSource(x string, root *xnode) (*paraScan, bool) {
	s := &paraScan{fnRuns: map[int]string{}}
	var walk func(n *xnode) bool
	add := func(end bool, raw string) {
		s.anchors = append(s.anchors, anchor{at: len(s.atoms), end: end, raw: raw})
	}
	run := func(n *xnode) bool {
		raw := x[n.start:n.end]
		fld, text := false, false
		for _, c := range n.kids {
			switch c.name {
			case "fldChar", "instrText":
				fld = true
			case "t", "tab", "br", "drawing", "pict", "footnoteReference", "AlternateContent", "object":
				text = true
			}
		}
		if fld {
			if text {
				return false
			}
			end := false
			if f := n.child("fldChar"); f != nil && f.attrs["fldCharType"] == "end" {
				end = true
			}
			add(end, raw)
			return true
		}
		for _, c := range n.kids {
			switch c.name {
			case "commentReference", "endnoteReference":
				if text || len(n.kids) > 2 {
					return false
				}
				add(true, raw)
				return true
			case "footnoteReference":
				s.fnRuns[len(s.atoms)] = raw
				s.atoms = append(s.atoms, atomNote)
				return true
			}
		}
		for _, c := range n.kids {
			switch c.name {
			case "t":
				for _, r := range c.text {
					s.atoms = append(s.atoms, string(r))
				}
			case "tab":
				s.atoms = append(s.atoms, "\t")
			case "br":
				if t := c.attrs["type"]; t == "page" || t == "column" {
					return false
				}
				s.atoms = append(s.atoms, atomBreak)
			case "drawing", "pict":
				if !c.has("pic") || c.has("txbxContent") || c.has("wsp") {
					return false
				}
				s.atoms = append(s.atoms, atomPic)
			case "AlternateContent", "object":
				return false
			}
		}
		return true
	}
	walk = func(n *xnode) bool {
		switch n.name {
		case "pPr":
			s.pPr = n
		case "r":
			return run(n)
		case "hyperlink", "smartTag", "customXml", "sdtContent":
			for _, k := range n.kids {
				if !walk(k) {
					return false
				}
			}
		case "sdt":
			c := n.child("sdtContent")
			if c == nil {
				return false
			}
			add(false, x[n.start:c.openEnd])
			for _, k := range c.kids {
				if !walk(k) {
					return false
				}
			}
			add(true, x[c.closeAt:n.end])
		case "ins", "moveTo":
			add(false, x[n.start:n.openEnd])
			for _, k := range n.kids {
				if !walk(k) {
					return false
				}
			}
			add(true, x[n.closeAt:n.end])
		case "fldSimple":
			instr := n.attrs["instr"]
			add(false, `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve">`+xmlText(instr)+`</w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>`)
			for _, k := range n.kids {
				if !walk(k) {
					return false
				}
			}
			add(true, `<w:r><w:fldChar w:fldCharType="end"/></w:r>`)
		case "del", "moveFrom":
			add(true, x[n.start:n.end])
		case "commentRangeStart", "bookmarkStart", "moveFromRangeStart", "moveToRangeStart", "permStart":
			add(false, x[n.start:n.end])
		case "commentRangeEnd", "bookmarkEnd", "moveFromRangeEnd", "moveToRangeEnd", "permEnd":
			add(true, x[n.start:n.end])
		case "proofErr":
		default:
			return false
		}
		return true
	}
	for _, k := range root.kids {
		if !walk(k) {
			return nil, false
		}
	}
	return s, true
}

// genChild is a child of the paragraph the document's own writer made, with the atoms it covers.
type genChild struct {
	n      *xnode
	a0, a1 int
	split  *xnode // the one w:t of a run of plain text, which can be cut
	note   bool   // a footnote mark
}

func scanGen(x string, root *xnode) (kids []genChild, atoms []string, pPr *xnode, ok bool) {
	var atomsOf func(n *xnode) bool
	atomsOf = func(n *xnode) bool {
		switch n.name {
		case "r":
			for _, c := range n.kids {
				switch c.name {
				case "t":
					for _, r := range c.text {
						atoms = append(atoms, string(r))
					}
				case "tab":
					atoms = append(atoms, "\t")
				case "br":
					if t := c.attrs["type"]; t == "page" || t == "column" {
						return false
					}
					atoms = append(atoms, atomBreak)
				case "drawing", "pict":
					atoms = append(atoms, atomPic)
				case "footnoteReference":
					atoms = append(atoms, atomNote)
				}
			}
		case "hyperlink":
			for _, k := range n.kids {
				if !atomsOf(k) {
					return false
				}
			}
		default:
			return false
		}
		return true
	}
	for _, k := range root.kids {
		if k.name == "pPr" {
			pPr = k
			continue
		}
		g := genChild{n: k, a0: len(atoms)}
		if !atomsOf(k) {
			return nil, nil, nil, false
		}
		g.a1 = len(atoms)
		if k.name == "r" {
			var ts []*xnode
			other := false
			for _, c := range k.kids {
				switch c.name {
				case "t":
					ts = append(ts, c)
				case "rPr":
				default:
					other = true
				}
			}
			if len(ts) == 1 && !other {
				g.split = ts[0]
			}
			if k.child("footnoteReference") != nil {
				g.note = true
			}
		}
		kids = append(kids, g)
	}
	return kids, atoms, pPr, true
}

var (
	reFnID    = regexp.MustCompile(`w:id="(\d+)"`)
	reMarkRun = regexp.MustCompile(`(?s)<w:rPr>.*?</w:rPr>`)
)

// patchParagraph writes the paragraph the document has (gen, written from the document) with what the file's own paragraph (src) had between its words.
// It reports the relationship ids the carried XML uses, and false when it left gen as it was.
func patchParagraph(src, gen string) (string, []string, bool) {
	sroot, groot := parseTree(src), parseTree(gen)
	if sroot == nil || groot == nil || sroot.name != "p" || groot.name != "p" {
		return gen, nil, false
	}
	sc, ok := scanSource(src, sroot)
	if !ok {
		return gen, nil, false
	}
	kids, gatoms, gpPr, ok := scanGen(gen, groot)
	if !ok {
		return gen, nil, false
	}
	// what goes on the paragraph itself
	extra := ""
	if sc.pPr != nil {
		if r := sc.pPr.child("rPr"); r != nil && (r.child("ins") != nil || r.child("del") != nil || r.child("moveFrom") != nil || r.child("moveTo") != nil) {
			extra += src[r.start:r.end]
		}
		for _, name := range []string{"sectPr", "pPrChange"} {
			if c := sc.pPr.child(name); c != nil {
				extra += src[c.start:c.end]
			}
		}
	}
	match := wordMatch(sc.atoms, gatoms)
	swap := map[int]string{} // the place of a footnote mark among the document's atoms, to the file's own mark
	for i, raw := range sc.fnRuns {
		if match[i] >= 0 {
			swap[match[i]] = reFnID.ReplaceAllString(raw, `w:id="s$1"`)
		}
	}
	if len(sc.anchors) == 0 && extra == "" && len(swap) == 0 {
		return gen, nil, false
	}
	// each anchor goes where the content it held to now is; with that content changed, to the edges of what replaced it
	type put struct {
		at  int
		end bool
		raw string
	}
	var puts []put
	prev := 0
	for _, a := range sc.anchors {
		pos := 0
		if a.end {
			switch {
			case a.at > 0 && match[a.at-1] >= 0:
				pos = match[a.at-1] + 1
			default:
				pos = len(gatoms)
				for k := a.at; k < len(sc.atoms); k++ {
					if match[k] >= 0 {
						pos = match[k]
						break
					}
				}
			}
		} else {
			switch {
			case a.at < len(sc.atoms) && match[a.at] >= 0:
				pos = match[a.at]
			default:
				for k := a.at - 1; k >= 0; k-- {
					if match[k] >= 0 {
						pos = match[k] + 1
						break
					}
				}
			}
		}
		// an anchor does not land inside a link or a picture: it goes to the edge
		for _, g := range kids {
			if g.split == nil && pos > g.a0 && pos < g.a1 {
				if a.end {
					pos = g.a1
				} else {
					pos = g.a0
				}
			}
		}
		pos = max(pos, prev)
		prev = pos
		puts = append(puts, put{pos, a.end, a.raw})
	}
	sort.SliceStable(puts, func(i, j int) bool { return puts[i].at < puts[j].at })
	var out strings.Builder
	out.WriteString(gen[:groot.openEnd])
	if gpPr != nil {
		out.WriteString(gen[gpPr.start:gpPr.end])
	}
	emit := func(upTo int, next *int) {
		for *next < len(puts) && puts[*next].at <= upTo {
			out.WriteString(puts[*next].raw)
			*next++
		}
	}
	next := 0
	for _, g := range kids {
		if g.n.name == "pPr" {
			continue
		}
		emit(g.a0, &next)
		raw := gen[g.n.start:g.n.end]
		if g.note {
			if r, ok := swap[g.a0]; ok {
				raw = r
			}
		}
		if g.split != nil && next < len(puts) && puts[next].at < g.a1 {
			t := []rune(g.split.text)
			pre := gen[g.n.start:g.split.start]
			open := gen[g.split.start:g.split.openEnd]
			post := gen[g.split.end:g.n.end]
			from := 0
			for next < len(puts) && puts[next].at < g.a1 {
				cut := puts[next].at - g.a0
				if cut > from {
					out.WriteString(pre + open + xmlText(string(t[from:cut])) + `</w:t>` + post)
					from = cut
				}
				emit(g.a0+cut, &next)
			}
			out.WriteString(pre + open + xmlText(string(t[from:])) + `</w:t>` + post)
			continue
		}
		out.WriteString(raw)
	}
	emit(len(gatoms), &next)
	out.WriteString(gen[groot.closeAt:])
	res := out.String()
	if extra != "" && gpPr != nil {
		// the paragraph's own settings are written from the document, and the section and tracked settings go back at their end
		i := strings.Index(res, "</w:pPr>")
		if i < 0 {
			return gen, nil, false
		}
		res = res[:i] + extra + res[i:]
	} else if extra != "" {
		return gen, nil, false
	}
	var rids []string
	for _, a := range sc.anchors {
		for _, m := range reRelAttr.FindAllStringSubmatch(a.raw, -1) {
			rids = append(rids, m[1])
		}
	}
	for _, m := range reRelAttr.FindAllStringSubmatch(extra, -1) {
		rids = append(rids, m[1])
	}
	return res, rids, true
}

// hasPatchable says whether a paragraph of the file holds anything patchParagraph would put back.
func hasPatchable(x string) bool {
	for _, k := range []string{"commentRange", "commentReference", "fldChar", "fldSimple", "<w:ins ", "<w:del ", "w:moveFrom", "w:moveTo", "bookmarkStart", "endnoteReference", "<w:sectPr", "pPrChange", "footnoteReference", "<w:sdt"} {
		if strings.Contains(x, k) {
			return true
		}
	}
	return false
}

// textRatio is how much of the longer of two paragraphs' text the two share, 0 to 1.
func textRatio(a, b *Node) float64 {
	x, y := []rune(plain(a)), []rune(plain(b))
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	xs, ys := make([]string, len(x)), make([]string, len(y))
	for i, r := range x {
		xs[i] = string(r)
	}
	for i, r := range y {
		ys[i] = string(r)
	}
	n := 0
	for _, m := range lcsMatch(xs, ys) {
		if m >= 0 {
			n++
		}
	}
	return float64(n) / float64(max(len(x), len(y)))
}

// wordMatch pairs the atoms of two paragraphs by words, so a replaced word is one change and the letters two words happen to share are not matched.
func wordMatch(a, b []string) []int {
	tok := func(atoms []string) (toks []string, first []int) {
		for i := 0; i < len(atoms); {
			j := i + 1
			if isWordAtom(atoms[i]) {
				for j < len(atoms) && isWordAtom(atoms[j]) {
					j++
				}
			}
			toks = append(toks, strings.Join(atoms[i:j], ""))
			first = append(first, i)
			i = j
		}
		return
	}
	at, af := tok(a)
	bt, bf := tok(b)
	tm := lcsMatch(at, bt)
	m := make([]int, len(a))
	for i := range m {
		m[i] = -1
	}
	for i, j := range tm {
		if j < 0 {
			continue
		}
		end := len(a)
		if i+1 < len(af) {
			end = af[i+1]
		}
		for k := af[i]; k < end; k++ {
			m[k] = bf[j] + k - af[i]
		}
	}
	return m
}

func isWordAtom(s string) bool {
	r := []rune(s)
	return len(r) == 1 && (unicode.IsLetter(r[0]) || unicode.IsDigit(r[0]))
}

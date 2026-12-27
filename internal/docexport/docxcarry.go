package docexport

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
)

// A save onto a Word file writes the blocks the user edited from the document, and carries every block the user did not touch as the file's own XML, so
// comments, text boxes, table of contents and date fields, tracked changes and row heights in the parts of the document nobody edited reach the saved file as they were.

var (
	reMarker   = regexp.MustCompile(`<!--@(\d+|end)-->`)
	reRelAttr  = regexp.MustCompile(`\b[ro]:[A-Za-z]+="([^"]+)"`)
	reXMLNSDec = regexp.MustCompile(`\bxmlns:(\w+)="([^"]*)"`)
)

// splitBody cuts the body of a document part into the raw XML of each element child of the body, and returns the document's own root tag.
func splitBody(x []byte) (root string, kids [][]byte, ok bool) {
	dec := xml.NewDecoder(bytes.NewReader(x))
	dec.Strict = false
	depth := 0
	inBody := false
	start := 0
	for {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case depth == 1:
				root = string(x[before:dec.InputOffset()])
			case depth == 2 && t.Name.Local == "body":
				inBody = true
			case depth == 3 && inBody:
				start = before
			}
		case xml.EndElement:
			switch {
			case depth == 3 && inBody:
				kids = append(kids, x[start:int(dec.InputOffset())])
			case depth == 2 && inBody:
				inBody = false
				ok = true
			}
			depth--
		}
	}
	return root, kids, ok && root != "" && !strings.HasSuffix(root, "/>")
}

// nodeSig is what a block says, the same whether it was read from the file or came back from the editor: the editor leaves out settings that are empty, and the picture addresses differ.
func nodeSig(n *Node) string {
	b, _ := json.Marshal(normNode(n))
	return string(b)
}

func normNode(n *Node) *Node {
	c := &Node{Type: n.Type, Text: n.Text}
	if len(n.Attrs) > 0 {
		a := map[string]any{}
		for k, v := range n.Attrs {
			if v == nil || v == "" || (n.Type == "image" && k == "src") {
				continue
			}
			a[k] = v
		}
		if len(a) > 0 {
			c.Attrs = a
		}
	}
	for _, m := range n.Marks {
		mm := Mark{Type: m.Type}
		if len(m.Attrs) > 0 {
			a := map[string]any{}
			for k, v := range m.Attrs {
				if v != nil && v != "" {
					a[k] = v
				}
			}
			if len(a) > 0 {
				mm.Attrs = a
			}
		}
		c.Marks = append(c.Marks, mm)
	}
	for _, k := range n.Content {
		c.Content = append(c.Content, normNode(k))
	}
	return c
}

// lcsMatch pairs the blocks that read and cur share, in order, and returns for each read block the place of its pair in cur, or -1.
func lcsMatch(read, cur []string) []int {
	m := make([]int, len(read))
	for i := range m {
		m[i] = -1
	}
	lo := 0
	for lo < len(read) && lo < len(cur) && read[lo] == cur[lo] {
		m[lo] = lo
		lo++
	}
	rh, ch := len(read), len(cur)
	for rh > lo && ch > lo && read[rh-1] == cur[ch-1] {
		rh--
		ch--
		m[rh] = ch
	}
	a, b := read[lo:rh], cur[lo:ch]
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > 40_000_000 {
		return m
	}
	w := len(b) + 1
	t := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i*w+j] = t[(i+1)*w+j+1] + 1
			} else {
				t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
			}
		}
	}
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j]:
			m[lo+i] = lo + j
			i++
			j++
		case t[(i+1)*w+j] >= t[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	return m
}

type carryPlan struct {
	first map[int]string // the place in the document of the first block of a carried run, to the file's own XML for it
	skip  map[int]bool   // the other blocks of a carried run, which the file's XML already holds
	root  string         // the root tag the saved body goes under: the file's own, with the document's namespaces added
	rids  map[string]bool
	table map[int]*tablePlan // an edited table of the document, by its place, whose rows the file's own rows stand for
	patch map[int]string     // an edited paragraph of the document, by its place, and the file's own paragraph it was edited from
	known map[string]bool    // the relationship ids the file has
	raws  []string           // the file's own XML of every run of blocks carried over
}

// tablePlan says how an edited table is written: the table as the file has it with each row the user did not touch kept (whole), or the table written from the
// document (not whole), and in both the row settings the file gave each row (height, header row, rows that do not split) put back on the rows that were written.
type tablePlan struct {
	src   string   // the file's own XML of the table, when it is the frame
	whole bool     // the frame is the file's table
	keep  []bool   // for each row, the file's own row stands
	trPr  []string // for each row, the row settings of the file's row
}

// planCarry works out which runs of blocks of the file the document still has as they were read. Nil when nothing can be carried.
func planCarry(read *Node, cur *Node, srcDoc []byte, srcRels map[string]bool) *carryPlan {
	root, kids, ok := splitBody(srcDoc)
	if !ok || len(read.Content) == 0 {
		return nil
	}
	have := map[string]string{}
	for _, m := range reXMLNSDec.FindAllStringSubmatch(root, -1) {
		have[m[1]] = m[2]
	}
	for _, m := range reXMLNSDec.FindAllStringSubmatch(nsW, -1) {
		if u, ok := have[m[1]]; ok && u != m[2] {
			return nil
		}
	}
	add := ""
	for _, m := range reXMLNSDec.FindAllStringSubmatch(nsW, -1) {
		if _, ok := have[m[1]]; !ok {
			add += ` xmlns:` + m[1] + `="` + m[2] + `"`
		}
	}
	rs := make([]string, len(read.Content))
	for i, n := range read.Content {
		rs[i] = nodeSig(n)
	}
	cs := make([]string, len(cur.Content))
	for i, n := range cur.Content {
		cs[i] = nodeSig(n)
	}
	match := lcsMatch(rs, cs)
	p := &carryPlan{first: map[int]string{}, skip: map[int]bool{}, rids: map[string]bool{}, known: srcRels}
	p.root = strings.TrimSuffix(root, ">") + add + ">"
	for i := 0; i < len(read.Content); {
		n := read.Content[i]
		j := i + 1
		lo, hi := n.src.lo, n.src.hi
		good := n.src.ok
		for good && j < len(read.Content) && read.Content[j].src.ok && read.Content[j].src.lo <= hi {
			hi = max(hi, read.Content[j].src.hi)
			j++
		}
		for k := i; good && k < j; k++ {
			good = match[k] >= 0 && (k == i || match[k] == match[k-1]+1)
		}
		var raw bytes.Buffer
		if good && lo >= 0 && hi < len(kids) {
			for k := lo; k <= hi; k++ {
				raw.Write(kids[k])
			}
		} else {
			good = false
		}
		if good {
			p.first[match[i]] = raw.String()
			p.raws = append(p.raws, raw.String())
			for k := i + 1; k < j; k++ {
				p.skip[match[k]] = true
			}
			for _, m := range reRelAttr.FindAllStringSubmatch(raw.String(), -1) {
				if srcRels[m[1]] {
					p.rids[m[1]] = true
				}
			}
		}
		i = j
	}
	// an edited table keeps what the file set on its rows
	back := make([]int, len(cur.Content))
	for i := range back {
		back[i] = -1
	}
	for r, c := range match {
		if c >= 0 {
			back[c] = r
		}
	}
	used := map[int]bool{}
	for i, n := range cur.Content {
		if back[i] >= 0 || n.Type != "table" {
			continue
		}
		pr, nr := -1, len(read.Content)
		for k := i - 1; k >= 0; k-- {
			if back[k] >= 0 {
				pr = back[k]
				break
			}
		}
		for k := i + 1; k < len(cur.Content); k++ {
			if back[k] >= 0 {
				nr = back[k]
				break
			}
		}
		for r := pr + 1; r < nr; r++ {
			rn := read.Content[r]
			if rn.Type != "table" || match[r] >= 0 || used[r] || !rn.src.ok || rn.src.lo != rn.src.hi || rn.src.lo >= len(kids) || len(rn.Content) != len(n.Content) {
				continue
			}
			used[r] = true
			if tp := planTable(rn, n, kids[rn.src.lo]); tp != nil {
				if p.table == nil {
					p.table = map[int]*tablePlan{}
				}
				p.table[i] = tp
				if tp.whole {
					for _, m := range reRelAttr.FindAllStringSubmatch(tp.src, -1) {
						if srcRels[m[1]] {
							p.rids[m[1]] = true
						}
					}
				}
			}
			break
		}
	}
	// an edited paragraph keeps the anchors, fields and tracked changes the file had in it
	usedP := map[int]bool{}
	lastR := -1
	isPara := func(n *Node) bool { return n.Type == "paragraph" || n.Type == "heading" }
	for i, n := range cur.Content {
		if back[i] >= 0 || !isPara(n) {
			continue
		}
		pr, nr := -1, len(read.Content)
		for k := i - 1; k >= 0; k-- {
			if back[k] >= 0 {
				pr = back[k]
				break
			}
		}
		for k := i + 1; k < len(cur.Content); k++ {
			if back[k] >= 0 {
				nr = back[k]
				break
			}
		}
		best, bestR := 0.3, -1
		for r := max(pr, lastR) + 1; r < nr; r++ {
			rn := read.Content[r]
			if !isPara(rn) || match[r] >= 0 || usedP[r] || !rn.src.ok || rn.src.lo != rn.src.hi || rn.src.lo >= len(kids) || !hasPatchable(string(kids[rn.src.lo])) {
				continue
			}
			if ratio := textRatio(rn, n); ratio >= best {
				best, bestR = ratio, r
			}
		}
		if bestR >= 0 {
			usedP[bestR], lastR = true, bestR
			if p.patch == nil {
				p.patch = map[int]string{}
			}
			p.patch[i] = string(kids[read.Content[bestR].src.lo])
		}
	}
	if len(p.first) == 0 && len(p.table) == 0 && len(p.patch) == 0 {
		return nil
	}
	return p
}

// childSpans gives the places of the elements called name that sit depth levels down in x, where the elements at the top of x are level 1.
func childSpans(x string, depth int, name string) [][2]int {
	dec := xml.NewDecoder(strings.NewReader(x))
	dec.Strict = false
	var out [][2]int
	d, start := 0, 0
	for {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			d++
			if d == depth && t.Name.Local == name {
				start = before
			}
		case xml.EndElement:
			if d == depth && t.Name.Local == name {
				out = append(out, [2]int{start, int(dec.InputOffset())})
			}
			d--
		}
	}
}

// planTable pairs the rows of a table as the file has it with the rows of the same table as the document has it now. Nil when the rows do not line up.
func planTable(read, cur *Node, raw []byte) *tablePlan {
	src := string(raw)
	if !strings.HasPrefix(src, "<w:tbl>") && !strings.HasPrefix(src, "<w:tbl ") {
		return nil
	}
	trs := childSpans(src, 2, "tr")
	if len(trs) != len(read.Content) {
		return nil
	}
	tp := &tablePlan{src: src, keep: make([]bool, len(trs)), trPr: make([]string, len(trs))}
	for k, sp := range trs {
		row := src[sp[0]:sp[1]]
		for _, name := range []string{"tblPrEx", "trPr"} {
			for _, c := range childSpans(row, 2, name) {
				tp.trPr[k] += row[c[0]:c[1]]
			}
		}
	}
	// the file's own frame holds when the columns and the table's own settings are as they were
	tp.whole = tableShape(read) == tableShape(cur)
	for k := range trs {
		tp.keep[k] = tp.whole && nodeSig(read.Content[k]) == nodeSig(cur.Content[k])
	}
	return tp
}

func tableShape(t *Node) string {
	type cell struct {
		W, S any
	}
	rows := make([][]cell, len(t.Content))
	for i, r := range t.Content {
		for _, c := range r.Content {
			rows[i] = append(rows[i], cell{c.Attrs["colwidth"], c.Attrs["colspan"]})
		}
	}
	b, _ := json.Marshal([]any{t.Attrs, rows})
	return string(b)
}

// mergeTable writes an edited table from the part of the body the document's own writer made for it, seg, and the file's table.
func (tp *tablePlan) merge(seg string) string {
	end := strings.Index(seg, "</w:tbl>")
	if end < 0 {
		return seg
	}
	end += len("</w:tbl>")
	gen, trailer := seg[:end], seg[end:]
	grs := childSpans(gen, 2, "tr")
	srs := childSpans(tp.src, 2, "tr")
	if len(grs) != len(tp.keep) || len(srs) != len(tp.keep) {
		return seg
	}
	row := func(k int) string {
		if tp.keep[k] {
			return tp.src[srs[k][0]:srs[k][1]]
		}
		g := gen[grs[k][0]:grs[k][1]]
		if tp.trPr[k] != "" && strings.HasPrefix(g, "<w:tr>") {
			g = "<w:tr>" + tp.trPr[k] + g[len("<w:tr>"):]
		}
		return g
	}
	var b strings.Builder
	if tp.whole {
		b.WriteString(tp.src[:srs[0][0]])
		for k := range srs {
			if k > 0 {
				b.WriteString(tp.src[srs[k-1][1]:srs[k][0]])
			}
			b.WriteString(row(k))
		}
		b.WriteString(tp.src[srs[len(srs)-1][1]:])
	} else {
		b.WriteString(gen[:grs[0][0]])
		for k := range grs {
			if k > 0 {
				b.WriteString(gen[grs[k-1][1]:grs[k][0]])
			}
			b.WriteString(row(k))
		}
		b.WriteString(gen[grs[len(grs)-1][1]:])
	}
	return b.String() + trailer
}

// assemble puts the carried XML into the document body in the place of the blocks it stands for, and takes the block marks out.
func (p *carryPlan) assemble(x string) string {
	locs := reMarker.FindAllStringSubmatchIndex(x, -1)
	if p == nil || len(locs) == 0 {
		return reMarker.ReplaceAllString(x, "")
	}
	var b strings.Builder
	head := x[:locs[0][0]]
	if i := strings.Index(head, "<w:document"); i >= 0 {
		if j := strings.Index(head[i:], ">"); j >= 0 {
			head = head[:i] + p.root + head[i+j+1:]
		}
	}
	b.WriteString(head)
	for k, l := range locs {
		tag := x[l[2]:l[3]]
		if tag == "end" {
			b.WriteString(x[l[1]:])
			return b.String()
		}
		i, _ := strconv.Atoi(tag)
		end := len(x)
		if k+1 < len(locs) {
			end = locs[k+1][0]
		}
		switch {
		case p.skip[i]:
		case p.first[i] != "":
			b.WriteString(p.first[i])
		case p.table[i] != nil:
			b.WriteString(p.table[i].merge(x[l[1]:end]))
		default:
			b.WriteString(x[l[1]:end])
		}
	}
	return b.String()
}

// strip takes out the blocks that the file's own XML will stand for, keeping their marks, so everything that works on the document's XML (list numbers, picture and link
// relationships, styles) sees only what is still written from the document.
func (p *carryPlan) strip(x string) string {
	if p == nil {
		return x
	}
	locs := reMarker.FindAllStringSubmatchIndex(x, -1)
	var b strings.Builder
	last := 0
	for k, l := range locs {
		tag := x[l[2]:l[3]]
		if tag == "end" {
			break
		}
		i, _ := strconv.Atoi(tag)
		if p.skip[i] || p.first[i] != "" {
			b.WriteString(x[last:l[1]])
			last = locs[k+1][0]
		}
	}
	b.WriteString(x[last:])
	return b.String()
}

// patchEdited writes each edited paragraph that the file had anchors, fields or tracked changes in with them put back, and takes the relationships they use into the plan.
func (p *carryPlan) patchEdited(x string) string {
	if p == nil || len(p.patch) == 0 {
		return x
	}
	locs := reMarker.FindAllStringSubmatchIndex(x, -1)
	var b strings.Builder
	last := 0
	for k, l := range locs {
		tag := x[l[2]:l[3]]
		if tag == "end" {
			break
		}
		i, _ := strconv.Atoi(tag)
		src, ok := p.patch[i]
		if !ok {
			continue
		}
		seg := x[l[1]:locs[k+1][0]]
		if strings.Count(seg, "<w:p>") != 1 || !strings.HasPrefix(seg, "<w:p>") || !strings.HasSuffix(seg, "</w:p>") {
			continue
		}
		out, rids, ok := patchParagraph(src, seg)
		if !ok {
			continue
		}
		for _, id := range rids {
			if p.known[id] {
				p.rids[id] = true
			}
		}
		b.WriteString(x[last:l[1]])
		b.WriteString(out)
		last = locs[k+1][0]
	}
	b.WriteString(x[last:])
	return b.String()
}

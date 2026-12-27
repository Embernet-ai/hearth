package docexport

import (
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

type docxIn struct {
	b         *builder
	files     zipFiles
	rels      map[string]string    // id to target
	styles    map[string]string    // style id to lower case name
	styleNum  map[string][3]string // style id to the list its style puts it in: list id, level, and the style it is based on
	numFmt    map[string]map[int]string
	notes     map[string]string
	pending   []*Node // blocks of the document so far
	secStart  int
	page      map[string]any
	hdr, ftr  [3]string // default, first, even
	titlePg   bool
	evenOdd   bool
	color     string
	sty       *dxStyles
	curStyle  string  // the paragraph style of the paragraph being read
	contentIn float64 // inches between the margins, for a picture's share of the line
	extra     []*Node // blocks a paragraph carried (the words of a text box) that follow it
}

var headingStyle = regexp.MustCompile(`^heading\s*([1-6])`)

func hex(v string) string {
	if len(v) == 6 && v != "auto" {
		return "#" + strings.ToLower(v)
	}
	return ""
}

var namedHighlight = map[string]string{"yellow": "#ffff00", "green": "#00ff00", "cyan": "#00ffff", "magenta": "#ff00ff", "blue": "#0000ff", "red": "#ff0000", "darkBlue": "#000080", "darkCyan": "#008080", "darkGreen": "#008000", "darkMagenta": "#800080", "darkRed": "#800000", "darkYellow": "#808000", "darkGray": "#808080", "lightGray": "#c0c0c0", "black": "#000000"}

func on(e *el) bool {
	if e == nil {
		return false
	}
	v := e.a("val")
	return v != "0" && v != "false" && v != "off"
}

func (d *docxIn) rel(id string) string { return d.rels[id] }

func (d *docxIn) relsOf(part string) map[string]string {
	out := map[string]string{}
	dir, file := path.Split(part)
	b, ok := d.files[dir+"_rels/"+file+".rels"]
	if !ok {
		return out
	}
	root, err := parseXML(b)
	if err != nil {
		return out
	}
	for _, r := range root.all("Relationship") {
		t := r.a("Target")
		if r.a("TargetMode") != "External" {
			t = path.Clean(path.Join(dir, t))
		}
		out[r.a("Id")] = t
	}
	return out
}

func (d *docxIn) marksOf(rpr *el) []Mark {
	if rpr == nil {
		return nil
	}
	var ms []Mark
	if on(rpr.find("b")) {
		ms = append(ms, Mark{Type: "bold"})
	}
	if on(rpr.find("i")) {
		ms = append(ms, Mark{Type: "italic"})
	}
	if u := rpr.find("u"); u != nil && u.a("val") != "none" {
		ms = append(ms, Mark{Type: "underline"})
	}
	if on(rpr.find("strike")) {
		ms = append(ms, Mark{Type: "strike"})
	}
	if on(rpr.find("smallCaps")) {
		ms = append(ms, Mark{Type: "smallCaps"})
	}
	if sp := rpr.find("spacing"); sp != nil {
		if v, err := strconv.ParseFloat(sp.a("val"), 64); err == nil && v != 0 && v/20 >= -3 && v/20 <= 20 {
			ms = append(ms, Mark{Type: "letterSpacing", Attrs: map[string]any{"pt": v / 20}})
		}
	}
	switch rpr.find("vertAlign").a("val") {
	case "superscript":
		ms = append(ms, Mark{Type: "superscript"})
	case "subscript":
		ms = append(ms, Mark{Type: "subscript"})
	}
	ts := map[string]any{}
	if c := hex(rpr.find("color").a("val")); c != "" && c != "#000000" {
		ts["color"] = c
	}
	if sz := rpr.find("sz"); sz != nil {
		if v, err := strconv.ParseFloat(sz.a("val"), 64); err == nil && v > 0 {
			ts["fontSize"] = fmt.Sprintf("%gpt", v/2)
		}
	}
	if f := rpr.find("rFonts").a("ascii"); f != "" {
		ts["fontFamily"] = f
	}
	if len(ts) > 0 {
		ms = append(ms, Mark{Type: "textStyle", Attrs: ts})
	}
	if h := rpr.find("highlight").a("val"); h != "" && h != "none" {
		c := namedHighlight[h]
		if c == "" {
			c = "#ffff00"
		}
		ms = append(ms, Mark{Type: "highlight", Attrs: map[string]any{"color": c}})
	} else if s := rpr.find("shd"); s != nil && hex(s.a("fill")) != "" && hex(s.a("fill")) != "#ffffff" {
		ms = append(ms, Mark{Type: "highlight", Attrs: map[string]any{"color": hex(s.a("fill"))}})
	}
	return ms
}

// inline reads the runs of a paragraph. brk reports a page break met inside it.
func (d *docxIn) inline(p *el, marks []Mark, out *[]*Node, brk *bool, colBrk *bool) {
	for _, k := range p.kids {
		switch k.name {
		case "r":
			ms := append(append([]Mark{}, marks...), d.marksOf(d.sty.rprFor(k.find("rPr"), d.curStyle, k.find("rPr").find("rStyle").a("val")))...)
			var text strings.Builder
			flush := func() {
				if text.Len() > 0 {
					*out = append(*out, textNode(text.String(), ms))
					text.Reset()
				}
			}
			var handle func(c *el)
			handle = func(c *el) {
				switch c.name {
				case "t":
					for _, t := range c.kids {
						text.WriteString(t.text)
					}
				case "tab":
					text.WriteString("\t")
				case "br":
					switch c.a("type") {
					case "page":
						flush()
						*brk = true
					case "column":
						flush()
						*colBrk = true
					default:
						flush()
						*out = append(*out, &Node{Type: "hardBreak"})
					}
				case "AlternateContent":
					// Word and LibreOffice wrap a picture or a text box in a choice and a fallback; the choice is the one to read
					if ch := c.find("Choice"); ch != nil {
						for _, x := range ch.kids {
							handle(x)
						}
					} else if fb := c.find("Fallback"); fb != nil {
						for _, x := range fb.kids {
							handle(x)
						}
					}
				case "drawing", "pict":
					flush()
					d.drawing(c, out)
				case "footnoteReference":
					flush()
					*out = append(*out, &Node{Type: "footnote", Attrs: map[string]any{"text": d.notes[c.a("id")]}})
				}
			}
			for _, c := range k.kids {
				handle(c)
			}
			flush()
		case "hyperlink":
			ms := marks
			if href := d.rel(k.a("id")); href != "" {
				ms = append(append([]Mark{}, marks...), Mark{Type: "link", Attrs: map[string]any{"href": href}})
			}
			d.inline(k, ms, out, brk, colBrk)
		case "fldSimple", "smartTag", "ins", "sdt", "sdtContent", "moveTo":
			d.inline(k, marks, out, brk, colBrk)
		}
	}
}

type docxPara struct {
	node    *Node
	numID   string
	level   int
	pageBrk bool
	colBrk  bool
	sect    *el
	extra   []*Node
}

func (d *docxIn) para(p *el) docxPara {
	out := docxPara{}
	ppr := p.find("pPr")
	var inl []*Node
	var brk, colBrk bool
	prevExtra, prevStyle := d.extra, d.curStyle
	d.extra, d.curStyle = nil, ppr.find("pStyle").a("val")
	d.inline(p, nil, &inl, &brk, &colBrk)
	out.extra = d.extra
	d.extra, d.curStyle = prevExtra, prevStyle
	out.pageBrk = brk || ppr.find("pageBreakBefore") != nil
	out.colBrk = colBrk
	typ, attrs := "paragraph", map[string]any{}
	if st := d.styles[ppr.find("pStyle").a("val")]; st != "" {
		if m := headingStyle.FindStringSubmatch(st); m != nil {
			typ = "heading"
			l, _ := strconv.Atoi(m[1])
			attrs["level"] = float64(l)
		} else if st == "title" {
			typ = "heading"
			attrs["level"] = float64(1)
		} else if st == "subtitle" {
			typ = "heading"
			attrs["level"] = float64(2)
		}
	}
	if ppr.find("keepNext") != nil {
		attrs["keepNext"] = true
	}
	if ppr.find("keepLines") != nil {
		attrs["keepLines"] = true
	}
	if wc := ppr.find("widowControl"); wc != nil && (wc.a("val") == "0" || wc.a("val") == "false") {
		attrs["singles"] = true
	}
	if bd := ppr.find("pBdr"); bd != nil {
		sides := ""
		var w float64
		col, style := "", "solid"
		for _, e := range []struct{ tag, k string }{{"top", "t"}, {"bottom", "b"}, {"left", "l"}, {"right", "r"}, {"between", "m"}} {
			if x := bd.find(e.tag); x != nil && x.a("val") != "none" && x.a("val") != "nil" {
				sides += e.k
				if v, err := strconv.ParseFloat(x.a("sz"), 64); err == nil && v > 0 {
					w = v / 6
				}
				if c := hex(x.a("color")); c != "" {
					col = c
				}
				switch x.a("val") {
				case "dashed", "dashSmallGap", "dashDotStroked":
					style = "dashed"
				case "dotted":
					style = "dotted"
				}
			}
		}
		if sides != "" {
			if w < 0.5 {
				w = 1
			}
			if w > 6 {
				w = 6
			}
			if col == "" {
				col = "#000000"
			}
			attrs["pb"] = map[string]any{"s": sides, "w": w, "k": style, "c": col}
		}
	}
	if c := hex(ppr.find("shd").a("fill")); c != "" {
		attrs["pshade"] = c
	}
	switch ppr.find("jc").a("val") {
	case "center":
		attrs["textAlign"] = "center"
	case "right", "end":
		attrs["textAlign"] = "right"
	case "both", "distribute":
		attrs["textAlign"] = "justify"
	}
	// a paragraph whose style puts it in a list (Word's List Bullet and List Number) is a list paragraph with no numbering of its own
	styleNumID, styleLvl := "", 0
	if ppr.find("numPr") == nil {
		styleNumID, styleLvl = d.styleList(ppr.find("pStyle").a("val"))
	}
	listPara := ppr.find("numPr").find("numId").a("val") != "" && ppr.find("numPr").find("numId").a("val") != "0" || styleNumID != "" && styleNumID != "0"
	d.sty.paraLayout(ppr, ppr.find("pStyle").a("val"), listPara, attrs)
	n := &Node{Type: typ, Content: inl}
	if len(attrs) > 0 {
		n.Attrs = attrs
	}
	out.node = n
	if np := ppr.find("numPr"); np != nil {
		out.numID = np.find("numId").a("val")
		out.level, _ = strconv.Atoi(np.find("ilvl").a("val"))
		if out.numID == "0" {
			out.numID = ""
		}
	}
	if out.numID == "" && styleNumID != "" && styleNumID != "0" {
		out.numID, out.level = styleNumID, styleLvl
	}
	out.sect = ppr.find("sectPr")
	return out
}

// styleList is the list a paragraph style puts its paragraphs in, looking through the styles it is based on.
func (d *docxIn) styleList(id string) (string, int) {
	for i := 0; id != "" && i < 12; i++ {
		e, ok := d.styleNum[id]
		if !ok {
			return "", 0
		}
		if e[0] != "" {
			lv, _ := strconv.Atoi(e[1])
			return e[0], lv
		}
		id = e[2]
	}
	return "", 0
}

func (d *docxIn) isBullet(numID string, lvl int) bool {
	f := d.numFmt[numID][lvl]
	return f == "bullet" || f == "none" || f == ""
}

// list nests a run of list paragraphs by their level.
type listBuild struct {
	root  *Node
	stack []*Node // list node at each depth
}

func (d *docxIn) addListItem(lb *listBuild, p docxPara) *listBuild {
	kind := "orderedList"
	if d.isBullet(p.numID, p.level) {
		kind = "bulletList"
	}
	item := &Node{Type: "listItem", Content: []*Node{p.node}}
	if lb == nil {
		l := &Node{Type: kind}
		lb = &listBuild{root: l, stack: []*Node{l}}
	}
	for len(lb.stack) > p.level+1 {
		lb.stack = lb.stack[:len(lb.stack)-1]
	}
	for len(lb.stack) < p.level+1 {
		parent := lb.stack[len(lb.stack)-1]
		if len(parent.Content) == 0 {
			parent.Content = append(parent.Content, &Node{Type: "listItem", Content: []*Node{{Type: "paragraph"}}})
		}
		last := parent.Content[len(parent.Content)-1]
		l := &Node{Type: kind}
		last.Content = append(last.Content, l)
		lb.stack = append(lb.stack, l)
	}
	cur := lb.stack[len(lb.stack)-1]
	cur.Content = append(cur.Content, item)
	return lb
}

func (d *docxIn) blocks(parent *el) []*Node {
	var out []*Node
	var lb *listBuild
	var lbID string
	lbLo, lbHi := 0, 0
	ei := -1 // the place of the element being read among the element children of the parent, which is where the block is in the file
	at := func(n *Node) *Node {
		n.src = nodeSrc{lo: ei, hi: ei, ok: true}
		return n
	}
	flushList := func() {
		if lb != nil {
			lb.root.src = nodeSrc{lo: lbLo, hi: lbHi, ok: true}
			out = append(out, lb.root)
			lb = nil
		}
	}
	for _, k := range parent.kids {
		if k.name == "#text" {
			continue
		}
		ei++
		switch k.name {
		case "p":
			p := d.para(k)
			if p.pageBrk && !(p.numID != "") {
				flushList()
				out = append(out, at(&Node{Type: "pageBreak"}))
			}
			if p.numID != "" && p.node.Type == "paragraph" {
				if lb != nil && lbID != p.numID && p.level == 0 {
					flushList()
				}
				if lb == nil {
					lbLo = ei
				}
				lbHi = ei
				lb = d.addListItem(lb, p)
				lbID = p.numID
			} else {
				flushList()
				empty := len(p.node.Content) == 0
				if !(empty && (p.pageBrk || p.colBrk) && p.sect == nil) {
					out = append(out, at(p.node))
				}
				for _, x := range p.extra {
					out = append(out, at(x))
				}
			}
			if p.colBrk {
				flushList()
				out = append(out, at(&Node{Type: "columnBreak"}))
			}
			if p.sect != nil {
				flushList()
				d.sectionEnd(p.sect, &out)
			}
		case "tbl":
			flushList()
			if t := d.table(k); t != nil {
				out = append(out, at(t))
			}
		case "sdt":
			flushList()
			if c := k.find("sdtContent"); c != nil {
				for _, x := range d.blocks(c) {
					out = append(out, at(x))
				}
			}
		}
	}
	flushList()
	return out
}

// sectionEnd closes a section: a section set in columns becomes a columns node around its blocks.
func (d *docxIn) sectionEnd(sect *el, out *[]*Node) {
	cols := 1
	gap := 0.5
	if c := sect.find("cols"); c != nil {
		if v, err := strconv.Atoi(c.a("num")); err == nil && v > 1 && v < 4 {
			cols = v
		}
		if v, err := strconv.ParseFloat(c.a("space"), 64); err == nil && v > 0 {
			gap = v / twip
		}
	}
	// sections here are numbered from the start of the output of this call
	if cols > 1 {
		*out = groupColumns(*out, d.secStartOf(out), cols, gap)
	}
	d.markSection(out)
}

func (d *docxIn) secStartOf(out *[]*Node) int {
	if d.secStart > len(*out) {
		return 0
	}
	return d.secStart
}

func (d *docxIn) markSection(out *[]*Node) { d.secStart = len(*out) }

func (d *docxIn) table(t *el) *Node {
	tbl := &Node{Type: "table"}
	if j := t.find("tblPr").find("jc").a("val"); j == "center" || j == "right" {
		tbl.Attrs = map[string]any{"talign": j}
	}
	if w := t.find("tblPr").find("tblW"); w != nil && w.a("type") == "pct" {
		if v, err := strconv.ParseFloat(w.a("w"), 64); err == nil && v/50 >= 10 && v/50 < 100 {
			if tbl.Attrs == nil {
				tbl.Attrs = map[string]any{}
			}
			tbl.Attrs["twidth"] = v / 50
		}
	}
	// the column widths Word set, in pixels the way the editor keeps them
	var grid []float64
	for _, gc := range t.find("tblGrid").all("gridCol") {
		w, _ := atof(gc.a("w"))
		grid = append(grid, math.Round(w/15))
	}
	for _, tr := range t.all("tr") {
		row := &Node{Type: "tableRow"}
		col := 0
		for _, tc := range tr.all("tc") {
			cell := &Node{Type: "tableCell"}
			span := 1
			if gs, err := strconv.Atoi(tc.find("tcPr").find("gridSpan").a("val")); err == nil && gs > 1 {
				cell.Attrs = map[string]any{"colspan": float64(gs)}
				span = gs
			}
			if len(grid) >= col+span {
				ws := make([]any, span)
				sum := 0.0
				for i := range ws {
					ws[i] = grid[col+i]
					sum += grid[col+i]
				}
				if sum > 0 {
					if cell.Attrs == nil {
						cell.Attrs = map[string]any{}
					}
					cell.Attrs["colwidth"] = ws
				}
			}
			col += span
			if c := hex(tc.find("tcPr").find("shd").a("fill")); c != "" && c != "#ffffff" {
				if cell.Attrs == nil {
					cell.Attrs = map[string]any{}
				}
				cell.Attrs["shade"] = c
			}
			setCell := func(k string, v any) {
				if cell.Attrs == nil {
					cell.Attrs = map[string]any{}
				}
				cell.Attrs[k] = v
			}
			switch tc.find("tcPr").find("vAlign").a("val") {
			case "center":
				setCell("valign", "middle")
			case "bottom":
				setCell("valign", "bottom")
			}
			if l, err := strconv.ParseFloat(tc.find("tcPr").find("tcMar").find("left").a("w"), 64); err == nil && l >= 0 && l/15 <= 40 {
				setCell("pad", l/15)
			}
			sub := &docxIn{b: d.b, files: d.files, rels: d.rels, styles: d.styles, numFmt: d.numFmt, notes: d.notes, sty: d.sty, styleNum: d.styleNum, contentIn: d.contentIn}
			blocks := sub.blocks(tc)
			for _, bl := range blocks {
				switch bl.Type {
				case "paragraph", "heading":
					pa := map[string]any{}
					for k, v := range bl.Attrs {
						if k != "level" {
							pa[k] = v
						}
					}
					if len(pa) == 0 {
						pa = nil
					}
					cell.Content = append(cell.Content, &Node{Type: "paragraph", Attrs: pa, Content: bl.Content})
				case "bulletList", "orderedList", "table", "image":
					// a list or a table in a cell stays where Word put it
					cell.Content = append(cell.Content, bl)
				}
			}
			if len(cell.Content) == 0 {
				cell.Content = []*Node{{Type: "paragraph"}}
			}
			row.Content = append(row.Content, cell)
		}
		if len(row.Content) > 0 {
			tbl.Content = append(tbl.Content, row)
		}
	}
	if len(tbl.Content) == 0 {
		return nil
	}
	return tbl
}

func (d *docxIn) barText(part string) string {
	b, ok := d.files[part]
	if !ok {
		return ""
	}
	root, err := parseXML(b)
	if err != nil {
		return ""
	}
	var s strings.Builder
	var walk func(e *el)
	// the number Word stored as the answer of a page field is not text: {page} stands for the field, so its stored answer is skipped
	field, skip := false, false
	walk = func(e *el) {
		switch e.name {
		case "fldChar":
			switch e.a("fldCharType") {
			case "begin":
				field, skip = false, false
			case "separate":
				skip = field
			case "end":
				field, skip = false, false
			}
			return
		case "t":
			if skip {
				return
			}
			for _, k := range e.kids {
				s.WriteString(k.text)
			}
			return
		case "instrText":
			var in strings.Builder
			for _, k := range e.kids {
				in.WriteString(k.text)
			}
			if strings.Contains(in.String(), "NUMPAGES") {
				s.WriteString("{pages}")
				field = true
			} else if strings.Contains(in.String(), "PAGE") {
				s.WriteString("{page}")
				field = true
			}
			return
		case "fldSimple":
			if strings.Contains(e.a("instr"), "NUMPAGES") {
				s.WriteString("{pages}")
			} else if strings.Contains(e.a("instr"), "PAGE") {
				s.WriteString("{page}")
			}
			return
		case "tab":
			s.WriteString(" ")
		case "p":
			if s.Len() > 0 {
				s.WriteString(" ")
			}
		}
		for _, k := range e.kids {
			walk(k)
		}
	}
	walk(root)
	return strings.TrimSpace(s.String())
}

// FromDOCX reads a Word file.
func FromDOCX(data []byte) (*Result, error) {
	files, err := unzip(data)
	if err != nil {
		return nil, err
	}
	main, ok := files["word/document.xml"]
	if !ok {
		return nil, fmt.Errorf("docexport: no word/document.xml: not a Word file")
	}
	root, err := parseXML(main)
	if err != nil {
		return nil, fmt.Errorf("docexport: word/document.xml: %w", err)
	}
	d := &docxIn{b: &builder{}, files: files, styles: map[string]string{}, numFmt: map[string]map[int]string{}, notes: map[string]string{}, styleNum: map[string][3]string{}}
	d.rels = d.relsOf("word/document.xml")
	d.contentIn = contentWidthOf(root.find("body").find("sectPr"))
	if sx, err := parseXML(files["word/styles.xml"]); err == nil {
		d.sty = readStyles(sx)
		for _, s := range sx.all("style") {
			if n := s.find("name"); n != nil {
				d.styles[s.a("styleId")] = strings.ToLower(n.a("val"))
			}
			np := s.find("pPr").find("numPr")
			d.styleNum[s.a("styleId")] = [3]string{np.find("numId").a("val"), np.find("ilvl").a("val"), s.find("basedOn").a("val")}
		}
	}
	if nx, err := parseXML(files["word/numbering.xml"]); err == nil {
		abs := map[string]map[int]string{}
		for _, a := range nx.all("abstractNum") {
			m := map[int]string{}
			for _, l := range a.all("lvl") {
				lv, _ := strconv.Atoi(l.a("ilvl"))
				m[lv] = l.find("numFmt").a("val")
			}
			abs[a.a("abstractNumId")] = m
		}
		for _, n := range nx.all("num") {
			d.numFmt[n.a("numId")] = abs[n.find("abstractNumId").a("val")]
		}
	}
	if fx, err := parseXML(files["word/footnotes.xml"]); err == nil {
		for _, f := range fx.all("footnote") {
			if f.a("type") != "" {
				continue
			}
			var s strings.Builder
			var walk func(e *el)
			walk = func(e *el) {
				if e.name == "t" {
					for _, k := range e.kids {
						s.WriteString(k.text)
					}
				}
				for _, k := range e.kids {
					walk(k)
				}
			}
			walk(f)
			d.notes[f.a("id")] = strings.TrimSpace(s.String())
		}
	}
	if sx, err := parseXML(files["word/settings.xml"]); err == nil && sx.find("evenAndOddHeaders") != nil {
		d.evenOdd = true
	}
	body := root.find("body")
	if body == nil {
		return nil, fmt.Errorf("docexport: the Word file has no body")
	}
	blocks := d.blocks(body)
	doc := &Node{Type: "doc", Content: blocks}
	// the last section's setup is the document's
	if sect := body.find("sectPr"); sect != nil {
		var out []*Node = doc.Content
		d.sectionEnd(sect, &out)
		doc.Content = out
		d.pageFrom(sect, doc, root)
	}
	finish(doc)
	return &Result{Doc: doc, Images: d.b.images}, nil
}

func (d *docxIn) pageFrom(sect *el, doc *Node, root *el) {
	w, h := 8.5, 11.0
	mt, mb, ml, mr := 1.0, 1.0, 1.0, 1.0
	hdrM, ftrM := 0.5, 0.5
	if sz := sect.find("pgSz"); sz != nil {
		if v, err := strconv.ParseFloat(sz.a("w"), 64); err == nil && v > 0 {
			w = v / twip
		}
		if v, err := strconv.ParseFloat(sz.a("h"), 64); err == nil && v > 0 {
			h = v / twip
		}
	}
	if m := sect.find("pgMar"); m != nil {
		f := func(k string, def float64) float64 {
			if v, err := strconv.ParseFloat(m.a(k), 64); err == nil && v >= 0 {
				return v / twip
			}
			return def
		}
		mt, mb, ml, mr = f("top", 1), f("bottom", 1), f("left", 1), f("right", 1)
		hdrM, ftrM = f("header", 0.5), f("footer", 0.5)
	}
	color := ""
	if bg := root.find("background"); bg != nil {
		color = hex(bg.a("color"))
	}
	page := pageAttrs(w, h, mt, mb, ml, mr, color)
	if pn := sect.find("pgNumType"); pn != nil {
		if v, err := strconv.Atoi(pn.a("start")); err == nil && v >= 0 {
			page["start"] = float64(v)
		}
	}
	bars := map[string]map[string]any{"header": {}, "footer": {}}
	for _, kind := range []string{"header", "footer"} {
		for _, ref := range sect.all(kind + "Reference") {
			text := d.barText(d.rel(ref.a("id")))
			switch ref.a("type") {
			case "default":
				bars[kind]["text"] = text
			case "first":
				bars[kind]["first"] = text
			case "even":
				bars[kind]["even"] = text
			}
		}
		if sect.find("titlePg") != nil {
			bars[kind]["diffFirst"] = true
		}
		if d.evenOdd {
			bars[kind]["oddEven"] = true
		}
		if kind == "header" {
			bars[kind]["margin"] = hdrM
		} else {
			bars[kind]["margin"] = ftrM
		}
		if len(bars[kind]) > 0 {
			page[kind] = bars[kind]
		}
	}
	if doc.Attrs == nil {
		doc.Attrs = map[string]any{}
	}
	doc.Attrs["page"] = page
}

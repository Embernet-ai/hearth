package docexport

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type odtIn struct {
	b         *builder
	files     zipFiles
	tstyle    map[string][]Mark            // text style name to marks
	pstyle    map[string]map[string]string // paragraph style name to its properties
	lstyle    map[string]bool              // list style name is numbered
	notes     int
	secs      map[string]int // section style to column count
	secGap    map[string]float64
	pending   []*Node
	fonts     map[string]string  // font face name to its family
	pparent   map[string]string  // paragraph style to the style it is based on
	pdisp     map[string]string  // paragraph style to the name a person sees ("Heading 1")
	colw      map[string]float64 // table column style to its width in inches
	relw      map[string]float64 // table column style to its share of the table
	tabw      map[string]float64 // table style to its width in inches
	contentIn float64            // inches between the margins, for a picture's share of the line
}

func inches(v string) float64 {
	v = strings.TrimSpace(v)
	for _, u := range []struct {
		suf string
		mul float64
	}{{"in", 1}, {"cm", 1 / 2.54}, {"mm", 1 / 25.4}, {"pt", 1.0 / 72}, {"px", 1.0 / 96}} {
		if strings.HasSuffix(v, u.suf) {
			f, err := strconv.ParseFloat(strings.TrimSuffix(v, u.suf), 64)
			if err == nil {
				return f * u.mul
			}
		}
	}
	return 0
}

func (o *odtIn) readStyles(root *el) {
	for _, group := range root.kids {
		if group.name == "font-face-decls" {
			for _, f := range group.all("font-face") {
				if fam := strings.Trim(f.a("font-family"), `'" `); fam != "" {
					o.fonts[f.a("name")] = fam
				}
			}
		}
		if group.name != "styles" && group.name != "automatic-styles" {
			continue
		}
		for _, s := range group.kids {
			switch s.name {
			case "style":
				name := s.a("name")
				switch s.a("family") {
				case "table-column":
					cp := s.find("table-column-properties")
					if w := inches(cp.a("column-width")); w > 0 {
						o.colw[name] = w
					} else if r := strings.TrimSuffix(cp.a("rel-column-width"), "*"); r != "" {
						// a width as a share of the table, in the unit the file chose
						if v, err := strconv.ParseFloat(r, 64); err == nil && v > 0 {
							o.relw[name] = v
						}
					}
				case "table":
					if w := inches(s.find("table-properties").a("width")); w > 0 {
						o.tabw[name] = w
					}
				case "text":
					tp := s.find("text-properties")
					if tp != nil && tp.a("font-family") == "" && o.fonts[tp.a("font-name")] != "" {
						tp.attr["font-family"] = o.fonts[tp.a("font-name")]
					}
					o.tstyle[name] = odtMarks(tp)
				case "paragraph":
					props := map[string]string{}
					for _, k := range []string{"paragraph-properties", "text-properties"} {
						if pp := s.find(k); pp != nil {
							for a, v := range pp.attr {
								props[a] = v
							}
						}
					}
					if f := props["font-name"]; f != "" && props["font-family"] == "" && o.fonts[f] != "" {
						props["font-family"] = o.fonts[f]
					}
					o.pparent[name] = s.a("parent-style-name")
					o.pdisp[name] = s.a("display-name")
					if s.a("default-outline-level") != "" {
						props["outline"] = s.a("default-outline-level")
					}
					o.pstyle[name] = props
				case "section":
					if c := s.find("section-properties").find("columns"); c != nil {
						n, _ := strconv.Atoi(c.a("column-count"))
						o.secs[name] = n
						o.secGap[name] = inches(c.a("column-gap"))
					}
				}
			case "list-style":
				if l := s.kids; len(l) > 0 {
					o.lstyle[s.a("name")] = l[0].name == "list-level-style-number"
				}
			}
		}
	}
}

func odtMarks(tp *el) []Mark {
	if tp == nil {
		return nil
	}
	var ms []Mark
	if w := tp.a("font-weight"); w == "bold" || w == "700" {
		ms = append(ms, Mark{Type: "bold"})
	}
	if tp.a("font-style") == "italic" {
		ms = append(ms, Mark{Type: "italic"})
	}
	if tp.a("font-variant") == "small-caps" {
		ms = append(ms, Mark{Type: "smallCaps"})
	}
	if u := tp.a("text-underline-style"); u != "" && u != "none" {
		ms = append(ms, Mark{Type: "underline"})
	}
	if l := tp.a("text-line-through-style"); l != "" && l != "none" {
		ms = append(ms, Mark{Type: "strike"})
	}
	if p := tp.a("text-position"); strings.HasPrefix(p, "super") {
		ms = append(ms, Mark{Type: "superscript"})
	} else if strings.HasPrefix(p, "sub") {
		ms = append(ms, Mark{Type: "subscript"})
	}
	ts := map[string]any{}
	if c := tp.a("color"); len(c) == 7 && c != "#000000" {
		ts["color"] = strings.ToLower(c)
	}
	if fs := tp.a("font-size"); strings.HasSuffix(fs, "pt") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(fs, "pt"), 64); err == nil && v > 0 {
			ts["fontSize"] = fmt.Sprintf("%gpt", v)
		}
	}
	if f := strings.Trim(tp.a("font-family"), `'" `); f != "" {
		ts["fontFamily"] = f
	}
	if len(ts) > 0 {
		ms = append(ms, Mark{Type: "textStyle", Attrs: ts})
	}
	if bg := tp.a("background-color"); len(bg) == 7 {
		ms = append(ms, Mark{Type: "highlight", Attrs: map[string]any{"color": strings.ToLower(bg)}})
	}
	return ms
}

func (o *odtIn) inline(p *el, marks []Mark, out *[]*Node) {
	for _, k := range p.kids {
		switch k.name {
		case "#text":
			if k.text != "" {
				*out = append(*out, textNode(k.text, marks))
			}
		case "span":
			o.inline(k, append(append([]Mark{}, marks...), o.tstyle[k.a("style-name")]...), out)
		case "a":
			ms := marks
			if h := k.a("href"); h != "" {
				ms = append(append([]Mark{}, marks...), Mark{Type: "link", Attrs: map[string]any{"href": h}})
			}
			o.inline(k, ms, out)
		case "line-break":
			*out = append(*out, &Node{Type: "hardBreak"})
		case "tab":
			*out = append(*out, textNode("\t", marks))
		case "s":
			n := 1
			if c, err := strconv.Atoi(k.a("c")); err == nil && c > 0 {
				n = c
			}
			*out = append(*out, textNode(strings.Repeat(" ", n), marks))
		case "frame":
			if img := k.find("image"); img != nil {
				href := img.a("href")
				if data, ok := o.files[href]; ok {
					if n := o.b.picture(href[strings.LastIndex(href, "/")+1:], "", data); n != nil {
						if d := k.find("desc"); d != nil && len(d.kids) > 0 {
							n.Attrs["alt"] = d.kids[0].text
						}
						if w := inches(k.a("width")); w > 0 && o.contentIn > 0 {
							if pct := math.Round(w/o.contentIn*1000) / 10; pct >= 1 {
								n.Attrs["width"] = strconv.FormatFloat(math.Min(pct, 100), 'f', -1, 64) + "%"
							}
						}
						*out = append(*out, n)
					}
				}
			}
		case "note":
			var s strings.Builder
			var walk func(e *el)
			walk = func(e *el) {
				if e.name == "#text" {
					s.WriteString(e.text)
				}
				for _, c := range e.kids {
					walk(c)
				}
			}
			walk(k.find("note-body"))
			*out = append(*out, &Node{Type: "footnote", Attrs: map[string]any{"text": strings.TrimSpace(s.String())}})
		}
	}
}

func (o *odtIn) para(p *el) *Node {
	var inl []*Node
	props := o.pprops(p.a("style-name"))
	base := odtMarks(&el{name: "text-properties", attr: textProps(props)})
	o.inline(p, base, &inl)
	n := &Node{Type: "paragraph", Content: inl}
	attrs := map[string]any{}
	if lv := o.headingLevel(p.a("style-name")); lv > 0 && p.name != "h" {
		n.Type = "heading"
		attrs["level"] = float64(lv)
	} else if p.name == "h" {
		n.Type = "heading"
		lv, _ := strconv.Atoi(p.a("outline-level"))
		if lv < 1 || lv > 6 {
			lv = 1
		}
		attrs["level"] = float64(lv)
	} else if props["outline"] != "" {
		n.Type = "heading"
		lv, _ := strconv.Atoi(props["outline"])
		if lv < 1 || lv > 6 {
			lv = 1
		}
		attrs["level"] = float64(lv)
	}
	switch props["text-align"] {
	case "center":
		attrs["textAlign"] = "center"
	case "end", "right":
		attrs["textAlign"] = "right"
	case "justify":
		attrs["textAlign"] = "justify"
	}
	o.paraLayout(props, attrs)
	if len(attrs) > 0 {
		n.Attrs = attrs
	}
	return n
}

func (o *odtIn) blocks(parent *el) []*Node {
	var out []*Node
	for _, k := range parent.kids {
		switch k.name {
		case "p", "h":
			props := o.pstyle[k.a("style-name")]
			if props["break-before"] == "page" {
				out = append(out, &Node{Type: "pageBreak"})
			}
			if props["break-before"] == "column" || props["break-after"] == "column" {
				if len(k.kids) == 0 {
					out = append(out, &Node{Type: "columnBreak"})
					continue
				}
			}
			if props["break-after"] == "page" && len(k.kids) == 0 {
				out = append(out, &Node{Type: "pageBreak"})
				continue
			}
			out = append(out, o.para(k))
			if props["break-after"] == "page" {
				out = append(out, &Node{Type: "pageBreak"})
			}
		case "list":
			out = append(out, o.list(k, o.lstyle[k.a("style-name")]))
		case "table":
			if t := o.table(k); t != nil {
				out = append(out, t)
			}
		case "section":
			inner := o.blocks(k)
			if n := o.secs[k.a("style-name")]; n > 1 && n < 4 {
				out = append(out, &Node{Type: "columns", Attrs: map[string]any{"count": float64(n), "gap": round2(o.secGap[k.a("style-name")]), "line": false}, Content: inner})
			} else {
				out = append(out, inner...)
			}
		case "table-of-content":
			// a contents list is built from the headings again, so the one in the file is not kept
		}
	}
	return out
}

func (o *odtIn) list(l *el, numbered bool) *Node {
	n := &Node{Type: "bulletList"}
	if numbered {
		n.Type = "orderedList"
	}
	for _, it := range l.all("list-item") {
		li := &Node{Type: "listItem"}
		for _, c := range it.kids {
			switch c.name {
			case "p", "h":
				li.Content = append(li.Content, o.para(c))
			case "list":
				li.Content = append(li.Content, o.list(c, o.lstyle[c.a("style-name")]))
			}
		}
		if len(li.Content) == 0 || li.Content[0].Type == "bulletList" || li.Content[0].Type == "orderedList" {
			li.Content = append([]*Node{{Type: "paragraph"}}, li.Content...)
		}
		n.Content = append(n.Content, li)
	}
	return n
}

func (o *odtIn) table(t *el) *Node {
	tbl := &Node{Type: "table"}
	var rows []*el
	for _, k := range t.kids {
		switch k.name {
		case "table-row":
			rows = append(rows, k)
		case "table-header-rows", "table-rows":
			rows = append(rows, k.all("table-row")...)
		}
	}
	// the width of each column, in inches
	var cols, rel []float64
	for _, k := range t.kids {
		if k.name == "table-column" {
			n := 1
			if r, err := strconv.Atoi(k.a("number-columns-repeated")); err == nil && r > 1 && r < 64 {
				n = r
			}
			for i := 0; i < n; i++ {
				cols = append(cols, o.colw[k.a("style-name")])
				rel = append(rel, o.relw[k.a("style-name")])
			}
		}
	}
	for _, w := range cols {
		if w <= 0 {
			cols = nil
		}
	}
	if cols == nil && len(rel) > 0 {
		sum, ok := 0.0, true
		for _, r := range rel {
			sum += r
			ok = ok && r > 0
		}
		if ok {
			total := o.tabw[t.a("style-name")]
			if total <= 0 {
				total = o.contentIn
			}
			for _, r := range rel {
				cols = append(cols, r/sum*total)
			}
		}
	}
	for ri, tr := range rows {
		row := &Node{Type: "tableRow"}
		col := 0
		for _, tc := range tr.all("table-cell") {
			typ := "tableCell"
			if ri == 0 && strings.Contains(strings.ToLower(tc.a("style-name")), "head") {
				typ = "tableHeader"
			}
			cell := &Node{Type: typ}
			span := 1
			if cs, err := strconv.Atoi(tc.a("number-columns-spanned")); err == nil && cs > 1 {
				cell.Attrs = map[string]any{"colspan": float64(cs)}
				span = cs
			}
			if len(cols) >= col+span {
				ws := make([]any, span)
				for i := range ws {
					ws[i] = math.Round(cols[col+i] * 96)
				}
				if cell.Attrs == nil {
					cell.Attrs = map[string]any{}
				}
				cell.Attrs["colwidth"] = ws
			}
			col += span
			for _, b := range o.blocks(tc) {
				if b.Type == "paragraph" || b.Type == "heading" {
					cell.Content = append(cell.Content, &Node{Type: "paragraph", Content: b.Content})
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

// FromODT reads an OpenDocument text file.
func FromODT(data []byte) (*Result, error) {
	files, err := unzip(data)
	if err != nil {
		return nil, err
	}
	c, ok := files["content.xml"]
	if !ok {
		return nil, fmt.Errorf("docexport: no content.xml: not an OpenDocument file")
	}
	content, err := parseXML(c)
	if err != nil {
		return nil, fmt.Errorf("docexport: content.xml: %w", err)
	}
	o := &odtIn{b: &builder{}, files: files, tstyle: map[string][]Mark{}, pstyle: map[string]map[string]string{}, lstyle: map[string]bool{}, fonts: map[string]string{}, pparent: map[string]string{}, pdisp: map[string]string{}, colw: map[string]float64{}, relw: map[string]float64{}, tabw: map[string]float64{}, secs: map[string]int{}, secGap: map[string]float64{}}
	var styles *el
	if sb, ok := files["styles.xml"]; ok {
		styles, _ = parseXML(sb)
		if styles != nil {
			o.readStyles(styles)
		}
	}
	o.readStyles(content)
	o.contentIn = 6.5
	if styles != nil {
		for _, g := range styles.kids {
			if g.name == "automatic-styles" {
				for _, l := range g.all("page-layout") {
					pp := l.find("page-layout-properties")
					if w := inches(pp.a("page-width")) - inches(pp.a("margin-left")) - inches(pp.a("margin-right")); w > 1 {
						o.contentIn = w
					}
				}
			}
		}
	}
	body := content.find("body").find("text")
	if body == nil {
		return nil, fmt.Errorf("docexport: the file has no text")
	}
	doc := &Node{Type: "doc", Content: o.blocks(body)}
	if styles != nil {
		o.page(styles, doc)
	}
	finish(doc)
	res := &Result{Doc: doc, Images: o.b.images}
	if meta, ok := files["meta.xml"]; ok {
		if m, err := parseXML(meta); err == nil {
			if t := m.deep("title"); t != nil && len(t.kids) > 0 {
				res.Title = strings.TrimSpace(t.kids[0].text)
			}
		}
	}
	return res, nil
}

func (o *odtIn) page(styles *el, doc *Node) {
	var layout *el
	for _, g := range styles.kids {
		if g.name == "automatic-styles" {
			for _, s := range g.all("page-layout") {
				layout = s
			}
		}
	}
	if layout == nil {
		return
	}
	pp := layout.find("page-layout-properties")
	if pp == nil {
		return
	}
	w, h := inches(pp.a("page-width")), inches(pp.a("page-height"))
	if w == 0 || h == 0 {
		return
	}
	page := pageAttrs(w, h, inches(pp.a("margin-top")), inches(pp.a("margin-bottom")), inches(pp.a("margin-left")), inches(pp.a("margin-right")), strings.ToLower(pp.a("background-color")))
	if c, ok := page["color"].(string); ok && len(c) != 7 {
		delete(page, "color")
	}
	if v, err := strconv.Atoi(pp.a("first-page-number")); err == nil && v >= 0 {
		page["start"] = float64(v)
	}
	if ms := styles.find("master-styles"); ms != nil {
		if mp := ms.find("master-page"); mp != nil {
			text := func(e *el) string {
				if e == nil {
					return ""
				}
				var s strings.Builder
				var walk func(x *el)
				walk = func(x *el) {
					switch x.name {
					case "#text":
						s.WriteString(x.text)
					case "page-number":
						s.WriteString("{page}")
						return
					case "page-count":
						s.WriteString("{pages}")
						return
					}
					for _, c := range x.kids {
						walk(c)
					}
				}
				walk(e)
				return strings.TrimSpace(s.String())
			}
			for _, kind := range []string{"header", "footer"} {
				b := map[string]any{}
				if t := text(mp.find(kind)); t != "" {
					b["text"] = t
				}
				if f := mp.find(kind + "-first"); f != nil {
					b["diffFirst"] = true
					b["first"] = text(f)
				}
				if f := mp.find(kind + "-left"); f != nil {
					b["oddEven"] = true
					b["even"] = text(f)
				}
				if len(b) > 0 {
					page[kind] = b
				}
			}
		}
	}
	if doc.Attrs == nil {
		doc.Attrs = map[string]any{}
	}
	doc.Attrs["page"] = page
}

// pprops is a paragraph style's properties with those of the styles it is based on filled in underneath.
func (o *odtIn) pprops(name string) map[string]string {
	out := map[string]string{}
	var chain []string
	for n, i := name, 0; n != "" && i < 12; i++ {
		chain = append(chain, n)
		n = o.pparent[n]
	}
	for i := len(chain) - 1; i >= 0; i-- {
		for k, v := range o.pstyle[chain[i]] {
			out[k] = v
		}
	}
	return out
}

var odtHeading = regexp.MustCompile(`^(?i:heading)[ _](?:20_)?([1-6])$`)

// headingLevel is the level of a paragraph whose style, or a style it is based on, is Heading 1 to 6.
func (o *odtIn) headingLevel(name string) int {
	for n, i := name, 0; n != "" && i < 12; i++ {
		for _, cand := range []string{n, o.pdisp[n]} {
			if m := odtHeading.FindStringSubmatch(cand); m != nil {
				lv, _ := strconv.Atoi(m[1])
				return lv
			}
		}
		n = o.pparent[n]
	}
	return 0
}

// textProps is the character properties out of a paragraph style's merged properties: a paragraph's own background is not a highlight.
func textProps(props map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range props {
		if k != "background-color" {
			out[k] = v
		}
	}
	return out
}

// paraLayout reads indents, line spacing, the space around a paragraph and a side border into the attributes the editor keeps.
func (o *odtIn) paraLayout(props map[string]string, attrs map[string]any) {
	r2 := func(f float64) float64 { return math.Round(f*100) / 100 }
	left := inches(firstOf(props, "margin-left", "margin"))
	if left > 0 {
		attrs["indent"] = r2(left)
	}
	if r := inches(props["margin-right"]); r > 0 {
		attrs["rightIndent"] = r2(r)
	}
	if ti := inches(props["text-indent"]); ti != 0 && left+ti >= 0 {
		attrs["firstLine"] = r2(left + ti)
	}
	if lh := props["line-height"]; strings.HasSuffix(lh, "%") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(lh, "%"), 64); err == nil && v >= 50 && v <= 600 && v != 100 {
			attrs["lineHeight"] = r2(v / 100)
		}
	}
	if v := inches(props["margin-top"]) * 72; v > 0 {
		attrs["spaceBefore"] = r2(v)
	}
	if v := inches(props["margin-bottom"]) * 72; v > 0 {
		attrs["spaceAfter"] = r2(v)
	}
	sides, w, col := "", 0.0, ""
	for _, e := range []struct{ prop, k string }{{"border-top", "t"}, {"border-bottom", "b"}, {"border-left", "l"}, {"border-right", "r"}, {"border", "tblr"}} {
		f := strings.Fields(props[e.prop])
		if len(f) == 0 || f[0] == "none" {
			continue
		}
		sides += e.k
		for _, x := range f {
			if strings.HasSuffix(x, "pt") {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(x, "pt"), 64); err == nil {
					w = v
				}
			} else if len(x) == 7 && x[0] == '#' {
				col = strings.ToLower(x)
			}
		}
	}
	if sides != "" {
		if w < 0.5 {
			w = 1
		}
		if col == "" {
			col = "#000000"
		}
		attrs["pb"] = map[string]any{"s": sides, "w": math.Min(w, 6), "k": "solid", "c": col}
	}
}

func firstOf(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

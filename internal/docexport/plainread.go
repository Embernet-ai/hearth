package docexport

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// FromText reads plain text: every line is a paragraph, and runs of blank lines are one gap.
func FromText(data []byte) *Result {
	s := strings.ToValidUTF8(string(data), "\uFFFD")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	doc := &Node{Type: "doc"}
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		doc.Content = append(doc.Content, &Node{Type: "paragraph", Content: []*Node{textNode(strings.ReplaceAll(l, "\f", ""), nil)}})
	}
	return &Result{Doc: finish(doc)}
}

// ---- RTF ----

type rtfState struct {
	bold, italic, underline, strike, sup, sub bool
	size                                      float64
	color                                     int
	skip                                      bool
	align                                     string
	hl                                        int
	font                                      int
}

type rtfIn struct {
	colors []string
	fonts  map[int]string
	doc    *Node
	para   []*Node
	align  string
	row    *Node
	cell   []*Node
	inRow  bool
	tbl    *Node
	cur    strings.Builder
}

func (r *rtfIn) marks(st rtfState) []Mark {
	var ms []Mark
	if st.bold {
		ms = append(ms, Mark{Type: "bold"})
	}
	if st.italic {
		ms = append(ms, Mark{Type: "italic"})
	}
	if st.underline {
		ms = append(ms, Mark{Type: "underline"})
	}
	if st.strike {
		ms = append(ms, Mark{Type: "strike"})
	}
	if st.sup {
		ms = append(ms, Mark{Type: "superscript"})
	}
	if st.sub {
		ms = append(ms, Mark{Type: "subscript"})
	}
	ts := map[string]any{}
	if st.color > 0 && st.color <= len(r.colors) && r.colors[st.color-1] != "" && r.colors[st.color-1] != "#000000" {
		ts["color"] = r.colors[st.color-1]
	}
	if st.size > 0 && st.size != 12 {
		ts["fontSize"] = fmt.Sprintf("%gpt", st.size)
	}
	if f := r.fonts[st.font]; f != "" && st.font != 0 {
		ts["fontFamily"] = f
	}
	if len(ts) > 0 {
		ms = append(ms, Mark{Type: "textStyle", Attrs: ts})
	}
	if st.hl > 0 && st.hl <= len(r.colors) && r.colors[st.hl-1] != "" {
		ms = append(ms, Mark{Type: "highlight", Attrs: map[string]any{"color": r.colors[st.hl-1]}})
	}
	return ms
}

func (r *rtfIn) flushText(st rtfState) {
	if r.cur.Len() > 0 {
		r.para = append(r.para, textNode(r.cur.String(), r.marks(st)))
		r.cur.Reset()
	}
}

func (r *rtfIn) endPara(st rtfState) {
	r.flushText(st)
	if len(r.para) > 0 || !r.inRow {
		n := &Node{Type: "paragraph", Content: r.para}
		if r.align != "" {
			n.Attrs = map[string]any{"textAlign": r.align}
		}
		if r.inRow {
			r.cell = append(r.cell, n)
		} else if len(r.para) > 0 {
			r.doc.Content = append(r.doc.Content, n)
		}
	}
	r.para = nil
}

var cp1252 = map[byte]rune{0x80: 0x20AC, 0x82: 0x201A, 0x83: 0x192, 0x84: 0x201E, 0x85: 0x2026, 0x86: 0x2020, 0x87: 0x2021, 0x88: 0x2C6, 0x89: 0x2030, 0x8A: 0x160, 0x8B: 0x2039, 0x8C: 0x152, 0x8E: 0x17D, 0x91: 0x2018, 0x92: 0x2019, 0x93: 0x201C, 0x94: 0x201D, 0x95: 0x2022, 0x96: 0x2013, 0x97: 0x2014, 0x98: 0x2DC, 0x99: 0x2122, 0x9A: 0x161, 0x9B: 0x203A, 0x9C: 0x153, 0x9E: 0x17E, 0x9F: 0x178}

// FromRTF reads Rich Text Format: text with bold, italic, underline, strike, super and subscript, size, color, alignment, fonts and tables.
func FromRTF(data []byte) (*Result, error) {
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{\\rtf")) {
		return nil, fmt.Errorf("docexport: not an RTF file")
	}
	r := &rtfIn{doc: &Node{Type: "doc"}, fonts: map[int]string{}}
	var stack []rtfState
	st := rtfState{}
	skipDepth := -1
	var destKind string // fonttbl, colortbl and others read specially
	destDepth := -1
	var colorBuf strings.Builder
	var curColor [3]int
	curFont := -1
	var fontBuf strings.Builder
	var uc = 1
	i, n := 0, len(data)
	depth := 0
	pendingSkip := 0
	for i < n {
		c := data[i]
		switch c {
		case '{':
			stack = append(stack, st)
			depth++
			i++
			if i+1 < n && data[i] == '\\' && data[i+1] == '*' {
				skipDepth = depth
			}
		case '}':
			if destKind == "fonttbl" && depth == destDepth+1 && curFont >= 0 {
				r.fonts[curFont] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(fontBuf.String()), ";"))
				fontBuf.Reset()
			}
			if destKind != "" && depth == destDepth {
				destKind, destDepth = "", -1
			}
			if skipDepth == depth {
				skipDepth = -1
			}
			r.flushText(st)
			if len(stack) > 0 {
				st = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
			depth--
			i++
		case '\\':
			i++
			if i >= n {
				break
			}
			c = data[i]
			switch {
			case c == '\\' || c == '{' || c == '}':
				if skipDepth < 0 && !st.skip && destKind == "" {
					r.cur.WriteByte(c)
				}
				i++
			case c == '\'':
				if i+2 < n {
					v, err := strconv.ParseUint(string(data[i+1:i+3]), 16, 8)
					if err == nil && skipDepth < 0 && !st.skip && destKind == "" {
						b := byte(v)
						if rr, ok := cp1252[b]; ok {
							r.cur.WriteRune(rr)
						} else {
							r.cur.WriteRune(rune(b))
						}
					}
				}
				i += 3
			case c == '~':
				if skipDepth < 0 && !st.skip {
					r.cur.WriteRune('\u00a0')
				}
				i++
			case c == '*' || c == '-' || c == '_' || c == '|' || c == ':':
				i++
			case c == '\n' || c == '\r':
				if skipDepth < 0 && !st.skip && destKind == "" {
					r.flushText(st)
					r.endPara(st)
				}
				i++
			case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
				j := i
				for j < n && (data[j] >= 'a' && data[j] <= 'z' || data[j] >= 'A' && data[j] <= 'Z') {
					j++
				}
				word := string(data[i:j])
				k := j
				if k < n && (data[k] == '-' || data[k] >= '0' && data[k] <= '9') {
					k++
					for k < n && data[k] >= '0' && data[k] <= '9' {
						k++
					}
				}
				arg, hasArg := 0, false
				if k > j {
					arg, _ = strconv.Atoi(string(data[j:k]))
					hasArg = true
				}
				if k < n && data[k] == ' ' {
					k++
				}
				i = k
				visible := skipDepth < 0 && !st.skip
				switch word {
				case "fonttbl", "colortbl":
					destKind, destDepth = word, depth
					if word == "colortbl" {
						r.colors = nil
						curColor = [3]int{}
						colorBuf.Reset()
					}
				case "stylesheet", "info", "pict", "header", "footer", "headerl", "headerr", "headerf", "footerl", "footerr", "footerf", "footnote", "field", "fldinst", "listtable", "listoverridetable", "generator", "revtbl", "rsidtbl":
					if word == "field" {
						continue
					}
					st.skip = true
				case "f":
					if destKind == "fonttbl" {
						curFont = arg
					} else {
						st.font = arg
					}
				case "red":
					curColor[0] = arg
				case "green":
					curColor[1] = arg
				case "blue":
					curColor[2] = arg
				case "uc":
					uc = arg
				case "u":
					if visible && destKind == "" {
						v := arg
						if v < 0 {
							v += 65536
						}
						r.cur.WriteRune(rune(v))
						// the plain character that stands in for it is skipped
						for s := 0; s < uc && i < n && data[i] != '\\' && data[i] != '{' && data[i] != '}'; s++ {
							_, sz := utf8.DecodeRune(data[i:])
							i += sz
						}
					}
				case "par":
					if visible && destKind == "" {
						r.endPara(st)
					}
				case "line":
					if visible && destKind == "" {
						r.flushText(st)
						r.para = append(r.para, &Node{Type: "hardBreak"})
					}
				case "tab":
					if visible && destKind == "" {
						r.cur.WriteByte('\t')
					}
				case "page":
					if visible {
						r.endPara(st)
						r.doc.Content = append(r.doc.Content, &Node{Type: "pageBreak"})
					}
				case "pard":
					st.align = ""
					r.align = ""
				case "plain":
					st = rtfState{skip: st.skip, align: st.align}
				case "ql":
					r.align = ""
				case "qc":
					r.align = "center"
				case "qr":
					r.align = "right"
				case "qj":
					r.align = "justify"
				case "b":
					r.flushText(st)
					st.bold = !hasArg || arg != 0
				case "i":
					r.flushText(st)
					st.italic = !hasArg || arg != 0
				case "ul":
					r.flushText(st)
					st.underline = !hasArg || arg != 0
				case "ulnone":
					r.flushText(st)
					st.underline = false
				case "strike":
					r.flushText(st)
					st.strike = !hasArg || arg != 0
				case "super":
					r.flushText(st)
					st.sup, st.sub = true, false
				case "sub":
					r.flushText(st)
					st.sub, st.sup = true, false
				case "nosupersub":
					r.flushText(st)
					st.sup, st.sub = false, false
				case "fs":
					r.flushText(st)
					st.size = float64(arg) / 2
				case "cf":
					r.flushText(st)
					st.color = arg
				case "highlight":
					r.flushText(st)
					st.hl = arg
				case "trowd":
					r.endPara(st)
					r.inRow = true
					r.row = &Node{Type: "tableRow"}
					r.cell = nil
				case "cell":
					if r.inRow {
						r.endPara(st)
						if len(r.cell) == 0 {
							r.cell = []*Node{{Type: "paragraph"}}
						}
						r.row.Content = append(r.row.Content, &Node{Type: "tableCell", Content: r.cell})
						r.cell = nil
					}
				case "row":
					if r.inRow {
						if r.tbl == nil {
							r.tbl = &Node{Type: "table"}
						}
						if len(r.row.Content) > 0 {
							r.tbl.Content = append(r.tbl.Content, r.row)
						}
						r.inRow = false
						// the table is closed by the first thing that is not a row
						if !nextIsRow(data, i) {
							r.doc.Content = append(r.doc.Content, r.tbl)
							r.tbl = nil
						}
					}
				}
				_ = pendingSkip
			default:
				i++
			}
		case '\n', '\r':
			i++
		default:
			if skipDepth < 0 && !st.skip {
				switch destKind {
				case "colortbl":
					if c == ';' {
						col := fmt.Sprintf("#%02x%02x%02x", curColor[0], curColor[1], curColor[2])
						if len(r.colors) == 0 && curColor == [3]int{} && colorBuf.Len() == 0 {
							// the first entry, before the first semicolon, is the automatic color
							r.colors = append(r.colors, "")
						} else {
							r.colors = append(r.colors, col)
						}
						curColor = [3]int{}
						colorBuf.WriteByte(';')
					}
				case "fonttbl":
					fontBuf.WriteByte(c)
				case "":
					// text: take the whole run up to the next control character
					j := i
					for j < n && data[j] != '\\' && data[j] != '{' && data[j] != '}' && data[j] != '\n' && data[j] != '\r' {
						j++
					}
					r.cur.WriteString(strings.ToValidUTF8(string(data[i:j]), "\uFFFD"))
					i = j - 1
				}
			}
			i++
		}
	}
	r.endPara(st)
	if r.tbl != nil {
		r.doc.Content = append(r.doc.Content, r.tbl)
	}
	// the color table's first slot is the automatic color; \cf1 is the first real entry
	if len(r.colors) > 0 {
		r.colors = r.colors[1:]
	}
	return &Result{Doc: finish(r.doc)}, nil
}

func nextIsRow(data []byte, i int) bool {
	rest := data[i:]
	if len(rest) > 400 {
		rest = rest[:400]
	}
	s := string(rest)
	s = strings.TrimLeft(s, " \r\n")
	return strings.HasPrefix(s, "\\trowd")
}

// ---- HTML ----

type htmlIn struct {
	b *builder
}

func styleProp(style, name string) string {
	for _, d := range strings.Split(style, ";") {
		kv := strings.SplitN(d, ":", 2)
		if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), name) {
			return strings.TrimSpace(kv[1])
		}
	}
	return ""
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func (h *htmlIn) inline(n *html.Node, marks []Mark, out *[]*Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			t := strings.Join(strings.Fields(c.Data), " ")
			if t == "" {
				if strings.TrimSpace(c.Data) == "" && c.Data != "" && len(*out) > 0 {
					t = " "
				} else {
					continue
				}
			} else {
				if c.Data[0] == ' ' || c.Data[0] == '\n' || c.Data[0] == '\t' {
					t = " " + t
				}
				if l := c.Data[len(c.Data)-1]; l == ' ' || l == '\n' || l == '\t' {
					t += " "
				}
			}
			*out = append(*out, textNode(t, marks))
		case html.ElementNode:
			ms := marks
			add := func(m Mark) { ms = append(append([]Mark{}, ms...), m) }
			switch c.Data {
			case "br":
				*out = append(*out, &Node{Type: "hardBreak"})
				continue
			case "strong", "b":
				add(Mark{Type: "bold"})
			case "em", "i":
				add(Mark{Type: "italic"})
			case "u", "ins":
				add(Mark{Type: "underline"})
			case "s", "strike", "del":
				add(Mark{Type: "strike"})
			case "sup":
				add(Mark{Type: "superscript"})
			case "sub":
				add(Mark{Type: "subscript"})
			case "code", "kbd", "tt":
				add(Mark{Type: "code"})
			case "mark":
				add(Mark{Type: "highlight", Attrs: map[string]any{"color": "#ffff00"}})
			case "a":
				if href := attr(c, "href"); strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "mailto:") || strings.HasPrefix(href, "#") {
					add(Mark{Type: "link", Attrs: map[string]any{"href": href}})
				}
			case "img":
				src := attr(c, "src")
				if strings.HasPrefix(src, "data:") {
					if i := strings.Index(src, ";base64,"); i > 0 {
						if data, err := base64.StdEncoding.DecodeString(src[i+8:]); err == nil {
							if img := h.b.picture("picture", src[5:i], data); img != nil {
								if alt := attr(c, "alt"); alt != "" {
									img.Attrs["alt"] = alt
								}
								*out = append(*out, img)
							}
						}
					}
				}
				continue
			case "script", "style", "head":
				continue
			}
			if st := attr(c, "style"); st != "" {
				ts := map[string]any{}
				if col := styleProp(st, "color"); len(col) == 7 && col[0] == '#' {
					ts["color"] = strings.ToLower(col)
				}
				if fs := styleProp(st, "font-size"); strings.HasSuffix(fs, "pt") {
					ts["fontSize"] = fs
				}
				if ff := styleProp(st, "font-family"); ff != "" {
					ts["fontFamily"] = strings.Trim(strings.Split(ff, ",")[0], `"' `)
				}
				if len(ts) > 0 {
					add(Mark{Type: "textStyle", Attrs: ts})
				}
				if w := styleProp(st, "font-weight"); w == "bold" || w == "700" {
					add(Mark{Type: "bold"})
				}
				if styleProp(st, "font-style") == "italic" {
					add(Mark{Type: "italic"})
				}
				if td := styleProp(st, "text-decoration"); strings.Contains(td, "underline") {
					add(Mark{Type: "underline"})
				}
			}
			h.inline(c, ms, out)
		}
	}
}

func isBlockTag(t string) bool {
	switch t {
	case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "blockquote", "pre", "hr", "table", "section", "article", "header", "footer", "nav", "main", "aside", "figure", "body", "html":
		return true
	}
	return false
}

func (h *htmlIn) blocks(n *html.Node, out *[]*Node) {
	var run []*html.Node // inline siblings gathered into one paragraph
	flush := func() {
		if len(run) == 0 {
			return
		}
		wrap := &html.Node{Type: html.ElementNode, Data: "span"}
		var inl []*Node
		for _, r := range run {
			if r.Type == html.TextNode {
				t := &html.Node{Type: html.TextNode, Data: r.Data}
				tmp := &html.Node{Type: html.ElementNode, Data: "span"}
				tmp.FirstChild, tmp.LastChild = t, t
				h.inline(tmp, nil, &inl)
			} else {
				tmp := &html.Node{Type: html.ElementNode, Data: "span"}
				cp := *r
				cp.Parent, cp.PrevSibling, cp.NextSibling = tmp, nil, nil
				tmp.FirstChild, tmp.LastChild = &cp, &cp
				h.inline(tmp, nil, &inl)
			}
		}
		_ = wrap
		inl = trimEnds(inl)
		if len(inl) > 0 {
			*out = append(*out, &Node{Type: "paragraph", Content: inl})
		}
		run = nil
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode || c.Type == html.ElementNode && !isBlockTag(c.Data) {
			if c.Type == html.ElementNode && (c.Data == "script" || c.Data == "style" || c.Data == "head") {
				continue
			}
			run = append(run, c)
			continue
		}
		if c.Type != html.ElementNode {
			continue
		}
		flush()
		switch c.Data {
		case "p":
			var inl []*Node
			h.inline(c, nil, &inl)
			inl = trimEnds(inl)
			p := &Node{Type: "paragraph", Content: inl}
			if a := styleProp(attr(c, "style"), "text-align"); a == "center" || a == "right" || a == "justify" {
				p.Attrs = map[string]any{"textAlign": a}
			}
			if len(inl) > 0 {
				*out = append(*out, p)
			}
		case "h1", "h2", "h3", "h4", "h5", "h6":
			var inl []*Node
			h.inline(c, nil, &inl)
			inl = trimEnds(inl)
			if len(inl) > 0 {
				*out = append(*out, &Node{Type: "heading", Attrs: map[string]any{"level": float64(c.Data[1] - '0')}, Content: inl})
			}
		case "ul", "ol":
			*out = append(*out, h.list(c))
		case "blockquote":
			var inner []*Node
			h.blocks(c, &inner)
			if len(inner) > 0 {
				*out = append(*out, &Node{Type: "blockquote", Content: inner})
			}
		case "pre":
			var sb strings.Builder
			var walk func(x *html.Node)
			walk = func(x *html.Node) {
				if x.Type == html.TextNode {
					sb.WriteString(x.Data)
				}
				if x.Type == html.ElementNode && x.Data == "br" {
					sb.WriteByte('\n')
				}
				for k := x.FirstChild; k != nil; k = k.NextSibling {
					walk(k)
				}
			}
			walk(c)
			*out = append(*out, &Node{Type: "codeBlock", Content: []*Node{textNode(strings.TrimRight(sb.String(), "\n"), nil)}})
		case "hr":
			*out = append(*out, &Node{Type: "horizontalRule"})
		case "table":
			if t := h.table(c); t != nil {
				*out = append(*out, t)
			}
		case "li":
			l := &html.Node{Type: html.ElementNode, Data: "ul"}
			l.FirstChild, l.LastChild = c, c
			*out = append(*out, h.list(l))
		default:
			h.blocks(c, out)
		}
	}
	flush()
}

func trimEnds(in []*Node) []*Node {
	for len(in) > 0 && in[0].Type == "text" {
		in[0].Text = strings.TrimLeft(in[0].Text, " ")
		if in[0].Text != "" {
			break
		}
		in = in[1:]
	}
	for len(in) > 0 && in[len(in)-1].Type == "text" {
		l := in[len(in)-1]
		l.Text = strings.TrimRight(l.Text, " ")
		if l.Text != "" {
			break
		}
		in = in[:len(in)-1]
	}
	return in
}

func (h *htmlIn) list(l *html.Node) *Node {
	kind := "bulletList"
	if l.Data == "ol" {
		kind = "orderedList"
	}
	n := &Node{Type: kind}
	for c := l.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "li" {
			continue
		}
		li := &Node{Type: "listItem"}
		var head []*Node
		var rest []*Node
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == html.ElementNode && (k.Data == "ul" || k.Data == "ol") {
				rest = append(rest, h.list(k))
				continue
			}
			tmp := &html.Node{Type: html.ElementNode, Data: "span"}
			cp := *k
			cp.Parent, cp.PrevSibling, cp.NextSibling = tmp, nil, nil
			tmp.FirstChild, tmp.LastChild = &cp, &cp
			h.inline(tmp, nil, &head)
		}
		head = trimEnds(head)
		li.Content = append([]*Node{{Type: "paragraph", Content: head}}, rest...)
		n.Content = append(n.Content, li)
	}
	if len(n.Content) == 0 {
		n.Content = []*Node{{Type: "listItem", Content: []*Node{{Type: "paragraph"}}}}
	}
	return n
}

func (h *htmlIn) table(t *html.Node) *Node {
	tbl := &Node{Type: "table"}
	var rows []*html.Node
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for k := x.FirstChild; k != nil; k = k.NextSibling {
			if k.Type != html.ElementNode {
				continue
			}
			switch k.Data {
			case "tr":
				rows = append(rows, k)
			case "thead", "tbody", "tfoot":
				walk(k)
			}
		}
	}
	walk(t)
	for _, tr := range rows {
		row := &Node{Type: "tableRow"}
		for c := tr.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || (c.Data != "td" && c.Data != "th") {
				continue
			}
			typ := "tableCell"
			if c.Data == "th" {
				typ = "tableHeader"
			}
			cell := &Node{Type: typ}
			if cs, err := strconv.Atoi(attr(c, "colspan")); err == nil && cs > 1 && cs < 50 {
				cell.Attrs = map[string]any{"colspan": float64(cs)}
			}
			var inner []*Node
			h.blocks(c, &inner)
			for _, b := range inner {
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

// FromHTML reads a web page: headings, paragraphs, lists, tables, links, code, pictures given as data addresses, and the usual inline styles.
func FromHTML(data []byte) (*Result, error) {
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("docexport: html: %w", err)
	}
	h := &htmlIn{b: &builder{}}
	doc := &Node{Type: "doc"}
	var body *html.Node
	var find func(n *html.Node)
	find = func(n *html.Node) {
		if body != nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(root)
	if body == nil {
		body = root
	}
	h.blocks(body, &doc.Content)
	res := &Result{Doc: finish(doc), Images: h.b.images}
	var title func(n *html.Node)
	title = func(n *html.Node) {
		if res.Title != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "title" && n.FirstChild != nil {
			res.Title = strings.TrimSpace(n.FirstChild.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			title(c)
		}
	}
	title(root)
	return res, nil
}

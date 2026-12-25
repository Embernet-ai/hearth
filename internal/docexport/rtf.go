package docexport

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strconv"
	"strings"
	"unicode/utf16"
)

const twip = 1440

func rtfText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\\' || r == '{' || r == '}':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\line `)
		case r == '\t':
			b.WriteString(`\tab `)
		case r < 0x80:
			b.WriteRune(r)
		default:
			for _, u := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, `\u%d?`, int16(u))
			}
		}
	}
	return b.String()
}

type rtfOut struct {
	b      strings.Builder
	colors []string
	fonts  []string
	imgs   Images
}

func (w *rtfOut) color(c string) int {
	for i, x := range w.colors {
		if x == c {
			return i + 1
		}
	}
	w.colors = append(w.colors, c)
	return len(w.colors)
}

func (w *rtfOut) font(f string) int {
	for i, x := range w.fonts {
		if strings.EqualFold(x, f) {
			return i
		}
	}
	w.fonts = append(w.fonts, f)
	return len(w.fonts) - 1
}

func (w *rtfOut) runs(n *Node, baseBold bool, baseSize float64) {
	for _, c := range n.Content {
		switch c.Type {
		case "text":
			if !visible(c) {
				continue
			}
			var on, off string
			if baseBold {
				on += `\b`
				off = `\b0` + off
			}
			size := baseSize
			for _, m := range c.Marks {
				switch m.Type {
				case "bold":
					on += `\b`
					off = `\b0` + off
				case "italic":
					on += `\i`
					off = `\i0` + off
				case "underline":
					on += `\ul`
					off = `\ulnone` + off
				case "strike":
					on += `\strike`
					off = `\strike0` + off
				case "superscript":
					on += `\super`
					off = `\nosupersub` + off
				case "subscript":
					on += `\sub`
					off = `\nosupersub` + off
				case "textStyle":
					if cc := m.str("color"); safeColor(cc) {
						on += fmt.Sprintf(`\cf%d`, w.color(cc))
						off = `\cf0` + off
					}
					if fs := strings.TrimSuffix(m.str("fontSize"), "pt"); fs != "" {
						if v, err := strconv.ParseFloat(fs, 64); err == nil && v > 0 && v < 400 {
							size = v
						}
					}
					if ff := m.str("fontFamily"); ff != "" {
						on += fmt.Sprintf(`\f%d`, w.font(strings.Trim(strings.Split(ff, ",")[0], `" '`)))
						off = `\f0` + off
					}
				case "highlight":
					cc := "#ffff00"
					if v := m.str("color"); safeColor(v) {
						cc = v
					}
					on += fmt.Sprintf(`\highlight%d`, w.color(cc))
					off = `\highlight0` + off
				case "code":
					on += fmt.Sprintf(`\f%d`, w.font("Courier New"))
					off = `\f0` + off
				}
			}
			if size != baseSize || baseSize != 0 {
				on = fmt.Sprintf(`\fs%d`, int(size*2)) + on
			}
			w.b.WriteString("{" + on + " " + rtfText(c.Text) + "}")
		case "hardBreak":
			w.b.WriteString(`\line `)
		case "image":
			w.image(c)
		case "footnote":
			w.b.WriteString(`{\super\chftn}{\footnote\pard\plain\fs20{\super\chftn} ` + rtfText(c.str("text")) + `}`)
		default:
			w.runs(c, baseBold, baseSize)
		}
	}
}

func (w *rtfOut) image(n *Node) {
	if w.imgs == nil {
		w.b.WriteString("[picture]")
		return
	}
	data, ct, ok := w.imgs.Fetch(n.str("src"))
	if !ok {
		w.b.WriteString("[picture]")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		w.b.WriteString("[picture]")
		return
	}
	kind := `\pngblip`
	if ct == "image/jpeg" {
		kind = `\jpegblip`
	} else if ct != "image/png" {
		w.b.WriteString("[picture]")
		return
	}
	// pixels at 96 to the inch, written in twips, scaled down to a page's width
	wd, ht := cfg.Width*twip/96, cfg.Height*twip/96
	if max := 6 * twip; wd > max {
		ht = ht * max / wd
		wd = max
	}
	fmt.Fprintf(&w.b, `{\pict%s\picw%d\pich%d\picwgoal%d\pichgoal%d `, kind, cfg.Width, cfg.Height, wd, ht)
	const hexd = "0123456789abcdef"
	for _, c := range data {
		w.b.WriteByte(hexd[c>>4])
		w.b.WriteByte(hexd[c&15])
	}
	w.b.WriteString("}")
}

func align(n *Node) string {
	switch n.str("textAlign") {
	case "center":
		return `\qc`
	case "right":
		return `\qr`
	case "justify":
		return `\qj`
	}
	return `\ql`
}

func (w *rtfOut) block(n *Node, indent int, doc *Node) {
	switch n.Type {
	case "paragraph":
		fmt.Fprintf(&w.b, `{\pard%s\li%d\sa160 `, align(n), indent*360)
		w.runs(n, false, 0)
		w.b.WriteString(`\par}` + "\n")
	case "heading":
		lv := int(n.num("level", 1))
		sizes := []float64{0, 20, 16, 14, 12, 11, 10}
		if lv < 1 || lv > 6 {
			lv = 1
		}
		fmt.Fprintf(&w.b, `{\pard%s\li%d\sb240\sa120\keepn `, align(n), indent*360)
		w.runs(n, true, sizes[lv])
		w.b.WriteString(`\par}` + "\n")
	case "codeBlock":
		fmt.Fprintf(&w.b, `{\pard\li%d\f%d `, indent*360, w.font("Courier New"))
		w.b.WriteString(rtfText(plain(n)))
		w.b.WriteString(`\par}` + "\n")
	case "blockquote":
		for _, c := range n.Content {
			w.block(c, indent+1, doc)
		}
	case "horizontalRule":
		w.b.WriteString(`{\pard\brdrb\brdrs\brdrw10\brsp20 \par}` + "\n")
	case "bulletList", "orderedList", "taskList":
		for i, li := range n.Content {
			mark := `\u8226? `
			switch n.Type {
			case "orderedList":
				mark = fmt.Sprintf("%d. ", int(n.num("start", 1))+i)
			case "taskList":
				mark = `\u9744? `
				if li.flag("checked") {
					mark = `\u9745? `
				}
			}
			for j, c := range li.Content {
				if j == 0 && c.Type == "paragraph" {
					fmt.Fprintf(&w.b, `{\pard\li%d\fi-360\sa60 %s\tab `, (indent+1)*360, mark)
					w.runs(c, false, 0)
					w.b.WriteString(`\par}` + "\n")
					continue
				}
				w.block(c, indent+1, doc)
			}
		}
	case "table":
		for _, row := range n.Content {
			cols := len(row.Content)
			if cols == 0 {
				continue
			}
			wide := 9000 / cols
			w.b.WriteString(`\trowd\trgaph108`)
			for i := range row.Content {
				w.b.WriteString(`\clbrdrt\brdrs\brdrw10\clbrdrl\brdrs\brdrw10\clbrdrb\brdrs\brdrw10\clbrdrr\brdrs\brdrw10`)
				fmt.Fprintf(&w.b, `\cellx%d`, wide*(i+1))
			}
			w.b.WriteString("\n")
			for _, c := range row.Content {
				hdr := c.Type == "tableHeader"
				for _, p := range c.Content {
					w.b.WriteString(`\pard\intbl `)
					w.runs(p, hdr, 0)
				}
				w.b.WriteString(`\cell` + "\n")
			}
			w.b.WriteString(`\row` + "\n")
		}
		w.b.WriteString(`{\pard \par}` + "\n")
	case "tableOfContents":
		for _, h := range tocHeadings(doc, n) {
			fmt.Fprintf(&w.b, `{\pard\li%d %s\par}`+"\n", int(float64(h.level-1)*n.num("indent", 1)*360), rtfText(h.text))
		}
	case "pageBreak":
		w.b.WriteString(`{\pard\page\par}` + "\n")
	case "columnBreak":
		w.b.WriteString(`\column ` + "\n")
	case "columns":
		fmt.Fprintf(&w.b, `{\sect\sbknone\cols%d\colsx%d`+"\n", int(n.num("count", 2)), int(n.num("gap", 0.5)*twip))
		for _, c := range n.Content {
			w.block(c, indent, doc)
		}
		w.b.WriteString(`\sect}` + "\n")
	default:
		for _, c := range n.Content {
			w.block(c, indent, doc)
		}
	}
}

func rtfField(tpl string) string {
	// {page} and {pages} become fields the reader fills in on every page
	var b strings.Builder
	for len(tpl) > 0 {
		i := strings.IndexByte(tpl, '{')
		if i < 0 || (!strings.HasPrefix(tpl[i:], "{page}") && !strings.HasPrefix(tpl[i:], "{pages}")) {
			if i < 0 {
				b.WriteString(rtfText(tpl))
				break
			}
			b.WriteString(rtfText(tpl[:i+1]))
			tpl = tpl[i+1:]
			continue
		}
		b.WriteString(rtfText(tpl[:i]))
		if strings.HasPrefix(tpl[i:], "{pages}") {
			b.WriteString(`{\field{\*\fldinst NUMPAGES}{\fldrslt 1}}`)
			tpl = tpl[i+7:]
		} else {
			b.WriteString(`{\field{\*\fldinst PAGE}{\fldrslt 1}}`)
			tpl = tpl[i+6:]
		}
	}
	return b.String()
}

// RTF writes the document as Rich Text Format, with its page setup, headers, footers, footnotes, tables and pictures.
func RTF(doc *Node, imgs Images) []byte {
	w := &rtfOut{imgs: imgs}
	w.font("Arial")
	p := PageOf(doc)
	var body rtfOut
	body.colors, body.fonts, body.imgs = w.colors, w.fonts, imgs
	for _, c := range doc.Content {
		body.block(c, 0, doc)
	}
	w.colors, w.fonts = body.colors, body.fonts
	hdr := fmt.Sprintf(`{\header\pard%s `, map[string]string{"left": `\ql`, "center": `\qc`, "right": `\qr`}[p.Header.Align]) + rtfField(p.Header.Text) + `\par}`
	ftr := fmt.Sprintf(`{\footer\pard%s `, map[string]string{"left": `\ql`, "center": `\qc`, "right": `\qr`}[p.Footer.Align]) + rtfField(p.Footer.Text) + `\par}`
	var out strings.Builder
	out.WriteString(`{\rtf1\ansi\ansicpg1252\deff0` + "\n{\\fonttbl")
	for i, f := range w.fonts {
		fmt.Fprintf(&out, `{\f%d\fnil %s;}`, i, rtfText(f))
	}
	out.WriteString("}\n{\\colortbl;")
	for _, c := range w.colors {
		var r, g, b int
		fmt.Sscanf(c[1:], "%02x%02x%02x", &r, &g, &b)
		fmt.Fprintf(&out, `\red%d\green%d\blue%d;`, r, g, b)
	}
	out.WriteString("}\n")
	fmt.Fprintf(&out, `\paperw%d\paperh%d\margl%d\margr%d\margt%d\margb%d`, int(p.W*twip), int(p.H*twip), int(p.ML*twip), int(p.MR*twip), int(p.MT*twip), int(p.MB*twip))
	if p.Landscape {
		out.WriteString(`\landscape`)
	}
	if p.Header.DiffFirst || p.Footer.DiffFirst {
		out.WriteString(`\titlepg`)
	}
	fmt.Fprintf(&out, `\pgnstart%d`+"\n", p.Start)
	// a different first page and different odd and even pages are headers and footers of their own
	al := map[string]string{"left": `\ql`, "center": `\qc`, "right": `\qr`}
	facing := p.Header.OddEven || p.Footer.OddEven
	bars := func(kind string, b Bar) string {
		var s strings.Builder
		if b.DiffFirst {
			fmt.Fprintf(&s, `{\%sf\pard%s %s\par}`, kind, al[b.Align], rtfField(b.First))
		}
		if facing {
			even := b.Text
			if b.OddEven {
				even = b.Even
			}
			fmt.Fprintf(&s, `{\%sl\pard%s %s\par}{\%sr\pard%s %s\par}`, kind, al[b.Align], rtfField(even), kind, al[b.Align], rtfField(b.Text))
		}
		return s.String()
	}
	if facing {
		out.WriteString(`\facingp`)
		hdr, ftr = "", ""
	}
	out.WriteString(hdr + ftr + bars("header", p.Header) + bars("footer", p.Footer) + "\n")
	out.WriteString(body.b.String())
	out.WriteString("}")
	return []byte(out.String())
}

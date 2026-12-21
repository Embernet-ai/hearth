package slides

// OpenDocument presentations (.odp), the format LibreOffice and Google Slides both read and write. ODP writes a deck the way pptx.go does and
// reads the text, shapes, lines, pictures, tables, notes, backgrounds and hidden slides of a file back in. Everything is placed in inches
// (96 pixels to the inch), so a 1280 by 720 slide is 13.333 by 7.5 inches.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"path"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf16"
)

const odpMime = "application/vnd.oasis.opendocument.presentation"

func inch(px float64) string { return strconv.FormatFloat(px/96, 'f', 4, 64) + "in" }

var odpGeom = map[string]string{"round": "round-rectangle", "tri": "isosceles-triangle", "diamond": "diamond", "star": "star5", "rarrow": "right-arrow", "larrow": "left-arrow"}

// odpStyles collects the automatic styles one deck needs.
type odpStyles struct{ sb strings.Builder }

func (o *odpStyles) add(name, family, props string) {
	fmt.Fprintf(&o.sb, `<style:style style:name="%s" style:family="%s">%s</style:style>`, name, family, props)
}

func odpTransform(e El, w, h float64) (string, string) {
	if e.Rot == 0 {
		return fmt.Sprintf(` svg:x="%s" svg:y="%s"`, inch(e.X), inch(e.Y)), ""
	}
	th := -e.Rot * math.Pi / 180
	cx, cy := e.X+w/2, e.Y+h/2
	hx, hy := w/2, h/2
	rx := hx*math.Cos(th) + hy*math.Sin(th)
	ry := -hx*math.Sin(th) + hy*math.Cos(th)
	tx, ty := cx-rx, cy-ry
	return "", fmt.Sprintf(` draw:transform="rotate (%.5f) translate (%s %s)"`, th, inch(tx), inch(ty))
}

// ODP writes the deck as an .odp file.
func (d *Deck) ODP() ([]byte, error) {
	d = d.Baked()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// the mimetype entry comes first and is stored, so a file's type can be read from its first bytes
	// written raw, with its size and checksum in the header and no data descriptor, which ODF readers require of this first entry
	mw, err := zw.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(odpMime)), CompressedSize64: uint64(len(odpMime)), UncompressedSize64: uint64(len(odpMime))})
	if err != nil {
		return nil, err
	}
	_, _ = io.WriteString(mw, odpMime)
	put := func(name, body string) error {
		w, err := zw.Create(name)
		if err == nil {
			_, err = io.WriteString(w, body)
		}
		return err
	}
	var pics [][3]string
	var st odpStyles
	var body strings.Builder
	scale := float64(d.W) / Width
	_ = scale
	st.add("dp-list-ul", "paragraph", "")
	sid := 0
	next := func(p string) string { sid++; return fmt.Sprintf("%s%d", p, sid) }
	for si, s := range d.Slides {
		pg := next("dp")
		props := `<style:drawing-page-properties draw:background-size="border" draw:fill="none"/>`
		if s.Bg != "" {
			props = fmt.Sprintf(`<style:drawing-page-properties draw:background-size="border" draw:fill="solid" draw:fill-color="%s"/>`, s.Bg)
		}
		st.add(pg, "drawing-page", props)
		vis := ""
		if s.Skip {
			vis = ` presentation:visibility="hidden"`
		}
		fmt.Fprintf(&body, `<draw:page draw:name="page%d" draw:style-name="%s" draw:master-page-name="Default"%s>`, si+1, pg, vis)
		for _, e := range s.Els {
			e = mediaText(e)
			start := body.Len()
			w, h := e.W, e.H
			gs, ps := next("gr"), next("pa")
			fill := `draw:fill="none"`
			if e.Fill != "" {
				fill = fmt.Sprintf(`draw:fill="solid" draw:fill-color="%s"`, e.Fill)
				if e.Op > 0 && e.Op < 1 {
					fill += fmt.Sprintf(` draw:opacity="%d%%"`, int(math.Round(e.Op*100)))
				}
			}
			stroke := `draw:stroke="none"`
			if e.Stroke != "" && e.SW > 0 {
				stroke = fmt.Sprintf(`draw:stroke="%s" svg:stroke-color="%s" svg:stroke-width="%s"`, map[string]string{"": "solid", "dash": "dash", "dot": "dash"}[e.Dash], e.Stroke, inch(e.SW))
			}
			va := map[string]string{"": "top", "t": "top", "m": "middle", "b": "bottom"}[e.VA]
			if e.VA == "" && e.T != "text" {
				va = "middle"
			}
			ends := ""
			if e.T == "arrow" || e.AH {
				ends += ` draw:marker-end="Arrow" draw:marker-end-width="0.12in"`
			}
			if e.AT {
				ends += ` draw:marker-start="Arrow" draw:marker-start-width="0.12in"`
			}
			if e.Fit == "shrink" {
				ends += ` draw:auto-grow-height="false" draw:fit-to-size="false" style:shrink-to-fit="true"`
			}
			st.add(gs, "graphic", fmt.Sprintf(`<style:graphic-properties %s %s%s draw:textarea-vertical-align="%s" draw:textarea-horizontal-align="%s" fo:padding="0.04in"/>`, fill, stroke, ends, va, "justify"))
			align := map[string]string{"c": "center", "r": "end"}[e.Al]
			if align == "" {
				align = "start"
			}
			if e.T != "text" && e.Al == "" {
				align = "center"
			}
			size := e.Size
			if size == 0 {
				size = 24
			}
			tprops := fmt.Sprintf(`<style:text-properties fo:font-size="%.1fpt" fo:color="%s"`, size*0.75, orStr(e.C, "#000000"))
			if e.B {
				tprops += ` fo:font-weight="bold"`
			}
			if e.I {
				tprops += ` fo:font-style="italic"`
			}
			if e.U {
				tprops += ` style:text-underline-style="solid" style:text-underline-width="auto" style:text-underline-color="font-color"`
			}
			if e.St {
				tprops += ` style:text-line-through-style="solid"`
			}
			if e.Font != "" {
				tprops += fmt.Sprintf(` fo:font-family="%s" style:font-name="%s"`, esc(e.Font), esc(e.Font))
			}
			tprops += `/>`
			lh := ""
			if e.LS > 0 {
				lh = fmt.Sprintf(` fo:line-height="%d%%"`, int(math.Round(e.LS*100/1.2)))
			}
			st.add(ps, "paragraph", fmt.Sprintf(`<style:paragraph-properties fo:text-align="%s"%s/>%s`, align, lh, tprops))
			x, tr := odpTransform(e, w, h)
			box := fmt.Sprintf(`%s%s svg:width="%s" svg:height="%s"`, x, tr, inch(w), inch(h))
			title := ""
			if e.Alt != "" {
				title = `<svg:title>` + esc(e.Alt) + `</svg:title>`
			}
			text := func() string {
				lines := strings.Split(e.Text, "\n")
				var tb strings.Builder
				pos := 0
				span := func(ln string) string {
					out := odpSpans(ln, pos, e.Runs, func(r Run) string {
						name := next("T")
						st.add(name, "text", odpRunProps(r))
						return name
					})
					pos += len(utf16.Encode([]rune(ln))) + 1
					return out
				}
				if e.List != "" {
					tb.WriteString(`<text:list text:style-name="` + map[string]string{"ul": "Lbullet", "ol": "Lnumber"}[e.List] + `">`)
					for _, ln := range lines {
						fmt.Fprintf(&tb, `<text:list-item><text:p text:style-name="%s">%s</text:p></text:list-item>`, ps, span(ln))
					}
					tb.WriteString(`</text:list>`)
					return tb.String()
				}
				for _, ln := range lines {
					fmt.Fprintf(&tb, `<text:p text:style-name="%s">%s</text:p>`, ps, span(ln))
				}
				return tb.String()
			}
			link := func(inner string) string { return inner }
			switch e.T {
			case "img":
				mime, data, ok := dataURL(e.Src)
				ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif"}[mime]
				if !ok || ext == "" {
					continue
				}
				name := fmt.Sprintf("Pictures/image%d-%d.%s", si+1, len(pics), ext)
				pics = append(pics, [3]string{name, mime, base64.StdEncoding.EncodeToString(data)})
				if err := func() error {
					w, err := zw.Create(name)
					if err == nil {
						_, err = w.Write(data)
					}
					return err
				}(); err != nil {
					return nil, err
				}
				fmt.Fprintf(&body, `<draw:frame draw:style-name="%s"%s>%s<draw:image xlink:href="%s" xlink:type="simple" xlink:show="embed" xlink:actuate="onLoad"/></draw:frame>`, gs, box, title, name)
			case "text":
				fmt.Fprintf(&body, `<draw:frame draw:style-name="%s"%s>%s<draw:text-box>%s</draw:text-box></draw:frame>`, gs, box, title, text())
			case "elbow", "curve":
				x1, y1, x2, y2 := e.ConnectorEnds()
				fmt.Fprintf(&body, `<draw:connector draw:style-name="%s" draw:type="%s" svg:x1="%s" svg:y1="%s" svg:x2="%s" svg:y2="%s">%s</draw:connector>`, gs, map[string]string{"elbow": "standard", "curve": "curve"}[e.T], inch(x1), inch(y1), inch(x2), inch(y2), title)
			case "line", "arrow":
				x1, y1, x2, y2 := e.X, e.Y, e.X+e.W, e.Y+e.H
				if e.FX {
					x1, x2 = x2, x1
				}
				if e.FY {
					y1, y2 = y2, y1
				}
				fmt.Fprintf(&body, `<draw:line draw:style-name="%s" svg:x1="%s" svg:y1="%s" svg:x2="%s" svg:y2="%s">%s</draw:line>`, gs, inch(x1), inch(y1), inch(x2), inch(y2), title)
			case "table":
				t, err := ParseTable(e.Tbl)
				if err != nil || len(t.Rows) == 0 {
					continue
				}
				cols := len(t.Rows[0])
				cw := t.CW
				if len(cw) != cols {
					cw = make([]float64, cols)
					for i := range cw {
						cw[i] = 1
					}
				}
				var sum float64
				for _, c := range cw {
					sum += c
				}
				fmt.Fprintf(&body, `<draw:frame draw:style-name="%s"%s>%s<table:table table:name="t%d">`, gs, box, title, sid)
				for _, c := range cw {
					cs := next("co")
					st.add(cs, "table-column", fmt.Sprintf(`<style:table-column-properties style:column-width="%s"/>`, inch(e.W*c/sum)))
					fmt.Fprintf(&body, `<table:table-column table:style-name="%s"/>`, cs)
				}
				bcol, bw, _ := t.borders(orStr(e.Stroke, "#868e96"))
				border := "none"
				if bw > 0 {
					border = fmt.Sprintf("%s solid %s", inch(bw), bcol)
				}
				cellStyles := map[string]string{}
				cellStyle := func(bg, va string) string {
					k := bg + "|" + va
					if n, ok := cellStyles[k]; ok {
						return n
					}
					n := next("ce")
					vas := ""
					if v := map[string]string{"t": "top", "m": "middle", "b": "bottom"}[va]; v != "" {
						vas = ` style:vertical-align="` + v + `"`
					}
					st.add(n, "table-cell", fmt.Sprintf(`<style:table-cell-properties fo:background-color="%s" fo:border="%s" fo:padding="0.05in"%s/>`, orStr(bg, "transparent"), border, vas))
					cellStyles[k] = n
					return n
				}
				var rsum float64
				for ri := range t.Rows {
					if len(t.RH) == len(t.Rows) {
						rsum += t.RH[ri]
					} else {
						rsum++
					}
				}
				for ri, r := range t.Rows {
					// LibreOffice 26.8 leaves a table:table-header-rows block out of the drawing, so the header row is a plain row that carries
					// a style named for it, which is how this reader knows it again
					rh := ""
					if len(t.RH) == len(t.Rows) {
						rh = ` style:row-height="` + inch(e.H*t.RH[ri]/rsum) + `" style:min-row-height="` + inch(e.H*t.RH[ri]/rsum) + `"`
					}
					if t.Head && ri == 0 {
						hr := next("hearthhead")
						st.add(hr, "table-row", `<style:table-row-properties style:use-optimal-row-height="true"`+rh+`/>`)
						fmt.Fprintf(&body, `<table:table-row table:style-name="%s">`, hr)
					} else if rh != "" {
						rs := next("rw")
						st.add(rs, "table-row", `<style:table-row-properties style:use-optimal-row-height="false"`+rh+`/>`)
						fmt.Fprintf(&body, `<table:table-row table:style-name="%s">`, rs)
					} else {
						body.WriteString(`<table:table-row>`)
					}
					for ci, c := range r {
						key := fmt.Sprintf("%d,%d", ri, ci)
						bg := t.FL[key]
						if t.Head && ri == 0 && bg == "" {
							bg = orStr(e.Fill, "#e9ecef")
						}
						cs := cellStyle(bg, t.VA[key])
						if m, opens, covered := t.mergeAt(ri, ci); covered && !opens {
							fmt.Fprintf(&body, `<table:covered-table-cell table:style-name="%s"/>`, cs)
							continue
						} else if opens {
							fmt.Fprintf(&body, `<table:table-cell table:style-name="%s" office:value-type="string" table:number-rows-spanned="%d" table:number-columns-spanned="%d">`, cs, m[2], m[3])
						} else {
							fmt.Fprintf(&body, `<table:table-cell table:style-name="%s" office:value-type="string">`, cs)
						}
						for _, ln := range strings.Split(c, "\n") {
							fmt.Fprintf(&body, `<text:p text:style-name="%s">%s</text:p>`, ps, esc(ln))
						}
						body.WriteString(`</table:table-cell>`)
					}
					body.WriteString(`</table:table-row>`)
				}
				body.WriteString(`</table:table></draw:frame>`)
			default:
				switch e.T {
				case "rect":
					fmt.Fprintf(&body, `<draw:rect draw:style-name="%s"%s>%s%s</draw:rect>`, gs, box, title, link(text()))
				case "ellipse":
					fmt.Fprintf(&body, `<draw:ellipse draw:style-name="%s"%s>%s%s</draw:ellipse>`, gs, box, title, link(text()))
				default:
					g := odpGeom[e.T]
					if g == "" {
						g = "rectangle"
					}
					fmt.Fprintf(&body, `<draw:custom-shape draw:style-name="%s"%s>%s%s<draw:enhanced-geometry draw:type="%s"/></draw:custom-shape>`, gs, box, title, text(), g)
				}
			}
			// a click link on the whole item wraps it in draw:a, an address or a jump to another page
			if e.Link != "" {
				href := ""
				if id, ok := strings.CutPrefix(e.Link, "#slide:"); ok {
					for j, o := range d.Slides {
						if o.ID == id {
							href = fmt.Sprintf("#page%d", j+1)
						}
					}
				} else if strings.HasPrefix(e.Link, "http://") || strings.HasPrefix(e.Link, "https://") || strings.HasPrefix(e.Link, "mailto:") {
					href = e.Link
				}
				if href != "" {
					all := body.String()
					body.Reset()
					body.WriteString(all[:start] + `<draw:a xlink:href="` + esc(href) + `" xlink:type="simple">` + all[start:] + `</draw:a>`)
				}
			}
		}
		if s.Notes != "" {
			fmt.Fprintf(&body, `<presentation:notes><draw:frame presentation:class="notes" svg:x="0.5in" svg:y="4in" svg:width="6in" svg:height="4in"><draw:text-box>`)
			for _, ln := range strings.Split(s.Notes, "\n") {
				fmt.Fprintf(&body, `<text:p>%s</text:p>`, esc(ln))
			}
			body.WriteString(`</draw:text-box></draw:frame></presentation:notes>`)
		}
		body.WriteString(`</draw:page>`)
	}
	ns := `xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0" xmlns:presentation="urn:oasis:names:tc:opendocument:xmlns:presentation:1.0" xmlns:smil="urn:oasis:names:tc:opendocument:xmlns:smil-compatible:1.0" xmlns:dc="http://purl.org/dc/elements/1.1/"`
	list := `<text:list-style style:name="Lbullet"><text:list-level-style-bullet text:level="1" text:bullet-char="&#8226;"><style:list-level-properties text:list-level-position-and-space-mode="label-alignment"><style:list-level-label-alignment text:label-followed-by="listtab" text:list-tab-stop-position="0.3in" fo:text-indent="-0.3in" fo:margin-left="0.3in"/></style:list-level-properties></text:list-level-style-bullet></text:list-style>` +
		`<text:list-style style:name="Lnumber"><text:list-level-style-number text:level="1" style:num-suffix="." style:num-format="1"><style:list-level-properties text:list-level-position-and-space-mode="label-alignment"><style:list-level-label-alignment text:label-followed-by="listtab" text:list-tab-stop-position="0.3in" fo:text-indent="-0.3in" fo:margin-left="0.3in"/></style:list-level-properties></text:list-level-style-number></text:list-style>`
	content := `<?xml version="1.0" encoding="UTF-8"?><office:document-content ` + ns + ` office:version="1.2"><office:automatic-styles>` + st.sb.String() + list + `</office:automatic-styles><office:body><office:presentation>` + body.String() + `</office:presentation></office:body></office:document-content>`
	styles := `<?xml version="1.0" encoding="UTF-8"?><office:document-styles ` + ns + ` office:version="1.2"><office:styles><draw:marker draw:name="Arrow" svg:viewBox="0 0 20 30" svg:d="M10 0l-10 30h20z"/></office:styles><office:automatic-styles><style:page-layout style:name="PL"><style:page-layout-properties fo:page-width="` + inch(float64(d.W)) + `" fo:page-height="` + inch(float64(d.H)) + `" fo:margin-top="0in" fo:margin-bottom="0in" fo:margin-left="0in" fo:margin-right="0in" style:print-orientation="landscape"/></style:page-layout></office:automatic-styles><office:master-styles><style:master-page style:name="Default" style:page-layout-name="PL"/></office:master-styles></office:document-styles>`
	manifest := `<?xml version="1.0" encoding="UTF-8"?><manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2"><manifest:file-entry manifest:full-path="/" manifest:version="1.2" manifest:media-type="` + odpMime + `"/><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/><manifest:file-entry manifest:full-path="styles.xml" manifest:media-type="text/xml"/>`
	for _, p := range pics {
		manifest += fmt.Sprintf(`<manifest:file-entry manifest:full-path="%s" manifest:media-type="%s"/>`, p[0], p[1])
	}
	manifest += `</manifest:manifest>`
	for _, f := range [][2]string{{"content.xml", content}, {"styles.xml", styles}, {"META-INF/manifest.xml", manifest}} {
		if err := put(f[0], f[1]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---- reading an .odp file ----

type onode struct {
	Name  string // local name, with the prefix kept: draw:frame
	Attr  map[string]string
	Kids  []*onode
	Chars string // text that sits directly in this node
	Pos   int    // how much of the parent's Chars came before this node, so mixed text and spans keep their order
}

func parseODF(data []byte) (*onode, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*onode
	var root *onode
	prefix := map[string]string{
		"urn:oasis:names:tc:opendocument:xmlns:office:1.0": "office", "urn:oasis:names:tc:opendocument:xmlns:style:1.0": "style", "urn:oasis:names:tc:opendocument:xmlns:text:1.0": "text",
		"urn:oasis:names:tc:opendocument:xmlns:table:1.0": "table", "urn:oasis:names:tc:opendocument:xmlns:drawing:1.0": "draw", "urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0": "fo",
		"http://www.w3.org/1999/xlink": "xlink", "urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0": "svg", "urn:oasis:names:tc:opendocument:xmlns:presentation:1.0": "presentation",
		"urn:oasis:names:tc:opendocument:xmlns:smil-compatible:1.0": "smil"}
	pn := func(n xml.Name) string {
		if p, ok := prefix[n.Space]; ok {
			return p + ":" + n.Local
		}
		return n.Local
	}
	nodes := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			nodes++
			if nodes > 400000 {
				return nil, errors.New("odp: too large")
			}
			n := &onode{Name: pn(t.Name), Attr: map[string]string{}}
			for _, a := range t.Attr {
				n.Attr[pn(a.Name)] = a.Value
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				n.Pos = len(p.Chars)
				p.Kids = append(p.Kids, n)
			} else {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Chars += string(t)
			}
		}
	}
	if root == nil {
		return nil, errors.New("odp: empty")
	}
	return root, nil
}

func (n *onode) find(name string) *onode {
	if n.Name == name {
		return n
	}
	for _, k := range n.Kids {
		if f := k.find(name); f != nil {
			return f
		}
	}
	return nil
}

func (n *onode) all(name string, out *[]*onode) {
	if n.Name == name {
		*out = append(*out, n)
	}
	for _, k := range n.Kids {
		k.all(name, out)
	}
}

// plain is a node's text: spans joined, line breaks kept.
func (n *onode) plain() string {
	switch n.Name {
	case "text:line-break":
		return "\n"
	case "text:tab":
		return "\t"
	case "text:s":
		c, _ := strconv.Atoi(n.Attr["text:c"])
		return strings.Repeat(" ", max(1, c))
	}
	var sb strings.Builder
	last := 0
	for _, k := range n.Kids {
		if k.Pos > last && k.Pos <= len(n.Chars) {
			sb.WriteString(n.Chars[last:k.Pos])
			last = k.Pos
		}
		sb.WriteString(k.plain())
	}
	sb.WriteString(n.Chars[last:])
	return sb.String()
}

// odpPieces is a paragraph's text cut into pieces, each with the text properties of the spans around it, in order.
type odpPiece struct {
	text  string
	attrs map[string]string
	link  string
}

func (n *onode) pieces(styles func(string) *onode, inh map[string]string, link string, out *[]odpPiece) {
	attrs := inh
	if n.Name == "text:span" {
		if ts := styles(n.Attr["text:style-name"]); ts != nil {
			attrs = map[string]string{}
			for k, v := range inh {
				attrs[k] = v
			}
			for k, v := range ts.Attr {
				attrs[k] = v
			}
		}
	}
	if n.Name == "text:a" {
		link = n.Attr["xlink:href"]
	}
	switch n.Name {
	case "text:line-break", "text:tab", "text:s":
		*out = append(*out, odpPiece{n.plain(), attrs, link})
		return
	}
	last := 0
	for _, k := range n.Kids {
		if k.Pos > last && k.Pos <= len(n.Chars) {
			*out = append(*out, odpPiece{n.Chars[last:k.Pos], attrs, link})
			last = k.Pos
		}
		k.pieces(styles, attrs, link, out)
	}
	if last < len(n.Chars) {
		*out = append(*out, odpPiece{n.Chars[last:], attrs, link})
	}
}

// odpRuns is the stretches of a box's text whose style differs from the box's own, over UTF-16 positions, the way Run counts them.
func odpRuns(ps []*onode, styles func(string) *onode, base El) []Run {
	var runs []Run
	off := 0
	for _, p := range ps {
		var pcs []odpPiece
		p.pieces(styles, nil, "", &pcs)
		for _, pc := range pcs {
			n := len(utf16.Encode([]rune(pc.text)))
			if n == 0 {
				continue
			}
			r := Run{S: off, E: off + n}
			any := false
			a := pc.attrs
			if v, ok := a["fo:font-weight"]; ok && (v == "bold") != base.B {
				b := v == "bold"
				r.B, any = &b, true
			}
			if v, ok := a["fo:font-style"]; ok && (v == "italic") != base.I {
				b := v == "italic"
				r.I, any = &b, true
			}
			if v, ok := a["style:text-underline-style"]; ok && (v != "" && v != "none") != base.U {
				b := v != "" && v != "none"
				r.U, any = &b, true
			}
			if v, ok := a["style:text-line-through-style"]; ok && (v != "" && v != "none") != base.St {
				b := v != "" && v != "none"
				r.St, any = &b, true
			}
			if c := hexColour(a["fo:color"]); c != "" && c != base.C {
				r.C, any = c, true
			}
			if px := pxOf(a["fo:font-size"]); px >= 6 && px <= 400 && math.Abs(math.Round(px*10)/10-base.Size) > 0.5 {
				r.Size, any = math.Round(px*10)/10, true
			}
			if f := plainFont(a["style:font-name"]); f != "" && f != base.Font {
				r.Font, any = f, true
			}
			if pc.link != "" && len(pc.link) <= 2000 && (strings.HasPrefix(pc.link, "http") || strings.HasPrefix(pc.link, "mailto:")) {
				r.Link, any = pc.link, true
			}
			if any && len(runs) < maxRuns && r.E <= 20000 {
				if k := len(runs); k > 0 && runs[k-1].E == r.S && sameRun(runs[k-1], r) && runs[k-1].Link == r.Link {
					runs[k-1].E = r.E
				} else {
					runs = append(runs, r)
				}
			}
			off += n
		}
		off++
	}
	return runs
}

// pxOf reads a length in any unit ODF uses.
func pxOf(s string) float64 {
	s = strings.TrimSpace(s)
	for _, u := range []struct {
		suffix string
		k      float64
	}{{"cm", 96 / 2.54}, {"mm", 96 / 25.4}, {"in", 96}, {"pt", 96.0 / 72}, {"px", 1}, {"pc", 16}} {
		if v, ok := strings.CutSuffix(s, u.suffix); ok {
			f, err := strconv.ParseFloat(v, 64)
			if err == nil {
				return f * u.k
			}
		}
	}
	return 0
}

func hexColour(s string) string {
	if len(s) == 7 && s[0] == '#' {
		return strings.ToLower(s)
	}
	return ""
}

// FromODP reads an .odp file. The second result lists what the file had that Hearth could not bring in.
func FromODP(data []byte) (*Deck, []string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, errors.New("that is not an OpenDocument file")
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(name string) ([]byte, error) {
		f := files[name]
		if f == nil {
			return nil, errors.New("missing " + name)
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(io.LimitReader(r, 80<<20))
	}
	if m, err := read("mimetype"); err != nil || strings.TrimSpace(string(m)) != odpMime {
		return nil, nil, errors.New("that is not an OpenDocument presentation")
	}
	cb, err := read("content.xml")
	if err != nil {
		return nil, nil, err
	}
	root, err := parseODF(cb)
	if err != nil {
		return nil, nil, err
	}
	d := &Deck{V: 1, W: Width, H: Height}
	if sb, err := read("styles.xml"); err == nil {
		if sr, err := parseODF(sb); err == nil {
			// the page size is the one the first master page uses, not a notes or handout layout
			var layouts []*onode
			sr.all("style:page-layout", &layouts)
			want := ""
			if mp := sr.find("style:master-page"); mp != nil {
				want = mp.Attr["style:page-layout-name"]
			}
			for _, l := range layouts {
				if pl := l.find("style:page-layout-properties"); pl != nil && (want == "" || l.Attr["style:name"] == want) {
					w, h := pxOf(pl.Attr["fo:page-width"]), pxOf(pl.Attr["fo:page-height"])
					if w >= 400 && w <= 4000 && h >= 300 && h <= 4000 {
						d.W, d.H = int(math.Round(w)), int(math.Round(h))
					}
					break
				}
			}
		}
	}
	// styles by name, from the automatic styles and the common ones
	type sty struct{ gfx, para, text, page, cell, col, row *onode }
	styles := map[string]sty{}
	var sn []*onode
	root.all("style:style", &sn)
	for _, s := range sn {
		v := sty{}
		for _, k := range s.Kids {
			switch k.Name {
			case "style:graphic-properties":
				v.gfx = k
			case "style:paragraph-properties":
				v.para = k
			case "style:text-properties":
				v.text = k
			case "style:drawing-page-properties":
				v.page = k
			case "style:table-cell-properties":
				v.cell = k
			case "style:table-column-properties":
				v.col = k
			case "style:table-row-properties":
				v.row = k
			}
		}
		styles[s.Attr["style:name"]] = v
	}
	numbered := map[string]bool{}
	var ls []*onode
	root.all("text:list-style", &ls)
	for _, l := range ls {
		if l.find("text:list-level-style-number") != nil {
			numbered[l.Attr["style:name"]] = true
		}
	}
	var skipped int
	pages := []*onode{}
	if pres := root.find("office:presentation"); pres != nil {
		for _, k := range pres.Kids {
			if k.Name == "draw:page" {
				pages = append(pages, k)
			}
		}
	}
	if len(pages) == 0 {
		return nil, nil, errors.New("that file has no slides")
	}
	for pi, pg := range pages {
		if len(d.Slides) >= maxSlides {
			break
		}
		sl := Slide{ID: "s" + strconv.Itoa(pi+1), Els: []El{}}
		if v, ok := styles[pg.Attr["draw:style-name"]]; ok && v.page != nil && v.page.Attr["draw:fill"] == "solid" {
			sl.Bg = hexColour(v.page.Attr["draw:fill-color"])
		}
		sl.Skip = pg.Attr["presentation:visibility"] == "hidden"
		n := 0
		wrap := "" // the address of the draw:a an item sits inside
		var walk func(k *onode)
		walk = func(k *onode) {
			if len(sl.Els) >= maxEls {
				return
			}
			switch k.Name {
			case "draw:a":
				prev := wrap
				wrap = k.Attr["xlink:href"]
				for _, c := range k.Kids {
					walk(c)
				}
				wrap = prev
				return
			case "presentation:notes":
				var ps []*onode
				k.all("text:p", &ps)
				var lines []string
				for _, p := range ps {
					lines = append(lines, p.plain())
				}
				sl.Notes = strings.TrimSpace(strings.Join(lines, "\n"))
				if len(sl.Notes) > 20000 {
					sl.Notes = sl.Notes[:20000]
				}
				return
			case "draw:g":
				for _, c := range k.Kids {
					walk(c)
				}
				return
			case "draw:frame", "draw:rect", "draw:ellipse", "draw:custom-shape", "draw:line", "draw:connector":
			default:
				return
			}
			e := El{}
			gs := styles[k.Attr["draw:style-name"]]
			w, h := pxOf(k.Attr["svg:width"]), pxOf(k.Attr["svg:height"])
			e.X, e.Y, e.W, e.H = pxOf(k.Attr["svg:x"]), pxOf(k.Attr["svg:y"]), w, h
			if tr := k.Attr["draw:transform"]; tr != "" {
				if a, tx, ty, ok := parseODFTransform(tr); ok {
					hx, hy := w/2, h/2
					rx := hx*math.Cos(a) + hy*math.Sin(a)
					ry := -hx*math.Sin(a) + hy*math.Cos(a)
					e.X, e.Y = tx+rx-w/2, ty+ry-h/2
					e.Rot = math.Round(-a*180/math.Pi*10) / 10
					if e.Rot > 180 {
						e.Rot -= 360
					}
				}
			}
			if t := k.find("svg:title"); t != nil {
				e.Alt = strings.TrimSpace(t.plain())
				if len(e.Alt) > 500 {
					e.Alt = e.Alt[:500]
				}
			}
			if g := gs.gfx; g != nil {
				if g.Attr["draw:fill"] == "solid" {
					e.Fill = hexColour(g.Attr["draw:fill-color"])
					if o := strings.TrimSuffix(g.Attr["draw:opacity"], "%"); o != "" {
						if f, err := strconv.ParseFloat(o, 64); err == nil && f > 0 && f < 100 {
							e.Op = f / 100
						}
					}
				}
				if s := g.Attr["draw:stroke"]; s != "" && s != "none" {
					e.Stroke = hexColour(g.Attr["svg:stroke-color"])
					if e.Stroke == "" {
						e.Stroke = "#000000"
					}
					e.SW = math.Max(1, math.Round(pxOf(g.Attr["svg:stroke-width"])*10)/10)
					if s == "dash" {
						e.Dash = "dash"
					}
				}
				if g.Attr["style:shrink-to-fit"] == "true" {
					e.Fit = "shrink"
				}
				switch g.Attr["draw:textarea-vertical-align"] {
				case "middle":
					e.VA = "m"
				case "bottom":
					e.VA = "b"
				}
				e.AH = g.Attr["draw:marker-end"] != ""
				e.AT = g.Attr["draw:marker-start"] != ""
			}
			// text: the paragraphs, the first one's style
			var ps []*onode
			list := ""
			var walkText func(t *onode)
			walkText = func(t *onode) {
				switch t.Name {
				case "text:list":
					if numbered[t.Attr["text:style-name"]] {
						list = "ol"
					} else if list == "" {
						list = "ul"
					}
				case "text:p", "text:h":
					ps = append(ps, t)
					return
				case "table:table":
					return
				}
				for _, c := range t.Kids {
					walkText(c)
				}
			}
			walkText(k)
			var lines []string
			for _, p := range ps {
				lines = append(lines, p.plain())
			}
			text := strings.TrimRight(strings.Join(lines, "\n"), "\n")
			if len(text) > 20000 {
				text = text[:20000]
			}
			applyText := func(p *onode) {
				ps := styles[p.Attr["text:style-name"]]
				if ps.para != nil {
					switch ps.para.Attr["fo:text-align"] {
					case "center":
						e.Al = "c"
					case "end", "right":
						e.Al = "r"
					}
					if lh := strings.TrimSuffix(ps.para.Attr["fo:line-height"], "%"); lh != "" {
						if f, err := strconv.ParseFloat(lh, 64); err == nil && f > 0 && f <= 300 {
							e.LS = math.Round(f*1.2) / 100
						}
					}
				}
				ts := ps.text
				// a span inside the paragraph styles its words; the first one wins
				if ts == nil {
					for _, c := range p.Kids {
						if c.Name == "text:span" {
							ts = styles[c.Attr["text:style-name"]].text
							break
						}
					}
				}
				if ts == nil {
					return
				}
				if fs := ts.Attr["fo:font-size"]; fs != "" {
					if px := pxOf(fs); px >= 6 && px <= 400 {
						e.Size = math.Round(px*10) / 10
					}
				}
				e.B = ts.Attr["fo:font-weight"] == "bold"
				e.I = ts.Attr["fo:font-style"] == "italic"
				e.U = ts.Attr["style:text-underline-style"] != "" && ts.Attr["style:text-underline-style"] != "none"
				e.St = ts.Attr["style:text-line-through-style"] != "" && ts.Attr["style:text-line-through-style"] != "none"
				e.C = hexColour(ts.Attr["fo:color"])
				if f := plainFont(ts.Attr["style:font-name"]); f != "" {
					e.Font = f
				}
			}
			switch k.Name {
			case "draw:line", "draw:connector":
				x1, y1, x2, y2 := pxOf(k.Attr["svg:x1"]), pxOf(k.Attr["svg:y1"]), pxOf(k.Attr["svg:x2"]), pxOf(k.Attr["svg:y2"])
				e.T = "line"
				if k.Name == "draw:connector" {
					switch k.Attr["draw:type"] {
					case "standard":
						e.T = "elbow"
					case "curve":
						e.T = "curve"
					}
				}
				e.X, e.Y, e.W, e.H = math.Min(x1, x2), math.Min(y1, y2), math.Max(1, math.Abs(x2-x1)), math.Max(1, math.Abs(y2-y1))
				e.FX, e.FY = x1 > x2, y1 > y2
				if e.Stroke == "" {
					e.Stroke, e.SW = "#000000", 3
				}
			case "draw:ellipse":
				e.T = "ellipse"
			case "draw:rect":
				e.T = "rect"
			case "draw:custom-shape":
				e.T = "rect"
				if eg := k.find("draw:enhanced-geometry"); eg != nil {
					for hearth, odf := range odpGeom {
						if odf == eg.Attr["draw:type"] {
							e.T = hearth
						}
					}
					if eg.Attr["draw:type"] == "ellipse" {
						e.T = "ellipse"
					}
				}
			case "draw:frame":
				switch {
				case k.find("draw:image") != nil:
					im := k.find("draw:image")
					href := im.Attr["xlink:href"]
					f := files[path.Clean(href)]
					if f == nil {
						skipped++
						return
					}
					r, err := f.Open()
					if err != nil {
						skipped++
						return
					}
					b, _ := io.ReadAll(io.LimitReader(r, maxPictureBytes*4))
					r.Close()
					mime := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif"}[strings.ToLower(path.Ext(href))]
					if mime == "" || len(b) == 0 {
						skipped++
						return
					}
					src := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
					if len(src) > maxPictureBytes {
						skipped++
						return
					}
					e.T, e.Src, e.Fill, e.Stroke, e.SW, e.VA = "img", src, "", "", 0, ""
				case k.find("table:table") != nil:
					te := odpTable(k.find("table:table"), func(name string) *onode { return styles[name].col }, func(name string) *onode { return styles[name].cell }, func(name string) *onode { return styles[name].row })
					if te == "" {
						skipped++
						return
					}
					e.T, e.Tbl = "table", te
					e.Fill, e.Stroke, e.SW = "", "", 0
					if len(ps) > 0 {
						applyText(ps[0])
					}
					if e.Size == 0 {
						e.Size = 20
					}
				case k.find("draw:text-box") != nil:
					e.T = "text"
					e.Fill, e.Stroke, e.SW = "", "", 0
				default:
					skipped++ // a chart, a formula, or another embedded object
					return
				}
			}
			if e.T != "img" && e.T != "line" && !e.IsConnector() && e.T != "table" && len(ps) > 0 {
				applyText(ps[0])
				e.Text, e.List = text, list
				e.Runs = odpRuns(ps, func(name string) *onode { return styles[name].text }, e)
				if !validRuns(e.Runs) {
					e.Runs = nil
				}
				if e.Size == 0 {
					e.Size = 24
				}
				if e.T == "text" && e.C == "" {
					e.C = "#000000"
				}
			}
			if e.T != "line" && !e.IsConnector() && (e.W <= 0 || e.H <= 0) {
				return
			}
			if e.T == "text" && text == "" {
				return // an empty text box
			}
			if e.T == "table" || e.T == "img" {
				if e.T == "table" && !validTable(e.Tbl) {
					skipped++
					return
				}
			}
			n++
			e.ID = "e" + strconv.Itoa(n)
			e.X, e.Y, e.W, e.H = round1(e.X), round1(e.Y), math.Max(1, round1(e.W)), math.Max(1, round1(e.H))
			if wrap != "" {
				if pg, ok := strings.CutPrefix(wrap, "#"); ok {
					for j, o := range pages {
						if o.Attr["draw:name"] == pg {
							e.Link = "#slide:s" + strconv.Itoa(j+1)
						}
					}
				} else if strings.HasPrefix(wrap, "http://") || strings.HasPrefix(wrap, "https://") || strings.HasPrefix(wrap, "mailto:") {
					e.Link = wrap
				}
			}
			sl.Els = append(sl.Els, e)
		}
		for _, k := range pg.Kids {
			walk(k)
		}
		d.Slides = append(d.Slides, sl)
	}
	var notes []string
	if skipped > 0 {
		notes = append(notes, fmt.Sprintf("%d charts or other embedded objects were left out; Hearth reads text, shapes, lines, pictures and tables.", skipped))
	}
	return d, notes, nil
}

// parseODFTransform reads "rotate (a) translate (x y)": the angle in radians, counterclockwise, and where the turned shape's corner lands.
func parseODFTransform(s string) (a, tx, ty float64, ok bool) {
	i := strings.Index(s, "rotate")
	j := strings.Index(s, "translate")
	if i < 0 || j < 0 {
		return 0, 0, 0, false
	}
	num := func(from string) []string {
		l, r := strings.Index(from, "("), strings.Index(from, ")")
		if l < 0 || r < l {
			return nil
		}
		return strings.Fields(strings.ReplaceAll(from[l+1:r], ",", " "))
	}
	ra, tr := num(s[i:]), num(s[j:])
	if len(ra) < 1 || len(tr) < 2 {
		return 0, 0, 0, false
	}
	a, err := strconv.ParseFloat(ra[0], 64)
	if err != nil {
		return 0, 0, 0, false
	}
	return a, pxOf(tr[0]), pxOf(tr[1]), true
}

func odpTable(t *onode, col, cellSty, rowSty func(string) *onode) string {
	var cols, rows []*onode
	t.all("table:table-column", &cols)
	t.all("table:table-row", &rows)
	var tb Table
	var widths, heights []float64
	for _, c := range cols {
		rep := 1
		if r, err := strconv.Atoi(c.Attr["table:number-columns-repeated"]); err == nil && r > 0 && r < maxTblCols {
			rep = r
		}
		w := 1.0
		if cp := col(c.Attr["table:style-name"]); cp != nil {
			if px := pxOf(cp.Attr["style:column-width"]); px > 0 {
				w = px
			}
		}
		for i := 0; i < rep; i++ {
			widths = append(widths, w)
		}
	}
	ncols := 0
	for ri, r := range rows {
		var row []string
		var cells []*onode
		for _, c := range r.Kids {
			if c.Name == "table:table-cell" || c.Name == "table:covered-table-cell" {
				cells = append(cells, c)
			}
		}
		colAt := 0
		for _, c := range cells {
			rs, _ := strconv.Atoi(c.Attr["table:number-rows-spanned"])
			cs, _ := strconv.Atoi(c.Attr["table:number-columns-spanned"])
			if c.Name == "table:table-cell" && (rs > 1 || cs > 1) {
				tb.MG = append(tb.MG, [4]int{ri, colAt, max(1, rs), max(1, cs)})
			}
			rep := 1
			if v, err := strconv.Atoi(c.Attr["table:number-columns-repeated"]); err == nil && v > 0 && v < maxTblCols {
				rep = v
			}
			colAt += rep
			var ps []*onode
			c.all("text:p", &ps)
			var lines []string
			for _, p := range ps {
				lines = append(lines, p.plain())
			}
			txt := strings.TrimRight(strings.Join(lines, "\n"), "\n")
			if len(txt) > maxTblCell {
				txt = txt[:maxTblCell]
			}
			if cp := cellSty(c.Attr["table:style-name"]); cp != nil && c.Name == "table:table-cell" {
				key := fmt.Sprintf("%d,%d", ri, colAt-rep)
				if bg := strings.ToLower(cp.Attr["fo:background-color"]); colorRE.MatchString(bg) && !(ri == 0 && strings.HasPrefix(rows[0].Attr["table:style-name"], "hearthhead")) {
					if tb.FL == nil {
						tb.FL = map[string]string{}
					}
					tb.FL[key] = bg
				}
				if va := map[string]string{"top": "t", "middle": "m", "bottom": "b"}[cp.Attr["style:vertical-align"]]; va != "" {
					if tb.VA == nil {
						tb.VA = map[string]string{}
					}
					tb.VA[key] = va
				}
				if ri == 0 && colAt-rep == 0 {
					f := strings.Fields(cp.Attr["fo:border"])
					if len(f) == 1 && f[0] == "none" {
						zero := 0.0
						tb.BW = &zero
					} else if len(f) == 3 && colorRE.MatchString(f[2]) {
						tb.BC = strings.ToLower(f[2])
						if px := pxOf(f[0]); px > 0 {
							px = math.Max(0.5, math.Min(12, math.Round(px*10)/10))
							tb.BW = &px
						}
					}
				}
			}
			for i := 0; i < rep; i++ {
				row = append(row, txt)
			}
		}
		if rp := rowSty(r.Attr["table:style-name"]); rp != nil {
			if px := pxOf(rp.Attr["style:row-height"]); px > 0 {
				heights = append(heights, px)
			} else {
				heights = append(heights, 0)
			}
		} else {
			heights = append(heights, 0)
		}
		if ri == 0 {
			ncols = len(row)
		}
		if ncols < 1 || ncols > maxTblCols {
			return ""
		}
		for len(row) < ncols {
			row = append(row, "")
		}
		tb.Rows = append(tb.Rows, row[:ncols])
		if len(tb.Rows) >= maxTblRows {
			break
		}
	}
	if len(tb.Rows) == 0 {
		return ""
	}
	tb.Head = t.find("table:table-header-rows") != nil || (len(rows) > 0 && strings.HasPrefix(rows[0].Attr["table:style-name"], "hearthhead"))
	for i, m := range tb.MG {
		m[2], m[3] = min(m[2], len(tb.Rows)-m[0]), min(m[3], ncols-m[1])
		tb.MG[i] = m
	}
	if !validMerges(tb.MG, len(tb.Rows), ncols) {
		tb.MG = nil
	}
	if len(widths) >= ncols {
		var sum float64
		for _, w := range widths[:ncols] {
			sum += w
		}
		for _, w := range widths[:ncols] {
			tb.CW = append(tb.CW, math.Round(w/sum*10000)/100)
		}
	}
	if n := len(tb.Rows); len(heights) >= n {
		var sum float64
		set, uniform := true, true
		for _, h := range heights[:n] {
			if h <= 0 {
				set = false
			}
			sum += h
		}
		if set {
			for _, h := range heights[:n] {
				if math.Abs(h-sum/float64(n)) > sum/float64(n)*0.02 {
					uniform = false
				}
			}
			if !uniform {
				for _, h := range heights[:n] {
					tb.RH = append(tb.RH, math.Round(h/sum*10000)/100)
				}
			}
		}
	}
	b, _ := json.Marshal(tb)
	return string(b)
}

// odpRunProps is the text properties one run asks for.
func odpRunProps(r Run) string {
	p := `<style:text-properties`
	if r.B != nil {
		p += map[bool]string{true: ` fo:font-weight="bold"`, false: ` fo:font-weight="normal"`}[*r.B]
	}
	if r.I != nil {
		p += map[bool]string{true: ` fo:font-style="italic"`, false: ` fo:font-style="normal"`}[*r.I]
	}
	if r.U != nil {
		p += map[bool]string{true: ` style:text-underline-style="solid" style:text-underline-width="auto" style:text-underline-color="font-color"`, false: ` style:text-underline-style="none"`}[*r.U]
	}
	if r.St != nil {
		p += map[bool]string{true: ` style:text-line-through-style="solid"`, false: ` style:text-line-through-style="none"`}[*r.St]
	}
	if hexColour(r.C) != "" {
		p += fmt.Sprintf(` fo:color="%s"`, r.C)
	}
	if r.Size > 0 {
		p += fmt.Sprintf(` fo:font-size="%.1fpt"`, r.Size*0.75)
	}
	if r.Font != "" {
		p += fmt.Sprintf(` fo:font-family="%s" style:font-name="%s"`, esc(r.Font), esc(r.Font))
	}
	return p + `/>`
}

// odpSpans writes one line of a box's text, wrapping each stretch a run styles in a span. start is the line's first UTF-16 position in the whole text.
func odpSpans(line string, start int, runs []Run, style func(Run) string) string {
	if len(runs) == 0 {
		return esc(line)
	}
	rs := []rune(line)
	var sb strings.Builder
	pos := start
	var cur *Run
	var curLink string
	open := false
	closeSpan := func() {
		if open {
			if curLink != "" {
				sb.WriteString(`</text:a>`)
			}
			sb.WriteString(`</text:span>`)
			open = false
		}
	}
	for _, ch := range rs {
		var eff Run
		has := false
		for _, r := range runs {
			if pos >= r.S && pos < r.E {
				has = true
				if r.B != nil {
					eff.B = r.B
				}
				if r.I != nil {
					eff.I = r.I
				}
				if r.U != nil {
					eff.U = r.U
				}
				if r.St != nil {
					eff.St = r.St
				}
				if r.C != "" {
					eff.C = r.C
				}
				if r.Size > 0 {
					eff.Size = r.Size
				}
				if r.Font != "" {
					eff.Font = r.Font
				}
				if r.Link != "" {
					eff.Link = r.Link
				}
			}
		}
		eff.S, eff.E = 0, 0
		if !has || cur == nil || !reflect.DeepEqual(*cur, eff) {
			closeSpan()
			cur = nil
		}
		if has && cur == nil {
			e := eff
			cur = &e
			curLink = eff.Link
			fmt.Fprintf(&sb, `<text:span text:style-name="%s">`, style(eff))
			if curLink != "" {
				fmt.Fprintf(&sb, `<text:a xlink:href="%s" xlink:type="simple">`, esc(curLink))
			}
			open = true
		}
		sb.WriteString(esc(string(ch)))
		pos += len(utf16.Encode([]rune{ch}))
	}
	closeSpan()
	return sb.String()
}

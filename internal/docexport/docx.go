package docexport

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"strconv"
	"strings"
)

func xmlText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\t', '\n', '\r':
			b.WriteRune(r)
		default:
			if r < 0x20 || r == 0xFFFE || r == 0xFFFF {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

const (
	nsW   = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"`
	emuIn = 914400
)

type docxOut struct {
	imgs      Images
	rels      []string // relationship elements for document.xml
	media     []packedImage
	fns       []string
	nums      []string // w:num elements for ordered lists
	numCount  int
	body      strings.Builder
	p         Page
	contentIn float64
	docPrID   int
	sections  int
	secs      []Section // the sections after the first
	cur       int       // the section being written
	started   map[int]bool
	newPage   bool // the section being closed began on a new page, after a section break
	marks     bool // write a comment before each top level block, so a save onto a file can tell which blocks the document's own XML is
}

func (d *docxOut) rel(typ, target string, external bool) string {
	id := fmt.Sprintf("rId%d", len(d.rels)+10)
	mode := ""
	if external {
		mode = ` TargetMode="External"`
	}
	d.rels = append(d.rels, fmt.Sprintf(`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s"%s/>`, id, typ, xmlText(target), mode))
	return id
}

func (d *docxOut) rpr(c *Node, bold bool, size float64) string {
	var s strings.Builder
	if bold {
		s.WriteString("<w:b/>")
	}
	for _, m := range c.Marks {
		switch m.Type {
		case "bold":
			if !bold {
				s.WriteString("<w:b/>")
			}
		case "italic":
			s.WriteString("<w:i/>")
		case "underline":
			s.WriteString(`<w:u w:val="single"/>`)
		case "strike":
			s.WriteString("<w:strike/>")
		case "smallCaps":
			s.WriteString("<w:smallCaps/>")
		case "fontWeight":
			// Word has bold and not-bold: 600 and heavier is bold, unless the Bold mark already wrote it
			if w, ok := m.Attrs["w"].(float64); ok && w >= 600 && !bold && !hasMark(c.Marks, "bold") {
				s.WriteString("<w:b/>")
			}
		case "letterSpacing":
			if pt, ok := m.Attrs["pt"].(float64); ok && pt != 0 {
				fmt.Fprintf(&s, `<w:spacing w:val="%d"/>`, int(pt*20))
			}
		case "superscript":
			s.WriteString(`<w:vertAlign w:val="superscript"/>`)
		case "subscript":
			s.WriteString(`<w:vertAlign w:val="subscript"/>`)
		case "code":
			s.WriteString(`<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/>`)
		case "highlight":
			cc := "FFFF00"
			if v := m.str("color"); safeColor(v) {
				cc = strings.ToUpper(v[1:])
			}
			s.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + cc + `"/>`)
		case "textStyle":
			if v := m.str("color"); safeColor(v) {
				s.WriteString(`<w:color w:val="` + strings.ToUpper(v[1:]) + `"/>`)
			}
			if v := strings.TrimSuffix(m.str("fontSize"), "pt"); v != "" {
				if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 400 {
					size = f
				}
			}
			if ff := m.str("fontFamily"); ff != "" {
				f := xmlText(strings.Trim(strings.Split(ff, ",")[0], `" '`))
				s.WriteString(`<w:rFonts w:ascii="` + f + `" w:hAnsi="` + f + `" w:cs="` + f + `"/>`)
			}
		}
	}
	if size > 0 {
		fmt.Fprintf(&s, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, int(size*2), int(size*2))
	}
	if s.Len() == 0 {
		return ""
	}
	return "<w:rPr>" + s.String() + "</w:rPr>"
}

func (d *docxOut) runs(n *Node, bold bool, size float64) string {
	var b strings.Builder
	for _, c := range n.Content {
		switch c.Type {
		case "text":
			if !visible(c) {
				continue
			}
			run := `<w:r>` + d.rpr(c, bold, size) + `<w:t xml:space="preserve">` + xmlText(c.Text) + `</w:t></w:r>`
			if m, ok := c.hasMark("link"); ok && m.str("href") != "" {
				id := d.rel("hyperlink", m.str("href"), true)
				run = `<w:hyperlink r:id="` + id + `">` + run + `</w:hyperlink>`
			}
			b.WriteString(run)
		case "hardBreak":
			b.WriteString(`<w:r><w:br/></w:r>`)
		case "image":
			b.WriteString(d.image(c))
		case "footnote":
			d.fns = append(d.fns, c.str("text"))
			fmt.Fprintf(&b, `<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteReference w:id="%d"/></w:r>`, len(d.fns))
		default:
			b.WriteString(d.runs(c, bold, size))
		}
	}
	return b.String()
}

func (d *docxOut) image(n *Node) string {
	if d.imgs == nil {
		return `<w:r><w:t>[picture]</w:t></w:r>`
	}
	data, ct, ok := d.imgs.Fetch(n.str("src"))
	if !ok {
		return `<w:r><w:t>[picture]</w:t></w:r>`
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return `<w:r><w:t>[picture]</w:t></w:r>`
	}
	wIn := float64(cfg.Width) / 96
	if w := n.str("width"); strings.HasSuffix(w, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(w, "%"), 64); err == nil && pct > 0 && pct <= 100 {
			wIn = d.contentIn * pct / 100
		}
	}
	if wIn > d.contentIn {
		wIn = d.contentIn
	}
	hIn := wIn * float64(cfg.Height) / float64(cfg.Width)
	name := fmt.Sprintf("image%d%s", len(d.media)+1, extFor(ct))
	d.media = append(d.media, packedImage{Name: name, Type: ct, Data: data})
	id := d.rel("image", "media/"+name, false)
	d.docPrID++
	cx, cy := int64(wIn*emuIn), int64(hIn*emuIn)
	pic := fmt.Sprintf(`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic>`, d.docPrID, name, id, cx, cy)
	doc := fmt.Sprintf(`<wp:docPr id="%d" name="Picture %d" descr="%s"/>`, d.docPrID, d.docPrID, xmlText(n.str("alt")))
	if wrap := n.str("wrap"); wrap != "" && wrap != "inline" {
		// a picture that floats keeps floating: text runs around it, over it or under it the way the page set it
		align, wrapEl, behind := "left", `<wp:wrapSquare wrapText="bothSides"/>`, 0
		switch wrap {
		case "right":
			align = "right"
		case "break":
			wrapEl = `<wp:wrapTopAndBottom/>`
			align = "center"
		case "behind":
			wrapEl, behind = `<wp:wrapNone/>`, 1
		case "front":
			wrapEl = `<wp:wrapNone/>`
		}
		return fmt.Sprintf(`<w:r><w:drawing><wp:anchor distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="251658240" behindDoc="%d" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="column"><wp:align>%s</wp:align></wp:positionH><wp:positionV relativeFrom="paragraph"><wp:posOffset>0</wp:posOffset></wp:positionV><wp:extent cx="%d" cy="%d"/><wp:effectExtent l="0" t="0" r="0" b="0"/>%s%s<wp:cNvGraphicFramePr/>%s</wp:anchor></w:drawing></w:r>`,
			behind, align, cx, cy, wrapEl, doc, pic)
	}
	return fmt.Sprintf(`<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/>%s%s%s</wp:inline></w:drawing></w:r>`, cx, cy, doc, `<wp:cNvGraphicFramePr/>`, pic)
}

// the paragraph properties Documents keeps beyond alignment: keep with next, keep lines together, single lines allowed, a border and a shade,
// in the order WordprocessingML wants them (keepNext, keepLines, widowControl, pBdr, shd)
func paraKeep(n *Node) string {
	var s strings.Builder
	if n.flag("keepNext") {
		s.WriteString("<w:keepNext/>")
	}
	if n.flag("keepLines") {
		s.WriteString("<w:keepLines/>")
	}
	if n.flag("singles") {
		s.WriteString(`<w:widowControl w:val="0"/>`)
	}
	return s.String()
}

func paraBox(n *Node) string {
	var s strings.Builder
	if pb, ok := n.Attrs["pb"].(map[string]any); ok {
		sides, _ := pb["s"].(string)
		w, _ := pb["w"].(float64)
		if w <= 0 {
			w = 1
		}
		val := map[string]string{"solid": "single", "dashed": "dashed", "dotted": "dotted"}[fmt.Sprint(pb["k"])]
		if val == "" {
			val = "single"
		}
		col := "000000"
		if c, _ := pb["c"].(string); safeColor(c) {
			col = strings.ToUpper(c[1:])
		}
		pad := int(n.num("ppad", 1))
		if pad < 1 {
			pad = 1
		}
		var edge strings.Builder
		for _, e := range []struct{ k, tag string }{{"t", "top"}, {"l", "left"}, {"b", "bottom"}, {"r", "right"}} {
			if strings.Contains(sides, e.k) {
				fmt.Fprintf(&edge, `<w:%s w:val="%s" w:sz="%d" w:space="%d" w:color="%s"/>`, e.tag, val, int(w*6), pad, col)
			}
		}
		if strings.Contains(sides, "m") {
			fmt.Fprintf(&edge, `<w:between w:val="%s" w:sz="%d" w:space="%d" w:color="%s"/>`, val, int(w*6), pad, col)
		}
		if edge.Len() > 0 {
			s.WriteString("<w:pBdr>" + edge.String() + "</w:pBdr>")
		}
	}
	if c := n.str("pshade"); safeColor(c) {
		s.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + strings.ToUpper(c[1:]) + `"/>`)
	}
	return s.String()
}

func jc(n *Node) string {
	switch n.str("textAlign") {
	case "center":
		return `<w:jc w:val="center"/>`
	case "right":
		return `<w:jc w:val="right"/>`
	case "justify":
		return `<w:jc w:val="both"/>`
	}
	return ""
}

func (d *docxOut) sect(cols int, gap float64, cont bool) string {
	p := d.p
	var s strings.Builder
	s.WriteString("<w:sectPr>")
	hid, fid := "rIdHdr", "rIdFtr"
	if _, ok := OwnText(d.secs, d.cur, false); ok && d.cur > 0 {
		hid = fmt.Sprintf("rIdHdrS%d", d.cur)
	}
	if _, ok := OwnText(d.secs, d.cur, true); ok && d.cur > 0 {
		fid = fmt.Sprintf("rIdFtrS%d", d.cur)
	}
	fmt.Fprintf(&s, `<w:headerReference w:type="default" r:id="%s"/><w:footerReference w:type="default" r:id="%s"/>`, hid, fid)
	if d.cur == 0 && (p.Header.DiffFirst || p.Footer.DiffFirst) {
		s.WriteString(`<w:headerReference w:type="first" r:id="rIdHdrF"/><w:footerReference w:type="first" r:id="rIdFtrF"/>`)
	}
	if p.Header.OddEven || p.Footer.OddEven {
		// a section with a header or footer of its own shows it on every page, as the editor does
		he, fe := "rIdHdrE", "rIdFtrE"
		if hid != "rIdHdr" {
			he = hid
		}
		if fid != "rIdFtr" {
			fe = fid
		}
		fmt.Fprintf(&s, `<w:headerReference w:type="even" r:id="%s"/><w:footerReference w:type="even" r:id="%s"/>`, he, fe)
	}
	if cont && !d.newPage {
		s.WriteString(`<w:type w:val="continuous"/>`)
	}
	orient := ""
	w, h := p.W, p.H
	if p.Landscape {
		orient = ` w:orient="landscape"`
	}
	fmt.Fprintf(&s, `<w:pgSz w:w="%d" w:h="%d"%s/>`, int(w*twip), int(h*twip), orient)
	fmt.Fprintf(&s, `<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="%d" w:footer="%d" w:gutter="0"/>`, int(p.MT*twip), int(p.MR*twip), int(p.MB*twip), int(p.ML*twip), int(p.Header.Margin*twip), int(p.Footer.Margin*twip))
	if d.cur == 0 {
		fmt.Fprintf(&s, `<w:pgNumType w:start="%d"/>`, p.Start)
	} else if d.cur-1 < len(d.secs) && d.secs[d.cur-1].Restart != nil && !d.started[d.cur] {
		fmt.Fprintf(&s, `<w:pgNumType w:start="%d"/>`, *d.secs[d.cur-1].Restart)
	}
	if d.started == nil {
		d.started = map[int]bool{}
	}
	d.started[d.cur] = true
	d.newPage = false
	if cols > 1 {
		fmt.Fprintf(&s, `<w:cols w:num="%d" w:space="%d"/>`, cols, int(gap*twip))
	} else {
		s.WriteString(`<w:cols w:space="720"/>`)
	}
	if d.cur == 0 && (p.Header.DiffFirst || p.Footer.DiffFirst) {
		s.WriteString(`<w:titlePg/>`)
	}
	s.WriteString("</w:sectPr>")
	return s.String()
}

func (d *docxOut) list(n *Node, level int, doc *Node) {
	numID := 1
	kind := n.Type
	if kind == "orderedList" {
		d.numCount++
		numID = 10 + d.numCount
		d.nums = append(d.nums, fmt.Sprintf(`<w:num w:numId="%d"><w:abstractNumId w:val="2"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="%d"/></w:lvlOverride></w:num>`, numID, int(n.num("start", 1))))
	}
	if kind == "taskList" {
		numID = 3
	}
	for _, li := range n.Content {
		first := true
		for _, c := range li.Content {
			switch c.Type {
			case "paragraph":
				if first {
					prefix := ""
					if kind == "taskList" {
						prefix = `<w:r><w:t xml:space="preserve">&#9744; </w:t></w:r>`
						if li.flag("checked") {
							prefix = `<w:r><w:t xml:space="preserve">&#9745; </w:t></w:r>`
						}
					}
					fmt.Fprintf(&d.body, `<w:p><w:pPr><w:pStyle w:val="ListParagraph"/><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>%s</w:pPr>%s%s</w:p>`, level, numID, jc(c), prefix, d.runs(c, false, 0))
				} else {
					fmt.Fprintf(&d.body, `<w:p><w:pPr><w:ind w:left="%d"/>%s</w:pPr>%s</w:p>`, (level+1)*720, jc(c), d.runs(c, false, 0))
				}
				first = false
			case "bulletList", "orderedList", "taskList":
				d.list(c, level+1, doc)
			default:
				d.block(c, doc)
			}
		}
	}
}

func (d *docxOut) block(n *Node, doc *Node) {
	switch n.Type {
	case "paragraph":
		fmt.Fprintf(&d.body, `<w:p><w:pPr>%s%s%s%s</w:pPr>%s</w:p>`, paraKeep(n), paraBox(n), paraSpacing(n), jc(n), d.runs(n, false, 0))
	case "heading":
		lv := int(n.num("level", 1))
		if lv < 1 || lv > 6 {
			lv = 1
		}
		fmt.Fprintf(&d.body, `<w:p><w:pPr><w:pStyle w:val="Heading%d"/>%s%s%s%s</w:pPr>%s</w:p>`, lv, paraKeep(n), paraBox(n), paraSpacing(n), jc(n), d.runs(n, false, 0))
	case "codeBlock":
		for _, l := range strings.Split(plain(n), "\n") {
			fmt.Fprintf(&d.body, `<w:p><w:pPr><w:pStyle w:val="Code"/></w:pPr><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlText(l))
		}
	case "blockquote":
		for _, c := range n.Content {
			if c.Type == "paragraph" {
				fmt.Fprintf(&d.body, `<w:p><w:pPr><w:pStyle w:val="Quote"/>%s</w:pPr>%s</w:p>`, jc(c), d.runs(c, false, 0))
			} else {
				d.block(c, doc)
			}
		}
	case "horizontalRule":
		d.body.WriteString(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="808080"/></w:pBdr></w:pPr></w:p>`)
	case "bulletList", "orderedList", "taskList":
		d.list(n, 0, doc)
	case "table":
		d.table(n, doc)
	case "tableOfContents":
		for _, h := range tocHeadings(doc, n) {
			fmt.Fprintf(&d.body, `<w:p><w:pPr><w:ind w:left="%d"/></w:pPr><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, int(float64(h.level-1)*n.num("indent", 1)*360), xmlText(h.text))
		}
	case "pageBreak":
		if n.flag("section") {
			// the section that ends here is closed with its own page setup and header and footer, and the next one starts on a new page
			d.body.WriteString(`<w:p><w:pPr>` + d.sect(1, 0, d.sections > 0) + `</w:pPr></w:p>`)
			d.sections++
			d.cur++
			d.newPage = true
			return
		}
		d.body.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
	case "columnBreak":
		d.body.WriteString(`<w:p><w:r><w:br w:type="column"/></w:r></w:p>`)
	case "columns":
		// a section break closes what came before, the columns are a section of their own, and a section break after them brings back one column
		d.body.WriteString(`<w:p><w:pPr>` + d.sect(1, 0, d.sections > 0) + `</w:pPr></w:p>`)
		d.sections++
		for _, c := range n.Content {
			d.block(c, doc)
		}
		d.body.WriteString(`<w:p><w:pPr>` + d.sect(int(n.num("count", 2)), n.num("gap", 0.5), true) + `</w:pPr></w:p>`)
		d.sections++
	default:
		for _, c := range n.Content {
			d.block(c, doc)
		}
	}
}

func (d *docxOut) table(n *Node, doc *Node) {
	cols := 0
	for _, r := range n.Content {
		w := 0
		for _, c := range r.Content {
			w += int(c.num("colspan", 1))
		}
		if w > cols {
			cols = w
		}
	}
	if cols == 0 {
		return
	}
	wide := int(d.contentIn*twip) / cols
	// the widths the columns were given: a cell that carries them sets its columns, the rest share what is left of the line
	widths := make([]int, cols)
	for _, r := range n.Content {
		at := 0
		for _, c := range r.Content {
			span := int(c.num("colspan", 1))
			if cw, ok := c.Attrs["colwidth"].([]any); ok && len(cw) == span {
				for i, v := range cw {
					if px, ok := v.(float64); ok && px > 0 && at+i < cols && widths[at+i] == 0 {
						widths[at+i] = int(px * 15)
					}
				}
			}
			at += span
		}
	}
	for i := range widths {
		if widths[i] == 0 {
			widths[i] = wide
		}
	}
	tj := ""
	if a := n.str("talign"); a == "center" || a == "right" {
		tj = `<w:jc w:val="` + a + `"/>`
	}
	tw := `<w:tblW w:w="0" w:type="auto"/>`
	if pc := n.num("twidth", 0); pc >= 10 && pc < 100 {
		tw = fmt.Sprintf(`<w:tblW w:w="%d" w:type="pct"/>`, int(pc*50))
	}
	d.body.WriteString(`<w:tbl><w:tblPr>` + tw + tj + `<w:tblBorders>`)
	for _, e := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		fmt.Fprintf(&d.body, `<w:%s w:val="single" w:sz="4" w:space="0" w:color="808080"/>`, e)
	}
	d.body.WriteString(`</w:tblBorders></w:tblPr><w:tblGrid>`)
	for i := 0; i < cols; i++ {
		fmt.Fprintf(&d.body, `<w:gridCol w:w="%d"/>`, widths[i])
	}
	d.body.WriteString(`</w:tblGrid>`)
	for _, r := range n.Content {
		d.body.WriteString(`<w:tr>`)
		at := 0
		for _, c := range r.Content {
			span := int(c.num("colspan", 1))
			cw := 0
			for i := 0; i < span && at+i < cols; i++ {
				cw += widths[at+i]
			}
			at += span
			pr := fmt.Sprintf(`<w:tcW w:w="%d" w:type="dxa"/>`, cw)
			if span > 1 {
				pr += fmt.Sprintf(`<w:gridSpan w:val="%d"/>`, span)
			}
			if sh := c.str("shade"); safeColor(sh) {
				pr += `<w:shd w:val="clear" w:color="auto" w:fill="` + strings.ToUpper(sh[1:]) + `"/>`
			} else if c.Type == "tableHeader" {
				pr += `<w:shd w:val="clear" w:color="auto" w:fill="F1F3F4"/>`
			}
			if px, ok := c.Attrs["pad"].(float64); ok && px >= 0 {
				tw := int(px * 15)
				pr += fmt.Sprintf(`<w:tcMar><w:top w:w="%d" w:type="dxa"/><w:left w:w="%d" w:type="dxa"/><w:bottom w:w="%d" w:type="dxa"/><w:right w:w="%d" w:type="dxa"/></w:tcMar>`, tw, tw, tw, tw)
			}
			if va := c.str("valign"); va == "middle" || va == "bottom" {
				pr += `<w:vAlign w:val="` + map[string]string{"middle": "center", "bottom": "bottom"}[va] + `"/>`
			}
			d.body.WriteString(`<w:tc><w:tcPr>` + pr + `</w:tcPr>`)
			wrote := false
			for _, p := range c.Content {
				if p.Type == "paragraph" || p.Type == "heading" {
					fmt.Fprintf(&d.body, `<w:p><w:pPr>%s%s%s</w:pPr>%s</w:p>`, paraBox(p), paraSpacing(p), jc(p), d.runs(p, c.Type == "tableHeader", 0))
					wrote = true
				} else {
					d.block(p, doc)
					wrote = true
				}
			}
			if !wrote {
				d.body.WriteString(`<w:p/>`)
			}
			d.body.WriteString(`</w:tc>`)
		}
		d.body.WriteString(`</w:tr>`)
	}
	d.body.WriteString(`</w:tbl><w:p/>`)
}

func fieldXML(tpl string) string {
	// text with {page} and {pages} as Word fields
	var b strings.Builder
	for len(tpl) > 0 {
		i := strings.IndexByte(tpl, '{')
		if i < 0 {
			b.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(tpl) + `</w:t></w:r>`)
			break
		}
		if strings.HasPrefix(tpl[i:], "{pages}") {
			b.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(tpl[:i]) + `</w:t></w:r><w:fldSimple w:instr=" NUMPAGES "><w:r><w:t>1</w:t></w:r></w:fldSimple>`)
			tpl = tpl[i+7:]
		} else if strings.HasPrefix(tpl[i:], "{page}") {
			b.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(tpl[:i]) + `</w:t></w:r><w:fldSimple w:instr=" PAGE "><w:r><w:t>1</w:t></w:r></w:fldSimple>`)
			tpl = tpl[i+6:]
		} else {
			b.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(tpl[:i+1]) + `</w:t></w:r>`)
			tpl = tpl[i+1:]
		}
	}
	return b.String()
}

func hf(tag, align, text string) string {
	j := map[string]string{"left": "left", "center": "center", "right": "right"}[align]
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:` + tag + ` ` + nsW + `><w:p><w:pPr><w:jc w:val="` + j + `"/></w:pPr>` + fieldXML(text) + `</w:p></w:` + tag + `>`
}

// DOCX writes the document as a Word file: styles, lists, tables, pictures, columns, footnotes, headers and footers, page setup.
func DOCX(doc *Node, title string, imgs Images) ([]byte, error) {
	return docxBuild(doc, title, imgs, false)
}

// blockMark is the comment written before the block at the given place of the document when the output is marked, and endMark closes the last one.
func blockMark(i int) string { return fmt.Sprintf("<!--@%d-->", i) }

const endMark = "<!--@end-->"

func docxBuild(doc *Node, title string, imgs Images, marks bool) ([]byte, error) {
	d := &docxOut{imgs: imgs, p: PageOf(doc), secs: Sections(doc), marks: marks}
	d.contentIn = d.p.W - d.p.ML - d.p.MR
	for i, c := range doc.Content {
		if marks {
			d.body.WriteString(blockMark(i))
		}
		d.block(c, doc)
	}
	if marks {
		d.body.WriteString(endMark)
	}
	body := d.body.String() + d.sect(1, 0, d.sections > 0)
	bg := ""
	if d.p.Color != "" {
		bg = `<w:background w:color="` + strings.ToUpper(d.p.Color[1:]) + `"/>`
	}
	documentXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document ` + nsW + `>` + bg + `<w:body>` + body + `</w:body></w:document>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}
	types := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/><Default Extension="jpg" ContentType="image/jpeg"/><Default Extension="gif" ContentType="image/gif"/><Default Extension="webp" ContentType="image/webp"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/><Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/><Override PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/>`
	for _, part := range []string{"header", "footer"} {
		for _, suf := range []string{"", "F", "E"} {
			types += `<Override PartName="/word/` + part + suf + `.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.` + part + `+xml"/>`
		}
	}
	for i := 1; i <= len(d.secs); i++ {
		for _, part := range []string{"header", "footer"} {
			if _, ok := OwnText(d.secs, i, part == "footer"); ok {
				types += fmt.Sprintf(`<Override PartName="/word/%sS%d.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.%s+xml"/>`, part, i, part)
			}
		}
	}
	types += `<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`
	if err := put("[Content_Types].xml", types); err != nil {
		return nil, err
	}
	if err := put("_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`); err != nil {
		return nil, err
	}
	if err := put("docProps/core.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+xmlText(title)+`</dc:title></cp:coreProperties>`); err != nil {
		return nil, err
	}
	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rIdSt" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="rIdNum" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering" Target="numbering.xml"/><Relationship Id="rIdSet" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings" Target="settings.xml"/><Relationship Id="rIdFn" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footnotes" Target="footnotes.xml"/>`
	for id, f := range map[string]string{"rIdHdr": "header", "rIdFtr": "footer"} {
		rels += `<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/` + f + `" Target="` + f + `.xml"/>`
	}
	for id, f := range map[string]string{"rIdHdrF": "header", "rIdFtrF": "footer"} {
		rels += `<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/` + f + `" Target="` + f + `F.xml"/>`
	}
	for id, f := range map[string]string{"rIdHdrE": "header", "rIdFtrE": "footer"} {
		rels += `<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/` + f + `" Target="` + f + `E.xml"/>`
	}
	for i := 1; i <= len(d.secs); i++ {
		for _, part := range []string{"header", "footer"} {
			if _, ok := OwnText(d.secs, i, part == "footer"); ok {
				id := map[string]string{"header": "rIdHdrS", "footer": "rIdFtrS"}[part]
				rels += fmt.Sprintf(`<Relationship Id="%s%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%sS%d.xml"/>`, id, i, part, part, i)
			}
		}
	}
	rels += strings.Join(d.rels, "") + `</Relationships>`
	if err := put("word/_rels/document.xml.rels", rels); err != nil {
		return nil, err
	}
	if err := put("word/document.xml", documentXML); err != nil {
		return nil, err
	}
	if err := put("word/styles.xml", docxStyles); err != nil {
		return nil, err
	}
	if err := put("word/numbering.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:numbering `+nsW+`>`+docxNumbering+strings.Join(d.nums, "")+`</w:numbering>`); err != nil {
		return nil, err
	}
	settings := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:settings ` + nsW + `>`
	if d.p.Header.OddEven || d.p.Footer.OddEven {
		settings += `<w:evenAndOddHeaders/>`
	}
	if d.p.Color != "" {
		settings += `<w:displayBackgroundShape/>`
	}
	settings += `<w:footnotePr><w:footnote w:id="-1"/><w:footnote w:id="0"/></w:footnotePr></w:settings>`
	if err := put("word/settings.xml", settings); err != nil {
		return nil, err
	}
	fn := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:footnotes ` + nsW + `><w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote><w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>`
	for i, t := range d.fns {
		fn += fmt.Sprintf(`<w:footnote w:id="%d"><w:p><w:pPr><w:pStyle w:val="FootnoteText"/></w:pPr><w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteRef/></w:r><w:r><w:t xml:space="preserve"> %s</w:t></w:r></w:p></w:footnote>`, i+1, xmlText(t))
	}
	fn += `</w:footnotes>`
	if err := put("word/footnotes.xml", fn); err != nil {
		return nil, err
	}
	for _, kind := range []struct{ tag, file string }{{"hdr", "header"}, {"ftr", "footer"}} {
		b := d.p.Header
		if kind.tag == "ftr" {
			b = d.p.Footer
		}
		even := b.Text
		if b.OddEven {
			even = b.Even
		}
		if err := put("word/"+kind.file+".xml", hf(kind.tag, b.Align, b.Text)); err != nil {
			return nil, err
		}
		first := b.Text
		if b.DiffFirst {
			first = b.First
		}
		if err := put("word/"+kind.file+"F.xml", hf(kind.tag, b.Align, first)); err != nil {
			return nil, err
		}
		if err := put("word/"+kind.file+"E.xml", hf(kind.tag, b.Align, even)); err != nil {
			return nil, err
		}
	}
	for i := 1; i <= len(d.secs); i++ {
		for _, kind := range []struct{ tag, file string }{{"hdr", "header"}, {"ftr", "footer"}} {
			if t, ok := OwnText(d.secs, i, kind.file == "footer"); ok {
				b := d.p.Header
				if kind.tag == "ftr" {
					b = d.p.Footer
				}
				if err := put(fmt.Sprintf("word/%sS%d.xml", kind.file, i), hf(kind.tag, b.Align, t)); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, m := range d.media {
		if err := put("word/media/"+m.Name, string(m.Data)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const docxNumbering = `<w:abstractNum w:abstractNumId="1"><w:multiLevelType w:val="hybridMultilevel"/>` +
	`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="&#8226;"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr></w:lvl>` +
	`<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="o"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="1440" w:hanging="360"/></w:pPr></w:lvl>` +
	`<w:lvl w:ilvl="2"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="&#9642;"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="2160" w:hanging="360"/></w:pPr></w:lvl></w:abstractNum>` +
	`<w:abstractNum w:abstractNumId="2"><w:multiLevelType w:val="hybridMultilevel"/>` +
	`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr></w:lvl>` +
	`<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="lowerLetter"/><w:lvlText w:val="%2."/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="1440" w:hanging="360"/></w:pPr></w:lvl>` +
	`<w:lvl w:ilvl="2"><w:start w:val="1"/><w:numFmt w:val="lowerRoman"/><w:lvlText w:val="%3."/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="2160" w:hanging="360"/></w:pPr></w:lvl></w:abstractNum>` +
	`<w:num w:numId="1"><w:abstractNumId w:val="1"/></w:num><w:num w:numId="3"><w:abstractNumId w:val="1"/></w:num>`

const docxStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:styles ` + nsW + `><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Arial" w:hAnsi="Arial" w:cs="Arial"/><w:sz w:val="22"/><w:szCs w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
	`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="360" w:after="120"/><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:sz w:val="40"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="320" w:after="100"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:b/><w:sz w:val="32"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="280" w:after="80"/><w:outlineLvl w:val="2"/></w:pPr><w:rPr><w:b/><w:sz w:val="28"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading4"><w:name w:val="heading 4"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:outlineLvl w:val="3"/></w:pPr><w:rPr><w:b/><w:sz w:val="24"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading5"><w:name w:val="heading 5"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:outlineLvl w:val="4"/></w:pPr><w:rPr><w:b/><w:sz w:val="22"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading6"><w:name w:val="heading 6"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:outlineLvl w:val="5"/></w:pPr><w:rPr><w:b/><w:sz w:val="20"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="60"/><w:contextualSpacing/></w:pPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Quote"><w:name w:val="Quote"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:left="720"/></w:pPr><w:rPr><w:i/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Code"><w:name w:val="Code"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="0"/></w:pPr><w:rPr><w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/><w:sz w:val="20"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="FootnoteText"><w:name w:val="footnote text"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:rPr><w:sz w:val="20"/></w:rPr></w:style>` +
	`<w:style w:type="character" w:styleId="FootnoteReference"><w:name w:val="footnote reference"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style></w:styles>`

func hasMark(ms []Mark, t string) bool {
	for _, m := range ms {
		if m.Type == t {
			return true
		}
	}
	return false
}

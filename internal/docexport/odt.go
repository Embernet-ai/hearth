package docexport

import (
	"archive/zip"
	"bytes"
	"fmt"
	"hash/crc32"
	"image"
	"io"
	"sort"
	"strconv"
	"strings"
)

const odtMime = "application/vnd.oasis.opendocument.text"

type odtOut struct {
	imgs           Images
	media          []packedImage
	styles         map[string]string // key to style name
	order          []string
	p              Page
	contentI       float64
	body           strings.Builder
	secs           int
	sectionN       int // section breaks met so far
	sectionStyles  []string
	sectionMasters []string
	sectionList    []Section
	lists          int
	tables         int
	fn             int
}

func (o *odtOut) textStyle(c *Node, bold bool, size float64) string {
	var props []string
	if bold {
		props = append(props, `fo:font-weight="bold"`)
	}
	for _, m := range c.Marks {
		switch m.Type {
		case "bold":
			props = append(props, `fo:font-weight="bold"`)
		case "italic":
			props = append(props, `fo:font-style="italic"`)
		case "underline":
			props = append(props, `style:text-underline-style="solid" style:text-underline-width="auto" style:text-underline-color="font-color"`)
		case "strike":
			props = append(props, `style:text-line-through-style="solid"`)
		case "smallCaps":
			props = append(props, `fo:font-variant="small-caps"`)
		case "fontWeight":
			if w, ok := m.Attrs["w"].(float64); ok && w >= 100 && w <= 900 && !hasMark(c.Marks, "bold") {
				props = append(props, fmt.Sprintf(`fo:font-weight="%d"`, int(w)))
			}
		case "superscript":
			props = append(props, `style:text-position="super 58%"`)
		case "subscript":
			props = append(props, `style:text-position="sub 58%"`)
		case "code":
			props = append(props, `style:font-name="Courier New" fo:font-family="'Courier New'"`)
		case "highlight":
			cc := "#ffff00"
			if v := m.str("color"); safeColor(v) {
				cc = v
			}
			props = append(props, `fo:background-color="`+cc+`"`)
		case "textStyle":
			if v := m.str("color"); safeColor(v) {
				props = append(props, `fo:color="`+v+`"`)
			}
			if v := strings.TrimSuffix(m.str("fontSize"), "pt"); v != "" {
				if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 400 {
					size = f
				}
			}
			if ff := m.str("fontFamily"); ff != "" {
				f := xmlText(strings.Trim(strings.Split(ff, ",")[0], `" '`))
				props = append(props, `style:font-name="`+f+`" fo:font-family="'`+f+`'"`)
			}
		}
	}
	if size > 0 {
		props = append(props, fmt.Sprintf(`fo:font-size="%gpt"`, size))
	}
	if len(props) == 0 {
		return ""
	}
	sort.Strings(props)
	key := strings.Join(props, " ")
	if name, ok := o.styles["T"+key]; ok {
		return name
	}
	name := fmt.Sprintf("T%d", len(o.order)+1)
	o.styles["T"+key] = name
	o.order = append(o.order, fmt.Sprintf(`<style:style style:name="%s" style:family="text"><style:text-properties %s/></style:style>`, name, key))
	return name
}

func (o *odtOut) runs(n *Node, bold bool, size float64) string {
	var b strings.Builder
	for _, c := range n.Content {
		switch c.Type {
		case "text":
			if !visible(c) {
				continue
			}
			t := xmlText(c.Text)
			t = strings.ReplaceAll(t, "\t", "<text:tab/>")
			t = strings.ReplaceAll(t, "  ", " <text:s/>")
			if st := o.textStyle(c, bold, size); st != "" {
				t = `<text:span text:style-name="` + st + `">` + t + `</text:span>`
			}
			if m, ok := c.hasMark("link"); ok && m.str("href") != "" {
				t = `<text:a xlink:type="simple" xlink:href="` + xmlText(m.str("href")) + `">` + t + `</text:a>`
			}
			b.WriteString(t)
		case "hardBreak":
			b.WriteString("<text:line-break/>")
		case "image":
			b.WriteString(o.image(c))
		case "footnote":
			o.fn++
			fmt.Fprintf(&b, `<text:note text:id="ftn%d" text:note-class="footnote"><text:note-citation>%d</text:note-citation><text:note-body><text:p text:style-name="Footnote">%s</text:p></text:note-body></text:note>`, o.fn, o.fn, xmlText(c.str("text")))
		default:
			b.WriteString(o.runs(c, bold, size))
		}
	}
	return b.String()
}

func (o *odtOut) image(n *Node) string {
	if o.imgs == nil {
		return "[picture]"
	}
	data, ct, ok := o.imgs.Fetch(n.str("src"))
	if !ok {
		return "[picture]"
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width == 0 {
		return "[picture]"
	}
	w := float64(cfg.Width) / 96
	if s := n.str("width"); strings.HasSuffix(s, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64); err == nil && pct > 0 && pct <= 100 {
			w = o.contentI * pct / 100
		}
	}
	if w > o.contentI {
		w = o.contentI
	}
	h := w * float64(cfg.Height) / float64(cfg.Width)
	name := fmt.Sprintf("image%d%s", len(o.media)+1, extFor(ct))
	o.media = append(o.media, packedImage{Name: name, Type: ct, Data: data})
	return fmt.Sprintf(`<draw:frame draw:name="%s" text:anchor-type="as-char" svg:width="%.3fin" svg:height="%.3fin"><draw:image xlink:href="Pictures/%s" xlink:type="simple" xlink:show="embed" xlink:actuate="onLoad"/><svg:desc>%s</svg:desc></draw:frame>`, name, w, h, name, xmlText(n.str("alt")))
}

func odtAlign(n *Node) string {
	switch n.str("textAlign") {
	case "center":
		return "Pc"
	case "right":
		return "Pr"
	case "justify":
		return "Pj"
	}
	return "Standard"
}

func (o *odtOut) block(n *Node, doc *Node) {
	w := &o.body
	switch n.Type {
	case "paragraph":
		fmt.Fprintf(w, `<text:p text:style-name="%s">%s</text:p>`, odtAlign(n), o.runs(n, false, 0))
	case "heading":
		lv := int(n.num("level", 1))
		if lv < 1 || lv > 6 {
			lv = 1
		}
		fmt.Fprintf(w, `<text:h text:style-name="Heading_20_%d" text:outline-level="%d">%s</text:h>`, lv, lv, o.runs(n, false, 0))
	case "codeBlock":
		for _, l := range strings.Split(plain(n), "\n") {
			fmt.Fprintf(w, `<text:p text:style-name="Code">%s</text:p>`, strings.ReplaceAll(xmlText(l), "  ", " <text:s/>"))
		}
	case "blockquote":
		for _, c := range n.Content {
			if c.Type == "paragraph" {
				fmt.Fprintf(w, `<text:p text:style-name="Quote">%s</text:p>`, o.runs(c, false, 0))
			} else {
				o.block(c, doc)
			}
		}
	case "horizontalRule":
		w.WriteString(`<text:p text:style-name="Rule"/>`)
	case "bulletList", "orderedList", "taskList":
		o.list(n, doc)
	case "table":
		o.table(n, doc)
	case "tableOfContents":
		for _, h := range tocHeadings(doc, n) {
			fmt.Fprintf(w, `<text:p text:style-name="Standard">%s%s</text:p>`, strings.Repeat("<text:s text:c=\"4\"/>", h.level-1), xmlText(h.text))
		}
	case "pageBreak":
		if n.flag("section") {
			// the paragraph that opens the next section starts a page on that section's own master page (its header and footer) and may restart the page count
			o.sectionN++
			i := o.sectionN
			_, hOwn := OwnText(o.sectionList, i, false)
			_, fOwn := OwnText(o.sectionList, i, true)
			own := o.sectionList[i-1]
			props := ""
			if own.Header != nil || own.Footer != nil {
				o.sectionMasters = append(o.sectionMasters, fmt.Sprintf(`<style:master-page style:name="Sec%d" style:page-layout-name="Mpm1">`, i)+o.sectionBars(i)+`</style:master-page>`)
				props = fmt.Sprintf(` style:master-page-name="Sec%d"`, i)
			} else if hOwn || fOwn {
				props = fmt.Sprintf(` style:master-page-name="Sec%d"`, o.lastMaster(i))
			}
			if own.Restart != nil {
				props += fmt.Sprintf(` style:page-number="%d"`, *own.Restart)
			}
			if props == "" {
				w.WriteString(`<text:p text:style-name="PageBreak"/>`)
				return
			}
			o.order = append(o.order, fmt.Sprintf(`<style:style style:name="SecStart%d" style:family="paragraph" style:parent-style-name="Standard"><style:paragraph-properties fo:break-before="page"%s/></style:style>`, i, props))
			fmt.Fprintf(w, `<text:p text:style-name="SecStart%d"/>`, i)
			return
		}
		w.WriteString(`<text:p text:style-name="PageBreak"/>`)
	case "columnBreak":
		w.WriteString(`<text:p text:style-name="ColumnBreak"/>`)
	case "columns":
		o.secs++
		name := fmt.Sprintf("Sect%d", o.secs)
		line := ""
		if n.flag("line") {
			line = `<style:column-sep style:width="0.0069in" style:color="#5f6368" style:height="100%" style:style="solid"/>`
		}
		cols := int(n.num("count", 2))
		colXML := ""
		for i := 0; i < cols; i++ {
			colXML += `<style:column style:rel-width="1*" fo:start-indent="0in" fo:end-indent="0in"/>`
		}
		o.order = append(o.order, fmt.Sprintf(`<style:style style:name="%s" style:family="section"><style:section-properties text:dont-balance-text-columns="false"><style:columns fo:column-count="%d" fo:column-gap="%gin">%s%s</style:columns></style:section-properties></style:style>`, name, cols, n.num("gap", 0.5), line, colXML))
		fmt.Fprintf(w, `<text:section text:style-name="%s" text:name="%s">`, name, name)
		for _, c := range n.Content {
			o.block(c, doc)
		}
		w.WriteString(`</text:section>`)
	default:
		for _, c := range n.Content {
			o.block(c, doc)
		}
	}
}

func (o *odtOut) list(n *Node, doc *Node) {
	o.lists++
	style := "LB"
	if n.Type == "orderedList" {
		style = "LN"
	}
	w := &o.body
	fmt.Fprintf(w, `<text:list text:style-name="%s">`, style)
	for _, li := range n.Content {
		start := ""
		if n.Type == "orderedList" && n == li {
			start = ""
		}
		w.WriteString(`<text:list-item` + start + `>`)
		first := true
		for _, c := range li.Content {
			if c.Type == "paragraph" {
				prefix := ""
				if n.Type == "taskList" && first {
					prefix = "&#9744; "
					if li.flag("checked") {
						prefix = "&#9745; "
					}
				}
				fmt.Fprintf(w, `<text:p text:style-name="%s">%s%s</text:p>`, odtAlign(c), prefix, o.runs(c, false, 0))
			} else {
				o.block(c, doc)
			}
			first = false
		}
		w.WriteString(`</text:list-item>`)
	}
	w.WriteString(`</text:list>`)
}

func (o *odtOut) table(n *Node, doc *Node) {
	cols := 0
	for _, r := range n.Content {
		c := 0
		for _, x := range r.Content {
			c += int(x.num("colspan", 1))
		}
		if c > cols {
			cols = c
		}
	}
	if cols == 0 {
		return
	}
	o.tables++
	name := fmt.Sprintf("Tbl%d", o.tables)
	o.order = append(o.order, fmt.Sprintf(`<style:style style:name="%s" style:family="table"><style:table-properties style:width="%.3fin" table:align="left"/></style:style>`, name, o.contentI))
	w := &o.body
	fmt.Fprintf(w, `<table:table table:name="%s" table:style-name="%s"><table:table-column table:number-columns-repeated="%d"/>`, name, name, cols)
	for _, r := range n.Content {
		w.WriteString(`<table:table-row>`)
		for _, c := range r.Content {
			span := ""
			if cs := int(c.num("colspan", 1)); cs > 1 {
				span = fmt.Sprintf(` table:number-columns-spanned="%d"`, cs)
			}
			st := "Cell"
			if c.Type == "tableHeader" {
				st = "CellHead"
			}
			fmt.Fprintf(w, `<table:table-cell table:style-name="%s" office:value-type="string"%s>`, st, span)
			wrote := false
			for _, p := range c.Content {
				if p.Type == "paragraph" || p.Type == "heading" {
					fmt.Fprintf(w, `<text:p text:style-name="%s">%s</text:p>`, odtAlign(p), o.runs(p, c.Type == "tableHeader", 0))
				} else {
					o.block(p, doc)
				}
				wrote = true
			}
			if !wrote {
				w.WriteString(`<text:p/>`)
			}
			w.WriteString(`</table:table-cell>`)
			for i := 1; i < int(c.num("colspan", 1)); i++ {
				w.WriteString(`<table:covered-table-cell/>`)
			}
		}
		w.WriteString(`</table:table-row>`)
	}
	w.WriteString(`</table:table>`)
}

func odtBar(tag string, b Bar, which string, pageTotal bool) string {
	text := b.Text
	switch which {
	case "first":
		text = b.First
	case "left":
		text = b.Even
	}
	st := map[string]string{"left": "Standard", "center": "Pc", "right": "Pr"}[b.Align]
	s := strings.NewReplacer("{page}", "\x00P\x00", "{pages}", "\x00N\x00").Replace(xmlText(text))
	s = strings.ReplaceAll(s, "\x00P\x00", "<text:page-number text:select-page=\"current\">1</text:page-number>")
	s = strings.ReplaceAll(s, "\x00N\x00", "<text:page-count>1</text:page-count>")
	return fmt.Sprintf(`<style:%s><text:p text:style-name="%s">%s</text:p></style:%s>`, tag, st, s, tag)
}

// sectionBars is the header and footer of section i: its own, or the nearest earlier one it is linked to, or the document's.
func (o *odtOut) sectionBars(i int) string {
	h, f := o.p.Header, o.p.Footer
	if t, ok := OwnText(o.sectionList, i, false); ok {
		h.Text, h.DiffFirst, h.OddEven = t, false, false
	}
	if t, ok := OwnText(o.sectionList, i, true); ok {
		f.Text, f.DiffFirst, f.OddEven = t, false, false
	}
	return odtBar("header", h, "", false) + odtBar("footer", f, "", false)
}

// lastMaster is the master page a section that has no header or footer of its own carries on with: the one of the nearest earlier section that made one.
func (o *odtOut) lastMaster(i int) int {
	for k := i - 1; k >= 1; k-- {
		if o.sectionList[k-1].Header != nil || o.sectionList[k-1].Footer != nil {
			return k
		}
	}
	return 0
}

// ODT writes the document as an OpenDocument text file.
func ODT(doc *Node, title string, imgs Images) ([]byte, error) {
	o := &odtOut{imgs: imgs, styles: map[string]string{}, p: PageOf(doc), sectionList: Sections(doc)}
	o.contentI = o.p.W - o.p.ML - o.p.MR
	for _, c := range doc.Content {
		o.block(c, doc)
	}
	ns := `xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:meta="urn:oasis:names:tc:opendocument:xmlns:meta:1.0"`
	content := `<?xml version="1.0" encoding="UTF-8"?><office:document-content ` + ns + ` office:version="1.2"><office:automatic-styles>` + strings.Join(o.order, "") + `</office:automatic-styles><office:body><office:text>` + o.body.String() + `</office:text></office:body></office:document-content>`
	p := o.p
	orient := "portrait"
	if p.Landscape {
		orient = "landscape"
	}
	bg := ""
	if p.Color != "" {
		bg = ` fo:background-color="` + p.Color + `"`
	}
	hdrs, ftrs := "", ""
	master := `<style:master-page style:name="Standard" style:page-layout-name="Mpm1">`
	_ = hdrs
	_ = ftrs
	master += odtBar("header", p.Header, "", false) + odtBar("footer", p.Footer, "", false)
	if p.Header.DiffFirst || p.Footer.DiffFirst {
		master += odtBar("header-first", p.Header, "first", false) + odtBar("footer-first", p.Footer, "first", false)
	}
	if p.Header.OddEven || p.Footer.OddEven {
		master += odtBar("header-left", p.Header, "left", false) + odtBar("footer-left", p.Footer, "left", false)
	}
	master += `</style:master-page>` + strings.Join(o.sectionMasters, "")
	paraStyle := func(name, extra string) string {
		return fmt.Sprintf(`<style:style style:name="%s" style:family="paragraph" style:parent-style-name="Standard">%s</style:style>`, name, extra)
	}
	head := func(i int, size string) string {
		return fmt.Sprintf(`<style:style style:name="Heading_20_%d" style:display-name="Heading %d" style:family="paragraph" style:parent-style-name="Standard" style:next-style-name="Standard" style:default-outline-level="%d"><style:paragraph-properties fo:margin-top="0.17in" fo:margin-bottom="0.08in" fo:keep-with-next="always"/><style:text-properties fo:font-size="%s" fo:font-weight="bold"/></style:style>`, i, i, i, size)
	}
	listStyle := func(name, kind string) string {
		var s strings.Builder
		fmt.Fprintf(&s, `<text:list-style style:name="%s">`, name)
		for lv := 1; lv <= 3; lv++ {
			ind := float64(lv) * 0.5
			if kind == "bullet" {
				fmt.Fprintf(&s, `<text:list-level-style-bullet text:level="%d" text:bullet-char="&#8226;"><style:list-level-properties text:list-level-position-and-space-mode="label-alignment"><style:list-level-label-alignment text:label-followed-by="listtab" text:list-tab-stop-position="%gin" fo:text-indent="-0.25in" fo:margin-left="%gin"/></style:list-level-properties></text:list-level-style-bullet>`, lv, ind, ind)
			} else {
				fmt.Fprintf(&s, `<text:list-level-style-number text:level="%d" style:num-suffix="." style:num-format="1"><style:list-level-properties text:list-level-position-and-space-mode="label-alignment"><style:list-level-label-alignment text:label-followed-by="listtab" text:list-tab-stop-position="%gin" fo:text-indent="-0.25in" fo:margin-left="%gin"/></style:list-level-properties></text:list-level-style-number>`, lv, ind, ind)
			}
		}
		s.WriteString(`</text:list-style>`)
		return s.String()
	}
	styles := `<?xml version="1.0" encoding="UTF-8"?><office:document-styles ` + ns + ` office:version="1.2"><office:styles>` +
		`<style:default-style style:family="paragraph"><style:text-properties style:font-name="Arial" fo:font-size="11pt" fo:font-family="Arial"/></style:default-style>` +
		`<style:style style:name="Standard" style:family="paragraph"><style:paragraph-properties fo:margin-bottom="0.08in" fo:line-height="115%"/></style:style>` +
		paraStyle("Pc", `<style:paragraph-properties fo:text-align="center"/>`) + paraStyle("Pr", `<style:paragraph-properties fo:text-align="end"/>`) + paraStyle("Pj", `<style:paragraph-properties fo:text-align="justify"/>`) +
		paraStyle("Quote", `<style:paragraph-properties fo:margin-left="0.5in"/><style:text-properties fo:font-style="italic"/>`) +
		paraStyle("Code", `<style:paragraph-properties fo:margin-bottom="0in"/><style:text-properties style:font-name="Courier New" fo:font-family="'Courier New'" fo:font-size="10pt"/>`) +
		paraStyle("Footnote", `<style:paragraph-properties fo:margin-bottom="0in"/><style:text-properties fo:font-size="10pt"/>`) +
		paraStyle("Rule", `<style:paragraph-properties fo:border-bottom="0.5pt solid #808080"/>`) +
		paraStyle("PageBreak", `<style:paragraph-properties fo:break-after="page"/>`) + paraStyle("ColumnBreak", `<style:paragraph-properties fo:break-after="column"/>`) +
		head(1, "20pt") + head(2, "16pt") + head(3, "14pt") + head(4, "12pt") + head(5, "11pt") + head(6, "10pt") +
		`<style:style style:name="Cell" style:family="table-cell"><style:table-cell-properties fo:padding="0.04in" fo:border="0.5pt solid #808080"/></style:style>` +
		`<style:style style:name="CellHead" style:family="table-cell"><style:table-cell-properties fo:padding="0.04in" fo:border="0.5pt solid #808080" fo:background-color="#f1f3f4"/></style:style>` +
		listStyle("LB", "bullet") + listStyle("LN", "number") +
		`</office:styles><office:automatic-styles><style:page-layout style:name="Mpm1"><style:page-layout-properties fo:page-width="` + fmt.Sprintf("%.3fin", p.W) + `" fo:page-height="` + fmt.Sprintf("%.3fin", p.H) + `" style:print-orientation="` + orient + `" fo:margin-top="` + fmt.Sprintf("%.3fin", p.MT) + `" fo:margin-bottom="` + fmt.Sprintf("%.3fin", p.MB) + `" fo:margin-left="` + fmt.Sprintf("%.3fin", p.ML) + `" fo:margin-right="` + fmt.Sprintf("%.3fin", p.MR) + `" style:first-page-number="` + fmt.Sprint(p.Start) + `"` + bg + `/><style:header-style/><style:footer-style/></style:page-layout></office:automatic-styles><office:master-styles>` + master + `</office:master-styles></office:document-styles>`
	// footnotes carry no style definition of their own beyond Footnote
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mw, err := zw.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(odtMime)), CompressedSize64: uint64(len(odtMime)), UncompressedSize64: uint64(len(odtMime))})
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(mw, odtMime); err != nil {
		return nil, err
	}
	put := func(name, c string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, c)
		return err
	}
	man := `<?xml version="1.0" encoding="UTF-8"?><manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2"><manifest:file-entry manifest:full-path="/" manifest:media-type="` + odtMime + `"/><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/><manifest:file-entry manifest:full-path="styles.xml" manifest:media-type="text/xml"/><manifest:file-entry manifest:full-path="meta.xml" manifest:media-type="text/xml"/>`
	for _, m := range o.media {
		man += `<manifest:file-entry manifest:full-path="Pictures/` + m.Name + `" manifest:media-type="` + m.Type + `"/>`
	}
	man += `</manifest:manifest>`
	for _, e := range []struct{ n, c string }{
		{"content.xml", content}, {"styles.xml", styles},
		{"meta.xml", `<?xml version="1.0" encoding="UTF-8"?><office:document-meta ` + ns + ` office:version="1.2"><office:meta><dc:title>` + xmlText(title) + `</dc:title></office:meta></office:document-meta>`},
		{"META-INF/manifest.xml", man},
	} {
		if err := put(e.n, e.c); err != nil {
			return nil, err
		}
	}
	for _, m := range o.media {
		if err := put("Pictures/"+m.Name, string(m.Data)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

package docexport

import (
	"bytes"
	"fmt"
	"image"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

type pdfOut struct {
	pdf    *fpdf.Fpdf
	p      Page
	imgs   Images
	left   float64
	nImg   int
	fnList []string
	// nextSection says the page about to start begins a new section
	nextSection func()
}

func hexRGBs(c string) (int, int, int, bool) {
	if !safeColor(c) {
		return 0, 0, 0, false
	}
	var r, g, b int
	if _, err := fmt.Sscanf(c[1:], "%02x%02x%02x", &r, &g, &b); err != nil {
		return 0, 0, 0, false
	}
	return r, g, b, true
}

func (o *pdfOut) style(c *Node, bold bool, size float64) (family, style string, sz float64, color [3]int, link string) {
	family, sz = "Go", size
	if sz == 0 {
		sz = 11
	}
	for _, m := range c.Marks {
		switch m.Type {
		case "bold":
			bold = true
		case "italic":
			style += "I"
		case "underline":
			style += "U"
		case "code":
			family = "GoMono"
		case "superscript", "subscript":
			sz = sz * 0.7
		case "link":
			link = m.str("href")
			color = [3]int{26, 115, 232}
			style += "U"
		case "textStyle":
			if r, g, b, ok := hexRGBs(m.str("color")); ok {
				color = [3]int{r, g, b}
			}
			if v := strings.TrimSuffix(m.str("fontSize"), "pt"); v != "" {
				if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 400 {
					sz = f
				}
			}
		}
	}
	if bold {
		style = "B" + style
	}
	return
}

// printable keeps what the PDF fonts can draw; the Go fonts cover Latin, Greek and Cyrillic, and anything else becomes a question mark.
func printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == '\n' || r >= 0x20 && r < 0x3000 || r >= 0xFF00 && r < 0xFFF0:
			b.WriteRune(r)
		case r >= 0x3000:
			b.WriteRune('?')
		}
	}
	return b.String()
}

func (o *pdfOut) runs(n *Node, bold bool, size float64) {
	pdf := o.pdf
	for _, c := range n.Content {
		switch c.Type {
		case "text":
			if !visible(c) {
				continue
			}
			fam, st, sz, col, link := o.style(c, bold, size)
			pdf.SetFont(fam, st, sz)
			pdf.SetTextColor(col[0], col[1], col[2])
			t := printable(c.Text)
			if link != "" {
				pdf.WriteLinkString(sz*1.4, t, link)
			} else {
				pdf.Write(sz*1.4, t)
			}
		case "hardBreak":
			pdf.Ln(-1)
		case "image":
			o.image(c)
		case "footnote":
			o.fnList = append(o.fnList, c.str("text"))
			pdf.SetFont("Go", "", 7)
			pdf.SetTextColor(26, 115, 232)
			pdf.Write(8, fmt.Sprint(len(o.fnList)))
		default:
			o.runs(c, bold, size)
		}
	}
	pdf.SetTextColor(0, 0, 0)
}

func (o *pdfOut) image(n *Node) {
	if o.imgs == nil {
		return
	}
	data, ct, ok := o.imgs.Fetch(n.str("src"))
	if !ok {
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width == 0 {
		return
	}
	typ := map[string]string{"image/png": "PNG", "image/jpeg": "JPG", "image/gif": "GIF"}[ct]
	if typ == "" {
		return
	}
	pdf := o.pdf
	pageW, _ := pdf.GetPageSize()
	l, _, r, _ := pdf.GetMargins()
	avail := pageW - l - r - (o.left - l)
	w := float64(cfg.Width) * 0.75
	if s := n.str("width"); strings.HasSuffix(s, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64); err == nil && pct > 0 && pct <= 100 {
			w = avail * pct / 100
		}
	}
	if w > avail {
		w = avail
	}
	h := w * float64(cfg.Height) / float64(cfg.Width)
	_, ph := pdf.GetPageSize()
	_, _, _, bm := pdf.GetMargins()
	if pdf.GetY()+h > ph-bm {
		pdf.AddPage()
	}
	o.nImg++
	name := fmt.Sprintf("img%d", o.nImg)
	pdf.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: typ}, bytes.NewReader(data))
	if pdf.Err() {
		pdf.ClearError()
		return
	}
	pdf.ImageOptions(name, pdf.GetX(), pdf.GetY(), w, h, false, fpdf.ImageOptions{ImageType: typ}, 0, "")
	pdf.SetY(pdf.GetY() + h + 4)
	pdf.SetX(o.left)
}

func (o *pdfOut) plainBlock(n *Node, bold bool, size float64) string {
	return printable(plain(n))
}

func (o *pdfOut) para(n *Node, bold bool, size float64) {
	pdf := o.pdf
	pdf.SetX(o.left)
	a := n.str("textAlign")
	if a == "center" || a == "right" || a == "justify" {
		// aligned text is drawn as one run in the style of its first words
		fam, st, sz, col, _ := "Go", "", size, [3]int{}, ""
		for _, c := range n.Content {
			if c.Type == "text" {
				fam, st, sz, col, _ = o.style(c, bold, size)
				break
			}
		}
		if sz == 0 {
			sz = 11
		}
		pdf.SetFont(fam, st, sz)
		pdf.SetTextColor(col[0], col[1], col[2])
		al := map[string]string{"center": "C", "right": "R", "justify": "J"}[a]
		pdf.MultiCell(0, sz*1.4, o.plainBlock(n, bold, size), "", al, false)
		pdf.SetTextColor(0, 0, 0)
		pdf.Ln(4)
		return
	}
	if size == 0 {
		size = 11
	}
	o.runs(n, bold, size)
	pdf.Ln(size*1.4 + 4)
}

func (o *pdfOut) block(n *Node, doc *Node) {
	pdf := o.pdf
	switch n.Type {
	case "paragraph":
		o.para(n, false, 0)
	case "heading":
		sizes := []float64{0, 20, 16, 14, 12, 11, 10}
		lv := int(n.num("level", 1))
		if lv < 1 || lv > 6 {
			lv = 1
		}
		pdf.Ln(6)
		o.para(n, true, sizes[lv])
	case "codeBlock":
		pdf.SetFont("GoMono", "", 9)
		pdf.SetX(o.left)
		pdf.SetFillColor(245, 245, 245)
		pdf.MultiCell(0, 12, printable(plain(n)), "", "L", true)
		pdf.Ln(4)
	case "blockquote":
		save := o.left
		o.left += 20
		pdf.SetLeftMargin(o.left)
		for _, c := range n.Content {
			o.block(c, doc)
		}
		o.left = save
		pdf.SetLeftMargin(save)
		pdf.SetX(save)
	case "horizontalRule":
		y := pdf.GetY() + 4
		l, _, r, _ := pdf.GetMargins()
		w, _ := pdf.GetPageSize()
		pdf.SetDrawColor(128, 128, 128)
		pdf.Line(o.left, y, w-r, y)
		_ = l
		pdf.Ln(10)
	case "bulletList", "orderedList", "taskList":
		save := o.left
		for i, li := range n.Content {
			mark := "\u2022"
			switch n.Type {
			case "orderedList":
				mark = fmt.Sprintf("%d.", int(n.num("start", 1))+i)
			case "taskList":
				mark = "[ ]"
				if li.flag("checked") {
					mark = "[x]"
				}
			}
			for j, c := range li.Content {
				if j == 0 && c.Type == "paragraph" {
					pdf.SetX(save + 6)
					pdf.SetFont("Go", "", 11)
					pdf.Write(15, mark)
					o.left = save + 24
					pdf.SetLeftMargin(o.left)
					pdf.SetX(o.left)
					o.runs(c, false, 11)
					pdf.Ln(15 + 2)
					continue
				}
				o.left = save + 24
				pdf.SetLeftMargin(o.left)
				o.block(c, doc)
			}
			o.left = save
			pdf.SetLeftMargin(save)
		}
		pdf.SetX(save)
		pdf.Ln(4)
	case "table":
		o.table(n)
	case "tableOfContents":
		for _, h := range tocHeadings(doc, n) {
			pdf.SetFont("Go", "", 11)
			pdf.SetX(o.left + float64(h.level-1)*14)
			pdf.Write(15, printable(h.text))
			pdf.Ln(15)
		}
		pdf.Ln(4)
	case "pageBreak":
		if n.flag("section") && o.nextSection != nil {
			o.nextSection()
		}
		pdf.AddPage()
	default:
		for _, c := range n.Content {
			o.block(c, doc)
		}
	}
}

func (o *pdfOut) table(n *Node) {
	pdf := o.pdf
	cols := 0
	for _, r := range n.Content {
		if len(r.Content) > cols {
			cols = len(r.Content)
		}
	}
	if cols == 0 {
		return
	}
	pageW, pageH := pdf.GetPageSize()
	_, _, rm, bm := pdf.GetMargins()
	w := (pageW - rm - o.left) / float64(cols)
	pdf.SetDrawColor(128, 128, 128)
	for _, r := range n.Content {
		lines := 1
		texts := make([]string, len(r.Content))
		for i, c := range r.Content {
			texts[i] = printable(strings.TrimSpace(plain(c)))
			pdf.SetFont("Go", "", 10)
			if l := len(pdf.SplitText(texts[i], w-8)); l > lines {
				lines = l
			}
		}
		h := float64(lines)*13 + 6
		if pdf.GetY()+h > pageH-bm {
			pdf.AddPage()
		}
		x, y := o.left, pdf.GetY()
		for i, c := range r.Content {
			if c.Type == "tableHeader" {
				pdf.SetFillColor(241, 243, 244)
				pdf.Rect(x, y, w, h, "FD")
				pdf.SetFont("Go", "B", 10)
			} else {
				pdf.Rect(x, y, w, h, "D")
				pdf.SetFont("Go", "", 10)
			}
			pdf.SetXY(x+4, y+3)
			pdf.MultiCell(w-8, 13, texts[i], "", "L", false)
			x += w
		}
		pdf.SetXY(o.left, y+h)
	}
	pdf.Ln(8)
}

// PDF writes the document as a PDF on the page size, margins, headers, footers and page numbers it carries. Footnotes are listed at the end,
// and aligned paragraphs are set in one style; the browser's own print is the exact page.
func PDF(doc *Node, title string, imgs Images) ([]byte, error) {
	return PDFWith(doc, title, imgs, PDFExtras{})
}

// PDFExtras lets a caller add to the end of the PDF: Appendix draws more pages after the document (the eSignature audit trail), Attach embeds files, and
// Keywords and Author go into the file's own properties.
type PDFExtras struct {
	Appendix         func(pdf *fpdf.Fpdf)
	Attach           []fpdf.Attachment
	Author, Keywords string
}

// PDFWith is PDF with the extras.
func PDFWith(doc *Node, title string, imgs Images, x PDFExtras) ([]byte, error) {
	p := PageOf(doc)
	pdf := fpdf.NewCustom(&fpdf.InitType{OrientationStr: "P", UnitStr: "pt", Size: fpdf.SizeType{Wd: p.W * 72, Ht: p.H * 72}})
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.AddUTF8FontFromBytes("Go", "I", goitalic.TTF)
	pdf.AddUTF8FontFromBytes("Go", "BI", gobolditalic.TTF)
	pdf.AddUTF8FontFromBytes("GoMono", "", gomono.TTF)
	pdf.SetTitle(title, true)
	pdf.SetMargins(p.ML*72, p.MT*72, p.MR*72)
	pdf.SetAutoPageBreak(true, p.MB*72)
	pdf.AliasNbPages("{nb}")
	// sections: a section break moves to the next one when its first page starts, so the footer that closes the page before still reads the old one
	secs := Sections(doc)
	sec, advance := 0, false
	first := map[int]int{}
	numOf := func(page int) int {
		for i := sec; i >= 1; i-- {
			if i-1 < len(secs) && secs[i-1].Restart != nil {
				return *secs[i-1].Restart + page - first[i]
			}
		}
		return page + p.Start - 1
	}
	bar := func(b Bar, y float64, footer bool) {
		text := b.barText(pdf.PageNo())
		if own, ok := OwnText(secs, sec, footer); ok {
			text = own
		}
		if strings.TrimSpace(text) == "" {
			return
		}
		text = printable(fill(strings.ReplaceAll(text, "{pages}", "{nb}"), numOf(pdf.PageNo()), 0, 1))
		pdf.SetFont("Go", "", 9)
		pdf.SetTextColor(95, 99, 104)
		pdf.SetXY(p.ML*72, y)
		al := map[string]string{"left": "L", "center": "C", "right": "R"}[b.Align]
		pdf.CellFormat(p.W*72-(p.ML+p.MR)*72, 12, text, "", 0, al, false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	}
	pdf.SetHeaderFuncMode(func() {
		if advance {
			sec++
			advance = false
			first[sec] = pdf.PageNo()
		}
		if r, g, b, ok := hexRGBs(p.Color); ok {
			pdf.SetFillColor(r, g, b)
			pdf.Rect(0, 0, p.W*72, p.H*72, "F")
		}
		bar(p.Header, p.MT*72/2-6, false)
		pdf.SetY(p.MT * 72)
	}, true)
	pdf.SetFooterFunc(func() { bar(p.Footer, p.H*72-p.MB*72/2-6, true) })
	o := &pdfOut{pdf: pdf, p: p, imgs: imgs, left: p.ML * 72, nextSection: func() { advance = true }}
	pdf.AddPage()
	for _, c := range doc.Content {
		o.block(c, doc)
	}
	if len(o.fnList) > 0 {
		pdf.Ln(8)
		pdf.SetFont("Go", "B", 10)
		pdf.Write(14, "Notes")
		pdf.Ln(16)
		for i, f := range o.fnList {
			pdf.SetFont("Go", "", 9)
			pdf.SetX(o.left)
			pdf.MultiCell(0, 12, printable(fmt.Sprintf("%d. %s", i+1, f)), "", "L", false)
		}
	}
	if x.Appendix != nil {
		x.Appendix(pdf)
	}
	if len(x.Attach) > 0 {
		pdf.SetAttachments(x.Attach)
	}
	if x.Author != "" {
		pdf.SetAuthor(x.Author, true)
	}
	if x.Keywords != "" {
		pdf.SetKeywords(x.Keywords, true)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	// the page count is only known at the end: the alias stands in until then, so the footer text is filled with it
	return buf.Bytes(), nil
}

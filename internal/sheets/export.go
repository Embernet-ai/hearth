//go:build !(js && wasm)

package sheets

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/goregular"
)

// Files a sheet is written to besides xlsx and csv: tab separated text, a web page, OpenDocument (.ods) and PDF. What
// the sheet keeps out of sight (hidden and filtered rows, hidden columns) stays out of the page and the PDF, as it does
// when Sheets prints; the data formats (tsv, ods) carry every row and mark the hidden ones.

// extent is the rows and columns that hold anything, counting merges.
func (g *Grid) extent() (int, int) {
	rows, cols := -1, -1
	for k := range g.Cells {
		r, c, _ := ParseAddr(k)
		rows, cols = max(rows, r), max(cols, c)
	}
	for _, m := range g.Merges {
		rows, cols = max(rows, m.R2), max(cols, m.C2)
	}
	return rows + 1, cols + 1
}

// shownRows and shownCols are what a printed page shows.
func (g *Grid) shownRows(e *Eval, n int) []int {
	hid := g.HiddenRows(e)
	var out []int
	for r := 0; r < n; r++ {
		if !hid[r] {
			out = append(out, r)
		}
	}
	return out
}

func (g *Grid) shownCols(n int) []int {
	hid := g.HiddenAxis("c")
	var out []int
	for c := 0; c < n; c++ {
		if !hid[c] {
			out = append(out, c)
		}
	}
	return out
}

// TSV writes the sheet as tab separated text, shown values as csv does.
func (g *Grid) TSV() ([]byte, error) {
	b, err := g.CSV()
	if err != nil || len(b) == 0 {
		return b, err
	}
	rd := csv.NewReader(bytes.NewReader(b))
	rd.FieldsPerRecord = -1
	rd.LazyQuotes = true
	recs, err := rd.ReadAll()
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	for _, rec := range recs {
		for i, f := range rec {
			if i > 0 {
				out.WriteByte('\t')
			}
			out.WriteString(strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(f))
		}
		out.WriteByte('\n')
	}
	return out.Bytes(), nil
}

func cssOf(f *Format, color string) string {
	var s []string
	if f == nil {
		if color != "" {
			return "color:" + color
		}
		return ""
	}
	if f.B {
		s = append(s, "font-weight:bold")
	}
	if f.I {
		s = append(s, "font-style:italic")
	}
	if f.U || f.St {
		d := ""
		if f.U {
			d += "underline "
		}
		if f.St {
			d += "line-through"
		}
		s = append(s, "text-decoration:"+strings.TrimSpace(d))
	}
	if f.Bg != "" && isHex(f.Bg) {
		s = append(s, "background:"+f.Bg)
	}
	fg := f.Fg
	if color != "" {
		fg = color
	}
	if fg != "" && (isHex(fg) || colorNames[strings.ToLower(fg)]) {
		s = append(s, "color:"+fg)
	}
	switch f.Al {
	case "l":
		s = append(s, "text-align:left")
	case "c":
		s = append(s, "text-align:center")
	case "r":
		s = append(s, "text-align:right")
	}
	if f.Sz > 0 {
		s = append(s, "font-size:"+strconv.Itoa(f.Sz)+"pt")
	}
	if f.Ff != "" && !strings.ContainsAny(f.Ff, `;"'<>{}`) {
		s = append(s, "font-family:"+f.Ff)
	}
	for _, e := range []struct{ k, v string }{{"top", f.Bt}, {"right", f.Br}, {"bottom", f.Bb}, {"left", f.Bl}} {
		if st, col, ok := strings.Cut(e.v, " "); ok && isHex(col) {
			w := map[string]string{"thin": "1px solid", "medium": "2px solid", "thick": "3px solid", "dashed": "1px dashed", "dotted": "1px dotted", "double": "3px double"}[st]
			if w != "" {
				s = append(s, "border-"+e.k+":"+w+" "+col)
			}
		}
	}
	return strings.Join(s, ";")
}

var hexRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func isHex(s string) bool { return hexRE.MatchString(s) }

// HTML writes the sheet as a web page with one table to a tab.
func (root *Grid) HTML(title string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><title>" + html.EscapeString(title) + "</title>")
	b.WriteString("<style>body{font-family:Arial,sans-serif}table{border-collapse:collapse;margin:0 0 1.5rem}td,th{border:1px solid #ccc;padding:2px 6px;font-size:10pt}td.n{text-align:right}</style></head><body>")
	ts := &tabSet{root: root, ev: map[*Grid]*Eval{}}
	for _, g := range root.All() {
		e := ts.eval(g)
		rows, cols := g.extent()
		b.WriteString("<h2>" + html.EscapeString(g.TabName()) + "</h2><table>")
		if rows <= 0 {
			b.WriteString("</table>")
			continue
		}
		sr, sc := g.shownRows(e, rows), g.shownCols(cols)
		cover := map[string]Merge{}
		skip := map[string]bool{}
		for _, m := range g.Merges {
			cover[Addr(m.R1, m.C1)] = m
			for r := m.R1; r <= m.R2; r++ {
				for c := m.C1; c <= m.C2; c++ {
					if r != m.R1 || c != m.C1 {
						skip[Addr(r, c)] = true
					}
				}
			}
		}
		b.WriteString("<colgroup>")
		for _, c := range sc {
			if w := g.W[ColName(c)]; w > 0 {
				fmt.Fprintf(&b, `<col style="width:%dpx">`, w)
			} else {
				b.WriteString("<col>")
			}
		}
		b.WriteString("</colgroup>")
		for _, r := range sr {
			b.WriteString("<tr>")
			for _, c := range sc {
				a := Addr(r, c)
				if skip[a] {
					continue
				}
				cell := g.Cells[a]
				var f *Format
				txt, color, cls := "", "", ""
				if cell != nil {
					f = cell.F
				}
				if v := e.Cell(a); v.K != 0 {
					txt, color = DisplayColorIn(v, f, e.locale())
					if v.K == 'n' {
						cls = ` class="n"`
					}
				}
				span := ""
				if m, ok := cover[a]; ok {
					cs, rs := 0, 0
					for _, x := range sc {
						if x >= m.C1 && x <= m.C2 {
							cs++
						}
					}
					for _, x := range sr {
						if x >= m.R1 && x <= m.R2 {
							rs++
						}
					}
					span = fmt.Sprintf(` colspan="%d" rowspan="%d"`, max(cs, 1), max(rs, 1))
				}
				style := ""
				if css := cssOf(f, color); css != "" {
					style = ` style="` + html.EscapeString(css) + `"`
				}
				fmt.Fprintf(&b, "<td%s%s%s>%s</td>", cls, span, style, html.EscapeString(Show(txt)))
			}
			b.WriteString("</tr>")
		}
		b.WriteString("</table>")
	}
	b.WriteString("</body></html>")
	return b.Bytes(), nil
}

// ---- PDF ----

// PDF writes the sheet as a PDF, one section to a tab, rows and columns that are shown, split over pages that repeat the
// frozen rows, set up as the sheet's print setup says (paper, direction, scale, margins, gridlines, header and footer,
// page numbers). A merged block is one cell across the columns and rows it covers.
func (root *Grid) PDF(title string) ([]byte, error) {
	ps := root.Print.norm()
	paperW, paperH := ps.paperSize()
	pdf := fpdf.New(map[bool]string{true: "L", false: "P"}[ps.Orient == "l"], "pt", "A4", "")
	if ps.Paper != "a4" {
		pdf = fpdf.NewCustom(&fpdf.InitType{OrientationStr: map[bool]string{true: "L", false: "P"}[ps.Orient == "l"], UnitStr: "pt", Size: fpdf.SizeType{Wd: min(paperW, paperH), Ht: max(paperW, paperH)}})
	}
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.AddUTF8FontFromBytes("Go", "I", goitalic.TTF)
	pdf.SetAutoPageBreak(false, 0)
	mg := ps.margin()
	pdf.SetMargins(mg, mg, mg)
	pdf.AliasNbPages("{nb}")
	pw, ph := pdf.GetPageSize()
	ts := &tabSet{root: root, ev: map[*Grid]*Eval{}}
	rgb := func(h string) (int, int, int, bool) { return hexRGB(h) }
	tabName := ""
	pdf.SetHeaderFunc(func() {
		pdf.SetFont("Go", "", 8)
		pdf.SetTextColor(90, 90, 90)
		if ps.Header != "" {
			pdf.Text(mg, mg-10, printable(ps.expand(ps.Header, title, tabName, pdf.PageNo())))
		}
	})
	pdf.SetFooterFunc(func() {
		pdf.SetFont("Go", "", 8)
		pdf.SetTextColor(90, 90, 90)
		foot := ps.Footer
		if ps.Numbers && foot == "" {
			foot = "Page {page} of {pages}"
		}
		if foot != "" {
			t := printable(ps.expand(foot, title, tabName, pdf.PageNo()))
			pdf.Text((pw-pdf.GetStringWidth(t))/2, ph-mg+14, t)
		}
	})
	for _, g := range root.All() {
		e := ts.eval(g)
		rows, cols := g.extent()
		tabName = g.TabName()
		pdf.AddPage()
		pdf.SetFont("Go", "B", 12)
		pdf.SetTextColor(0, 0, 0)
		pdf.Text(mg, mg-4+ps.headGap(), printable(title+" - "+g.TabName()))
		if rows <= 0 {
			pdfExtras(pdf, root, g, e, title, mg)
			continue
		}
		sr, sc := g.shownRows(e, rows), g.shownCols(cols)
		pageW, pageH := pw-2*mg, ph-2*mg-ps.headGap()-18
		colW := make([]float64, len(sc))
		total := 0.0
		for i, c := range sc {
			w := 96.0
			if px := g.W[ColName(c)]; px > 0 {
				w = float64(px)
			}
			colW[i] = w * 0.75
			total += colW[i]
		}
		k := ps.scale(total, pageW)
		for i := range colW {
			colW[i] *= k
		}
		rowH := 16.0 * k
		fontK := k
		// columns that do not fit a page go to the next band of pages
		var bands [][2]int
		for i := 0; i < len(sc); {
			j, w := i, 0.0
			for j < len(sc) && (j == i || w+colW[j] <= pageW+0.01) {
				w += colW[j]
				j++
			}
			bands = append(bands, [2]int{i, j})
			i = j
		}
		colAt := map[int]int{} // a column's place among the shown ones
		for i, c := range sc {
			colAt[c] = i
		}
		rowAt := map[int]int{}
		for i, r := range sr {
			rowAt[r] = i
		}
		origin := map[string]Merge{}
		covered := map[string]bool{}
		for _, m := range g.Merges {
			origin[Addr(m.R1, m.C1)] = m
			for r := m.R1; r <= m.R2; r++ {
				for c := m.C1; c <= m.C2; c++ {
					if r != m.R1 || c != m.C1 {
						covered[Addr(r, c)] = true
					}
				}
			}
		}
		frozen := 0
		if ps.Repeat {
			for _, r := range sr {
				if r < g.Fr {
					frozen++
				}
			}
		}
		perPage := max(1, int(pageH/rowH)-frozen)
		for _, bd := range bands {
			first := true
			for start := frozen; start < len(sr) || first; start += perPage {
				if !first {
					pdf.AddPage()
				}
				first = false
				y := mg + ps.headGap() + 4
				pageRows := append(append([]int{}, sr[:frozen]...), sr[min(start, len(sr)):min(start+perPage, len(sr))]...)
				for pi, r := range pageRows {
					x := mg
					for i := bd[0]; i < bd[1]; i++ {
						c := sc[i]
						a := Addr(r, c)
						w, h := colW[i], rowH
						m, isOrigin := origin[a]
						if isOrigin {
							w, h = 0, 0
							for cc := m.C1; cc <= m.C2; cc++ {
								if j, ok := colAt[cc]; ok && j >= bd[0] && j < bd[1] {
									w += colW[j]
								}
							}
							for rr := m.R1; rr <= m.R2; rr++ {
								if j, ok := rowAt[rr]; ok {
									for _, pr := range pageRows[pi:] {
										if pr == sr[j] {
											h += rowH
											break
										}
									}
								}
							}
						}
						cell := g.Cells[a]
						var f *Format
						if cell != nil {
							f = cell.F
						}
						if covered[a] {
							// a covered cell is drawn by the block's first cell, which, when the block began on an earlier page or
							// band, is not here: its background still shows
							if f != nil && f.Bg != "" {
								if r1, g1, b1, ok := rgb(f.Bg); ok {
									pdf.SetFillColor(r1, g1, b1)
									pdf.Rect(x, y, colW[i], rowH, "F")
								}
							}
							x += colW[i]
							continue
						}
						txt, color := "", ""
						if v := e.Cell(a); v.K != 0 {
							txt, color = DisplayColorIn(v, f, e.locale())
						}
						if f != nil && f.Bg != "" {
							if r1, g1, b1, ok := rgb(f.Bg); ok {
								pdf.SetFillColor(r1, g1, b1)
								pdf.Rect(x, y, w, h, "F")
							}
						}
						style := ""
						if f != nil && f.B {
							style += "B"
						}
						if f != nil && f.I {
							style += "I"
						}
						size := 8.0 * fontK
						if f != nil && f.Sz > 0 {
							size = float64(f.Sz) * 0.8 * fontK
						}
						pdf.SetFont("Go", style, size)
						fg := ""
						if f != nil {
							fg = f.Fg
						}
						if color != "" {
							fg = color
						}
						if r1, g1, b1, ok := rgb(fg); ok {
							pdf.SetTextColor(r1, g1, b1)
						} else {
							pdf.SetTextColor(0, 0, 0)
						}
						t := printable(Show(txt))
						for pdf.GetStringWidth(t) > w-4 && len(t) > 1 {
							t = t[:len(t)-1]
						}
						tw := pdf.GetStringWidth(t)
						tx := x + 2
						if (f != nil && f.Al == "r") || (f == nil || f.Al == "") && e.Cell(a).K == 'n' {
							tx = x + w - 2 - tw
						} else if f != nil && f.Al == "c" {
							tx = x + (w-tw)/2
						}
						ty := y + h - 5*k
						if h > rowH*1.5 || (f != nil && f.Va == "m") {
							ty = y + h/2 + size/3
						}
						pdf.Text(tx, ty, t)
						if !ps.NoGrid {
							pdf.SetDrawColor(200, 200, 200)
							pdf.Rect(x, y, w, h, "D")
						}
						if f != nil {
							pdfBorders(pdf, f, x, y, w, h)
						}
						x += colW[i]
					}
					y += rowH
				}
			}
		}
		pdfExtras(pdf, root, g, e, title, mg)
	}
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// pdfBorders draws a cell's own borders over the gridline.
func pdfBorders(pdf *fpdf.Fpdf, f *Format, x, y, w, h float64) {
	line := func(spec string, x1, y1, x2, y2 float64) {
		if spec == "" {
			return
		}
		style, col, _ := strings.Cut(spec, " ")
		width := map[string]float64{"thin": .5, "medium": 1.2, "thick": 2, "dashed": .6, "dotted": .6, "double": 1.6}[style]
		if width == 0 {
			width = .5
		}
		r, g, b, ok := hexRGB(col)
		if !ok {
			r, g, b = 0, 0, 0
		}
		pdf.SetDrawColor(r, g, b)
		pdf.SetLineWidth(width)
		switch style {
		case "dashed":
			pdf.SetDashPattern([]float64{3, 2}, 0)
		case "dotted":
			pdf.SetDashPattern([]float64{1, 1.5}, 0)
		}
		pdf.Line(x1, y1, x2, y2)
		pdf.SetDashPattern([]float64{}, 0)
		pdf.SetLineWidth(.2)
	}
	line(f.Bt, x, y, x+w, y)
	line(f.Bb, x, y+h, x+w, y+h)
	line(f.Bl, x, y, x, y+h)
	line(f.Br, x+w, y, x+w, y+h)
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// ---- OpenDocument spreadsheets ----

const odsMime = "application/vnd.oasis.opendocument.spreadsheet"

var odsRefRE = regexp.MustCompile(`(?i)(?:('[^']+'|[A-Za-z_][A-Za-z0-9_.]*)!)?(\$?[A-Z]{1,3}\$?[0-9]{1,6})(?::(\$?[A-Z]{1,3}\$?[0-9]{1,6}))?`)

// odfFormula writes a formula the way OpenDocument does: of:=SUM([.A1:.B2];[$Other.C3]).
func odfFormula(f string) string {
	var b strings.Builder
	inStr := false
	for i := 0; i < len(f); {
		if f[i] == '"' {
			inStr = !inStr
			b.WriteByte('"')
			i++
			continue
		}
		if inStr {
			b.WriteByte(f[i])
			i++
			continue
		}
		if f[i] == ',' {
			b.WriteByte(';')
			i++
			continue
		}
		if (i == 0 || !identChar(f[i-1])) && i < len(f) {
			if loc := odsRefRE.FindStringIndex(f[i:]); loc != nil && loc[0] == 0 && (i+loc[1] >= len(f) || (!identChar(f[i+loc[1]]) && f[i+loc[1]] != '(')) {
				m := odsRefRE.FindStringSubmatch(f[i : i+loc[1]])
				sheet := ""
				if m[1] != "" {
					sheet = "$" + strings.Trim(m[1], "'")
				}
				ref := "[" + sheet + "." + m[2]
				if m[3] != "" {
					ref += ":." + m[3]
				}
				b.WriteString(ref + "]")
				i += loc[1]
				continue
			}
		}
		b.WriteByte(f[i])
		i++
	}
	return "of:=" + b.String()
}

var odsBackRE = regexp.MustCompile(`\[(\$?[^.\]\[]*)\.(\$?[A-Z]{1,3}\$?[0-9]{1,6})(?::\.?(\$?[A-Z]{1,3}\$?[0-9]{1,6}))?\]`)

// fromODFFormula reads one back into the formula language of the sheet.
func fromODFFormula(f string) string {
	f = strings.TrimPrefix(strings.TrimPrefix(f, "of:"), "=")
	var b strings.Builder
	inStr := false
	for i := 0; i < len(f); {
		if f[i] == '"' {
			inStr = !inStr
		}
		if !inStr && f[i] == ';' {
			b.WriteByte(',')
			i++
			continue
		}
		if !inStr && f[i] == '[' {
			if loc := odsBackRE.FindStringSubmatchIndex(f[i:]); loc != nil && loc[0] == 0 {
				m := odsBackRE.FindStringSubmatch(f[i:])
				ref := m[2]
				if m[3] != "" {
					ref += ":" + m[3]
				}
				if sh := strings.TrimPrefix(m[1], "$"); sh != "" {
					ref = quoteTab(sh) + "!" + ref
				}
				b.WriteString(ref)
				i += len(m[0])
				continue
			}
		}
		b.WriteByte(f[i])
		i++
	}
	return "=" + b.String()
}

// ODS writes the sheet as an .ods file: values, formulas, looks, merges, widths and hidden rows and columns.
func (root *Grid) ODS() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mw, err := zw.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(odsMime)), CompressedSize64: uint64(len(odsMime)), UncompressedSize64: uint64(len(odsMime))})
	if err != nil {
		return nil, err
	}
	_, _ = io.WriteString(mw, odsMime)
	styles := map[string]string{}
	var names []string
	styleOf := func(f *Format) string {
		css := cssOf(f, "")
		if css == "" {
			return ""
		}
		if n, ok := styles[css]; ok {
			return n
		}
		n := fmt.Sprintf("ce%d", len(styles)+1)
		styles[css] = n
		names = append(names, css)
		return n
	}
	ts := &tabSet{root: root, ev: map[*Grid]*Eval{}}
	var body strings.Builder
	for ti, g := range root.All() {
		e := ts.eval(g)
		rows, cols := g.extent()
		fmt.Fprintf(&body, `<table:table table:name="%s">`, xmlEsc(g.TabName()))
		hc, hr := g.HiddenAxis("c"), g.HiddenRows(e)
		for c := 0; c < max(cols, 1); c++ {
			vis := ""
			if hc[c] {
				vis = ` table:visibility="collapse"`
			}
			w := ""
			if px := g.W[ColName(c)]; px > 0 {
				w = fmt.Sprintf(` style:width="%.3fin"`, float64(px)/96)
			}
			fmt.Fprintf(&body, `<table:table-column%s%s/>`, vis, w)
		}
		cover := map[string]Merge{}
		covered := map[string]bool{}
		for _, m := range g.Merges {
			cover[Addr(m.R1, m.C1)] = m
			for r := m.R1; r <= m.R2; r++ {
				for c := m.C1; c <= m.C2; c++ {
					if r != m.R1 || c != m.C1 {
						covered[Addr(r, c)] = true
					}
				}
			}
		}
		for r := 0; r < max(rows, 1); r++ {
			vis := ""
			if hr[r] {
				vis = ` table:visibility="collapse"`
			}
			fmt.Fprintf(&body, `<table:table-row%s>`, vis)
			for c := 0; c < max(cols, 1); c++ {
				a := Addr(r, c)
				if covered[a] {
					body.WriteString(`<table:covered-table-cell/>`)
					continue
				}
				cell := g.Cells[a]
				if cell == nil {
					body.WriteString(`<table:table-cell/>`)
					continue
				}
				attrs := ""
				if n := styleOf(cell.F); n != "" {
					attrs += ` table:style-name="` + n + `"`
				}
				if m, ok := cover[a]; ok {
					attrs += fmt.Sprintf(` table:number-columns-spanned="%d" table:number-rows-spanned="%d"`, m.C2-m.C1+1, m.R2-m.R1+1)
				}
				if strings.HasPrefix(cell.V, "=") {
					attrs += ` table:formula="` + xmlEsc(odfFormula(cell.V[1:])) + `"`
				}
				v := e.Cell(a)
				shown := ""
				if v.K != 0 {
					shown = DisplayIn(v, cell.F, e.locale())
				}
				switch v.K {
				case 'n':
					attrs += fmt.Sprintf(` office:value-type="float" office:value="%s"`, strconv.FormatFloat(v.N, 'g', -1, 64))
				case 'b':
					attrs += fmt.Sprintf(` office:value-type="boolean" office:boolean-value="%v"`, v.N != 0)
				case 's', 'e':
					attrs += ` office:value-type="string"`
				}
				if v.K == 0 {
					fmt.Fprintf(&body, `<table:table-cell%s/>`, attrs)
					continue
				}
				fmt.Fprintf(&body, `<table:table-cell%s><text:p>%s</text:p></table:table-cell>`, attrs, xmlEsc(Show(shown)))
			}
			body.WriteString(`</table:table-row>`)
		}
		body.WriteString(`</table:table>`)
		_ = ti
	}
	var auto strings.Builder
	for _, css := range names {
		n := styles[css]
		var cellP, textP string
		for _, d := range strings.Split(css, ";") {
			k, v, _ := strings.Cut(d, ":")
			switch k {
			case "font-weight", "font-style", "color", "font-size", "text-decoration":
				switch k {
				case "font-weight":
					textP += ` fo:font-weight="` + v + `"`
				case "font-style":
					textP += ` fo:font-style="` + v + `"`
				case "color":
					textP += ` fo:color="` + v + `"`
				case "font-size":
					textP += ` fo:font-size="` + v + `"`
				case "text-decoration":
					if strings.Contains(v, "underline") {
						textP += ` style:text-underline-style="solid"`
					}
					if strings.Contains(v, "line-through") {
						textP += ` style:text-line-through-style="solid"`
					}
				}
			case "background":
				cellP += ` fo:background-color="` + v + `"`
			case "text-align":
				cellP += ` fo:text-align="` + v + `"`
			}
		}
		fmt.Fprintf(&auto, `<style:style style:name="%s" style:family="table-cell"><style:table-cell-properties%s/><style:text-properties%s/></style:style>`, n, cellP, textP)
	}
	content := `<?xml version="1.0" encoding="UTF-8"?><office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" xmlns:of="urn:oasis:names:tc:opendocument:xmlns:of:1.2" office:version="1.2"><office:automatic-styles>` + auto.String() + `</office:automatic-styles><office:body><office:spreadsheet>` + body.String() + `</office:spreadsheet></office:body></office:document-content>`
	put := func(name, s string) error {
		w, err := zw.Create(name)
		if err == nil {
			_, err = io.WriteString(w, s)
		}
		return err
	}
	if err := put("content.xml", content); err != nil {
		return nil, err
	}
	if err := put("META-INF/manifest.xml", `<?xml version="1.0" encoding="UTF-8"?><manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2"><manifest:file-entry manifest:full-path="/" manifest:media-type="`+odsMime+`"/><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>`); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return strings.ReplaceAll(b.String(), "&#xA;", "&#10;")
}

type odsNode struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Nodes   []odsNode  `xml:",any"`
	Text    string     `xml:",chardata"`
}

func (n odsNode) attr(local string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func (n odsNode) text() string {
	var parts []string
	for _, c := range n.Nodes {
		if c.XMLName.Local == "p" {
			parts = append(parts, c.text())
		}
	}
	if len(parts) == 0 {
		return strings.TrimSpace(n.Text)
	}
	return strings.Join(parts, "\n")
}

// FromODS reads an .ods file: every table becomes a tab, with values, formulas, merges and hidden rows and columns.
func FromODS(rd io.Reader) (*Grid, error) {
	data, err := io.ReadAll(io.LimitReader(rd, 64<<20))
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("sheets: ods: %w", err)
	}
	var content []byte
	for _, f := range zr.File {
		if f.Name == "content.xml" {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			content, err = io.ReadAll(io.LimitReader(r, 128<<20))
			r.Close()
			if err != nil {
				return nil, err
			}
		}
	}
	if content == nil {
		return nil, fmt.Errorf("sheets: ods: no content")
	}
	var doc odsNode
	if err := xml.Unmarshal(content, &doc); err != nil {
		return nil, fmt.Errorf("sheets: ods: %w", err)
	}
	var tables []odsNode
	var find func(n odsNode)
	find = func(n odsNode) {
		if n.XMLName.Local == "table" && n.attr("name") != "" {
			tables = append(tables, n)
			return
		}
		for _, c := range n.Nodes {
			find(c)
		}
	}
	find(doc)
	if len(tables) == 0 {
		return nil, fmt.Errorf("sheets: ods: no tables")
	}
	var root *Grid
	for ti, t := range tables {
		g := New()
		g.Name = t.attr("name")
		var hideRows []int
		var hideCols []int
		r := 0
		c0 := 0
		for _, n := range t.Nodes {
			switch n.XMLName.Local {
			case "table-column":
				rep := max(atoiOr(n.attr("number-columns-repeated"), 1), 1)
				for i := 0; i < rep && c0 < MaxCols; i++ {
					if n.attr("visibility") == "collapse" || n.attr("visibility") == "filter" {
						hideCols = append(hideCols, c0)
					}
					c0++
				}
			case "table-row":
				rep := max(atoiOr(n.attr("number-rows-repeated"), 1), 1)
				empty := true
				type pc struct {
					c    int
					cell *Cell
					m    *Merge
				}
				var cells []pc
				c := 0
				for _, cn := range n.Nodes {
					if cn.XMLName.Local != "table-cell" && cn.XMLName.Local != "covered-table-cell" {
						continue
					}
					crep := max(atoiOr(cn.attr("number-columns-repeated"), 1), 1)
					if cn.XMLName.Local == "table-cell" {
						v := ""
						switch cn.attr("value-type") {
						case "float", "percentage", "currency":
							v = cn.attr("value")
						case "boolean":
							v = strings.ToUpper(cn.attr("boolean-value"))
						case "date":
							v = strings.SplitN(cn.attr("date-value"), "T", 2)[0]
						default:
							v = cn.text()
						}
						if f := cn.attr("formula"); f != "" && strings.HasPrefix(f, "of:=") {
							v = fromODFFormula(f)
						}
						if v != "" && crep < 50 && c < MaxCols {
							for i := 0; i < crep && c+i < MaxCols; i++ {
								cell := &Cell{V: v}
								var m *Merge
								if cs, rs := atoiOr(cn.attr("number-columns-spanned"), 1), atoiOr(cn.attr("number-rows-spanned"), 1); (cs > 1 || rs > 1) && i == 0 {
									m = &Merge{R1: r, C1: c, R2: r + rs - 1, C2: c + cs - 1}
								}
								cells = append(cells, pc{c + i, cell, m})
								empty = false
							}
						} else if v == "" && (atoiOr(cn.attr("number-columns-spanned"), 1) > 1 || atoiOr(cn.attr("number-rows-spanned"), 1) > 1) {
							cs, rs := atoiOr(cn.attr("number-columns-spanned"), 1), atoiOr(cn.attr("number-rows-spanned"), 1)
							cells = append(cells, pc{c, nil, &Merge{R1: r, C1: c, R2: r + rs - 1, C2: c + cs - 1}})
						}
					}
					c += crep
				}
				if empty && len(cells) == 0 {
					r += rep
					continue
				}
				for i := 0; i < min(rep, 50) && r+i < MaxRows; i++ {
					for _, p := range cells {
						if p.cell != nil {
							v := p.cell.V
							if strings.HasPrefix(v, "=") && i > 0 {
								v = "=" + shiftFormula(v[1:], i, 0)
							}
							g.Cells[Addr(r+i, p.c)] = &Cell{V: v}
						}
						if p.m != nil && i == 0 {
							g.Merges = append(g.Merges, *p.m)
						}
					}
					if n.attr("visibility") == "collapse" || n.attr("visibility") == "filter" {
						hideRows = append(hideRows, r+i)
					}
				}
				r += rep
				if r > MaxRows {
					return nil, ErrTooBig
				}
			}
		}
		for _, x := range hideRows {
			g.Hide = append(g.Hide, Span{"r", x, x})
		}
		for _, x := range hideCols {
			g.Hide = append(g.Hide, Span{"c", x, x})
		}
		g.Hide = normSpans(g.Hide)
		g.fit()
		for _, m := range g.Merges {
			g.Rows, g.Cols = max(g.Rows, m.R2+1), max(g.Cols, m.C2+1)
		}
		if ti == 0 {
			root = g
			root.Name = g.Name
		} else {
			g.ID = "t" + strconv.Itoa(ti+1)
			root.Tabs = append(root.Tabs, g)
		}
	}
	return root, nil
}

func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

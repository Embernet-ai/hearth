//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// ErrTooBig is a file with more than a sheet holds.
var ErrTooBig = fmt.Errorf("that file has more than a sheet holds (%d rows by %d columns)", MaxRows, MaxCols)

// FromCSV reads a CSV file. A cell that starts with = stays a formula.
func FromCSV(data []byte) (*Grid, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	// the delimiter is whichever of comma, semicolon and tab the first line uses most
	first := data
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		first = data[:i]
	}
	delim := ','
	best := bytes.Count(first, []byte(","))
	for _, d := range []rune{';', '\t'} {
		if n := bytes.Count(first, []byte(string(d))); n > best {
			best, delim = n, d
		}
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	g := New()
	row := 0
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("sheets: csv: %w", err)
		}
		if row >= MaxRows || len(rec) > MaxCols {
			return nil, ErrTooBig
		}
		for c, v := range rec {
			if v != "" {
				g.Cells[Addr(row, c)] = &Cell{V: v}
			}
		}
		row++
	}
	g.fit()
	return g, nil
}

// fit makes the sheet at least as big as what is in it.
func (g *Grid) fit() {
	for k := range g.Cells {
		r, c, _ := ParseAddr(k)
		g.Rows = max(g.Rows, r+1)
		g.Cols = max(g.Cols, c+1)
	}
}

// FromXLSX reads an Excel file: every sheet becomes a tab, with values, formulas and the common looks.
func FromXLSX(rd io.Reader) (*Grid, error) {
	data, err := io.ReadAll(rd)
	if err != nil {
		return nil, fmt.Errorf("sheets: xlsx: %w", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("sheets: xlsx: %w", err)
	}
	defer f.Close()
	var names []string
	for _, n := range f.GetSheetList() {
		if n != metaSheet {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("sheets: that file has no sheet in it")
	}
	if len(names) > MaxTabs {
		names = names[:MaxTabs]
	}
	styles := map[int]*Format{}
	root, err := readSheet(f, names[0], styles)
	if err != nil {
		return nil, err
	}
	root.Name = names[0]
	for i, n := range names[1:] {
		t, err := readSheet(f, n, styles)
		if err != nil {
			return nil, err
		}
		t.Name, t.ID = n, "t"+strconv.Itoa(i+2)
		root.Tabs = append(root.Tabs, t)
	}
	byName := map[string]*Grid{names[0]: root}
	for i, n := range names[1:] {
		byName[n] = root.Tabs[i]
	}
	readCharts(data, byName)
	readLayout(data, byName)
	readStyledBlanks(f, data, byName, styles)
	readWorkbookExtras(f, root)
	return root, nil
}

func readSheet(f *excelize.File, sheet string, styles map[int]*Format) (*Grid, error) {
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheets: xlsx: %w", err)
	}
	defer rows.Close()
	g := New()
	r := 0
	for rows.Next() {
		cols, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, fmt.Errorf("sheets: xlsx: %w", err)
		}
		if len(cols) > 0 && r >= MaxRows {
			return nil, ErrTooBig
		}
		if len(cols) > MaxCols {
			cols = cols[:MaxCols]
		}
		for c, v := range cols {
			a := Addr(r, c)
			name, _ := excelize.CoordinatesToCellName(c+1, r+1)
			if fm, _ := f.GetCellFormula(sheet, name); fm != "" {
				v = "=" + fm
			}
			var look *Format
			if sid, err := f.GetCellStyle(sheet, name); err == nil && sid != 0 {
				if cached, ok := styles[sid]; ok {
					look = cached
				} else {
					look = readLook(f, sid)
					styles[sid] = look
				}
			}
			if v == "" && look == nil {
				continue
			}
			g.Cells[a] = &Cell{V: v, F: look}
		}
		r++
	}
	if ms, err := f.GetMergeCells(sheet, true); err == nil {
		for _, m := range ms {
			c1, r1, e1 := excelize.CellNameToCoordinates(m.GetStartAxis())
			c2, r2, e2 := excelize.CellNameToCoordinates(m.GetEndAxis())
			if e1 == nil && e2 == nil && r2 <= MaxRows && c2 <= MaxCols {
				g.Merges = append(g.Merges, Merge{R1: r1 - 1, C1: c1 - 1, R2: r2 - 1, C2: c2 - 1})
			}
		}
	}
	if p, err := f.GetPanes(sheet); err == nil && p.Freeze {
		g.Fr, g.Fc = min(p.YSplit, 500), min(p.XSplit, 26)
	}
	g.fit()
	for _, m := range g.Merges {
		g.Rows, g.Cols = max(g.Rows, m.R2+1), max(g.Cols, m.C2+1)
	}
	readHidden(f, sheet, g, r)
	readRules(f, sheet, g)
	readLinksAndColor(f, sheet, g)
	return g, nil
}

// readHidden reads the hidden rows and columns and the outline levels (row and column groups) of an xlsx sheet. A row a
// filter hid reads as a hidden row, which shows the sheet as the file showed it.
func readHidden(f *excelize.File, sheet string, g *Grid, rows int) {
	scan := func(ax string, n int, visible func(i int) bool, level func(i int) int) {
		var hide []Span
		levels := make([]int, n)
		for i := 0; i < n; i++ {
			if !visible(i) {
				if k := len(hide); k > 0 && hide[k-1].B == i-1 {
					hide[k-1].B = i
				} else {
					hide = append(hide, Span{ax, i, i})
				}
			}
			levels[i] = level(i)
		}
		g.Hide = append(g.Hide, hide...)
		for d := 1; d <= MaxDepth; d++ {
			start := -1
			for i := 0; i <= n; i++ {
				in := i < n && levels[i] >= d
				if in && start < 0 {
					start = i
				}
				if !in && start >= 0 {
					if len(g.Groups) < MaxGroups {
						g.Groups = append(g.Groups, Group{ax, start, i - 1, false})
					}
					start = -1
				}
			}
		}
	}
	scan("r", min(rows, MaxRows), func(i int) bool {
		v, err := f.GetRowVisible(sheet, i+1)
		return err != nil || v
	}, func(i int) int {
		l, err := f.GetRowOutlineLevel(sheet, i+1)
		if err != nil {
			return 0
		}
		return int(l)
	})
	scan("c", min(g.Cols, MaxCols), func(i int) bool {
		v, err := f.GetColVisible(sheet, ColName(i))
		return err != nil || v
	}, func(i int) int {
		l, err := f.GetColOutlineLevel(sheet, ColName(i))
		if err != nil {
			return 0
		}
		return int(l)
	})
	g.Hide = normSpans(g.Hide)
	if len(g.Hide) > MaxHide {
		g.Hide = g.Hide[:MaxHide]
	}
	if len(g.Hide) == 0 {
		g.Hide = nil
	}
	g.sortGroups()
}

// writeHidden writes what the sheet keeps out of sight, its groups as outline levels, and its filter's range.
func writeHidden(f *excelize.File, sheet string, g *Grid) error {
	hr := g.HiddenRows(NewEval(g))
	for r := range hr {
		if err := f.SetRowVisible(sheet, r+1, false); err != nil {
			return err
		}
	}
	for c := range g.HiddenAxis("c") {
		if err := f.SetColVisible(sheet, ColName(c), false); err != nil {
			return err
		}
	}
	rl, cl := map[int]int{}, map[int]int{}
	for _, x := range g.Groups {
		for i := x.A; i <= x.B; i++ {
			if x.Ax == "r" {
				rl[i]++
			} else {
				cl[i]++
			}
		}
	}
	for r, l := range rl {
		if err := f.SetRowOutlineLevel(sheet, r+1, uint8(min(l, MaxDepth))); err != nil {
			return err
		}
	}
	for c, l := range cl {
		if err := f.SetColOutlineLevel(sheet, ColName(c), uint8(min(l, MaxDepth))); err != nil {
			return err
		}
	}
	if fl := g.Filter; fl != nil {
		if err := f.AutoFilter(sheet, Addr(fl.R1, fl.C1)+":"+Addr(fl.R2, fl.C2), nil); err != nil {
			return err
		}
	}
	return nil
}

var xlsxBorderStyle = map[int]string{1: "thin", 2: "medium", 3: "dashed", 4: "dotted", 5: "thick", 6: "double"}
var xlsxBorderCode = map[string]int{"thin": 1, "medium": 2, "dashed": 3, "dotted": 4, "thick": 5, "double": 6}

// builtinFormats are the number formats Excel numbers by id.
var builtinFormats = map[int]string{1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00", 9: "0%", 10: "0.00%", 11: "0.00E+00", 12: "# ?/?", 13: "# ??/??",
	14: "m/d/yyyy", 15: "d-mmm-yy", 16: "d-mmm", 17: "mmm-yy", 18: "h:mm AM/PM", 19: "h:mm:ss AM/PM", 20: "h:mm", 21: "h:mm:ss", 22: "m/d/yyyy h:mm",
	37: "#,##0;(#,##0)", 38: "#,##0;[Red](#,##0)", 39: "#,##0.00;(#,##0.00)", 40: "#,##0.00;[Red](#,##0.00)", 45: "mm:ss", 46: "[h]:mm:ss", 47: "mm:ss.0", 48: "##0.0E+0", 49: "@"}

func readLook(f *excelize.File, sid int) *Format {
	st, err := f.GetStyle(sid)
	if err != nil || st == nil {
		return nil
	}
	l := &Format{}
	if st.Font != nil {
		l.B, l.I = st.Font.Bold, st.Font.Italic
		l.U = st.Font.Underline == "single"
		if c := strings.TrimPrefix(st.Font.Color, "#"); len(c) == 6 && c != "000000" {
			l.Fg = "#" + strings.ToLower(c)
		}
		l.St = st.Font.Strike
		if st.Font.Size > 0 && st.Font.Size != 11 {
			l.Sz = int(st.Font.Size + 0.5)
		}
		if st.Font.Family != "" && st.Font.Family != "Calibri" {
			l.Ff = st.Font.Family
		}
	}
	for _, b := range st.Border {
		v := xlsxBorderStyle[b.Style]
		if v == "" {
			continue
		}
		col := "#000000"
		if c := strings.TrimPrefix(b.Color, "#"); len(c) == 6 {
			col = "#" + strings.ToLower(c)
		}
		switch b.Type {
		case "top":
			l.Bt = v + " " + col
		case "right":
			l.Br = v + " " + col
		case "bottom":
			l.Bb = v + " " + col
		case "left":
			l.Bl = v + " " + col
		}
	}
	if len(st.Fill.Color) > 0 && st.Fill.Type == "pattern" && st.Fill.Pattern == 1 {
		if c := strings.TrimPrefix(st.Fill.Color[0], "#"); len(c) == 6 {
			l.Bg = "#" + strings.ToLower(c)
		}
	}
	if st.Alignment != nil {
		switch st.Alignment.Horizontal {
		case "left":
			l.Al = "l"
		case "center":
			l.Al = "c"
		case "right":
			l.Al = "r"
		}
		if st.Alignment.WrapText {
			l.Wr = "wrap"
		}
		switch st.Alignment.Vertical {
		case "top":
			l.Va = "t"
		case "center":
			l.Va = "m"
		case "bottom":
			l.Va = "b"
		}
		l.Ind = min(st.Alignment.Indent, 8)
		// xlsx writes 0 to 90 for counterclockwise and 91 to 180 for clockwise (91 is 1 degree down, 180 is 90 down); 255 is stacked
		switch tr := st.Alignment.TextRotation; {
		case tr >= 1 && tr <= 90:
			l.Rot = tr
		case tr >= 91 && tr <= 180:
			l.Rot = 90 - tr
		}
	}
	l.Fmt = xlsxToFmt(st)
	if *l == (Format{}) {
		return nil
	}
	return l
}

func xlsxToFmt(st *excelize.Style) string {
	if st.CustomNumFmt != nil && *st.CustomNumFmt != "" && *st.CustomNumFmt != "General" {
		return *st.CustomNumFmt
	}
	return builtinFormats[st.NumFmt]
}

// CSV writes the sheet the way it shows: formulas worked out, number formats applied.
func (g *Grid) CSV() ([]byte, error) {
	e := NewEval(g)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	lastRow, lastCol := 0, 0
	for k := range g.Cells {
		r, c, _ := ParseAddr(k)
		lastRow, lastCol = max(lastRow, r), max(lastCol, c)
	}
	if len(g.Cells) == 0 {
		return nil, nil
	}
	for r := 0; r <= lastRow; r++ {
		rec := make([]string, lastCol+1)
		for c := 0; c <= lastCol; c++ {
			a := Addr(r, c)
			if cell := g.Cells[a]; cell != nil && cell.V != "" {
				rec[c] = csvSafe(DisplayIn(e.Cell(a), cell.F, e.locale()))
			}
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// csvSafe stops a cell that starts like a formula from running as one when the file is opened in a spreadsheet.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+@", rune(s[0])) {
		return "'" + s
	}
	return s
}

// XLSX writes the sheet as an Excel file, one worksheet to a tab: formulas stay formulas, and the looks come along.
func (root *Grid) XLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	styles := map[Format]int{}
	ts := &tabSet{root: root, ev: map[*Grid]*Eval{}}
	for i, t := range root.All() {
		name := excelSheetName(t.TabName())
		if i == 0 {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				return nil, err
			}
		} else if _, err := f.NewSheet(name); err != nil {
			return nil, err
		}
		if err := t.writeSheet(f, name, ts.eval(t), styles, i); err != nil {
			return nil, err
		}
	}
	if err := root.writeWorkbookExtras(f); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	laid, err := withLayout(buf.Bytes(), root.All())
	if err != nil {
		return nil, err
	}
	return withAnswers(laid, root.All(), ts)
}

// excelSheetName is a tab name Excel accepts: no : \ / ? * [ ] and at most 31 characters.
func excelSheetName(n string) string {
	n = strings.Map(func(r rune) rune {
		if strings.ContainsRune(":\\/?*[]", r) {
			return '_'
		}
		return r
	}, n)
	if r := []rune(n); len(r) > 31 {
		n = string(r[:31])
	}
	return n
}

func (g *Grid) writeSheet(f *excelize.File, sheet string, e *Eval, styles map[Format]int, tab int) error {
	for _, k := range g.SortedKeys() {
		cell := g.Cells[k]
		if cell.V != "" {
			if _, _, isPic := pictureOf(cell.V); isPic {
				// writePictures draws the picture on the cell, so the cell holds it and not a long address; a picture placed in the cell is
				// a marker here that withLayout turns into the cell Excel writes for one
				if inCellImage(cell.V) {
					if err := f.SetCellFormula(sheet, k, "HLPIC"); err != nil {
						return err
					}
				}
			} else if strings.HasPrefix(cell.V, "=") {
				if err := f.SetCellFormula(sheet, k, cell.V[1:]); err != nil {
					return err
				}
			} else {
				v := e.Cell(k)
				var err error
				switch v.K {
				case 'n':
					err = f.SetCellFloat(sheet, k, v.N, -1, 64)
				case 'b':
					err = f.SetCellBool(sheet, k, v.N != 0)
				default:
					err = f.SetCellStr(sheet, k, cell.V)
				}
				if err != nil {
					return err
				}
			}
		}
		if cell.F != nil {
			sid, ok := styles[*cell.F]
			if !ok {
				st := &excelize.Style{Font: &excelize.Font{Bold: cell.F.B, Italic: cell.F.I, Strike: cell.F.St}}
				if cell.F.Sz > 0 {
					st.Font.Size = float64(cell.F.Sz)
				}
				if cell.F.Ff != "" {
					st.Font.Family = cell.F.Ff
				}
				for _, e := range []struct{ typ, v string }{{"top", cell.F.Bt}, {"right", cell.F.Br}, {"bottom", cell.F.Bb}, {"left", cell.F.Bl}} {
					if sty, col, ok := strings.Cut(e.v, " "); ok && xlsxBorderCode[sty] > 0 {
						st.Border = append(st.Border, excelize.Border{Type: e.typ, Color: col, Style: xlsxBorderCode[sty]})
					}
				}
				if cell.F.U {
					st.Font.Underline = "single"
				}
				if cell.F.Fg != "" {
					st.Font.Color = cell.F.Fg
				}
				if cell.F.Bg != "" {
					st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{cell.F.Bg}}
				}
				al := excelize.Alignment{WrapText: cell.F.Wr == "wrap", Indent: cell.F.Ind}
				switch cell.F.Al {
				case "l":
					al.Horizontal = "left"
				case "c":
					al.Horizontal = "center"
				case "r":
					al.Horizontal = "right"
				}
				switch cell.F.Va {
				case "t":
					al.Vertical = "top"
				case "m":
					al.Vertical = "center"
				case "b":
					al.Vertical = "bottom"
				}
				switch r := cell.F.Rot; {
				case r >= 1 && r <= 90:
					al.TextRotation = r
				case r <= -1 && r >= -90:
					al.TextRotation = 90 - r
				}
				if al != (excelize.Alignment{}) {
					st.Alignment = &al
				}
				if cell.F.Fmt != "" {
					nf := cell.F.Fmt
					st.CustomNumFmt = &nf
				}
				id, err := f.NewStyle(st)
				if err != nil {
					return err
				}
				sid = id
				styles[*cell.F] = id
			}
			if err := f.SetCellStyle(sheet, k, k, sid); err != nil {
				return err
			}
		}
	}
	for col, px := range g.W {
		w := float64(px) / 7
		if cw, ok := g.Cw[col]; ok && pxOfChars(cw) == px {
			w = cw // the width the file gave it, so saving does not round it
		}
		if err := f.SetColWidth(sheet, col, col, w); err != nil {
			return err
		}
	}
	for r, h := range g.H {
		if err := f.SetRowHeight(sheet, r+1, h); err != nil {
			return err
		}
	}
	links := 0
	for k, cell := range g.Cells {
		if cell.F == nil || cell.F.Hr == "" || !safeLink(cell.F.Hr) || links >= 60000 {
			continue
		}
		kind, loc := "External", cell.F.Hr
		if strings.HasPrefix(loc, "#") {
			kind, loc = "Location", strings.TrimPrefix(loc, "#")
		}
		if err := f.SetCellHyperLink(sheet, k, loc, kind); err != nil {
			return err
		}
		links++
	}
	if validColor(g.Color) {
		rgb := "FF" + strings.ToUpper(g.Color[1:])
		if err := f.SetSheetProps(sheet, &excelize.SheetPropsOptions{TabColorRGB: &rgb}); err != nil {
			return err
		}
	}
	for _, m := range g.Merges {
		if err := f.MergeCell(sheet, Addr(m.R1, m.C1), Addr(m.R2, m.C2)); err != nil {
			return err
		}
	}
	if err := writeHidden(f, sheet, g); err != nil {
		return err
	}
	if err := g.writeRules(f, sheet); err != nil {
		return err
	}
	if err := g.writeCharts(f, sheet); err != nil {
		return err
	}
	if err := g.writePictures(f, sheet, tab); err != nil {
		return err
	}
	if g.Fr > 0 || g.Fc > 0 {
		p := &excelize.Panes{Freeze: true, XSplit: g.Fc, YSplit: g.Fr, TopLeftCell: Addr(g.Fr, g.Fc), ActivePane: "bottomRight"}
		switch {
		case g.Fr > 0 && g.Fc == 0:
			p.ActivePane = "bottomLeft"
		case g.Fc > 0 && g.Fr == 0:
			p.ActivePane = "topRight"
		}
		if err := f.SetPanes(sheet, p); err != nil {
			return err
		}
	}
	return nil
}

// readLinksAndColor reads the links on the cells of an xlsx sheet, and the color of its tab.
func readLinksAndColor(f *excelize.File, sheet string, g *Grid) {
	if p, err := f.GetSheetProps(sheet); err == nil && p.TabColorRGB != nil && len(*p.TabColorRGB) == 8 {
		if c := "#" + strings.ToLower((*p.TabColorRGB)[2:]); validColor(c) {
			g.Color = c
		}
	}
	for k, cell := range g.Cells {
		ok, loc, err := f.GetCellHyperLink(sheet, k)
		if err != nil || !ok || loc == "" {
			continue
		}
		if !safeLink(loc) {
			loc = "#" + loc
		}
		if !safeLink(loc) {
			continue
		}
		nf := Format{}
		if cell.F != nil {
			nf = *cell.F
		}
		nf.Hr = loc
		cell.F = &nf
	}
}

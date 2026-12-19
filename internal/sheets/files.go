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
	f, err := excelize.OpenReader(rd)
	if err != nil {
		return nil, fmt.Errorf("sheets: xlsx: %w", err)
	}
	defer f.Close()
	names := f.GetSheetList()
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
	g.fit()
	return g, nil
}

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
	}
	l.Fmt = xlsxToFmt(st)
	if *l == (Format{}) {
		return nil
	}
	return l
}

func xlsxToFmt(st *excelize.Style) string {
	if st.CustomNumFmt != nil {
		switch *st.CustomNumFmt {
		case "0", "0.00", "#,##0", "#,##0.00", "0%", "0.00%", "$#,##0.00", "yyyy-mm-dd":
			return *st.CustomNumFmt
		}
	}
	switch st.NumFmt {
	case 1:
		return "0"
	case 2:
		return "0.00"
	case 3:
		return "#,##0"
	case 4:
		return "#,##0.00"
	case 9:
		return "0%"
	case 10:
		return "0.00%"
	}
	return ""
}

var fmtToXLSX = map[string]string{"0": "0", "0.00": "0.00", "#,##0": "#,##0", "#,##0.00": "#,##0.00", "0%": "0%", "0.00%": "0.00%", "$#,##0.00": "$#,##0.00"}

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
				rec[c] = csvSafe(Display(e.Cell(a), cell.F))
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
		if err := t.writeSheet(f, name, ts.eval(t), styles); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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

func (g *Grid) writeSheet(f *excelize.File, sheet string, e *Eval, styles map[Format]int) error {
	for _, k := range g.SortedKeys() {
		cell := g.Cells[k]
		if cell.V != "" {
			if strings.HasPrefix(cell.V, "=") {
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
				st := &excelize.Style{Font: &excelize.Font{Bold: cell.F.B, Italic: cell.F.I}}
				if cell.F.U {
					st.Font.Underline = "single"
				}
				if cell.F.Fg != "" {
					st.Font.Color = cell.F.Fg
				}
				if cell.F.Bg != "" {
					st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{cell.F.Bg}}
				}
				switch cell.F.Al {
				case "l":
					st.Alignment = &excelize.Alignment{Horizontal: "left"}
				case "c":
					st.Alignment = &excelize.Alignment{Horizontal: "center"}
				case "r":
					st.Alignment = &excelize.Alignment{Horizontal: "right"}
				}
				if nf, ok := fmtToXLSX[cell.F.Fmt]; ok {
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
		if err := f.SetColWidth(sheet, col, col, float64(px)/7); err != nil {
			return err
		}
	}
	return nil
}

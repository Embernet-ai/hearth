//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/extrame/xls"
)

// FromXLS reads an Excel 97 to 2003 file (.xls). Every sheet becomes a tab. Cells come in with the value they held, the
// number format, bold, italic, underline, strikethrough, font and size, alignment, wrapping, indent and rotation, merged
// blocks, hidden sheets left out and the links on cells. A formula comes in as the value Excel last worked out for it,
// because an .xls file stores formulas as compiled tokens and Hearth reads the answer, not the tokens. Cell fill and font
// colors are not read, because the file keeps them as palette numbers.
func FromXLS(rd io.Reader) (*Grid, error) {
	data, err := io.ReadAll(io.LimitReader(rd, 64<<20))
	if err != nil {
		return nil, err
	}
	wb, err := xls.OpenReader(bytes.NewReader(data), "utf-8")
	if err != nil || wb == nil {
		if err == nil {
			err = errors.New("no workbook")
		}
		return nil, fmt.Errorf("sheets: xls: %w", err)
	}
	defer wb.Close()
	var order []int
	for i := 0; i < wb.NumSheets(); i++ {
		if s := wb.GetSheet(i); s != nil && s.Visibility == xls.WorkSheetVisible {
			order = append(order, i)
		}
	}
	if len(order) == 0 {
		return nil, errors.New("sheets: that file has no sheet in it")
	}
	if len(order) > MaxTabs {
		order = order[:MaxTabs]
	}
	// First pass: read each cell's look while the workbook still knows its styles.
	looks := make([]map[[2]int]*Format, len(order))
	for si, idx := range order {
		s := wb.GetSheet(idx)
		looks[si] = map[[2]int]*Format{}
		if int(s.MaxRow) >= MaxRows {
			return nil, ErrTooBig
		}
		for r := 0; r <= int(s.MaxRow); r++ {
			row := s.Row(r)
			if row == nil || row.IsEmpty() {
				continue
			}
			for c := row.FirstCol(); c <= row.LastCol() && c < MaxCols; c++ {
				if st, ok := row.Style(c); ok {
					if f := xlsLook(st, !wb.Is5ver, wb.Fonts); f != nil {
						looks[si][[2]int{r, c}] = f
					}
				}
			}
		}
	}
	// Second pass: with the styles dropped the workbook hands back every number as the number itself, not as the text its
	// format would draw.
	for i := range wb.Xfs {
		wb.Xfs[i] = nil
	}
	var root *Grid
	for si, idx := range order {
		s := wb.GetSheet(idx)
		g := New()
		for r := 0; r <= int(s.MaxRow); r++ {
			row := s.Row(r)
			if row == nil || row.IsEmpty() {
				continue
			}
			for c := row.FirstCol(); c <= row.LastCol() && c < MaxCols; c++ {
				v := row.ColExact(c)
				f := looks[si][[2]int{r, c}]
				if h := s.Hyperlink(r, c); h != nil && h.IsUrl && safeLink(h.Url) {
					if f == nil {
						f = &Format{}
					}
					f.Hr = h.Url
					if v == "" {
						v = h.Description
					}
				}
				if v == "" && f == nil {
					continue
				}
				g.Cells[Addr(r, c)] = &Cell{V: v, F: f}
			}
		}
		for _, m := range s.MergedCells() {
			if int(m.LastRowB) < MaxRows && int(m.LastColB) < MaxCols {
				g.Merges = append(g.Merges, Merge{R1: int(m.FirstRowB), C1: int(m.FristColB), R2: int(m.LastRowB), C2: int(m.LastColB)})
			}
		}
		g.fit()
		for _, m := range g.Merges {
			g.Rows, g.Cols = max(g.Rows, m.R2+1), max(g.Cols, m.C2+1)
		}
		if si == 0 {
			root = g
			root.Name = s.Name
			continue
		}
		g.Name, g.ID = s.Name, fmt.Sprintf("t%d", si+1)
		root.Tabs = append(root.Tabs, g)
	}
	return root, nil
}

// xlsLook turns an .xls style into a cell format, nil when it says nothing a plain cell does not.
func xlsLook(st xls.CellStyle, biff8 bool, fonts []xls.Font) *Format {
	// The file numbers its fonts with 4 left out, so a style naming font n (5 or more) means the (n-1)th the reader kept.
	for i := range fonts {
		if &fonts[i] == st.Font && i >= 5 {
			st.Font = &fonts[i-1]
			break
		}
	}
	f := &Format{}
	if st.Format != "" && !strings.EqualFold(st.Format, "general") && st.Format != "@" {
		f.Fmt = st.Format
	}
	if st.Font != nil {
		if in := st.Font.Info; in != nil {
			f.B = in.Bold >= 700
			f.I = in.Flag&0x2 != 0
			f.St = in.Flag&0x8 != 0
			f.U = in.Underline != 0
			if pt := int(in.Height) / 20; pt > 0 && pt != 10 && pt != 11 {
				f.Sz = pt
			}
		}
		if n := st.Font.Name; n != "" && !strings.EqualFold(n, "Arial") && !strings.EqualFold(n, "Calibri") {
			f.Ff = n
		}
	}
	if !biff8 {
		if *f == (Format{}) {
			return nil
		}
		return f
	}
	switch st.Align & 7 {
	case 1:
		f.Al = "l"
	case 2:
		f.Al = "c"
	case 3:
		f.Al = "r"
	}
	if st.Align&8 != 0 {
		f.Wr = "wrap"
	}
	switch (st.Align >> 4) & 7 {
	case 0:
		f.Va = "t"
	case 1:
		f.Va = "m"
	}
	f.Ind = int(st.Ident & 0xF)
	switch {
	case st.Rotation >= 1 && st.Rotation <= 90:
		f.Rot = int(st.Rotation)
	case st.Rotation >= 91 && st.Rotation <= 180:
		f.Rot = -(int(st.Rotation) - 90)
	}
	if *f == (Format{}) {
		return nil
	}
	return f
}

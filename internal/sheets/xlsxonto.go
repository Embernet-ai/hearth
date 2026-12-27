//go:build !(js && wasm)

package sheets

import (
	"bytes"
)

// XLSXOnto writes the workbook for the Excel file it was read from. A workbook nobody changed is the file itself, every part of it byte for byte, so
// opening and closing a file never rewrites what it holds that Hearth does not show; a changed workbook is written from the workbook.
// The test of "nobody changed it" is that writing the file as it reads and writing the workbook give the same bytes.
func (root *Grid) XLSXOnto(cur []byte) ([]byte, error) {
	gen, err := root.XLSX()
	if err != nil || len(cur) == 0 {
		return gen, err
	}
	g0, err := FromXLSX(bytes.NewReader(cur))
	if err != nil {
		return gen, nil
	}
	if b0, err := g0.XLSX(); err == nil && bytes.Equal(b0, gen) {
		return cur, nil
	}
	tabs := map[string]*Grid{}
	for _, t := range root.All() {
		tabs[excelSheetName(t.TabName())] = t
	}
	orig := map[string]*Grid{}
	for _, t := range g0.All() {
		orig[excelSheetName(t.TabName())] = t
	}
	return carryXLSX(gen, cur, tabs, orig), nil
}

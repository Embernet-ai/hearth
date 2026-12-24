//go:build !(js && wasm)

package sheets

import (
	"encoding/base64"
	"regexp"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Pictures travel through xlsx files the way Google Sheets carries them: a picture in a cell (Hearth's IMAGE with the picture
// held in the formula) downloads as a real picture anchored on that cell, and a picture an xlsx file holds on a cell opens as
// that cell's picture. Google lists images among what Sheets keeps when you open an Excel file, at
// https://support.google.com/docs/answer/9109390.

// maxPictureBytes and maxPictures keep one file from filling a sheet with images.
const (
	maxPictureBytes = 2 << 20
	maxPictures     = 200
)

var dataImageFormula = regexp.MustCompile(`^=IMAGE\(\s*"data:image/(png|jpeg|gif);base64,([A-Za-z0-9+/=]+)"\s*[,)]`)

// pictureOf is the picture a cell holds in its IMAGE formula, when that formula carries the picture itself.
func pictureOf(v string) (ext string, data []byte, ok bool) {
	m := dataImageFormula.FindStringSubmatch(v)
	if m == nil {
		return "", nil, false
	}
	b, err := base64.StdEncoding.DecodeString(m[2])
	if err != nil || len(b) == 0 || len(b) > maxPictureBytes {
		return "", nil, false
	}
	return "." + m[1], b, true
}

// writePictures puts the picture of each cell that holds one into the sheet, anchored on that cell.
func (g *Grid) writePictures(f *excelize.File, sheet string) error {
	n := 0
	for _, k := range g.SortedKeys() {
		cell := g.Cells[k]
		if n >= maxPictures || cell.V == "" {
			continue
		}
		ext, b, ok := pictureOf(cell.V)
		if !ok {
			continue
		}
		pic := &excelize.Picture{Extension: ext, File: b, Format: &excelize.GraphicOptions{AutoFit: true, LockAspectRatio: true, Positioning: "oneCell"}}
		if err := f.AddPictureFromBytes(sheet, k, pic); err != nil {
			return err
		}
		n++
	}
	return nil
}

// readPictures reads the pictures an xlsx sheet holds on cells into IMAGE formulas on those cells. A cell that already holds
// something keeps it, and a picture too large or of a kind a page cannot show is left out.
func readPictures(f *excelize.File, sheet string, g *Grid) {
	cells, err := f.GetPictureCells(sheet)
	if err != nil {
		return
	}
	n := 0
	for _, name := range cells {
		pics, err := f.GetPictures(sheet, name)
		if err != nil || len(pics) == 0 || n >= maxPictures {
			continue
		}
		p := pics[0]
		ext := strings.ToLower(strings.TrimPrefix(p.Extension, "."))
		if ext == "jpg" {
			ext = "jpeg"
		}
		if (ext != "png" && ext != "jpeg" && ext != "gif") || len(p.File) == 0 || len(p.File) > maxPictureBytes {
			continue
		}
		col, row, err := excelize.CellNameToCoordinates(name)
		if err != nil || row > MaxRows || col > MaxCols {
			continue
		}
		a := Addr(row-1, col-1)
		if c := g.Cells[a]; c != nil && c.V != "" {
			continue
		}
		v := `=IMAGE("data:image/` + ext + `;base64,` + base64.StdEncoding.EncodeToString(p.File) + `")`
		if c := g.Cells[a]; c != nil {
			c.V = v
		} else {
			g.Cells[a] = &Cell{V: v}
		}
		n++
	}
	g.fit()
}

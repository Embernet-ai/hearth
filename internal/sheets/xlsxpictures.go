//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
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

var dataImageFormula = regexp.MustCompile(`^=IMAGE\(\s*"data:image/(png|jpeg|gif|svg\+xml|x-emf|x-wmf);base64,([A-Za-z0-9+/=]+)"\s*[,)]`)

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
	return extOfMime(m[1]), b, true
}

// writePictures puts the picture of each cell that holds one into the sheet, anchored on that cell.
func (g *Grid) writePictures(f *excelize.File, sheet string, tab int) error {
	if err := g.writeFloating(f, sheet, tab); err != nil {
		return err
	}
	n := 0
	for _, k := range g.SortedKeys() {
		cell := g.Cells[k]
		if n >= maxPictures || cell.V == "" {
			continue
		}
		ext, b, ok := pictureOf(cell.V)
		if !ok || inCellImage(cell.V) || rawPicture(ext) {
			continue // a picture the Excel library cannot take stays in its formula
		}
		pic := &excelize.Picture{Extension: ext, File: b, Format: &excelize.GraphicOptions{Name: cellImageName, AutoFit: true, LockAspectRatio: true, Positioning: "oneCell"}}
		if err := f.AddPictureFromBytes(sheet, k, pic); err != nil {
			return err
		}
		n++
	}
	return nil
}

// writeFloating puts the pictures floating over the sheet in, each where it was: the Excel library places it in whole pixels, and
// withLayout then sets the exact numbers.
func (g *Grid) writeFloating(f *excelize.File, sheet string, tab int) error {
	for i, p := range g.Pics {
		m := dataPicture.FindStringSubmatch(p.U)
		if m == nil || i >= maxPictures {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(m[2])
		if err != nil || len(b) == 0 {
			continue
		}
		ext := extOfMime(m[1])
		if rawPicture(ext) {
			// the Excel library only takes pictures it can decode, so a stand-in goes in and withLayout puts the real file over it
			ext, b = ".png", standIn(tab, i)
		}
		pic := &excelize.Picture{Extension: ext, File: b, Format: &excelize.GraphicOptions{Name: fmt.Sprintf("hlpic-%d-%d", tab, i), AltText: p.Alt, OffsetX: int(p.X / EMUPerPixel), OffsetY: int(p.Y / EMUPerPixel), ScaleX: 1, ScaleY: 1, Positioning: "oneCell"}}
		if err := f.AddPictureFromBytes(sheet, Addr(p.R, p.C), pic); err != nil {
			return err
		}
	}
	return nil
}

var dataPicture = regexp.MustCompile(`^data:image/(png|jpeg|gif|svg\+xml|x-emf|x-wmf);base64,([A-Za-z0-9+/=]+)$`)

// cellImageName is the name the picture of a cell's IMAGE formula carries in the file, so reading it back tells it from a picture
// floating over the sheet.
const cellImageName = "hearth-cell-image"

// inCellImage is a picture held in a cell's IMAGE formula that Excel keeps as a picture placed in the cell, which is the
// formula with its sizing argument set to 1 (fit in the cell). The other pictures in IMAGE formulas hang on their cell.
func inCellImage(v string) bool {
	if _, _, ok := pictureOf(v); !ok {
		return false
	}
	rest := strings.ReplaceAll(v[strings.LastIndex(v, `"`)+1:], " ", "")
	return rest == ",1)"
}

// extOfMime is the file extension for the subtype of a picture's data address.
func extOfMime(sub string) string {
	switch sub {
	case "svg+xml":
		return ".svg"
	case "x-emf":
		return ".emf"
	case "x-wmf":
		return ".wmf"
	}
	return "." + sub
}

// mimeSubtype is the subtype of a picture's data address for a file extension without its dot.
func mimeSubtype(ext string) string {
	switch ext {
	case "svg":
		return "svg+xml"
	case "emf":
		return "x-emf"
	case "wmf":
		return "x-wmf"
	}
	return ext
}

// mimeOfExt is the content type a file extension (with its dot) goes by in the package.
func mimeOfExt(ext string) string {
	return "image/" + mimeSubtype(strings.TrimPrefix(ext, "."))
}

// rawPicture is a picture kind Hearth carries without decoding it: an svg, or a Windows metafile.
func rawPicture(ext string) bool { return ext == ".svg" || ext == ".emf" || ext == ".wmf" }

// standIn is a one pixel png that is different for each floating picture, so the Excel library keeps each in a file of its own.
func standIn(tab, i int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, 1, 1))
	n := tab*maxPictures + i + 1
	m.Set(0, 0, color.RGBA{R: uint8(n), G: uint8(n >> 8), B: uint8(n >> 16), A: 255})
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}

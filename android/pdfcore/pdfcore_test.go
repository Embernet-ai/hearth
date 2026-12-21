package pdfcore

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/patrickryan01/halyard/pdftools"
)

func pic(c color.Color, enc func(*bytes.Buffer, image.Image) error) []byte {
	im := image.NewRGBA(image.Rect(0, 0, 60, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 60; x++ {
			im.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := enc(&b, im); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// A scan of two pages becomes a two page PDF, and a signature lands on one of them: the whole path the app uses.
func TestScanThenSign(t *testing.T) {
	b := NewPDFBuilder()
	b.AddPage(pic(color.White, func(w *bytes.Buffer, i image.Image) error { return jpeg.Encode(w, i, nil) }))
	b.AddPage(pic(color.Gray{Y: 200}, func(w *bytes.Buffer, i image.Image) error { return jpeg.Encode(w, i, nil) }))
	pdf, err := b.Bytes()
	if err != nil || b.Pages() != 2 {
		t.Fatalf("scan = %v pages %d", err, b.Pages())
	}
	sig := pic(color.Black, func(w *bytes.Buffer, i image.Image) error { return png.Encode(w, i) })
	out, err := SignPDF(pdf, 2, sig, 0.1, 0.1, 0.3, 0.1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := pdftools.PageCount(out); err != nil || n != 2 {
		t.Fatalf("signed pdf has %d pages, %v", n, err)
	}
	if _, err := SignPDF(pdf, 9, sig, 0.1, 0.1, 0.3, 0.1, 0); err == nil {
		t.Error("a page that does not exist was accepted")
	}
}

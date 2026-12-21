// Package pdfcore is the Go half of the PDF tools in the Hearth phone app: the one library Halyard and Hearth share writes onto PDFs and builds
// them from scans with pdfcpu, through this thin surface that gomobile binds into the app. It holds no logic of its own; the work is the
// halyard repository's pdftools package, pinned in go.mod.
package pdfcore

import "github.com/patrickryan01/halyard/pdftools"

// SignPDF flattens the PNG picture onto a page (1 based) of the PDF and returns the new PDF. x, y and w are fractions of the page width from the
// top left, h a fraction of its height, and rotation is in degrees.
func SignPDF(pdf []byte, page int, png []byte, x, y, w, h, rotation float64) ([]byte, error) {
	return pdftools.Stamp(pdf, page, png, x, y, w, h, rotation)
}

// PDFBuilder collects scanned pages, in order, and writes them as one PDF.
type PDFBuilder struct{ pages [][]byte }

// NewPDFBuilder starts an empty scan.
func NewPDFBuilder() *PDFBuilder { return &PDFBuilder{} }

// AddPage adds one picture (JPEG or PNG) as the next page.
func (b *PDFBuilder) AddPage(img []byte) { b.pages = append(b.pages, append([]byte(nil), img...)) }

// Pages is how many pages have been added.
func (b *PDFBuilder) Pages() int { return len(b.pages) }

// Bytes writes the PDF.
func (b *PDFBuilder) Bytes() ([]byte, error) { return pdftools.FromImages(b.pages) }

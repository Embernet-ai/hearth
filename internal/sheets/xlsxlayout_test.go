//go:build !(js && wasm)

package sheets

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"io"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, b := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(b))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func unzipOf(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

const hdr = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// excelLike is a workbook laid out the way Excel saves one with custom widths and heights, a floating picture on a oneCellAnchor and
// a picture placed in a cell: the shape of the Cover tab of the workbook Jeff reported (2026-12-26), without anything of the customer's.
func excelLike(t *testing.T) []byte {
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	return zipOf(t, map[string]string{
		"[Content_Types].xml":                     hdr + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="png" ContentType="image/png"/><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/metadata.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheetMetadata+xml"/><Override PartName="/xl/richData/richValueRel.xml" ContentType="application/vnd.ms-excel.richvaluerel+xml"/><Override PartName="/xl/richData/rdrichvalue.xml" ContentType="application/vnd.ms-excel.rdrichvalue+xml"/><Override PartName="/xl/richData/rdrichvaluestructure.xml" ContentType="application/vnd.ms-excel.rdrichvaluestructure+xml"/><Override PartName="/xl/drawings/drawing1.xml" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/></Types>`,
		"_rels/.rels":                             hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":                         hdr + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Cover" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels":              hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sheetMetadata" Target="metadata.xml"/><Relationship Id="rId3" Type="http://schemas.microsoft.com/office/2017/06/relationships/rdRichValue" Target="richData/rdrichvalue.xml"/><Relationship Id="rId4" Type="http://schemas.microsoft.com/office/2017/06/relationships/rdRichValueStructure" Target="richData/rdrichvaluestructure.xml"/><Relationship Id="rId5" Type="http://schemas.microsoft.com/office/2022/10/relationships/richValueRel" Target="richData/richValueRel.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":                hdr + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><dimension ref="B1:C36"/><sheetFormatPr defaultRowHeight="16.5"/><cols><col min="1" max="1" width="2.77734375" customWidth="1"/><col min="2" max="2" width="5.6640625" customWidth="1"/><col min="3" max="4" width="80.33203125" style="10" customWidth="1"/><col min="5" max="5" width="9.1" /></cols><sheetData><row r="1" ht="12" customHeight="1"/><row r="21" ht="35.25"><c r="C21" t="inlineStr"><is><t>Title</t></is></c></row><row r="34" ht="69.95" customHeight="1"><c r="C34" t="e" vm="1"><v>#VALUE!</v></c></row><row r="35" ht="50.1" customHeight="1"><c r="C35" t="e" vm="2"><v>#VALUE!</v></c></row></sheetData><drawing r:id="rId1"/></worksheet>`,
		"xl/worksheets/_rels/sheet1.xml.rels":     hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/drawing" Target="../drawings/drawing1.xml"/></Relationships>`,
		"xl/drawings/drawing1.xml":                hdr + `<xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><xdr:oneCellAnchor><xdr:from><xdr:col>2</xdr:col><xdr:colOff>1933575</xdr:colOff><xdr:row>1</xdr:row><xdr:rowOff>171450</xdr:rowOff></xdr:from><xdr:ext cx="2786454" cy="3629025"/><xdr:pic><xdr:nvPicPr><xdr:cNvPr id="2" name="Picture 1" descr="Fireball logo"/><xdr:cNvPicPr/></xdr:nvPicPr><xdr:blipFill><a:blip xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" r:embed="rId1"/></xdr:blipFill><xdr:spPr><a:xfrm><a:off x="2286000" y="381000"/><a:ext cx="2786454" cy="3629025"/></a:xfrm></xdr:spPr></xdr:pic><xdr:clientData/></xdr:oneCellAnchor></xdr:wsDr>`,
		"xl/drawings/_rels/drawing1.xml.rels":     hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image1.png"/></Relationships>`,
		"xl/metadata.xml":                         hdr + `<metadata xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:xlrd="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata"><metadataTypes count="1"><metadataType name="XLRICHVALUE" minSupportedVersion="120000"/></metadataTypes><futureMetadata name="XLRICHVALUE" count="2"><bk><extLst><ext uri="{3e2802c4-a4d2-4d8b-9148-e3be6c30e623}"><xlrd:rvb i="0"/></ext></extLst></bk><bk><extLst><ext uri="{3e2802c4-a4d2-4d8b-9148-e3be6c30e623}"><xlrd:rvb i="1"/></ext></extLst></bk></futureMetadata><valueMetadata count="2"><bk><rc t="1" v="0"/></bk><bk><rc t="1" v="1"/></bk></valueMetadata></metadata>`,
		"xl/richData/rdrichvalue.xml":             hdr + `<rvData xmlns="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata" count="2"><rv s="0"><v>0</v><v>5</v></rv><rv s="0"><v>1</v><v>5</v></rv></rvData>`,
		"xl/richData/rdrichvaluestructure.xml":    hdr + `<rvStructures xmlns="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata" count="1"><s t="_localImage"><k n="_rvRel:LocalImageIdentifier" t="i"/><k n="CalcOrigin" t="i"/></s></rvStructures>`,
		"xl/richData/richValueRel.xml":            hdr + `<richValueRels xmlns="http://schemas.microsoft.com/office/spreadsheetml/2022/richvaluerel" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><rel r:id="rId1"/><rel r:id="rId2"/></richValueRels>`,
		"xl/richData/_rels/richValueRel.xml.rels": hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image2.png"/><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image1.png"/></Relationships>`,
		"xl/media/image1.png":                     string(png),
		"xl/media/image2.png":                     string(png) + "",
	})
}

func TestXLSXReadsColumnWidthsAndRowHeights(t *testing.T) {
	g, err := FromXLSX(bytes.NewReader(excelLike(t)))
	if err != nil {
		t.Fatal(err)
	}
	// Excel stores a width in characters of the workbook's default font, and the pixels are that width times the font's widest digit. These
	// widths (2.77734375, 5.6640625, 80.33203125) are whole pixels only at 9 pixels a digit, which is the default font of Jeff's workbook,
	// Rockwell Nova 12: the reader finds the digit width from the widths themselves, so a column is 25, 51 and 723 pixels, not 19, 40 and 562.
	for col, want := range map[string]int{"A": 25, "B": 51, "C": 723, "D": 723} {
		if g.W[col] != want {
			t.Errorf("column %s is %d px, want %d (all: %v)", col, g.W[col], want, g.W)
		}
	}
	if _, ok := g.W["E"]; ok {
		t.Errorf("a column without customWidth keeps the default width, got %d", g.W["E"])
	}
	if g.H[0] != 12 || g.H[33] != 69.95 || g.H[34] != 50.1 {
		t.Errorf("row heights not read: %v", g.H)
	}
	if _, ok := g.H[20]; ok {
		t.Errorf("a row without customHeight is auto fit, got %v", g.H[20])
	}
}

func TestXLSXReadsFloatingPictureAtItsSize(t *testing.T) {
	g, err := FromXLSX(bytes.NewReader(excelLike(t)))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Pics) != 1 {
		t.Fatalf("want the one floating picture, got %d", len(g.Pics))
	}
	p := g.Pics[0]
	if p.R != 1 || p.C != 2 || p.X != 1933575 || p.Y != 171450 || p.CX != 2786454 || p.CY != 3629025 || p.Alt != "Fireball logo" || !strings.HasPrefix(p.U, "data:image/png;base64,") {
		t.Fatalf("the picture is not where and as big as the file says: %+v", p)
	}
	if got := g.Cells["B2"]; got != nil {
		t.Fatalf("a floating picture must not shrink into a cell: %+v", got)
	}
}

func TestXLSXReadsPicturesPlacedInCells(t *testing.T) {
	g, err := FromXLSX(bytes.NewReader(excelLike(t)))
	if err != nil {
		t.Fatal(err)
	}
	want := `=IMAGE("data:image/png;base64,` + tinyPNG + `",1)`
	for _, a := range []string{"C34", "C35"} {
		if c := g.Cells[a]; c == nil || c.V != want {
			t.Fatalf("%s should hold its picture, got %+v", a, c)
		}
	}
	if c := g.Cells["C21"]; c == nil || c.V != "Title" {
		t.Fatalf("a text cell changed: %+v", c)
	}
}

// Saving writes back the widths, heights, pictures and cell pictures the file came with, so it opens again as it was.
func TestXLSXSaveKeepsWidthsHeightsAndPictures(t *testing.T) {
	g, err := FromXLSX(bytes.NewReader(excelLike(t)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	parts := unzipOf(t, out)
	sheet := parts["xl/worksheets/sheet1.xml"]
	// the saved file's default font is Calibri 11 (7 pixels a digit), so the widths are written in those characters: the same 723, 25 and 51 pixels
	for _, want := range []string{`ht="69.95"`, `ht="50.1"`, `ht="12"`, `vm="1"`, `vm="2"`} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the saved sheet lacks %s:\n%.2000s", want, sheet)
		}
	}
	if strings.Contains(sheet, "HLPIC") || strings.Contains(sheet, `t="str"><f>`) {
		t.Errorf("a picture cell was saved as a formula: %.2000s", sheet)
	}
	for _, n := range []string{"xl/metadata.xml", "xl/richData/rdrichvalue.xml", "xl/richData/rdrichvaluestructure.xml", "xl/richData/richValueRel.xml", "xl/richData/_rels/richValueRel.xml.rels"} {
		if parts[n] == "" {
			t.Errorf("%s is not in the saved file", n)
		}
	}
	d := parts["xl/drawings/drawing1.xml"]
	for _, want := range []string{`<xdr:colOff>1933575</xdr:colOff>`, `<xdr:rowOff>171450</xdr:rowOff>`, `cx="2786454" cy="3629025"`} {
		if !strings.Contains(d, want) {
			t.Errorf("the saved drawing lacks %s:\n%s", want, d)
		}
	}
	back, err := FromXLSX(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if back.W["A"] != 25 || back.W["B"] != 51 || back.W["C"] != 723 {
		t.Errorf("the saved widths are not the same pixels: %v", back.W)
	}
	for col, px := range g.W {
		if back.W[col] != px || math.Abs(back.Cw[col]-g.Cw[col]) > 0.001 {
			t.Errorf("column %s: %d px %v chars, came back %d px %v chars", col, px, g.Cw[col], back.W[col], back.Cw[col])
		}
	}
	for r, h := range g.H {
		if back.H[r] != h {
			t.Errorf("row %d: %v pt came back %v", r+1, h, back.H[r])
		}
	}
	if len(back.Pics) != 1 || back.Pics[0] != g.Pics[0] {
		t.Errorf("the floating picture changed: %+v want %+v", back.Pics, g.Pics)
	}
	for _, a := range []string{"C34", "C35"} {
		if back.Cells[a] == nil || back.Cells[a].V != g.Cells[a].V {
			t.Errorf("%s: the picture in the cell changed: %+v", a, back.Cells[a])
		}
	}
	// and a second save writes the same layout
	again, err := back.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	if unzipOf(t, again)["xl/worksheets/sheet1.xml"] != sheet {
		t.Errorf("a second save changed the sheet")
	}
}

func TestRowAndColumnInsertsMoveHeightsAndPictures(t *testing.T) {
	g, err := FromXLSX(bytes.NewReader(excelLike(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 2}); err != nil {
		t.Fatal(err)
	}
	if g.H[2] != 12 || g.H[35] != 69.95 || g.Pics[0].R != 3 {
		t.Fatalf("a row insert left the layout behind: H=%v pic=%+v", g.H, g.Pics[0])
	}
	if err := g.Apply(Op{T: "ins", Axis: "c", At: 0, N: 1}); err != nil {
		t.Fatal(err)
	}
	if g.W["D"] != 723 || pxOfChars(g.Cw["D"]) != 723 || g.Pics[0].C != 3 {
		t.Fatalf("a column insert left the layout behind: W=%v Cw=%v pic=%+v", g.W, g.Cw, g.Pics[0])
	}
	if err := g.Apply(Op{T: "del", Axis: "r", At: 3, N: 1}); err != nil {
		t.Fatal(err)
	}
	if len(g.Pics) != 0 {
		t.Fatalf("a picture whose row was deleted should go: %+v", g.Pics)
	}
}

// A hand-built sheet with pictures placed in cells also saves as cell pictures, and the same image used twice is stored once.
func TestXLSXWritesPicturesPlacedInCells(t *testing.T) {
	img := `=IMAGE("data:image/png;base64,` + tinyPNG + `",1)`
	g := grid(map[string]string{"A1": "x", "B2": img, "C3": img})
	out, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	parts := unzipOf(t, out)
	n := 0
	for k := range parts {
		if strings.HasPrefix(k, "xl/media/hlrich") {
			n++
		}
	}
	if n != 1 || !strings.Contains(parts["xl/worksheets/sheet1.xml"], `vm="2"`) {
		t.Fatalf("want one stored image used by two cells, got %d media", n)
	}
	back, err := FromXLSX(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"B2", "C3"} {
		if back.Cells[a] == nil || back.Cells[a].V != img {
			t.Fatalf("%s: %+v", a, back.Cells[a])
		}
	}
}

// JEFF_XLSX points at the workbook Jeff sent (kept in the codex evidence, not in this repo): the Cover tab must read and save as Excel wrote it.
func TestXLSXJeffsWorkbook(t *testing.T) {
	p := os.Getenv("JEFF_XLSX")
	if p == "" {
		t.Skip("JEFF_XLSX is not set")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	g, err := FromXLSX(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if g.TabName() != "Cover" || g.W["C"] != 723 || g.W["A"] != 25 || g.H[33] != 69.95 || g.H[34] != 50.1 || len(g.Pics) != 2 {
		t.Fatalf("Cover: Cw=%v H=%v pics=%d", g.Cw, g.H, len(g.Pics))
	}
	if p := g.Pics[0]; p.CX != 2786454 || p.CY != 3629025 || p.C != 2 || p.X != 1933575 {
		t.Fatalf("the Fireball logo: %+v", p)
	}
	if !strings.HasPrefix(g.Cells["C34"].V, `=IMAGE("data:image/png`) || !strings.HasPrefix(g.Cells["C35"].V, `=IMAGE("data:image/png`) {
		t.Fatalf("the partner logos did not load: %q", g.Cells["C34"].V)
	}
	if ci := g.All()[1]; ci.W["A"] != 214 || ci.W["B"] != 630 {
		t.Fatalf("Customer Info columns A and B are 214 and 630 pixels in the file: %v", ci.W)
	}
	if c := g.All()[1].Cells["B12"]; c == nil || c.F == nil || c.F.Bb == "" {
		t.Fatalf("Customer Info B12, a ruled blank, did not load: %+v", c)
	}
	if pr := g.All()[2]; pr.W["C"] != 570 {
		t.Fatalf("Project column C is 570 pixels in the file: %v", pr.W)
	}
	out, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	for i, tb := range g.All() {
		bt := back.All()[i]
		if len(bt.Pics) != len(tb.Pics) || len(bt.H) != len(tb.H) || len(bt.W) != len(tb.W) {
			t.Errorf("tab %s lost layout on save", tb.TabName())
		}
		for r, h := range tb.H {
			if bt.H[r] != h {
				t.Errorf("tab %s row %d: %v became %v", tb.TabName(), r+1, h, bt.H[r])
			}
		}
		for c, w := range tb.Cw {
			if bt.Cw[c] != w {
				t.Errorf("tab %s column %s: %v became %v", tb.TabName(), c, w, bt.Cw[c])
			}
		}
	}
	if os.Getenv("SAVE_XLSX") != "" {
		os.WriteFile(os.Getenv("SAVE_XLSX"), out, 0o644)
	}
}

// Excel keeps a style on a cell that holds nothing: a ruled or shaded blank after the last value in its row, or a whole row of them. The reader
// used to stop at the last value of each row, so those cells, and the rules and fills on them, were dropped the first time a workbook was saved
// (Customer Info B12 and B30 in the workbook Jeff reported, 2026-12-27).
func TestXLSXKeepsStyledBlankCellsAcrossASave(t *testing.T) {
	f := excelize.NewFile()
	rule, _ := f.NewStyle(&excelize.Style{Border: []excelize.Border{{Type: "bottom", Color: "000000", Style: 1}}, Fill: excelize.Fill{Type: "pattern", Color: []string{"FFF2CC"}, Pattern: 1}})
	if err := f.SetCellValue("Sheet1", "A1", "Title"); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"B1", "C1", "A3", "B3", "D4"} {
		if err := f.SetCellStyle("Sheet1", a, a, rule); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	g, err := FromXLSX(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	check := func(g *Grid, when string) {
		t.Helper()
		for _, a := range []string{"B1", "C1", "A3", "B3", "D4"} {
			c := g.Cells[a]
			if c == nil || c.F == nil || c.F.Bb == "" || c.F.Bg != "#fff2cc" || c.V != "" {
				t.Errorf("%s: %s lost its rule and fill: %+v", when, a, c)
			}
		}
		if c := g.Cells["A1"]; c == nil || c.V != "Title" {
			t.Errorf("%s: A1 changed: %+v", when, c)
		}
		if g.Cells["E1"] != nil || g.Cells["A2"] != nil {
			t.Errorf("%s: a cell nobody styled appeared", when)
		}
	}
	check(g, "read")
	out, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	check(back, "after a save")
}

func TestXLSXColumnPixelsFollowTheDefaultFontsDigitWidth(t *testing.T) {
	// a workbook on Calibri 11 stores widths in 7 pixel digits: 8.43 is Excel's own default, 64 pixels
	for _, tc := range []struct {
		name   string
		widths []float64
		want   int
	}{
		{"calibri", []float64{8.7109375, 13.7109375, 20.7109375}, 7},
		{"rockwell", []float64{2.77734375, 5.6640625, 23.77734375}, 9},
		{"only whole numbers, so the default font decides", []float64{10, 20, 30}, 7},
	} {
		if got := digitWidthOf(tc.widths, 11); got != tc.want {
			t.Errorf("%s: %d pixels a digit, want %d", tc.name, got, tc.want)
		}
	}
	if got := digitWidthOf([]float64{10, 20}, 12); got != 8 {
		t.Errorf("whole numbers on a 12 point default font: %d, want 8", got)
	}
}

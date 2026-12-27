//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/opc"

	"github.com/xuri/excelize/v2"
)

// a workbook with what the workbook model has no way to write back: a chart of a kind it does not draw, a styled chart, a floating picture and a pivot table
func gapsBook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	s := "Sheet1"
	f.SetSheetRow(s, "A1", &[]any{"Region", "Product", "Sales"})
	rows := [][]any{{"East", "Nuts", 120}, {"East", "Bolts", 80}, {"West", "Nuts", 60}, {"West", "Bolts", 140}, {"North", "Nuts", 90}}
	for i, r := range rows {
		f.SetSheetRow(s, fmt.Sprintf("A%d", i+2), &r)
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.AddChart(s, "F2", &excelize.Chart{Type: excelize.Col3D, Series: []excelize.ChartSeries{{Name: "Sheet1!$C$1", Categories: "Sheet1!$A$2:$A$6", Values: "Sheet1!$C$2:$C$6"}}, Title: excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: "Sales in three dimensions"}}}}))
	must(f.AddChart(s, "F20", &excelize.Chart{Type: excelize.Bubble, Series: []excelize.ChartSeries{{Name: "Sheet1!$C$1", Categories: "Sheet1!$C$2:$C$6", Values: "Sheet1!$C$2:$C$6"}}}))
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for x := 0; x < 40; x++ {
		for y := 0; y < 30; y++ {
			img.Set(x, y, color.RGBA{200, 30, 30, 255})
		}
	}
	var pb bytes.Buffer
	png.Encode(&pb, img)
	must(f.AddPictureFromBytes(s, "A12", &excelize.Picture{Extension: ".png", File: pb.Bytes(), Format: &excelize.GraphicOptions{AltText: "red logo"}}))
	f.NewSheet("Pivot")
	must(f.AddPivotTable(&excelize.PivotTableOptions{
		DataRange:       "Sheet1!A1:C6",
		PivotTableRange: "Pivot!A3:E12",
		Rows:            []excelize.PivotTableField{{Data: "Region"}},
		Columns:         []excelize.PivotTableField{{Data: "Product"}},
		Data:            []excelize.PivotTableField{{Data: "Sales", Subtotal: "Sum", Name: "Total sales"}},
		RowGrandTotals:  true, ColGrandTotals: true,
	}))
	var buf bytes.Buffer
	must(f.Write(&buf))
	return buf.Bytes()
}

func TestXLSXOntoCarriesChartsPicturesAndPivotTables(t *testing.T) {
	src := gapsBook(t)
	out := editedBook(t, src, "A2", "Edited")
	if d := os.Getenv("OFFICEGAPS_OUT"); d != "" {
		os.WriteFile(d+"/xlsx-gaps-source.xlsx", src, 0o644)
		os.WriteFile(d+"/xlsx-gaps-edited.xlsx", out, 0o644)
	}
	pa, pb := pparts(t, src), pparts(t, out)
	for _, p := range opc.Check(pb) {
		t.Error(p)
	}
	// every chart and picture of the file reaches the saved file as the file had it
	for name, want := range pa {
		if !(strings.HasPrefix(name, "xl/charts/chart") || strings.HasPrefix(name, "xl/media/")) || strings.HasSuffix(name, ".rels") {
			continue
		}
		found := false
		for _, got := range pb {
			if bytes.Equal(got, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s of the file is not in the saved file as it was", name)
		}
	}
	count := func(m map[string][]byte, prefix string) int {
		n := 0
		for k := range m {
			if strings.HasPrefix(k, prefix) && !strings.HasSuffix(k, ".rels") {
				n++
			}
		}
		return n
	}
	if a, b := count(pa, "xl/charts/chart"), count(pb, "xl/charts/chart"); b != a {
		t.Errorf("the file has %d charts, the saved file has %d", a, b)
	}
	// the pivot table and its cache
	for _, prefix := range []string{"xl/pivotTables/pivotTable", "xl/pivotCache/pivotCacheDefinition"} {
		if a, b := count(pa, prefix), count(pb, prefix); a == 0 || b != a {
			t.Errorf("%s: the file has %d, the saved file has %d", prefix, a, b)
		}
	}
	wb := string(pb["xl/workbook.xml"])
	m := regexp.MustCompile(`<pivotCache\b[^>]*cacheId="(\d+)"[^>]*r:id="([^"]+)"`).FindStringSubmatch(wb)
	if m == nil {
		t.Fatalf("the workbook lists no pivot cache: %s", wb)
	}
	if !strings.Contains(string(pb["xl/_rels/workbook.xml.rels"]), `Id="`+m[2]+`"`) {
		t.Errorf("the workbook's pivot cache %s has no relationship", m[2])
	}
	// the saved file opens in the Excel library, with the edit in it
	f, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if v, _ := f.GetCellValue("Sheet1", "A2"); v != "Edited" {
		t.Errorf("A2 reads %q", v)
	}
	if pics, _ := f.GetPictures("Sheet1", "A12"); len(pics) != 1 {
		t.Errorf("A12 has %d pictures", len(pics))
	}
	n := 0
	for name, b := range pb {
		if strings.HasPrefix(name, "xl/drawings/drawing") && !strings.HasSuffix(name, ".rels") {
			n += len(regexp.MustCompile(`<c:chart `).FindAllString(string(b), -1))
		}
	}
	if n != 2 {
		t.Errorf("the drawings hold %d charts", n)
	}
}

// a chart the edit changes is written from the workbook, and the file's own drawing no longer stands for it
func TestXLSXOntoChangedChartIsWrittenFromTheWorkbook(t *testing.T) {
	src := probeBook(t)
	g, err := FromXLSX(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	g, _ = Parse(g.String())
	if len(g.Charts) == 0 {
		t.Skip("the probe book's chart is not one the workbook reads")
	}
	g.Charts[0].Title = "A new title"
	out, err := g.XLSXOnto(src)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for n, b := range pparts(t, out) {
		if strings.HasPrefix(n, "xl/charts/chart") && bytes.Contains(b, []byte("A new title")) {
			found = true
		}
	}
	if !found {
		t.Error("the new title is not in the saved chart")
	}
}

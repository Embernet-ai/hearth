//go:build !(js && wasm)

package sheets

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/Embernet-ai/hearth/internal/opc"

	"github.com/xuri/excelize/v2"
)

func probeBook(t *testing.T) []byte {
	f := excelize.NewFile()
	s := "Sheet1"
	f.SetSheetRow(s, "A1", &[]any{"Name", "Qty", "Price"})
	for i := 2; i <= 6; i++ {
		f.SetSheetRow(s, fmt.Sprintf("A%d", i), &[]any{fmt.Sprintf("item%d", i), i * 10, float64(i) * 1.5})
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.AddTable(s, &excelize.Table{Range: "A1:C6", Name: "Items", StyleName: "TableStyleMedium2", ShowRowStripes: boolp(true)}))
	must(f.AddComment(s, excelize.Comment{Cell: "B2", Author: "Eric", Paragraph: []excelize.RichTextRun{{Text: "check this"}}}))
	dv := excelize.NewDataValidation(true)
	dv.Sqref = "B2:B6"
	dv.SetRange(1, 100, excelize.DataValidationTypeWhole, excelize.DataValidationOperatorBetween)
	must(f.AddDataValidation(s, dv))
	must(f.SetDefinedName(&excelize.DefinedName{Name: "Qty", RefersTo: "Sheet1!$B$2:$B$6"}))
	must(f.SetHeaderFooter(s, &excelize.HeaderFooterOptions{OddHeader: "&CReport"}))
	must(f.SetPageLayout(s, &excelize.PageLayoutOptions{Orientation: strp("landscape")}))
	must(f.SetSheetProps(s, &excelize.SheetPropsOptions{}))
	must(f.ProtectSheet(s, &excelize.SheetProtectionOptions{Password: "x", SelectLockedCells: true}))
	must(f.SetDocProps(&excelize.DocProperties{Title: "Quarterly", Creator: "Eric"}))
	must(f.AddChart(s, "E2", &excelize.Chart{Type: excelize.Col, Series: []excelize.ChartSeries{{Name: "Sheet1!$B$1", Categories: "Sheet1!$A$2:$A$6", Values: "Sheet1!$B$2:$B$6"}}}))
	var buf bytes.Buffer
	must(f.Write(&buf))
	return buf.Bytes()
}
func boolp(b bool) *bool    { return &b }
func strp(s string) *string { return &s }

func editedBook(t *testing.T, src []byte, cell, val string) []byte {
	t.Helper()
	g, err := FromXLSX(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	g, err = Parse(g.String()) // stored and read back, as the server does
	if err != nil {
		t.Fatal(err)
	}
	g.Cells[cell].V = val
	out, err := g.XLSXOnto(src)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// the parts of a workbook that the workbook model has no place for, and the pieces of the sheet that point at them
func TestXLSXOntoKeepsWhatTheWorkbookHasNoPlaceFor(t *testing.T) {
	src := probeBook(t)
	out := editedBook(t, src, "A2", "Edited")
	if d := os.Getenv("OFFICEGAPS_OUT"); d != "" { // for a reader's own check in a real office program
		os.WriteFile(d+"/xlsx-source.xlsx", src, 0o644)
		os.WriteFile(d+"/xlsx-edited.xlsx", out, 0o644)
	}
	pa, pb := pparts(t, src), pparts(t, out)
	for _, p := range opc.Check(pb) {
		t.Error(p)
	}
	for _, part := range []string{"xl/tables/table1.xml", "xl/comments1.xml", "xl/drawings/vmlDrawing1.vml", "docProps/core.xml", "xl/theme/theme1.xml"} {
		if !bytes.Equal(pa[part], pb[part]) {
			t.Errorf("%s: the file's own part is not in the saved file as it was", part)
		}
	}
	sx := pb["xl/worksheets/sheet1.xml"]
	for _, el := range []string{"<tableParts", "<legacyDrawing", "<headerFooter", "<pageSetup", "<sheetProtection", "<dataValidation", "<drawing"} {
		if !bytes.Contains(sx, []byte(el)) {
			t.Errorf("the saved sheet has no %s", el)
		}
	}
	if !bytes.Contains(pb["xl/workbook.xml"], []byte(`name="Qty"`)) {
		t.Error("the defined name is gone")
	}
	if !bytes.Contains(pb["xl/sharedStrings.xml"], []byte("Edited")) {
		t.Error("the edit is not in the saved file")
	}
	// the pieces of the sheet are in the order Excel reads them in
	_, names := topSpans(sx)
	for i := 1; i < len(names); i++ {
		if orderOf(names[i]) < orderOf(names[i-1]) {
			t.Errorf("%s comes after %s in the saved sheet", names[i], names[i-1])
		}
	}
	// the saved file opens, with its table, comment and name
	f, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if tb, err := f.GetTables("Sheet1"); err != nil || len(tb) != 1 || tb[0].Name != "Items" {
		t.Errorf("tables: %v %+v", err, tb)
	}
	if cm, err := f.GetComments("Sheet1"); err != nil || len(cm) != 1 {
		t.Errorf("comments: %v %+v", err, cm)
	}
	// a second save of what was just written keeps them too
	out2 := editedBook(t, out, "A3", "Edited again")
	if p2 := pparts(t, out2); !bytes.Contains(p2["xl/worksheets/sheet1.xml"], []byte("<tableParts")) || p2["xl/comments1.xml"] == nil {
		t.Error("a second save lost the table or the comment")
	}
}

// a table whose header cell was edited no longer matches its columns, so Excel would repair the file: the table is left out and the rest stays
func TestXLSXOntoLeavesOutATableWhoseHeaderWasEdited(t *testing.T) {
	src := probeBook(t)
	out := editedBook(t, src, "B1", "Count")
	pb := pparts(t, out)
	for _, p := range opc.Check(pb) {
		t.Error(p)
	}
	if bytes.Contains(pb["xl/worksheets/sheet1.xml"], []byte("<tableParts")) || pb["xl/tables/table1.xml"] != nil {
		t.Error("a table that no longer matches its header was kept")
	}
	if pb["xl/comments1.xml"] == nil || !bytes.Contains(pb["xl/worksheets/sheet1.xml"], []byte("<sheetProtection")) {
		t.Error("the comment or the protection went with the table")
	}
}

func pparts(t *testing.T, b []byte) map[string][]byte {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string][]byte{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		d, _ := io.ReadAll(rc)
		rc.Close()
		m[f.Name] = d
	}
	return m
}

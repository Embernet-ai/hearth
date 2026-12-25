//go:build !(js && wasm)

package sheets

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func zipFile(t *testing.T, b []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if f.Name == name {
			r, _ := f.Open()
			d, _ := io.ReadAll(r)
			return string(d)
		}
	}
	return ""
}

func TestXLSXCarriesAnswersNamesSlicersAndTimelines(t *testing.T) {
	g := grid(map[string]string{"A1": "Task", "B1": "Status", "C1": "Start", "D1": "End", "A2": "Ship", "B2": "Open", "C2": "2026-03-02", "D2": "2026-03-06", "E1": "4", "E2": "=E1*3", "E3": `="n"&E1`, "E4": "=E1>3", "E5": "=1/0"})
	apply := func(op Op) {
		t.Helper()
		if err := g.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	apply(Op{T: "name", ID: "n1", Named: &Named{ID: "n1", Name: "Tasks", Range: "A1:D2"}})
	apply(Op{T: "func", ID: "f1", Func: &NamedFunc{ID: "f1", Name: "MARKUP", Args: []string{"price", "pct"}, Body: "price*(1+pct)"}})
	apply(Op{T: "slicer", ID: "s1", Slicer: &Slicer{ID: "s1", Title: "Status", Range: "A1:D2", Crit: Crit{Col: 1, Hide: []string{"Done"}}}})
	apply(Op{T: "tview", ID: "t1", Timeline: &Timeline{ID: "t1", Name: "Plan", Range: "A1:D2", Title: "A", Start: "C", End: "D"}})
	apply(Op{T: "settings", Settings: &Settings{Calc: "manual"}})
	b, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	sheet := zipFile(t, b, "xl/worksheets/sheet1.xml")
	for _, want := range []string{`<c r="E2"><f>E1*3</f><v>12</v></c>`, `<c r="E3" t="str"><f>"n"&amp;E1</f><v>n4</v></c>`, `t="b"><f>E1&gt;3</f><v>1</v>`, `t="e"><f>1/0</f><v>#DIV/0!</v>`} {
		if !strings.Contains(strings.ReplaceAll(sheet, "&#34;", `"`), want) {
			t.Errorf("sheet lacks %s in %s", want, sheet)
		}
	}
	wb := zipFile(t, b, "xl/workbook.xml")
	if !strings.Contains(wb, `calcMode="manual"`) || !strings.Contains(wb, `name="Tasks"`) || !strings.Contains(wb, "_xlfn.LAMBDA(_xlpm.price,_xlpm.pct,_xlpm.price*(1+_xlpm.pct))") {
		t.Errorf("workbook: %s", wb)
	}
	back, err := FromXLSX(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Tabs) != 0 || back.Name == metaSheet {
		t.Errorf("the hidden sheet came back as a tab: %+v", back.Tabs)
	}
	if len(back.Slicers) != 1 || back.Slicers[0].Crit.Hide[0] != "Done" || len(back.Timelines) != 1 || back.Timelines[0].End != "D" || len(back.Funcs) != 1 || back.Funcs[0].Body != "price*(1+pct)" || len(back.Names) != 1 {
		t.Errorf("did not come back: slicers %+v timelines %+v funcs %+v names %+v", back.Slicers, back.Timelines, back.Funcs, back.Names)
	}
	// automatic calculation asks Excel to work everything out when the file opens
	g2 := grid(map[string]string{"A1": "1", "A2": "=A1+1"})
	b2, _ := g2.XLSX()
	if wb := zipFile(t, b2, "xl/workbook.xml"); !strings.Contains(wb, `fullCalcOnLoad="true"`) {
		t.Errorf("auto workbook: %s", wb)
	}
}

func TestPDFPrintsSlicersAndTimelines(t *testing.T) {
	g := grid(map[string]string{"A1": "Task", "B1": "Status", "C1": "Start", "D1": "End", "A2": "Ship", "B2": "Open", "C2": "2026-03-02", "D2": "2026-03-06"})
	plain, err := g.PDF("Plan")
	if err != nil {
		t.Fatal(err)
	}
	g.Apply(Op{T: "slicer", ID: "s1", Slicer: &Slicer{ID: "s1", Title: "Status", Range: "A1:D2", Crit: Crit{Col: 1, Hide: []string{"Done"}}}})
	g.Apply(Op{T: "tview", ID: "t1", Timeline: &Timeline{ID: "t1", Name: "Plan view", Range: "A1:D2", Title: "A", Start: "C", End: "D"}})
	with, err := g.PDF("Plan")
	if err != nil {
		t.Fatal(err)
	}
	pages := func(b []byte) int {
		return bytes.Count(b, []byte("/Type /Page\n")) + bytes.Count(b, []byte("/Type /Page "))
	}
	if pages(with) != pages(plain)+1 {
		t.Errorf("pages %d with, %d without", pages(with), pages(plain))
	}
	one, err := g.TimelinePDF("t1")
	if err != nil || !bytes.HasPrefix(one, []byte("%PDF")) {
		t.Errorf("timeline pdf %v", err)
	}
	svg, err := g.TimelineSVGFor("t1")
	if err != nil || !strings.Contains(string(svg), "Ship") {
		t.Errorf("timeline svg %v %s", err, svg)
	}
	if _, err := g.TimelinePDF("nope"); err == nil {
		t.Error("a timeline that is not there was drawn")
	}
	if s := NewEval(g).slicerSummary(g.Slicers[0]); !strings.Contains(s, "hides Done") || !strings.Contains(s, "Status") {
		t.Errorf("summary %q", s)
	}
}

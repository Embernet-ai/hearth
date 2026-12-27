package slides

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/opc"
)

// deckWithDiagram is a PowerPoint file whose first slide carries a SmartArt diagram and a scatter chart, which Hearth's own slides cannot draw, built from the feature deck.
func deckWithDiagram(t *testing.T) []byte {
	t.Helper()
	base, err := os.ReadFile("testdata/office/feature.pptx")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(base), int64(len(base)))
	if err != nil {
		t.Fatal(err)
	}
	const dgm = `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="40" name="Diagram 4"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="914400" y="1828800"/><a:ext cx="3657600" cy="2743200"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/diagram"><dgm:relIds xmlns:dgm="http://schemas.openxmlformats.org/drawingml/2006/diagram" r:dm="rId10" r:lo="rId11" r:qs="rId12" r:cs="rId13"/></a:graphicData></a:graphic></p:graphicFrame>`
	const cht = `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="41" name="Chart 5"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="5000000" y="1828800"/><a:ext cx="3000000" cy="2743200"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="rId15"/></a:graphicData></a:graphic></p:graphicFrame>`
	rel := func(id, typ, target string) string {
		return `<Relationship Id="` + id + `" Type="` + typ + `" Target="` + target + `"/>`
	}
	const od = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	rels := rel("rId10", od+"diagramData", "../diagrams/data1.xml") + rel("rId11", od+"diagramLayout", "../diagrams/layout1.xml") + rel("rId12", od+"diagramQuickStyle", "../diagrams/quickStyle1.xml") +
		rel("rId13", od+"diagramColors", "../diagrams/colors1.xml") + rel("rId14", "http://schemas.microsoft.com/office/2007/relationships/diagramDrawing", "../diagrams/drawing1.xml") + rel("rId15", od+"chart", "../charts/chart1.xml")
	parts := map[string]string{
		"ppt/diagrams/data1.xml":       `<dgm:dataModel xmlns:dgm="http://schemas.openxmlformats.org/drawingml/2006/diagram"><dgm:ptLst/><dgm:extLst><a:ext xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" uri="http://schemas.microsoft.com/office/drawing/2008/diagram"><dsp:dataModelExt xmlns:dsp="http://schemas.microsoft.com/office/drawing/2008/diagram" relId="rId14" minVer="http://schemas.openxmlformats.org/drawingml/2006/diagram"/></a:ext></dgm:extLst></dgm:dataModel>`,
		"ppt/diagrams/layout1.xml":     `<dgm:layoutDef xmlns:dgm="http://schemas.openxmlformats.org/drawingml/2006/diagram" uniqueId="urn:test"/>`,
		"ppt/diagrams/quickStyle1.xml": `<dgm:styleDef xmlns:dgm="http://schemas.openxmlformats.org/drawingml/2006/diagram" uniqueId="urn:test"/>`,
		"ppt/diagrams/colors1.xml":     `<dgm:colorsDef xmlns:dgm="http://schemas.openxmlformats.org/drawingml/2006/diagram" uniqueId="urn:test"/>`,
		"ppt/diagrams/drawing1.xml":    `<dsp:drawing xmlns:dsp="http://schemas.microsoft.com/office/drawing/2008/diagram"/>`,
		"ppt/charts/chart1.xml":        `<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart><c:plotArea><c:scatterChart><c:ser><c:idx val="0"/></c:ser></c:scatterChart></c:plotArea></c:chart></c:chartSpace>`,
	}
	ct := map[string]string{
		"ppt/diagrams/data1.xml":       "application/vnd.openxmlformats-officedocument.drawingml.diagramData+xml",
		"ppt/diagrams/layout1.xml":     "application/vnd.openxmlformats-officedocument.drawingml.diagramLayout+xml",
		"ppt/diagrams/quickStyle1.xml": "application/vnd.openxmlformats-officedocument.drawingml.diagramStyle+xml",
		"ppt/diagrams/colors1.xml":     "application/vnd.openxmlformats-officedocument.drawingml.diagramColors+xml",
		"ppt/diagrams/drawing1.xml":    "application/vnd.ms-office.drawingml.diagramDrawing+xml",
		"ppt/charts/chart1.xml":        "application/vnd.openxmlformats-officedocument.drawingml.chart+xml",
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, _ := f.Open()
		d, _ := io.ReadAll(rc)
		rc.Close()
		switch f.Name {
		case "ppt/slides/slide1.xml":
			d = bytes.Replace(d, []byte("</p:spTree>"), []byte(dgm+cht+"</p:spTree>"), 1)
		case "ppt/slides/_rels/slide1.xml.rels":
			d = bytes.Replace(d, []byte("</Relationships>"), []byte(rels+"</Relationships>"), 1)
		case "[Content_Types].xml":
			var add strings.Builder
			for n, c := range ct {
				add.WriteString(`<Override PartName="/` + n + `" ContentType="` + c + `"/>`)
			}
			d = bytes.Replace(d, []byte("</Types>"), []byte(add.String()+"</Types>"), 1)
		}
		w, _ := zw.Create(f.Name)
		w.Write(d)
	}
	for n, c := range parts {
		w, _ := zw.Create(n)
		w.Write([]byte(c))
	}
	zw.Close()
	return buf.Bytes()
}

func TestPPTXOntoKeepsTheDiagramAndChartOfAnEditedSlide(t *testing.T) {
	src := deckWithDiagram(t)
	checkPkg(t, zipParts(t, src))
	d, _, err := FromPPTX(src)
	if err != nil {
		t.Fatal(err)
	}
	d, err = Parse(d.String())
	if err != nil {
		t.Fatal(err)
	}
	hit := false
	for i := range d.Slides[0].Els {
		if d.Slides[0].Els[i].Text != "" {
			d.Slides[0].Els[i].Text += " edited"
			d.Slides[0].Els[i].Runs = nil
			hit = true
			break
		}
	}
	if !hit {
		t.Fatal("no text on slide 1")
	}
	out, err := d.PPTXOnto(src)
	if err != nil {
		t.Fatal(err)
	}
	if d := os.Getenv("OFFICEGAPS_OUT"); d != "" { // for a reader's own check in a real office program
		os.WriteFile(d+"/pptx-source.pptx", src, 0o644)
		os.WriteFile(d+"/pptx-edited.pptx", out, 0o644)
	}
	b := zipParts(t, out)
	checkPkg(t, b)
	s1 := string(b["ppt/slides/slide1.xml"])
	if !strings.Contains(s1, " edited") {
		t.Error("the edit is not on slide 1")
	}
	for _, want := range []string{"/drawingml/2006/diagram", "<dgm:relIds", "/drawingml/2006/chart", `r:id="rId15"`, `r:dm="rId10"`} {
		if !strings.Contains(s1, want) {
			t.Errorf("slide 1 lost %s", want)
		}
	}
	r1 := string(b["ppt/slides/_rels/slide1.xml.rels"])
	for _, want := range []string{"diagramData", "diagramLayout", "diagramQuickStyle", "diagramColors", "diagramDrawing", `Id="rId14"`, "charts/chart1.xml"} {
		if !strings.Contains(r1, want) {
			t.Errorf("slide 1 relationships lost %s: %s", want, r1)
		}
	}
	for n, c := range zipParts(t, src) {
		if strings.HasPrefix(n, "ppt/diagrams/") || strings.HasPrefix(n, "ppt/charts/") {
			if !bytes.Equal(b[n], c) {
				t.Errorf("%s was changed or dropped", n)
			}
		}
	}
	// no two shapes on the slide share an id
	seen := map[string]bool{}
	for _, m := range reShapeID.FindAllStringSubmatch(s1, -1) {
		if seen[m[1]] {
			t.Errorf("shape id %s is used twice on slide 1", m[1])
		}
		seen[m[1]] = true
	}
	// a second save of the saved file keeps them too
	d2, _, _ := FromPPTX(out)
	d2, _ = Parse(d2.String())
	out2, err := d2.PPTXOnto(out)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(zipParts(t, out2)["ppt/slides/slide1.xml"]); !strings.Contains(s, "<dgm:relIds") {
		t.Error("a second save lost the diagram")
	}
}

func TestKeepFramesRenumbersTheWrittenSlidesIdsThatClash(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(n, c string) { w, _ := zw.Create(n); w.Write([]byte(c)) }
	put("ppt/slides/slide1.xml", `<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:cSld><p:spTree><p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="4" name="D"/></p:nvGraphicFramePr><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/diagram"><dgm:relIds xmlns:dgm="http://schemas.openxmlformats.org/drawingml/2006/diagram" r:dm="rId2" r:lo="rId3" r:qs="rId4" r:cs="rId5"/></a:graphicData></a:graphic></p:graphicFrame></p:spTree></p:cSld></p:sld>`)
	const od = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	put("ppt/slides/_rels/slide1.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="`+od+`slideLayout" Target="../slideLayouts/slideLayout1.xml"/><Relationship Id="rId2" Type="`+od+`diagramData" Target="../diagrams/data1.xml"/><Relationship Id="rId3" Type="`+od+`diagramLayout" Target="../diagrams/layout1.xml"/><Relationship Id="rId4" Type="`+od+`diagramQuickStyle" Target="../diagrams/q1.xml"/><Relationship Id="rId5" Type="`+od+`diagramColors" Target="../diagrams/c1.xml"/></Relationships>`)
	put("[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`)
	zw.Close()
	S, ok := opcOpen(buf.Bytes())
	if !ok {
		t.Fatal("not a package")
	}
	sb := []byte(`<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:cSld><p:spTree><p:pic><p:blipFill><a:blip r:embed="rId2"/></p:blipFill><p:nvPicPr><p:cNvPr id="4" name="P"/></p:nvPicPr></p:pic></p:spTree></p:cSld></p:sld>`)
	rl := opcRels(`rId1`, od+`slideLayout`, `../slideLayouts/slideLayout1.xml`, `rId2`, od+`image`, `../media/a.png`)
	out, rls := keepFrames(S, "ppt/slides/slide1.xml", sb, rl)
	s := string(out)
	if !strings.Contains(s, `r:dm="rId2"`) || strings.Contains(s, `<a:blip r:embed="rId2"`) {
		t.Errorf("the diagram does not keep rId2 or the picture still uses it: %s", s)
	}
	img := ""
	for _, r := range rls {
		if strings.HasSuffix(r.Type, "/image") {
			img = r.ID
		}
	}
	if img == "" || img == "rId2" || !strings.Contains(s, `r:embed="`+img+`"`) {
		t.Errorf("the picture's relationship %q was not renumbered and followed: %s", img, s)
	}
	if strings.Count(s, `<p:cNvPr id="4"`) != 1 {
		t.Errorf("two shapes share id 4: %s", s)
	}
}

func opcOpen(b []byte) (*opc.Pkg, bool) { return opc.Open(b) }

func opcRels(kv ...string) []opc.Rel {
	var out []opc.Rel
	for i := 0; i+2 < len(kv)+0 && i+2 <= len(kv)-1; i += 3 {
		out = append(out, opc.R(kv[i], kv[i+1], kv[i+2]))
	}
	return out
}

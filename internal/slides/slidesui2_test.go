package slides

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/ledongthuc/pdf"
)

func put2(t *testing.T, d *Deck, ops ...Op) {
	t.Helper()
	for _, op := range ops {
		if err := d.Apply(op); err != nil {
			t.Fatalf("%+v: %v", op, err)
		}
	}
}

func TestGroup2FieldsAreChecked(t *testing.T) {
	d := New("x")
	put2(t, d, Op{T: "e", SID: "s1", El: el(map[string]any{"id": "p", "t": "text", "text": "a\nb", "pb": 6.0, "pa": 12.0, "li": 20.0, "fi": -10.0, "bl": "sup"})})
	e := d.Slides[0].Els[len(d.Slides[0].Els)-1]
	if e.PB != 6 || e.PA != 12 || e.LI != 20 || e.FI != -10 || e.BL != "sup" {
		t.Fatalf("not kept: %+v", e)
	}
	for _, bad := range []map[string]any{{"id": "p", "pb": -1.0}, {"id": "p", "li": 9999.0}, {"id": "p", "bl": "up"}, {"id": "p", "rc": "neon"}, {"id": "p", "cas": "x"}, {"id": "p", "ca": "a b"}} {
		if err := d.Apply(Op{T: "e", SID: "s1", El: el(bad)}); err == nil {
			t.Fatalf("%v should be refused", bad)
		}
	}
	put2(t, d, Op{T: "e", SID: "s1", El: el(map[string]any{"id": "c", "t": "elbow", "x": 10.0, "y": 10.0, "w": 100.0, "h": 50.0, "ca": "p", "cas": "r", "cb": "q", "cbs": "l"})})
	// background image, gradient, and a layout edited like the master
	bg, bg2, k, a, img := "#112233", "#aabbcc", "linear", 90.0, "data:image/png;base64,iVBORw0KGgo="
	put2(t, d, Op{T: "s~", ID: "s1", Bg: &bg, Bg2: &bg2, BgK: &k, BgA: &a, BgImg: &img})
	s := d.Slides[0]
	if s.Bg2 != bg2 || s.BgK != "linear" || s.BgA != 90 || s.BgImg != img {
		t.Fatalf("background not kept: %+v", s)
	}
	badk := "conic"
	if err := d.Apply(Op{T: "s~", ID: "s1", BgK: &badk}); err == nil {
		t.Fatal("an unknown gradient kind should be refused")
	}
	badimg := "https://evil.example/x.png"
	if err := d.Apply(Op{T: "s~", ID: "s1", BgImg: &badimg}); err == nil {
		t.Fatal("a background that is not a data picture should be refused")
	}
	put2(t, d, Op{T: "ly+", Slide: &Slide{ID: "l1", Name: "Photo left", Els: []El{{ID: "a", T: "text", X: 1, Y: 1, W: 100, H: 50, Text: "Title"}}}},
		Op{T: "e", SID: "ly:l1", El: el(map[string]any{"id": "b", "t": "rect", "x": 5.0, "y": 5.0, "w": 20.0, "h": 20.0, "fill": "#ff0000"})})
	if len(d.Layouts) != 1 || len(d.Layouts[0].Els) != 2 || d.Layouts[0].Name != "Photo left" {
		t.Fatalf("layout not edited: %+v", d.Layouts)
	}
	name := "Renamed"
	put2(t, d, Op{T: "s~", ID: "ly:l1", Notes: &name})
	if d.Layouts[0].Name != "Renamed" {
		t.Fatalf("layout not renamed")
	}
	put2(t, d, Op{T: "ly-", ID: "l1"})
	if len(d.Layouts) != 0 {
		t.Fatal("layout not removed")
	}
	put2(t, d, Op{T: "an", ID: "s1", An: []Anim{{ID: "p", Fx: "fade", On: "click", Bp: true}}})
	if !d.Slides[0].An[0].Bp {
		t.Fatal("by paragraph not kept")
	}
}

func TestGroup2TravelsThroughPPTX(t *testing.T) {
	d := New("x")
	pic := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	bg, bg2, k, a := "#112233", "#aabbcc", "radial", 0.0
	notes := "say this\nthen that"
	put2(t, d,
		Op{T: "e", SID: "s1", El: el(map[string]any{"id": "box", "t": "text", "x": 50.0, "y": 300.0, "w": 400.0, "h": 150.0, "text": "one\ntwo", "size": 30.0, "pb": 12.0, "pa": 24.0, "li": 30.0, "fi": -15.0})},
		Op{T: "e", SID: "s1", El: el(map[string]any{"id": "sup", "t": "text", "x": 50.0, "y": 500.0, "w": 400.0, "h": 60.0, "text": "E=mc2", "size": 30.0, "runs": []any{map[string]any{"s": 4.0, "e": 5.0, "bl": "sup"}}})},
		Op{T: "e", SID: "s1", El: el(map[string]any{"id": "r1", "t": "rect", "x": 600.0, "y": 100.0, "w": 100.0, "h": 60.0, "fill": "#2f9e44"})},
		Op{T: "e", SID: "s1", El: el(map[string]any{"id": "r2", "t": "rect", "x": 900.0, "y": 400.0, "w": 100.0, "h": 60.0, "fill": "#1c7ed6"})},
		Op{T: "e", SID: "s1", El: el(map[string]any{"id": "cx", "t": "elbow", "x": 700.0, "y": 130.0, "w": 250.0, "h": 270.0, "ca": "r1", "cas": "r", "cb": "r2", "cbs": "t", "stroke": "#000000", "sw": 3.0, "ah": true})},
		Op{T: "e", SID: "s1", El: el(map[string]any{"id": "pic", "t": "img", "x": 10.0, "y": 10.0, "w": 80.0, "h": 80.0, "src": pic, "rc": "sepia"})},
		Op{T: "s~", ID: "s1", Bg: &bg, Bg2: &bg2, BgK: &k, BgA: &a, Notes: &notes})
	data, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	have := map[string]bool{}
	for _, f := range zr.File {
		have[f.Name] = true
	}
	for _, n := range []string{"ppt/notesSlides/notesSlide1.xml", "ppt/notesMasters/notesMaster1.xml", "ppt/theme/theme2.xml"} {
		if !have[n] {
			t.Fatalf("%s is missing from the file", n)
		}
	}
	back, _, err := FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	s := back.Slides[0]
	if s.Notes != notes {
		t.Fatalf("notes %q", s.Notes)
	}
	var box, sup, cx El
	for _, e := range s.Els {
		switch {
		case strings.HasPrefix(e.Text, "one"):
			box = e
		case strings.HasPrefix(e.Text, "E=mc"):
			sup = e
		case e.T == "elbow":
			cx = e
		}
	}
	if box.PB < 11 || box.PB > 13 || box.PA < 23 || box.PA > 25 || box.LI < 29 || box.LI > 31 || box.FI > -14 || box.FI < -16 {
		t.Fatalf("paragraph spacing and indents lost: %+v", box)
	}
	if len(sup.Runs) == 0 || sup.Runs[0].BL != "sup" {
		t.Fatalf("superscript lost: %+v", sup.Runs)
	}
	if cx.T != "elbow" || cx.CA == "" || cx.CB == "" || cx.CAS != "r" || cx.CBS != "t" || !cx.AH {
		t.Fatalf("connector lost its ends: %+v", cx)
	}
	// the vertical-first connector (it ends going down onto the top of r2) is stored the same way it came
	var vc El
	put2(t, d, Op{T: "e", SID: "s1", El: el(map[string]any{"id": "vc", "t": "curve", "x": 100.0, "y": 100.0, "w": 200.0, "h": 120.0, "cas": "b", "fx": true})})
	data, _ = d.PPTX()
	back, _, _ = FromPPTX(data)
	for _, e := range back.Slides[0].Els {
		if e.T == "curve" {
			vc = e
		}
	}
	if vc.T != "curve" || !vc.VerticalFirst() || !vc.FX || vc.FY || vc.X < 99 || vc.X > 101 || vc.W < 199 || vc.W > 201 || vc.H < 119 || vc.H > 121 {
		t.Fatalf("a connector leaving downward came back as %+v", vc)
	}
	// the file's own XML holds the notes, the gradient background and the duotone
	sx := slideXML(t, zr, "ppt/slides/slide1.xml")
	for _, want := range []string{"<a:gradFill", "a:path path=\"circle\"", "bentConnector3", "<a:stCxn", "<a:endCxn", "<a:duotone>", "baseline=\"30000\"", "<a:spcBef>", "<a:spcAft>"} {
		if !strings.Contains(sx, want) {
			t.Fatalf("slide xml lacks %s", want)
		}
	}
}

func slideXML(t *testing.T, zr *zip.Reader, name string) string {
	t.Helper()
	for _, f := range zr.File {
		if f.Name == name {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			r.Close()
			return string(b)
		}
	}
	t.Fatalf("no %s", name)
	return ""
}

func TestPPTXReadsGroupsAndCharts(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(n, b string) { w, _ := zw.Create(n); io.WriteString(w, b) }
	add("[Content_Types].xml", `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`)
	add("ppt/presentation.xml", hdr+`<p:presentation `+nsA+` `+nsR+` `+nsP+`><p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst><p:sldSz cx="12192000" cy="6858000"/></p:presentation>`)
	add("ppt/_rels/presentation.xml.rels", rels([3]string{"rId1", "slide", "slides/slide1.xml"}))
	add("ppt/slides/_rels/slide1.xml.rels", rels([3]string{"rId5", "chart", "../charts/chart1.xml"}))
	add("ppt/slides/slide1.xml", hdr+`<p:sld `+nsA+` `+nsR+` `+nsP+`><p:cSld><p:spTree>`+emptyTree+
		// a group whose children live in a space of 2000000 by 1000000 and is drawn 4000000 EMU wide at (1000000, 500000): scale 2
		`<p:grpSp><p:nvGrpSpPr><p:cNvPr id="2" name="g"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="1000000" y="500000"/><a:ext cx="4000000" cy="2000000"/><a:chOff x="0" y="0"/><a:chExt cx="2000000" cy="1000000"/></a:xfrm></p:grpSpPr>`+
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="a"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="1000000" y="500000"/><a:ext cx="1000000" cy="500000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></p:spPr></p:sp>`+
		`<p:sp><p:nvSpPr><p:cNvPr id="4" name="b"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="500000" cy="500000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="00FF00"/></a:solidFill></p:spPr></p:sp>`+
		`</p:grpSp>`+
		`<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="9" name="Chart"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="1000000" y="3000000"/><a:ext cx="5000000" cy="3000000"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="rId5"/></a:graphicData></a:graphic></p:graphicFrame>`+
		`</p:spTree></p:cSld></p:sld>`)
	add("ppt/charts/chart1.xml", `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><c:chart><c:title><c:tx><c:rich><a:p><a:r><a:t>Sales</a:t></a:r></a:p></c:rich></c:tx></c:title><c:plotArea><c:barChart><c:ser><c:tx><c:strRef><c:strCache><c:pt idx="0"><c:v>2026</c:v></c:pt></c:strCache></c:strRef></c:tx><c:cat><c:strRef><c:strCache><c:pt idx="0"><c:v>Q1</c:v></c:pt><c:pt idx="1"><c:v>Q2</c:v></c:pt></c:strCache></c:strRef></c:cat><c:val><c:numRef><c:numCache><c:pt idx="0"><c:v>10</c:v></c:pt><c:pt idx="1"><c:v>25.5</c:v></c:pt></c:numCache></c:numRef></c:val></c:ser></c:barChart></c:plotArea></c:chart></c:chartSpace>`)
	zw.Close()
	d, notes, err := FromPPTX(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var a, b, ch *El
	for i := range d.Slides[0].Els {
		e := &d.Slides[0].Els[i]
		switch {
		case e.Fill == "#ff0000":
			a = e
		case e.Fill == "#00ff00":
			b = e
		case e.T == "chart":
			ch = e
		}
	}
	if a == nil || b == nil || ch == nil {
		t.Fatalf("group or chart missing: %+v notes %v", d.Slides[0].Els, notes)
	}
	// child at x 1000000 in a space drawn at twice the size from x 1000000: 1000000 + 1000000*2 = 3000000 EMU
	if a.X < 3000000*1280.0/12192000-1 || a.X > 3000000*1280.0/12192000+1 || a.G == "" || a.G != b.G {
		t.Fatalf("group not placed or grouped: %+v %+v", a, b)
	}
	if ch.Snap == "" || !strings.Contains(ch.Snap, `"Q2"`) || !strings.Contains(ch.Snap, "25.5") || !strings.Contains(ch.Snap, `"bar"`) {
		t.Fatalf("chart numbers: %q", ch.Snap)
	}
}

func TestPDFHasEverySlideAndItsText(t *testing.T) {
	d := New("Quarterly numbers")
	bg, bg2, k, a := "#223344", "#99aabb", "linear", 45.0
	put2(t, d,
		Op{T: "s+", At: 1, Slide: &Slide{ID: "s2", Els: []El{{ID: "a", T: "text", X: 100, Y: 100, W: 600, H: 200, Text: "Second slide words\nand a bullet", Size: 32, List: "ul", PA: 10}, {ID: "c", T: "elbow", X: 100, Y: 400, W: 300, H: 100, Stroke: "#ff0000", SW: 4, AH: true}, {ID: "r", T: "round", X: 800, Y: 100, W: 200, H: 100, Fill: "#2f9e44", Fill2: "#1c7ed6", GK: "linear"}}}},
		Op{T: "s~", ID: "s2", Bg: &bg, Bg2: &bg2, BgK: &k, BgA: &a})
	data, err := d.PDF("Deck")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Fatal("not a PDF")
	}
	rd, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if rd.NumPage() != 2 {
		t.Fatalf("%d pages, want 2", rd.NumPage())
	}
	var all strings.Builder
	for i := 1; i <= 2; i++ {
		txt, err := rd.Page(i).GetPlainText(nil)
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString(txt)
	}
	for _, w := range []string{"Quarterly", "numbers", "Second", "slide", "words", "bullet"} {
		if !strings.Contains(all.String(), w) {
			t.Fatalf("PDF text lacks %q: %q", w, all.String())
		}
	}
}

func TestODPKeepsConnectors(t *testing.T) {
	d := New("x")
	put2(t, d, Op{T: "e", SID: "s1", El: el(map[string]any{"id": "c1", "t": "elbow", "x": 100.0, "y": 100.0, "w": 200.0, "h": 120.0, "stroke": "#ff0000", "sw": 3.0, "ah": true, "fy": true})},
		Op{T: "e", SID: "s1", El: el(map[string]any{"id": "c2", "t": "curve", "x": 400.0, "y": 100.0, "w": 100.0, "h": 50.0, "stroke": "#0000ff", "sw": 3.0})})
	data, err := d.ODP()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromODP(data)
	if err != nil {
		t.Fatal(err)
	}
	var got []El
	for _, e := range back.Slides[0].Els {
		if e.IsConnector() {
			got = append(got, e)
		}
	}
	if len(got) != 2 || got[0].T != "elbow" || got[1].T != "curve" || !got[0].FY || got[0].W < 199 || got[0].W > 201 || !got[0].AH {
		t.Fatalf("connectors came back as %+v", got)
	}
}

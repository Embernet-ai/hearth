package slides

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/opc"
)

func zipParts(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		d, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = d
	}
	return out
}

func checkPkg(t *testing.T, parts map[string][]byte) {
	t.Helper()
	for _, p := range opc.Check(parts) {
		t.Error(p)
	}
}

func diffParts(a, b map[string][]byte) (same, changed, added, removed []string) {
	for n, x := range a {
		y, ok := b[n]
		switch {
		case !ok:
			removed = append(removed, n)
		case bytes.Equal(x, y):
			same = append(same, n)
		default:
			changed = append(changed, n)
		}
	}
	for n := range b {
		if _, ok := a[n]; !ok {
			added = append(added, n)
		}
	}
	sort.Strings(same)
	sort.Strings(changed)
	sort.Strings(added)
	sort.Strings(removed)
	return
}

func loadPy(t *testing.T) ([]byte, *Deck) {
	t.Helper()
	src, err := os.ReadFile("testdata/office/py.pptx")
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := FromPPTX(src)
	if err != nil {
		t.Fatal(err)
	}
	// the working copy is stored as its body and read back, as the server does
	d, err = Parse(d.String())
	if err != nil {
		t.Fatal(err)
	}
	return src, d
}

func TestPPTXOntoNoEditKeepsEveryPart(t *testing.T) {
	src, d := loadPy(t)
	out, err := d.PPTXOnto(src)
	if err != nil {
		t.Fatal(err)
	}
	same, changed, added, removed := diffParts(zipParts(t, src), zipParts(t, out))
	if len(changed)+len(added)+len(removed) != 0 {
		t.Fatalf("a save with no edit changed parts: changed %v added %v removed %v", changed, added, removed)
	}
	if len(same) < 40 {
		t.Fatalf("only %d parts kept", len(same))
	}
}

func TestPPTXOntoOneEditTouchesOnlyThatSlide(t *testing.T) {
	src, d := loadPy(t)
	hit := false
	for i := range d.Slides[1].Els {
		if strings.Contains(d.Slides[1].Els[i].Text, "Uptime") {
			d.Slides[1].Els[i].Text = strings.Replace(d.Slides[1].Els[i].Text, "99.2", "99.7", 1)
			d.Slides[1].Els[i].Runs = nil
			hit = true
		}
	}
	if !hit {
		t.Fatalf("no Uptime text in %+v", d.Slides[1].Els)
	}
	out, err := d.PPTXOnto(src)
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("OFFICEFID_OUT"); dir != "" {
		os.WriteFile(dir+"/py-edited.pptx", out, 0o644)
		if old, err := d.PPTX(); err == nil { // what a save wrote before: the whole package rebuilt from the model
			os.WriteFile(dir+"/py-rebuilt.pptx", old, 0o644)
		}
	}
	a, b := zipParts(t, src), zipParts(t, out)
	checkPkg(t, b)
	_, changed, added, removed := diffParts(a, b)
	t.Logf("changed %v added %v removed %v", changed, added, removed)
	for _, n := range changed {
		if n != "ppt/slides/slide2.xml" && n != "ppt/slides/_rels/slide2.xml.rels" {
			t.Errorf("part %s changed though only slide 2 was edited", n)
		}
	}
	if len(added)+len(removed) != 0 {
		t.Errorf("parts added %v or removed %v", added, removed)
	}
	if !bytes.Contains(b["ppt/slides/slide2.xml"], []byte("99.7")) {
		t.Error("the edit is not in slide 2")
	}
	// the slide still sits on its own layout, and every layout, the master and the theme are the file's own
	if !bytes.Contains(b["ppt/slides/_rels/slide2.xml.rels"], []byte("slideLayout2.xml")) {
		t.Errorf("slide 2 left its layout: %s", b["ppt/slides/_rels/slide2.xml.rels"])
	}
	back, _, err := FromPPTX(out)
	if err != nil || len(back.Slides) != 4 {
		t.Fatalf("read back: %v", err)
	}
}

func TestPPTXOntoAddMoveDelete(t *testing.T) {
	src, d := loadPy(t)
	// move slide 4 first, delete slide 3, add one
	s4, s3 := d.Slides[3], d.Slides[2]
	_ = s3
	nd := &Deck{V: 1, W: d.W, H: d.H}
	nd.Slides = append(nd.Slides, s4, d.Slides[0], d.Slides[1], Slide{ID: "new1", Els: []El{{ID: "e1", T: "text", X: 100, Y: 100, W: 600, H: 80, Text: "Added slide", Size: 32}}, Notes: "added note"})
	out, err := nd.PPTXOnto(src)
	if err != nil {
		t.Fatal(err)
	}
	if d := os.Getenv("OFFICEFID_OUT"); d != "" {
		os.WriteFile(d+"/py-moved.pptx", out, 0o644)
	}
	a, b := zipParts(t, src), zipParts(t, out)
	checkPkg(t, b)
	same, changed, added, removed := diffParts(a, b)
	t.Logf("same %d changed %v added %v removed %v", len(same), changed, added, removed)
	for n := range a {
		if strings.Contains(n, "slideLayouts/") || strings.Contains(n, "slideMasters/") || strings.Contains(n, "theme/") {
			if !bytes.Equal(a[n], b[n]) {
				t.Errorf("%s was rewritten", n)
			}
		}
	}
	back, _, err := FromPPTX(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Slides) != 4 {
		t.Fatalf("%d slides back", len(back.Slides))
	}
	var titles []string
	for _, s := range back.Slides {
		titles = append(titles, s.Els[0].Text)
	}
	t.Log(titles)
	if back.Slides[3].Notes != "added note" {
		t.Errorf("notes %q", back.Slides[3].Notes)
	}
	// slide 3 (the picture slide) is gone with its picture
	if _, ok := b["ppt/media/image1.png"]; ok {
		t.Error("the picture of the deleted slide is still in the file")
	}
	// the slide that was moved is still the file's own part, byte for byte
	if !bytes.Equal(a["ppt/slides/slide4.xml"], b["ppt/slides/slide4.xml"]) {
		t.Error("the moved slide was rewritten")
	}
	// reading and writing again changes nothing more
	d2, _, _ := FromPPTX(out)
	out2, err := d2.PPTXOnto(out)
	if err != nil {
		t.Fatal(err)
	}
	_, ch2, ad2, rm2 := diffParts(zipParts(t, out), zipParts(t, out2))
	if len(ch2)+len(ad2)+len(rm2) != 0 {
		t.Errorf("second save changed %v %v %v", ch2, ad2, rm2)
	}
}

func TestPPTXOntoSourceNotAFileWritesNew(t *testing.T) {
	d := New("x")
	out, err := d.PPTXOnto([]byte("not a zip"))
	if err != nil || len(out) == 0 {
		t.Fatal(err)
	}
}

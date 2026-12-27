package docexport

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/opc"
)

func zparts(t *testing.T, b []byte) map[string][]byte {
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

func zdiff(a, b map[string][]byte) (same, changed, added, removed []string) {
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
	for _, l := range [][]string{same, changed, added, removed} {
		sort.Strings(l)
	}
	return
}

func editFirst(n *Node, from, to string) bool {
	if n.Type == "text" && strings.Contains(n.Text, from) {
		n.Text = strings.Replace(n.Text, from, to, 1)
		return true
	}
	for _, c := range n.Content {
		if editFirst(c, from, to) {
			return true
		}
	}
	return false
}

func TestDOCXOntoKeepsEveryPartTheEditDidNotTouch(t *testing.T) {
	src, err := os.ReadFile("testdata/office/py.docx")
	if err != nil {
		t.Fatal(err)
	}
	res, err := FromDOCX(src)
	if err != nil {
		t.Fatal(err)
	}
	body := res.Doc.JSON()
	doc, err := Parse(body) // stored and read back, as the server does
	if err != nil {
		t.Fatal(err)
	}
	if !editFirst(doc, "First line", "Edited line") {
		t.Fatal("no first line in the document")
	}
	out, err := DOCXOnto(doc, res.Title, readImages(res.Images), src)
	if err != nil {
		t.Fatal(err)
	}
	if d := os.Getenv("OFFICEFID_OUT"); d != "" {
		os.WriteFile(d+"/py-edited.docx", out, 0o644)
		if old, err := DOCX(doc, res.Title, readImages(res.Images)); err == nil { // what a save wrote before: the whole package rebuilt from the model
			os.WriteFile(d+"/py-rebuilt.docx", old, 0o644)
		}
	}
	a, b := zparts(t, src), zparts(t, out)
	checkPackage(t, b)
	same, changed, added, removed := zdiff(a, b)
	t.Logf("same %v\nchanged %v\nadded %v\nremoved %v", same, changed, added, removed)
	for _, must := range []string{"word/styles.xml", "word/stylesWithEffects.xml", "word/theme/theme1.xml", "word/fontTable.xml", "word/webSettings.xml", "word/settings.xml",
		"customXml/item1.xml", "customXml/itemProps1.xml", "docProps/core.xml", "docProps/app.xml", "docProps/thumbnail.jpeg", "word/header1.xml", "word/footer1.xml", "word/media/image1.png", "_rels/.rels"} {
		if _, ok := b[must]; !ok {
			t.Errorf("%s is gone", must)
		} else if !bytes.Equal(a[must], b[must]) {
			t.Errorf("%s was rewritten", must)
		}
	}
	// the file's own list definitions are all still there, byte for byte: new ones are only added after them
	for _, def := range regexp.MustCompile(`(?s)<w:(abstractNum|num)\b.*?</w:(abstractNum|num)>`).FindAll(a["word/numbering.xml"], -1) {
		if !bytes.Contains(b["word/numbering.xml"], def) {
			t.Errorf("list definition lost: %.80s", def)
		}
	}
	if !bytes.Contains(b["word/document.xml"], []byte("<w:numPr>")) && !bytes.Contains(b["word/document.xml"], []byte("ListBullet")) && !bytes.Contains(b["word/document.xml"], []byte("List Bullet")) {
		t.Error("the bullets and numbers of the file are no longer lists")
	}
	if !bytes.Contains(b["word/document.xml"], []byte("Edited line")) {
		t.Error("the edit is not in the body")
	}
	back, err := FromDOCX(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(back.Doc.JSON(), "Edited line") || !strings.Contains(back.Doc.JSON(), "Bullet two") || !strings.Contains(back.Doc.JSON(), "Fireball") {
		t.Errorf("read back lost content: %s", back.Doc.JSON())
	}
	// a second save of what was just written changes only the body
	d2, _ := Parse(back.Doc.JSON())
	out2, err := DOCXOnto(d2, back.Title, readImages(back.Images), out)
	if err != nil {
		t.Fatal(err)
	}
	_, ch2, ad2, rm2 := zdiff(zparts(t, out), zparts(t, out2))
	t.Logf("second save: changed %v added %v removed %v", ch2, ad2, rm2)
	for _, n := range ch2 {
		if n != "word/document.xml" && n != "word/_rels/document.xml.rels" {
			t.Errorf("second save changed %s", n)
		}
	}
	if len(ad2)+len(rm2) != 0 {
		t.Errorf("second save added %v removed %v", ad2, rm2)
	}
}

func TestDOCXOntoNewFileFromNothing(t *testing.T) {
	doc, _ := Parse(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`)
	out, err := DOCXOnto(doc, "t", nil, []byte("nope"))
	if err != nil || len(out) == 0 {
		t.Fatal(err)
	}
}

func checkPackage(t *testing.T, parts map[string][]byte) {
	t.Helper()
	for _, p := range opc.Check(parts) {
		t.Error(p)
	}
}

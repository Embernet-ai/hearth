package docexport

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"testing"
)

// features of a Word body that the document model has no place for: they live in the file's own XML, so they reach the saved file only where the block that holds them is carried over from the file.
var docxFeatures = []string{"<w:txbxContent", "<w:fldChar", "<w:trHeight", "<w:sdt>", "<w:hyperlink", "<w:drawing"}

func countFeatures(x []byte) map[string]int {
	m := map[string]int{}
	for _, f := range docxFeatures {
		m[f] = bytes.Count(x, []byte(f))
	}
	return m
}

func TestDOCXOntoCarriesTheBlocksNobodyEdited(t *testing.T) {
	src, err := os.ReadFile("testdata/office/feature.docx")
	if err != nil {
		t.Fatal(err)
	}
	res, err := FromDOCX(src)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(res.Doc.JSON()) // stored and read back, as the server does
	if err != nil {
		t.Fatal(err)
	}
	if !editFirst(doc, "Bullet one", "Bullet uno") {
		t.Fatal("no bullet in the document")
	}
	out, err := DOCXOnto(doc, res.Title, readImages(res.Images), src)
	if err != nil {
		t.Fatal(err)
	}
	if d := os.Getenv("OFFICEGAPS_OUT"); d != "" { // for a reader's own check in a real office program
		os.WriteFile(d+"/docx-source.docx", src, 0o644)
		os.WriteFile(d+"/docx-edited.docx", out, 0o644)
	}
	a, b := zparts(t, src), zparts(t, out)
	checkPackage(t, b)
	if !bytes.Contains(b["word/document.xml"], []byte("Bullet uno")) {
		t.Fatal("the edit is not in the body")
	}
	before, after := countFeatures(a["word/document.xml"]), countFeatures(b["word/document.xml"])
	for f, n := range before {
		if after[f] < n {
			t.Errorf("%s: the file has %d, the saved file has %d", f, n, after[f])
		}
	}
	for _, must := range []string{"word/comments.xml", "word/header1.xml", "word/footer1.xml", "word/theme/theme1.xml"} {
		if !bytes.Equal(a[must], b[must]) {
			t.Errorf("%s was rewritten or is gone", must)
		}
	}
	// the saved file reads back to the document, text for text
	back, err := FromDOCX(out)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := plain(back.Doc), plain(doc); got != want {
		t.Errorf("read back has different text:\n got %.300q\nwant %.300q", got, want)
	}
}

func TestDOCXOntoRowHeightsOfAnEditedTable(t *testing.T) {
	src, err := os.ReadFile("testdata/office/feature.docx")
	if err != nil {
		t.Fatal(err)
	}
	res, _ := FromDOCX(src)
	doc, _ := Parse(res.Doc.JSON())
	if !editFirst(doc, "narrow", "narrower") {
		t.Fatal("no table cell to edit")
	}
	out, err := DOCXOnto(doc, res.Title, readImages(res.Images), src)
	if err != nil {
		t.Fatal(err)
	}
	b := zparts(t, out)
	if !bytes.Contains(b["word/document.xml"], []byte("narrower")) {
		t.Fatal("the edit is not in the body")
	}
	if n := bytes.Count(b["word/document.xml"], []byte("<w:trHeight")); n < 1 {
		t.Errorf("the edited table lost its row height: %d row heights", n)
	}
}

// withParts rewrites parts of a package, keeping the order of its entries.
func withParts(t *testing.T, src []byte, change map[string]func([]byte) []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, _ := f.Open()
		d, _ := io.ReadAll(rc)
		rc.Close()
		if fn := change[f.Name]; fn != nil {
			d = fn(d)
		}
		w, _ := zw.Create(f.Name)
		w.Write(d)
	}
	zw.Close()
	return buf.Bytes()
}

func TestDOCXOntoKeepsCommentsAndTrackedChangesOfBlocksNobodyEdited(t *testing.T) {
	base, err := os.ReadFile("testdata/office/feature.docx")
	if err != nil {
		t.Fatal(err)
	}
	// a paragraph Word wrote with a comment on it and tracked changes in it, put in front of the file's own body
	extra := `<w:p><w:r><w:t>Reviewed </w:t></w:r><w:commentRangeStart w:id="0"/><w:ins w:id="90" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:r><w:t>added words</w:t></w:r></w:ins><w:del w:id="91" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:r><w:delText>gone words</w:delText></w:r></w:del><w:commentRangeEnd w:id="0"/><w:r><w:commentReference w:id="0"/></w:r></w:p>`
	src := withParts(t, base, map[string]func([]byte) []byte{
		"word/document.xml": func(d []byte) []byte {
			return bytes.Replace(d, []byte("<w:body>"), []byte("<w:body>"+extra), 1)
		},
		"word/comments.xml": func(d []byte) []byte {
			return bytes.Replace(d, []byte("</w:comments>"), []byte(`<w:comment w:id="0" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:p><w:r><w:t>check this</w:t></w:r></w:p></w:comment></w:comments>`), 1)
		},
	})
	res, err := FromDOCX(src)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := Parse(res.Doc.JSON())
	if !editFirst(doc, "Bullet one", "Bullet uno") {
		t.Fatal("no bullet in the document")
	}
	out, err := DOCXOnto(doc, res.Title, readImages(res.Images), src)
	if err != nil {
		t.Fatal(err)
	}
	b := zparts(t, out)
	checkPackage(t, b)
	for _, want := range []string{"<w:commentRangeStart", "<w:commentReference", "<w:ins ", "<w:del ", "w:delText", "Bullet uno"} {
		if !bytes.Contains(b["word/document.xml"], []byte(want)) {
			t.Errorf("the saved body has no %s", want)
		}
	}
	if !bytes.Contains(b["word/comments.xml"], []byte("check this")) {
		t.Error("the comment is gone")
	}
}

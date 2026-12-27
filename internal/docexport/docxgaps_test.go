package docexport

import (
	"archive/zip"
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

// withNewParts adds parts to a package and the content types and relationships that name them.
func withNewParts(t *testing.T, src []byte, parts map[string]string, rels, types string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, _ := f.Open()
		d := new(bytes.Buffer)
		d.ReadFrom(rc)
		rc.Close()
		b := d.Bytes()
		switch f.Name {
		case "word/_rels/document.xml.rels":
			b = bytes.Replace(b, []byte("</Relationships>"), []byte(rels+"</Relationships>"), 1)
		case "[Content_Types].xml":
			b = bytes.Replace(b, []byte("</Types>"), []byte(types+"</Types>"), 1)
		}
		w, _ := zw.Create(f.Name)
		w.Write(b)
	}
	for n, c := range parts {
		w, _ := zw.Create(n)
		w.Write([]byte(c))
	}
	zw.Close()
	return buf.Bytes()
}

func featureDocx(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/office/feature.docx")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func intoBody(t *testing.T, base []byte, extra string) []byte {
	t.Helper()
	return withParts(t, base, map[string]func([]byte) []byte{
		"word/document.xml": func(d []byte) []byte { return bytes.Replace(d, []byte("<w:body>"), []byte("<w:body>"+extra), 1) },
	})
}

func saveEdited(t *testing.T, src []byte, edit func(doc *Node, res *Result)) (map[string][]byte, *Node) {
	t.Helper()
	res, err := FromDOCX(src)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := Parse(res.Doc.JSON())
	edit(doc, res)
	out, err := DOCXOnto(doc, res.Title, readImages(res.Images), src)
	if err != nil {
		t.Fatal(err)
	}
	parts := zparts(t, out)
	checkPackage(t, parts)
	if d := os.Getenv("OFFICEGAPS_OUT"); d != "" {
		os.WriteFile(d+"/gaps-"+strings.ReplaceAll(t.Name(), "/", "_")+"-source.docx", src, 0o644)
		os.WriteFile(d+"/gaps-"+strings.ReplaceAll(t.Name(), "/", "_")+"-edited.docx", out, 0o644)
	}
	back, err := FromDOCX(out)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := plain(back.Doc), plain(doc); got != want {
		t.Errorf("read back has different text:\n got %.300q\nwant %.300q", got, want)
	}
	return parts, doc
}

const fieldPara = `<w:p><w:r><w:t xml:space="preserve">Reviewed on </w:t></w:r><w:commentRangeStart w:id="0"/><w:r><w:t>the plan</w:t></w:r><w:commentRangeEnd w:id="0"/><w:r><w:rPr><w:rStyle w:val="CommentReference"/></w:rPr><w:commentReference w:id="0"/></w:r><w:r><w:t xml:space="preserve"> dated </w:t></w:r><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> DATE </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>2026-12-01</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r><w:ins w:id="90" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:r><w:t xml:space="preserve"> and signed</w:t></w:r></w:ins><w:del w:id="91" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:r><w:delText xml:space="preserve"> old words</w:delText></w:r></w:del></w:p>`

func withFieldParagraph(t *testing.T) []byte {
	base := intoBody(t, featureDocx(t), fieldPara)
	return withParts(t, base, map[string]func([]byte) []byte{
		"word/comments.xml": func(d []byte) []byte {
			return bytes.Replace(d, []byte("</w:comments>"), []byte(`<w:comment w:id="0" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:p><w:r><w:t>check this</w:t></w:r></w:p></w:comment></w:comments>`), 1)
		},
	})
}

// the paragraph that was edited keeps its comment, its date field and its tracked changes
func TestDOCXOntoEditedParagraphKeepsItsCommentFieldAndTrackedChanges(t *testing.T) {
	src := withFieldParagraph(t)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "Reviewed", "Checked") {
			t.Fatal("no paragraph to edit")
		}
	})
	x := string(parts["word/document.xml"])
	if !strings.Contains(x, "Checked on ") {
		t.Fatal("the edit is not in the body")
	}
	was := string(zparts(t, src)["word/document.xml"])
	for _, want := range []string{"<w:commentRangeStart", "<w:commentRangeEnd", "<w:commentReference", `w:fldCharType="begin"`, `w:fldCharType="separate"`, `w:fldCharType="end"`, "<w:instrText", "<w:ins ", "<w:del ", "w:delText"} {
		if strings.Count(x, want) != strings.Count(was, want) {
			t.Errorf("the saved body has %d of %s, the file had %d", strings.Count(x, want), want, strings.Count(was, want))
		}
	}
	// the comment still marks the words it marked, and the field still holds its result
	if m := regexp.MustCompile(`(?s)<w:commentRangeStart w:id="0"/>(.*?)<w:commentRangeEnd`).FindStringSubmatch(x); m == nil || !strings.Contains(m[1], "the plan") {
		t.Errorf("the comment does not mark the words it marked: %v", m)
	}
	if m := regexp.MustCompile(`(?s)fldCharType="separate"/></w:r>(.*?)<w:r><w:fldChar w:fldCharType="end"`).FindStringSubmatch(x); m == nil || !strings.Contains(m[1], "2026-12-01") {
		t.Errorf("the field does not hold its result: %v", m)
	}
	if m := regexp.MustCompile(`(?s)<w:ins [^>]*>(.*?)</w:ins>`).FindStringSubmatch(x); m == nil || !strings.Contains(m[1], "and signed") {
		t.Errorf("the tracked insertion does not hold its words: %v", m)
	}
}

// the words a comment marks are changed: the comment marks what replaced them
func TestDOCXOntoEditedParagraphKeepsTheCommentOnReplacedWords(t *testing.T) {
	src := withFieldParagraph(t)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "the plan", "the new budget") {
			t.Fatal("no paragraph to edit")
		}
	})
	x := string(parts["word/document.xml"])
	m := regexp.MustCompile(`(?s)<w:commentRangeStart w:id="0"/>(.*?)<w:commentRangeEnd w:id="0"/>(.*?)<w:commentReference`).FindStringSubmatch(x)
	if m == nil || !strings.Contains(m[1], "new budget") {
		t.Fatalf("the comment does not mark the replaced words: %v", m)
	}
	if strings.Contains(m[2], "<w:t") && strings.Contains(m[2], "dated") {
		t.Errorf("the comment mark sits after the words that follow: %q", m[2])
	}
}

const (
	noteStyle    = `<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteReference w:id="1"/></w:r>`
	noteBody     = `<w:footnote w:id="1"><w:p><w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteRef/></w:r><w:r><w:rPr><w:b/><w:color w:val="C00000"/></w:rPr><w:t xml:space="preserve"> Source note in red</w:t></w:r></w:p></w:footnote>`
	sectPara     = `<w:p><w:pPr><w:sectPr><w:headerReference w:type="default" r:id="rId7"/><w:footerReference w:type="default" r:id="rId8"/><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr></w:pPr><w:r><w:t>Cover page ends here</w:t></w:r></w:p>`
	endnoteStyle = `<w:r><w:endnoteReference w:id="1"/></w:r>`
)

func withNotesAndSection(t *testing.T) []byte {
	body := sectPara + `<w:p><w:r><w:t xml:space="preserve">Claim with a note</w:t></w:r>` + noteStyle + `<w:r><w:t xml:space="preserve"> and an endnote</w:t></w:r>` + endnoteStyle + `</w:p>`
	base := intoBody(t, featureDocx(t), body)
	const ns = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	return withNewParts(t, base, map[string]string{
		"word/footnotes.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:footnotes ` + ns + `><w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote><w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>` + noteBody + `</w:footnotes>`,
		"word/endnotes.xml":  `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:endnotes ` + ns + `><w:endnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:endnote><w:endnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:endnote><w:endnote w:id="1"><w:p><w:r><w:t>The endnote</w:t></w:r></w:p></w:endnote></w:endnotes>`,
	}, `<Relationship Id="rId91" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footnotes" Target="footnotes.xml"/><Relationship Id="rId92" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/endnotes" Target="endnotes.xml"/>`,
		`<Override PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/><Override PartName="/word/endnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.endnotes+xml"/>`)
}

// a block with a section break, a footnote mark and an endnote mark reaches the saved file as the file had it, and a note added in the edit is numbered past the file's own
func TestDOCXOntoCarriesSectionBreaksFootnotesAndEndnotes(t *testing.T) {
	src := withNotesAndSection(t)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "Bullet one", "Bullet uno") {
			t.Fatal("no bullet to edit")
		}
		// a note the editor adds to a paragraph of its own
		for _, c := range doc.Content {
			if c.Type == "heading" {
				c.Content = append(c.Content, &Node{Type: "footnote", Attrs: map[string]any{"text": "A fresh note"}})
				return
			}
		}
		t.Fatal("no heading")
	})
	x := string(parts["word/document.xml"])
	if !strings.Contains(x, sectPara) {
		t.Errorf("the block with the section break was not carried over as the file had it")
	}
	if !strings.Contains(x, noteStyle) || !strings.Contains(x, endnoteStyle) {
		t.Errorf("the footnote and endnote marks were not carried")
	}
	fn := string(parts["word/footnotes.xml"])
	if !strings.Contains(fn, noteBody) {
		t.Errorf("the file's own footnote was rewritten:\n%s", fn)
	}
	if !strings.Contains(fn, "A fresh note") || !regexp.MustCompile(`<w:footnote w:id="2">.*A fresh note`).MatchString(fn) {
		t.Errorf("the new note is not numbered past the file's own:\n%s", fn)
	}
	if !strings.Contains(x, `<w:footnoteReference w:id="2"/>`) {
		t.Errorf("the new note has no mark in the body")
	}
	if !bytes.Equal(parts["word/endnotes.xml"], zparts(t, src)["word/endnotes.xml"]) {
		t.Errorf("the endnotes were rewritten")
	}
	if !bytes.Equal(parts["word/header1.xml"], zparts(t, src)["word/header1.xml"]) || !strings.Contains(string(parts["word/_rels/document.xml.rels"]), `Id="rId7"`) {
		t.Errorf("the header the carried section break names is gone")
	}
	if n := strings.Count(x, "<w:sectPr"); n < 2 {
		t.Errorf("the saved file has %d section properties", n)
	}
}

// the edited paragraph's own section break and endnote mark stay with it
func TestDOCXOntoEditedParagraphKeepsItsSectionBreakAndEndnote(t *testing.T) {
	src := withNotesAndSection(t)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "Cover page ends here", "Cover ends here") {
			t.Fatal("no cover paragraph")
		}
		if !editFirst(doc, "Claim with a note", "Claim with the note") {
			t.Fatal("no claim paragraph")
		}
	})
	x := string(parts["word/document.xml"])
	if !strings.Contains(x, "Cover ends here") || !strings.Contains(x, "Claim with the note") {
		t.Fatal("the edit is not in the body")
	}
	if strings.Count(x, "<w:sectPr") < 2 || !strings.Contains(x, `r:id="rId7"`) {
		t.Errorf("the edited paragraph lost its section break")
	}
	if !strings.Contains(x, endnoteStyle) {
		t.Errorf("the edited paragraph lost its endnote mark")
	}
	if !strings.Contains(string(parts["word/footnotes.xml"]), noteBody) {
		t.Errorf("the edited paragraph's footnote was rewritten")
	}
}

// a picture added in the edit does not take the number of a picture carried over from the file
func TestDOCXOntoNewPictureDoesNotReuseACarriedDrawingID(t *testing.T) {
	src := featureDocx(t)
	parts, _ := saveEdited(t, src, func(doc *Node, res *Result) {
		if len(res.Images) == 0 {
			t.Fatal("no picture to reuse")
		}
		for _, c := range doc.Content {
			if c.Type == "heading" {
				c.Content = append(c.Content, &Node{Type: "image", Attrs: map[string]any{"src": "import:0"}})
				return
			}
		}
		t.Fatal("no heading")
	})
	x := string(parts["word/document.xml"])
	seen := map[string]int{}
	for _, m := range regexp.MustCompile(`<wp:docPr id="(\d+)"`).FindAllStringSubmatch(x, -1) {
		seen[m[1]]++
	}
	if len(seen) < 4 {
		t.Fatalf("expected the carried pictures and the new one, found %v", seen)
	}
	for id, n := range seen {
		if n > 1 {
			t.Errorf("drawing id %s is used %d times", id, n)
		}
	}
}

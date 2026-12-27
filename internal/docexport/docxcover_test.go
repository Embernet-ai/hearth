package docexport

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

const (
	anchoredRun = `<w:commentRangeStart w:id="0"/><w:r><w:t>noted words</w:t></w:r><w:commentRangeEnd w:id="0"/><w:r><w:commentReference w:id="0"/></w:r>`
	dateRuns    = `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> DATE </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>2026-12-01</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>`
)

func withComment(t *testing.T, body string) []byte {
	t.Helper()
	return withParts(t, intoBody(t, featureDocx(t), body), map[string]func([]byte) []byte{
		"word/comments.xml": func(d []byte) []byte {
			return bytes.Replace(d, []byte("</w:comments>"), []byte(`<w:comment w:id="0" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:p><w:r><w:t>check this</w:t></w:r></w:p></w:comment></w:comments>`), 1)
		},
	})
}

// paraWith is the paragraph of the body that holds the text.
func paraWith(x, text string) string {
	i := strings.Index(x, text)
	if i < 0 {
		return ""
	}
	a := strings.LastIndex(x[:i], "<w:p>")
	b := strings.Index(x[i:], "</w:p>")
	if a < 0 || b < 0 {
		return ""
	}
	return x[a : i+b+6]
}

func mustHave(t *testing.T, x string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(x, w) {
			t.Errorf("the saved body has no %s", w)
		}
	}
}

// a paragraph of an edited list keeps its comment and its date field
func TestDOCXOntoEditedListItemKeepsItsAnchorsAndFields(t *testing.T) {
	item := func(inner string) string {
		return `<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="2"/></w:numPr></w:pPr>` + inner + `</w:p>`
	}
	src := withComment(t, item(`<w:r><w:t xml:space="preserve">Alpha </w:t></w:r>`+anchoredRun+dateRuns)+item(`<w:r><w:t>Beta</w:t></w:r>`))
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "Alpha", "Omega") {
			t.Fatal("no list item to edit")
		}
	})
	x := string(parts["word/document.xml"])
	mustHave(t, x, "Omega", "<w:commentRangeStart", "<w:commentReference", `w:fldCharType="separate"`, "<w:instrText")
	was := string(zparts(t, src)["word/document.xml"])
	if a, b := strings.Count(x, "<w:instrText"), strings.Count(was, "<w:instrText"); a != b {
		t.Errorf("the file has %d fields, the saved file has %d", b, a)
	}
}

// a paragraph in a row of an edited table keeps its comment and its field
func TestDOCXOntoEditedTableRowKeepsTheParagraphsAnchors(t *testing.T) {
	cell := func(inner string) string {
		return `<w:tc><w:tcPr><w:tcW w:w="4000" w:type="dxa"/></w:tcPr><w:p>` + inner + `</w:p></w:tc>`
	}
	tbl := `<w:tbl><w:tblPr><w:tblW w:w="4000" w:type="dxa"/></w:tblPr><w:tblGrid><w:gridCol w:w="4000"/></w:tblGrid>` +
		`<w:tr>` + cell(`<w:r><w:t xml:space="preserve">Gamma </w:t></w:r>`+anchoredRun+dateRuns) + `</w:tr><w:tr>` + cell(`<w:r><w:t>Delta</w:t></w:r>`) + `</w:tr></w:tbl><w:p/>`
	src := withComment(t, tbl)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "Gamma", "Sigma") {
			t.Fatal("no cell to edit")
		}
	})
	x := string(parts["word/document.xml"])
	mustHave(t, x, "Sigma", "<w:commentRangeStart", "<w:commentReference", `w:fldCharType="separate"`)
}

// a run with a tracked change of formatting keeps it
func TestDOCXOntoEditedParagraphKeepsATrackedFormatChange(t *testing.T) {
	change := `<w:rPrChange w:id="5" w:author="Eric" w:date="2026-12-01T10:00:00Z"><w:rPr/></w:rPrChange>`
	src := intoBody(t, featureDocx(t), `<w:p><w:r><w:rPr><w:b/>`+change+`</w:rPr><w:t xml:space="preserve">bold now</w:t></w:r><w:r><w:t xml:space="preserve"> and the rest</w:t></w:r></w:p>`)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "and the rest", "and more of it") {
			t.Fatal("no paragraph to edit")
		}
	})
	x := string(parts["word/document.xml"])
	mustHave(t, x, "and more of it")
	if p := paraWith(x, "bold now"); !strings.Contains(p, "<w:rPrChange ") || strings.Index(p, "<w:rPrChange ") > strings.Index(p, "bold now") {
		t.Errorf("the run lost its tracked formatting change: %s", p)
	}
}

// the page break in a paragraph stays in the paragraph
func TestDOCXOntoEditedParagraphKeepsItsPageBreak(t *testing.T) {
	src := intoBody(t, featureDocx(t), `<w:p><w:r><w:br w:type="page"/></w:r><w:r><w:t>Chapter two begins</w:t></w:r></w:p><w:p><w:pPr><w:pageBreakBefore/></w:pPr><w:r><w:t>Chapter three begins</w:t></w:r></w:p>`)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "Chapter two begins", "Chapter two starts") || !editFirst(doc, "Chapter three begins", "Chapter three starts") {
			t.Fatal("no paragraph to edit")
		}
	})
	x := string(parts["word/document.xml"])
	if p := paraWith(x, "Chapter two starts"); !strings.Contains(p, `w:br w:type="page"`) {
		t.Errorf("the page break left its paragraph: %s", p)
	}
	if p := paraWith(x, "Chapter three starts"); !strings.Contains(p, "<w:pageBreakBefore/>") {
		t.Errorf("the paragraph lost its break before: %s", p)
	}
	was := string(zparts(t, src)["word/document.xml"])
	if a, b := strings.Count(x, `w:type="page"`)+strings.Count(x, "pageBreakBefore"), strings.Count(was, `w:type="page"`)+strings.Count(was, "pageBreakBefore"); a != b {
		t.Errorf("the file has %d page breaks, the saved file has %d", b, a)
	}
}

// a text box in an edited paragraph stays a text box
func TestDOCXOntoEditedParagraphKeepsItsTextBox(t *testing.T) {
	box := `<w:r><w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="3" behindDoc="0" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="column"><wp:posOffset>0</wp:posOffset></wp:positionH><wp:positionV relativeFrom="paragraph"><wp:posOffset>0</wp:posOffset></wp:positionV><wp:extent cx="1800000" cy="600000"/><wp:wrapSquare wrapText="bothSides"/><wp:docPr id="77" name="Box"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr txBox="1"/><wps:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="1800000" cy="600000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></wps:spPr><wps:txbx><w:txbxContent><w:p><w:r><w:t>Words in the box</w:t></w:r></w:p></w:txbxContent></wps:txbx><wps:bodyPr/></wps:wsp></a:graphicData></a:graphic></wp:anchor></w:drawing></w:r>`
	src := intoBody(t, featureDocx(t), `<w:p>`+box+`<w:commentRangeStart w:id="0"/><w:r><w:t>Paragraph with a box</w:t></w:r><w:commentRangeEnd w:id="0"/></w:p>`)
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "with a box", "beside a box") {
			t.Fatal("no paragraph to edit")
		}
	})
	x := string(parts["word/document.xml"])
	mustHave(t, x, "beside a box", `name="Box"`, "<w:commentRangeStart")
	if n := strings.Count(x, "Words in the box"); n != 1 {
		t.Errorf("the box text is in the file %d times", n)
	}
	if !regexp.MustCompile(`(?s)<w:txbxContent>.*Words in the box.*</w:txbxContent>`).MatchString(x) {
		t.Errorf("the text is not in the box")
	}
}

// an edited paragraph that holds a picture in an alternate content block still keeps its comment
func TestDOCXOntoEditedParagraphWithAnAlternateContentPictureKeepsItsComment(t *testing.T) {
	src := withParts(t, featureDocx(t), map[string]func([]byte) []byte{
		"word/document.xml": func(d []byte) []byte {
			d = bytes.Replace(d, []byte(`<w:t xml:space="preserve">Body in an unknown font with </w:t>`), []byte(`<w:t xml:space="preserve">Body in an unknown font with </w:t></w:r><w:commentRangeStart w:id="0"/><w:commentRangeEnd w:id="0"/><w:r><w:commentReference w:id="0"/></w:r><w:r><w:t xml:space="preserve"></w:t>`), 1)
			return d
		},
	})
	if !bytes.Contains(zparts(t, src)["word/document.xml"], []byte("commentRangeStart")) {
		t.Fatal("the sample did not take the comment")
	}
	parts, _ := saveEdited(t, src, func(doc *Node, _ *Result) {
		if !editFirst(doc, "unknown font", "known font") {
			t.Fatal("no paragraph to edit")
		}
	})
	x := string(parts["word/document.xml"])
	mustHave(t, x, "known font", "<w:commentRangeStart", "<w:commentReference")
}

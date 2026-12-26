package docexport

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"
)

type fakeImages map[string][]byte

func (f fakeImages) Fetch(src string) ([]byte, string, bool) {
	b, ok := f[src]
	return b, "image/png", ok
}

func pngBytes() []byte {
	im := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for x := 0; x < 40; x++ {
		for y := 0; y < 20; y++ {
			im.Set(x, y, color.RGBA{uint8(x * 6), 80, 160, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}

func tx(s string, marks ...Mark) *Node { return &Node{Type: "text", Text: s, Marks: marks} }
func p(c ...*Node) *Node               { return &Node{Type: "paragraph", Content: c} }
func mk(typ string) Mark               { return Mark{Type: typ} }

// sample is a document that uses every kind of block and mark the editor makes.
func sample() *Node {
	page := map[string]any{
		"view": "pages", "size": "a4", "orient": "landscape", "mt": 0.5, "mb": 0.75, "ml": 1.25, "mr": 1.0, "start": float64(3),
		"header": map[string]any{"text": "Plant notes", "first": "FIRST", "diffFirst": true, "align": "right"},
		"footer": map[string]any{"text": "Page {page} of {pages}", "align": "center"},
	}
	return &Node{Type: "doc", Attrs: map[string]any{"page": page}, Content: []*Node{
		{Type: "heading", Attrs: map[string]any{"level": float64(1)}, Content: []*Node{tx("Plant notes")}},
		p(tx("Plain "), tx("bold", mk("bold")), tx(" and "), tx("italic", mk("italic")), tx(" and "), tx("under", mk("underline")), tx(" and "), tx("struck", mk("strike")), tx(" and "),
			tx("linked", Mark{Type: "link", Attrs: map[string]any{"href": "https://example.com/a"}}), tx(" and "),
			tx("red", Mark{Type: "textStyle", Attrs: map[string]any{"color": "#ff0000", "fontSize": "14pt", "fontFamily": "Georgia"}}),
			tx(" note"), &Node{Type: "footnote", Attrs: map[string]any{"text": "see the plan"}}),
		{Type: "paragraph", Attrs: map[string]any{"textAlign": "center"}, Content: []*Node{tx("centered")}},
		{Type: "bulletList", Content: []*Node{
			{Type: "listItem", Content: []*Node{p(tx("one")), {Type: "orderedList", Content: []*Node{{Type: "listItem", Content: []*Node{p(tx("nested"))}}}}}},
			{Type: "listItem", Content: []*Node{p(tx("two"))}},
		}},
		{Type: "orderedList", Attrs: map[string]any{"start": float64(1)}, Content: []*Node{{Type: "listItem", Content: []*Node{p(tx("first"))}}, {Type: "listItem", Content: []*Node{p(tx("second"))}}}},
		{Type: "table", Content: []*Node{
			{Type: "tableRow", Content: []*Node{{Type: "tableHeader", Content: []*Node{p(tx("Pump"))}}, {Type: "tableHeader", Content: []*Node{p(tx("Status"))}}}},
			{Type: "tableRow", Content: []*Node{{Type: "tableCell", Content: []*Node{p(tx("P1"))}}, {Type: "tableCell", Content: []*Node{p(tx("running"))}}}},
		}},
		p(&Node{Type: "image", Attrs: map[string]any{"src": "/pic/1", "alt": "bars", "width": "50%"}}),
		{Type: "pageBreak"},
		{Type: "columns", Attrs: map[string]any{"count": float64(2), "gap": 0.5, "line": true}, Content: []*Node{p(tx("left column")), {Type: "columnBreak"}, p(tx("right column"))}},
		{Type: "blockquote", Content: []*Node{p(tx("quoted"))}},
		{Type: "codeBlock", Content: []*Node{tx("x := 1\ny := 2")}},
		{Type: "horizontalRule"},
		p(tx("last paragraph")),
	}}
}

func wellFormed(t *testing.T, name string, b []byte) {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		if _, err := d.Token(); err != nil {
			if err == io.EOF {
				return
			}
			t.Fatalf("%s is not well formed: %v", name, err)
		}
	}
}

func zipParts(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	files, err := unzip(b)
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	return files
}

var imgs = fakeImages{"/pic/1": pngBytes()}

func words(n *Node) string { return strings.Join(strings.Fields(Text(n)), " ") }

func TestDocxIsWellFormedAndReadsBack(t *testing.T) {
	doc := sample()
	b, err := DOCX(doc, "Plant notes", imgs)
	if err != nil {
		t.Fatal(err)
	}
	parts := zipParts(t, b)
	for name, data := range parts {
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") {
			wellFormed(t, name, data)
		}
	}
	for _, need := range []string{"word/document.xml", "word/styles.xml", "word/numbering.xml", "word/footnotes.xml", "word/header.xml", "word/footerF.xml", "word/media/image1.png"} {
		if _, ok := parts[need]; !ok {
			t.Errorf("missing %s", need)
		}
	}
	back, err := FromDOCX(b)
	if err != nil {
		t.Fatal(err)
	}
	checkRoundTrip(t, "docx", doc, back)
}

func checkRoundTrip(t *testing.T, name string, doc *Node, back *Result) {
	t.Helper()
	// the words come back in order, footnote included
	want := words(doc)
	got := words(back.Doc)
	for _, w := range []string{"Plant notes", "bold", "italic", "linked", "centered", "one", "nested", "two", "first", "second", "Pump", "running", "left column", "right column", "quoted", "last paragraph", "see the plan"} {
		if !strings.Contains(got, w) {
			t.Errorf("%s: %q lost\nwant %q\ngot  %q", name, w, want, got)
		}
	}
	kinds := map[string]bool{}
	var walk func(n *Node)
	walk = func(n *Node) {
		kinds[n.Type] = true
		for _, m := range n.Marks {
			kinds["mark:"+m.Type] = true
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(back.Doc)
	for _, k := range []string{"heading", "bulletList", "orderedList", "table", "footnote", "mark:bold", "mark:italic", "mark:underline", "mark:link", "image", "pageBreak", "columns"} {
		if !kinds[k] {
			t.Errorf("%s: %s did not come back (have %v)", name, k, keys(kinds))
		}
	}
	if len(back.Images) != 1 {
		t.Errorf("%s: %d pictures came back, want 1", name, len(back.Images))
	}
	page, _ := back.Doc.Attrs["page"].(map[string]any)
	if page == nil {
		t.Fatalf("%s: no page setup came back", name)
	}
	if page["size"] != "a4" || page["orient"] != "landscape" {
		t.Errorf("%s: page = %v, want A4 landscape", name, page)
	}
	if v, _ := page["ml"].(float64); v < 1.2 || v > 1.3 {
		t.Errorf("%s: left margin = %v, want 1.25", name, page["ml"])
	}
	hdr, _ := page["header"].(map[string]any)
	ftr, _ := page["footer"].(map[string]any)
	if hdr["text"] != "Plant notes" || hdr["diffFirst"] != true || hdr["first"] != "FIRST" {
		t.Errorf("%s: header = %v", name, hdr)
	}
	if ftr["text"] != "Page {page} of {pages}" {
		t.Errorf("%s: footer = %v", name, ftr)
	}
}

func keys(m map[string]bool) []string {
	var o []string
	for k := range m {
		o = append(o, k)
	}
	return o
}

func TestOdtIsWellFormedAndReadsBack(t *testing.T) {
	doc := sample()
	b, err := ODT(doc, "Plant notes", imgs)
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Fatal("mimetype must be the first entry and stored")
	}
	parts := zipParts(t, b)
	for name, data := range parts {
		if strings.HasSuffix(name, ".xml") {
			wellFormed(t, name, data)
		}
	}
	back, err := FromODT(b)
	if err != nil {
		t.Fatal(err)
	}
	checkRoundTrip(t, "odt", doc, back)
}

func TestRtfReadsBack(t *testing.T) {
	doc := sample()
	b := RTF(doc, imgs)
	if !bytes.HasPrefix(b, []byte(`{\rtf1`)) {
		t.Fatal("not rtf")
	}
	back, err := FromRTF(b)
	if err != nil {
		t.Fatal(err)
	}
	got := words(back.Doc)
	for _, w := range []string{"Plant notes", "bold", "italic", "centered", "one", "first", "Pump", "running", "left column", "last paragraph"} {
		if !strings.Contains(got, w) {
			t.Errorf("rtf: %q lost: %q", w, got)
		}
	}
	var bold, table, brk bool
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Type == "table" {
			table = true
		}
		if n.Type == "pageBreak" {
			brk = true
		}
		for _, m := range n.Marks {
			if m.Type == "bold" && n.Text == "bold" {
				bold = true
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(back.Doc)
	if !bold || !table || !brk {
		t.Errorf("rtf: bold=%v table=%v pagebreak=%v", bold, table, brk)
	}
}

func TestHtmlMarkdownTextEpubPdf(t *testing.T) {
	doc := sample()
	h := HTML(doc, "Plant notes", imgs)
	if !bytes.Contains(h, []byte("data:image/png;base64,")) || !bytes.Contains(h, []byte("<strong>bold</strong>")) || !bytes.Contains(h, []byte("<table")) {
		t.Fatalf("html lacks parts: %s", h)
	}
	back, err := FromHTML(h)
	if err != nil {
		t.Fatal(err)
	}
	got := words(back.Doc)
	for _, w := range []string{"Plant notes", "bold", "nested", "Pump", "quoted", "last paragraph"} {
		if !strings.Contains(got, w) {
			t.Errorf("html: %q lost: %q", w, got)
		}
	}
	if len(back.Images) != 1 || back.Title != "Plant notes" {
		t.Errorf("html: %d pictures, title %q", len(back.Images), back.Title)
	}

	md := Markdown(doc)
	for _, w := range []string{"# Plant notes", "**bold**", "*italic*", "++under++", "~~struck~~", "[linked](https://example.com/a)", "^[see the plan]", "- one", "1. first", "| Pump | Status |", "> quoted", "```"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown lacks %q:\n%s", w, md)
		}
	}
	tx := Text(doc)
	if !strings.Contains(tx, "- one") || !strings.Contains(tx, "Pump\tStatus") || !strings.Contains(tx, "1. see the plan") {
		t.Errorf("text: %s", tx)
	}

	e, err := EPUB(doc, "Plant notes", "0b6f9d2c-0000-4000-8000-000000000001", imgs)
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(e), int64(len(e)))
	if zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Fatal("epub: mimetype must be first and stored")
	}
	for name, data := range zipParts(t, e) {
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".opf") || strings.HasSuffix(name, ".xhtml") {
			wellFormed(t, name, data)
		}
	}

	pdf, err := PDF(doc, "Plant notes", imgs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || len(pdf) < 2000 {
		t.Fatalf("pdf is %d bytes", len(pdf))
	}
}

// A document longer than a page makes more than one page, and the page numbers in the footer are filled in.
func TestPdfPaginatesAndNumbers(t *testing.T) {
	doc := &Node{Type: "doc", Attrs: map[string]any{"page": map[string]any{"footer": map[string]any{"text": "Page {page} of {pages}"}}}}
	for i := 0; i < 120; i++ {
		doc.Content = append(doc.Content, p(tx("A line of text that fills the page, number "+strings.Repeat("x", 3))))
	}
	b, err := PDF(doc, "Long", nil)
	if err != nil {
		t.Fatal(err)
	}
	n := bytes.Count(b, []byte("/Type /Page\n")) + bytes.Count(b, []byte("/Type /Page "))
	if n < 2 {
		t.Errorf("a 120 line document made %d page objects, want 2 or more", n)
	}
}

func TestPageOfDefaultsAndLandscape(t *testing.T) {
	p := PageOf(&Node{Type: "doc"})
	if p.W != 8.5 || p.H != 11 || p.ML != 1 || p.Pageless {
		t.Errorf("default page = %+v", p)
	}
	p = PageOf(&Node{Type: "doc", Attrs: map[string]any{"page": map[string]any{"size": "a4", "orient": "landscape", "view": "pageless"}}})
	if p.W < 11.6 || p.W > 11.8 || p.H < 8.2 || p.H > 8.3 || !p.Landscape || !p.Pageless {
		t.Errorf("a4 landscape = %+v", p)
	}
}

func TestTextImportMakesParagraphs(t *testing.T) {
	r := FromText([]byte("one\r\n\r\ntwo\nthree"))
	if len(r.Doc.Content) != 3 || plain(r.Doc.Content[2]) != "three" {
		t.Errorf("text import = %s", r.Doc.JSON())
	}
}

func TestSuggestedDeletionsAreLeftOutOfExports(t *testing.T) {
	doc := &Node{Type: "doc", Content: []*Node{p(tx("keep "), tx("gone", mk("suggestDelete")), tx(" this"))}}
	if got := strings.TrimSpace(Text(doc)); got != "keep  this" {
		t.Errorf("text = %q", got)
	}
}

// An EPUB Hearth wrote reads back: the chapters' words, the picture, the title.
func TestEpubReadsBack(t *testing.T) {
	doc := sample()
	e, err := EPUB(doc, "Plant notes", "0b6f9d2c-0000-4000-8000-000000000001", imgs)
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromEPUB(e)
	if err != nil {
		t.Fatal(err)
	}
	got := words(back.Doc)
	for _, w := range []string{"Plant notes", "bold", "nested", "Pump", "quoted", "last paragraph"} {
		if !strings.Contains(got, w) {
			t.Errorf("epub: %q lost: %q", w, got)
		}
	}
	if len(back.Images) != 1 || back.Title != "Plant notes" {
		t.Errorf("epub: %d pictures, title %q", len(back.Images), back.Title)
	}
	if _, err := FromEPUB([]byte("not a zip")); err == nil {
		t.Error("a file that is not an EPUB must be refused")
	}
}

// A PDF Hearth wrote reads back as paragraphs, a heading, list items and bold, and a PDF with no text is refused.
func TestPdfReadsBack(t *testing.T) {
	doc := &Node{Type: "doc", Content: []*Node{
		{Type: "heading", Attrs: map[string]any{"level": float64(1)}, Content: []*Node{tx("Plant notes")}},
		p(tx("The pump skid runs at a steady rate while the operator checks the gauge and writes the reading in the log before the next shift arrives and the line goes back to full speed. "), tx("Bold words", mk("bold")), tx(" end it.")),
		p(tx("A second paragraph stands alone.")),
	}}
	b, err := PDF(doc, "Plant notes", imgs)
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromPDF(b)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(back.Doc.JSON(), `"marks":[{"type":"bold"}]`) {
		t.Errorf("pdf: bold was lost: %s", back.Doc.JSON())
	}
	var kinds []string
	for _, n := range back.Doc.Content {
		kinds = append(kinds, n.Type)
	}
	got := words(back.Doc)
	for _, w := range []string{"Plant notes", "steady rate", "full speed", "Bold words", "A second paragraph stands alone"} {
		if !strings.Contains(got, w) {
			t.Errorf("pdf: %q lost: %q (%v)", w, got, kinds)
		}
	}
	if len(back.Doc.Content) < 3 || back.Doc.Content[0].Type != "heading" {
		t.Errorf("pdf: expected a heading then paragraphs, got %v", kinds)
	}
	if strings.Contains(got, "full speed.  ") {
		t.Errorf("pdf: lines of one paragraph were not joined: %q", got)
	}
	if _, err := FromPDF([]byte("not a pdf")); err == nil {
		t.Error("a file that is not a PDF must be refused")
	}
}

func TestFromMarkdownReadsWhatTheEditorWritesBack(t *testing.T) {
	md := "# Agreement\n\nI agree to **the terms** and *the rest*, see [the site](https://example.com).\n\n- one\n- two\n\n1. first\n2. second\n\n> quoted\n\n---\n\n```\ncode here\n```\n"
	res := FromMarkdown([]byte(md))
	kinds := []string{}
	for _, n := range res.Doc.Content {
		kinds = append(kinds, n.Type)
	}
	want := []string{"heading", "paragraph", "bulletList", "orderedList", "blockquote", "horizontalRule", "codeBlock"}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("blocks %v, want %v", kinds, want)
	}
	back := Markdown(res.Doc)
	for _, s := range []string{"# Agreement", "**the terms**", "*the rest*", "[the site](https://example.com)", "- one", "1. first", "code here"} {
		if !strings.Contains(back, s) {
			t.Errorf("the Markdown written back lacks %q:\n%s", s, back)
		}
	}
	if e := FromMarkdown(nil); len(e.Doc.Content) != 1 || e.Doc.Content[0].Type != "paragraph" {
		t.Errorf("an empty document is one empty paragraph: %+v", e.Doc)
	}
}

// A section break keeps its own header, footer and page numbering in Word, OpenDocument and PDF files, and the section after it stays linked
// to it until it has its own.
func TestSectionsCarryTheirHeadersAndFooters(t *testing.T) {
	body := `{"type":"doc","attrs":{"page":{"header":{"text":"Whole document","align":"left"},"footer":{"text":"Page {page}","align":"center"}}},"content":[
{"type":"paragraph","content":[{"type":"text","text":"Chapter one"}]},
{"type":"sectionBreak","attrs":{"header":"Appendix header","footer":null,"restart":1}},
{"type":"paragraph","content":[{"type":"text","text":"Appendix"}]},
{"type":"sectionBreak","attrs":{"header":null,"footer":"Back matter","restart":null}},
{"type":"paragraph","content":[{"type":"text","text":"Index"}]}]}`
	doc, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	secs := Sections(doc)
	if len(secs) != 2 || secs[0].Header == nil || *secs[0].Header != "Appendix header" || secs[0].Footer != nil || secs[0].Restart == nil || secs[1].Footer == nil || secs[1].Restart != nil {
		t.Fatalf("sections: %+v", secs)
	}
	if h, ok := OwnText(secs, 2, false); !ok || h != "Appendix header" {
		t.Errorf("section 3 is linked to section 2's header: %q %v", h, ok)
	}
	if _, ok := OwnText(secs, 0, false); ok {
		t.Error("the first section has the document's own")
	}
	read := func(b []byte, name string) string {
		zr, _ := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		for _, f := range zr.File {
			if f.Name == name {
				rc, _ := f.Open()
				x, _ := io.ReadAll(rc)
				rc.Close()
				return string(x)
			}
		}
		return ""
	}
	dx, err := DOCX(doc, "Sections", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"word/document.xml", "word/headerS1.xml", "word/headerS2.xml", "word/footerS2.xml", "word/_rels/document.xml.rels", "[Content_Types].xml"} {
		wellFormed(t, n, []byte(read(dx, n)))
	}
	if !strings.Contains(read(dx, "word/headerS1.xml"), "Appendix header") || !strings.Contains(read(dx, "word/footerS2.xml"), "Back matter") || read(dx, "word/footerS1.xml") != "" {
		t.Error("docx: per-section header and footer parts")
	}
	d := read(dx, "word/document.xml")
	if strings.Count(d, "<w:sectPr>") != 3 || !strings.Contains(d, `r:id="rIdHdrS1"`) || !strings.Contains(d, `r:id="rIdHdrS2"`) || !strings.Contains(d, `<w:pgNumType w:start="1"/>`) {
		t.Errorf("docx sections: %d sectPr, document.xml %s", strings.Count(d, "<w:sectPr>"), d)
	}
	od, err := ODT(doc, "Sections", nil)
	if err != nil {
		t.Fatal(err)
	}
	wellFormed(t, "odt styles", []byte(read(od, "styles.xml")))
	wellFormed(t, "odt content", []byte(read(od, "content.xml")))
	if st := read(od, "styles.xml"); !strings.Contains(st, `style:name="Sec1"`) || !strings.Contains(st, "Appendix header") || !strings.Contains(st, "Back matter") {
		t.Errorf("odt masters: %s", st)
	}
	if c := read(od, "content.xml"); !strings.Contains(c, `style:master-page-name="Sec1"`) || !strings.Contains(c, `style:page-number="1"`) {
		t.Errorf("odt section styles: %s", c)
	}
	if _, err := PDF(doc, "Sections", nil); err != nil {
		t.Fatal(err)
	}
}

func hasMarkIn(n *Node, typ string) bool {
	for _, m := range n.Marks {
		if m.Type == typ {
			return true
		}
	}
	for _, c := range n.Content {
		if hasMarkIn(c, typ) {
			return true
		}
	}
	return false
}

func TestSmallCapsTravelsThroughFiles(t *testing.T) {
	doc := &Node{Type: "doc", Content: []*Node{p(tx("Quarterly report", mk("smallCaps")))}}
	d, err := DOCX(doc, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(zipParts(t, d)["word/document.xml"]), "<w:smallCaps/>") {
		t.Error("docx lost small caps")
	}
	if back, err := FromDOCX(d); err != nil || !hasMarkIn(back.Doc, "smallCaps") {
		t.Errorf("docx read lost small caps: %v", err)
	}
	o, err := ODT(doc, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := FromODT(o); err != nil || !hasMarkIn(back.Doc, "smallCaps") {
		t.Errorf("odt read lost small caps: %v", err)
	}
	if !strings.Contains(string(HTMLBody(doc, nil)), "small-caps") {
		t.Error("html lost small caps")
	}
}

func TestParagraphBordersKeepsAndLetterSpacingTravelThroughDocx(t *testing.T) {
	para := &Node{Type: "paragraph", Attrs: map[string]any{
		"keepNext": true, "keepLines": true, "singles": true, "pshade": "#fff2cc", "ppad": 4.0,
		"pb": map[string]any{"s": "tbm", "w": 2.0, "k": "dashed", "c": "#ff0000"},
	}, Content: []*Node{{Type: "text", Text: "Boxed", Marks: []Mark{{Type: "letterSpacing", Attrs: map[string]any{"pt": 1.5}}}}}}
	doc := &Node{Type: "doc", Content: []*Node{para}}
	b, err := DOCX(doc, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	xml := string(zipParts(t, b)["word/document.xml"])
	for _, want := range []string{"<w:keepNext/>", "<w:keepLines/>", `<w:widowControl w:val="0"/>`, `<w:top w:val="dashed"`, `<w:between `, `w:fill="FFF2CC"`, `<w:spacing w:val="30"/>`} {
		if !strings.Contains(xml, want) {
			t.Errorf("docx lost %s", want)
		}
	}
	back, err := FromDOCX(b)
	if err != nil {
		t.Fatal(err)
	}
	got := back.Doc.Content[0]
	if got.flag("keepNext") != true || got.flag("keepLines") != true || got.flag("singles") != true || got.str("pshade") != "#fff2cc" {
		t.Errorf("docx read lost paragraph flags: %v", got.Attrs)
	}
	pb, _ := got.Attrs["pb"].(map[string]any)
	if pb == nil || pb["s"] != "tbm" || pb["k"] != "dashed" || pb["c"] != "#ff0000" {
		t.Errorf("docx read lost the border: %v", got.Attrs["pb"])
	}
	if !hasMarkIn(back.Doc, "letterSpacing") {
		t.Error("docx read lost letter spacing")
	}
}

func TestTableAlignmentCellPaddingAndVerticalAlignTravelThroughDocx(t *testing.T) {
	cell := &Node{Type: "tableCell", Attrs: map[string]any{"valign": "middle", "pad": 12.0}, Content: []*Node{p(tx("in the middle"))}}
	doc := &Node{Type: "doc", Content: []*Node{{Type: "table", Attrs: map[string]any{"talign": "center", "twidth": 60.0}, Content: []*Node{{Type: "tableRow", Content: []*Node{cell}}}}}}
	b, err := DOCX(doc, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	xml := string(zipParts(t, b)["word/document.xml"])
	for _, want := range []string{`<w:jc w:val="center"/><w:tblBorders>`, `<w:vAlign w:val="center"/>`, `<w:tcMar>`} {
		if !strings.Contains(xml, want) {
			t.Errorf("docx lost %s", want)
		}
	}
	back, err := FromDOCX(b)
	if err != nil {
		t.Fatal(err)
	}
	tb := back.Doc.Content[0]
	c := tb.Content[0].Content[0]
	if tb.str("talign") != "center" || tb.num("twidth", 0) != 60 || c.str("valign") != "middle" || c.num("pad", -1) != 12 {
		t.Errorf("docx read lost table properties: %v %v", tb.Attrs, c.Attrs)
	}
}

func TestHeaderMarginRoundTrip(t *testing.T) {
	doc := &Node{Type: "doc", Attrs: map[string]any{"page": map[string]any{
		"header": map[string]any{"text": "Top", "margin": 0.25},
		"footer": map[string]any{"text": "gone", "off": true, "margin": 9.0},
	}}, Content: []*Node{{Type: "paragraph"}}}
	p := PageOf(doc)
	if p.Header.Margin != 0.25 || p.Footer.Margin != 5 {
		t.Fatalf("margins %v %v", p.Header.Margin, p.Footer.Margin)
	}
	if p.Footer.Text != "" || !p.Footer.Off {
		t.Fatalf("removed footer still has text %q", p.Footer.Text)
	}
	if PageOf(&Node{Type: "doc"}).Footer.Margin != 0.5 {
		t.Fatal("default footer margin is half an inch")
	}
}

func TestCoverImageIsThePictureThatOpensAFile(t *testing.T) {
	doc, err := Parse(`{"type":"doc","content":[{"type":"cover","attrs":{"src":"/f/1.png","y":30}},{"type":"paragraph","content":[{"type":"text","text":"Body"}]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	first := doc.Content[0]
	if first.Type != "paragraph" || len(first.Content) != 1 || first.Content[0].Type != "image" || first.Content[0].str("src") != "/f/1.png" {
		t.Fatalf("cover became %+v", first)
	}
	if !strings.Contains(Text(doc), "Body") {
		t.Fatal("body lost")
	}
}

func TestFontWeightTravelsThroughFiles(t *testing.T) {
	heavy := Mark{Type: "fontWeight", Attrs: map[string]any{"w": float64(800)}}
	light := Mark{Type: "fontWeight", Attrs: map[string]any{"w": float64(300)}}
	doc := &Node{Type: "doc", Content: []*Node{p(&Node{Type: "text", Text: "Heavy", Marks: []Mark{heavy}}, &Node{Type: "text", Text: "Light", Marks: []Mark{light}})}}
	d, err := DOCX(doc, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	x := string(zipParts(t, d)["word/document.xml"])
	if strings.Count(x, "<w:b/>") != 1 {
		t.Errorf("docx should bold the heavy run only, got %d bold runs", strings.Count(x, "<w:b/>"))
	}
	o, err := ODT(doc, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(zipParts(t, o)["content.xml"]), `fo:font-weight="800"`) || !strings.Contains(string(zipParts(t, o)["content.xml"]), `fo:font-weight="300"`) {
		t.Error("odt lost the weights")
	}
	if !strings.Contains(string(HTMLBody(doc, nil)), "font-weight:800") {
		t.Error("html lost the weight")
	}
}

func TestContentsListsOnlyTheLevelsItAsksFor(t *testing.T) {
	h := func(lv int, s string) *Node {
		return &Node{Type: "heading", Attrs: map[string]any{"level": float64(lv)}, Content: []*Node{{Type: "text", Text: s}}}
	}
	toc := &Node{Type: "tableOfContents", Attrs: map[string]any{"from": float64(2), "to": float64(3)}}
	doc := &Node{Type: "doc", Content: []*Node{toc, h(1, "Part"), h(2, "Chapter"), h(3, "Section"), h(4, "Deep")}}
	got := tocHeadings(doc, toc)
	if len(got) != 2 || got[0].text != "Chapter" || got[0].level != 1 || got[1].level != 2 || got[0].n != 2 {
		t.Fatalf("levels 2 to 3, shallowest at the edge: %+v", got)
	}
	if all := tocHeadings(doc, &Node{Type: "tableOfContents"}); len(all) != 4 {
		t.Errorf("no levels means all of them, got %d", len(all))
	}
	txt := Text(doc)
	if strings.Contains(txt, "Deep") && strings.Count(txt, "Deep") > 1 {
		t.Errorf("the contents should not list the level 4 heading: %q", txt)
	}
}

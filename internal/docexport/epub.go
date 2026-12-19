package docexport

import (
	"archive/zip"
	"bytes"
	"fmt"
	"hash/crc32"
	"html"
	"io"
	"regexp"
	"strings"
	"time"
)

var imgTag = regexp.MustCompile(`<img ([^>]*[^/])>`)

func xhtml(s string) string {
	s = strings.ReplaceAll(s, "<br>", "<br/>")
	s = strings.ReplaceAll(s, "<hr>", "<hr/>")
	return imgTag.ReplaceAllString(s, "<img $1/>")
}

// EPUB writes the document as an e-book: one chapter holding the whole text, a contents list built from the headings, the pictures packed in.
func EPUB(doc *Node, title, id string, imgs Images) ([]byte, error) {
	h := &htmlOut{imgs: imgs}
	h.body(doc)
	chapter := `<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><meta charset="utf-8"/><title>` + html.EscapeString(title) + `</title><style>body{font-family:serif;line-height:1.5}table{border-collapse:collapse}td,th{border:1px solid #888;padding:2px 6px}</style></head><body>` + "\n" + xhtml(h.b.String()) + `</body></html>`
	var nav strings.Builder
	nav.WriteString(`<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><meta charset="utf-8"/><title>Contents</title></head><body><nav epub:type="toc"><h1>Contents</h1><ol>`)
	hs := headingsOf(doc)
	if len(hs) == 0 {
		fmt.Fprintf(&nav, `<li><a href="chapter.xhtml">%s</a></li>`, html.EscapeString(title))
	}
	for i, hd := range hs {
		fmt.Fprintf(&nav, `<li><a href="chapter.xhtml#h%d">%s</a></li>`, i+1, html.EscapeString(hd.text))
	}
	nav.WriteString(`</ol></nav></body></html>`)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	const mime = "application/epub+zip"
	mw, err := zw.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(mime)), CompressedSize64: uint64(len(mime)), UncompressedSize64: uint64(len(mime))})
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(mw, mime); err != nil {
		return nil, err
	}
	put := func(name, c string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, c)
		return err
	}
	var items strings.Builder
	for i, m := range h.files {
		fmt.Fprintf(&items, `<item id="img%d" href="images/%s" media-type="%s"/>`, i+1, m.Name, m.Type)
	}
	opf := `<?xml version="1.0" encoding="UTF-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">urn:uuid:` + html.EscapeString(id) + `</dc:identifier><dc:title>` + html.EscapeString(title) + `</dc:title><dc:language>en</dc:language><meta property="dcterms:modified">` + time.Now().UTC().Format("2006-01-02T15:04:05Z") + `</meta></metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/>` + items.String() + `</manifest><spine><itemref idref="chapter"/></spine></package>`
	for _, e := range []struct{ n, c string }{
		{"META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"OEBPS/content.opf", opf}, {"OEBPS/nav.xhtml", nav.String()}, {"OEBPS/chapter.xhtml", chapter},
	} {
		if err := put(e.n, e.c); err != nil {
			return nil, err
		}
	}
	for _, m := range h.files {
		if err := put("OEBPS/images/"+m.Name, string(m.Data)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

package docexport

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strings"
)

// Result is what reading a file gives: the document, and the pictures it refers to as "import:N" for the caller to store.
type Result struct {
	Doc    *Node
	Images []Image
	Title  string
}

const maxPart = 64 << 20

// el is a parsed XML element with the namespace prefixes dropped, which is all reading a docx or an odt needs.
type el struct {
	name string
	attr map[string]string
	kids []*el
	text string
}

func (e *el) a(k string) string {
	if e == nil {
		return ""
	}
	return e.attr[k]
}

func (e *el) find(name string) *el {
	if e == nil {
		return nil
	}
	for _, k := range e.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (e *el) all(name string) []*el {
	var out []*el
	if e == nil {
		return nil
	}
	for _, k := range e.kids {
		if k.name == name {
			out = append(out, k)
		}
	}
	return out
}

// deep finds the first descendant with a name.
func (e *el) deep(name string) *el {
	if e == nil {
		return nil
	}
	for _, k := range e.kids {
		if k.name == name {
			return k
		}
		if d := k.deep(name); d != nil {
			return d
		}
	}
	return nil
}

func parseXML(data []byte) (*el, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var stack []*el
	var root *el
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			e := &el{name: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				e.attr[a.Name.Local] = a.Value
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, e)
			} else {
				root = e
			}
			stack = append(stack, e)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				e := stack[len(stack)-1]
				// character data between elements is kept as a pseudo child so mixed content keeps its order
				e.kids = append(e.kids, &el{name: "#text", text: string(t)})
			}
		}
	}
	if root == nil {
		return nil, fmt.Errorf("docexport: empty xml")
	}
	return root, nil
}

type zipFiles map[string][]byte

func unzip(data []byte) (zipFiles, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("docexport: not a zip file: %w", err)
	}
	out := zipFiles{}
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxPart+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		total += int64(len(b))
		if len(b) > maxPart || total > 4*maxPart {
			return nil, fmt.Errorf("docexport: file is too large to open")
		}
		out[f.Name] = b
	}
	return out, nil
}

// builder collects pictures and makes the nodes both readers share.
type builder struct {
	images []Image
}

func (b *builder) picture(name, ct string, data []byte) *Node {
	if ct == "" {
		switch {
		case bytes.HasPrefix(data, []byte("\x89PNG")):
			ct = "image/png"
		case bytes.HasPrefix(data, []byte("\xff\xd8")):
			ct = "image/jpeg"
		case bytes.HasPrefix(data, []byte("GIF8")):
			ct = "image/gif"
		case bytes.HasPrefix(data, []byte("RIFF")):
			ct = "image/webp"
		}
	}
	switch ct {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return nil
	}
	b.images = append(b.images, Image{Name: name, Type: ct, Data: data})
	return &Node{Type: "image", Attrs: map[string]any{"src": fmt.Sprintf("import:%d", len(b.images)-1), "alt": strings.TrimSuffix(name, "."+extOf(name))}}
}

func extOf(n string) string {
	if i := strings.LastIndexByte(n, '.'); i >= 0 {
		return n[i+1:]
	}
	return ""
}

func textNode(s string, marks []Mark) *Node {
	return &Node{Type: "text", Text: s, Marks: marks}
}

// pageAttrs turns a sheet and margins in inches into the page attribute the editor reads.
func pageAttrs(w, h, mt, mb, ml, mr float64, color string) map[string]any {
	landscape := w > h
	pw, ph := w, h
	if landscape {
		pw, ph = h, w
	}
	size := "custom"
	for name, d := range paper {
		if math.Abs(d[0]-pw) < 0.03 && math.Abs(d[1]-ph) < 0.03 {
			size = name
		}
	}
	m := map[string]any{"view": "pages", "size": size, "w": round2(pw), "h": round2(ph), "orient": "portrait", "mt": round2(mt), "mb": round2(mb), "ml": round2(ml), "mr": round2(mr)}
	if landscape {
		m["orient"] = "landscape"
	}
	if color != "" {
		m["color"] = color
	}
	return m
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// finish makes the document valid for the editor: it needs at least one block, and a table needs a cell in every row.
func finish(doc *Node) *Node {
	if len(doc.Content) == 0 {
		doc.Content = []*Node{{Type: "paragraph"}}
	}
	return doc
}

// groupColumns wraps the blocks from index start in a columns section.
func groupColumns(blocks []*Node, start, cols int, gap float64) []*Node {
	if cols < 2 || start >= len(blocks) {
		return blocks
	}
	sec := &Node{Type: "columns", Attrs: map[string]any{"count": float64(cols), "gap": round2(gap), "line": false}, Content: append([]*Node{}, blocks[start:]...)}
	return append(blocks[:start:start], sec)
}

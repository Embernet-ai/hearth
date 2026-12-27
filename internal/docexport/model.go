// Package docexport writes a rich Documents body (a ProseMirror document stored as JSON) as docx, odt, rtf, epub, html, Markdown, plain
// text and PDF, and reads docx, odt, rtf, epub, pdf, html, Markdown and plain text back into one. It holds no state and touches no database: the
// web layer hands it the body and a way to fetch a picture, and gets bytes back.
package docexport

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Node is one node of a ProseMirror document, in the shape the editor stores it.
type Node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []*Node        `json:"content,omitempty"`
	Text    string         `json:"text,omitempty"`
	Marks   []Mark         `json:"marks,omitempty"`

	src nodeSrc // where in the Word file a top level block was read from; never stored
}

// nodeSrc is the run of body elements of the Word file a block came from, counted among the element children of the body.
type nodeSrc struct {
	lo, hi int
	ok     bool
}

// Mark is a style on a run of text.
type Mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// Parse reads a stored rich body.
func Parse(body string) (*Node, error) {
	var d Node
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		return nil, fmt.Errorf("docexport: not a document: %w", err)
	}
	if d.Type != "doc" {
		return nil, fmt.Errorf("docexport: not a document")
	}
	tabsAsHeadings(&d)
	return &d, nil
}

// tabsAsHeadings writes each document tab marker as a heading carrying the tab's name (a sub-tab one level down), so a file that has no tabs still shows
// where each tab began.
func tabsAsHeadings(n *Node) {
	for _, c := range n.Content {
		if c.Type == "cover" {
			// the cover image is a banner in the editor; a file has it as the picture that opens the document
			src := c.str("src")
			c.Type, c.Attrs, c.Content = "paragraph", nil, nil
			if src != "" {
				c.Content = []*Node{{Type: "image", Attrs: map[string]any{"src": src, "alt": "Cover image"}}}
			}
			continue
		}
		if c.Type == "signField" {
			// a signature field not yet filled reads as its own label, so a plain export still shows where it sits
			c.Type = "text"
			c.Text = "[" + SignLabel(c) + "]"
			c.Attrs = nil
			continue
		}
		if c.Type == "equation" {
			// a formula reads as its LaTeX between dollar signs in a file that cannot typeset it (display math between two)
			tex := strings.TrimSpace(c.str("tex"))
			c.Type = "text"
			c.Text = "$" + tex + "$"
			if c.flag("display") {
				c.Text = "$$" + tex + "$$"
			}
			c.Attrs = nil
			continue
		}
		if c.Type == "sectionBreak" {
			// every writer starts the next section on a new page; the ones that have sections read "section" and the header, footer and restart it keeps
			c.Type = "pageBreak"
			a := map[string]any{"section": true}
			for _, k := range []string{"header", "footer", "restart"} {
				if v, ok := c.Attrs[k]; ok && v != nil {
					a[k] = v
				}
			}
			c.Attrs = a
			continue
		}
		if c.Type == "chip" {
			// a chip keeps the words it shows
			c.Type = "text"
			c.Text = strings.TrimSpace(c.str("label"))
			if c.Text == "" {
				c.Text = c.str("value")
			}
			c.Attrs = nil
			continue
		}
		if c.Type == "docTab" {
			level := float64(1)
			if c.str("parent") != "" {
				level = 2
			}
			title := c.str("title")
			if title == "" {
				title = "Untitled tab"
			}
			c.Type = "heading"
			c.Attrs = map[string]any{"level": level}
			c.Content = []*Node{{Type: "text", Text: title}}
			continue
		}
		tabsAsHeadings(c)
	}
}

// JSON writes the document the way the editor stores it.
func (n *Node) JSON() string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (n *Node) str(k string) string {
	if n == nil || n.Attrs == nil {
		return ""
	}
	if s, ok := n.Attrs[k].(string); ok {
		return s
	}
	return ""
}

func (n *Node) num(k string, def float64) float64 {
	if n == nil || n.Attrs == nil {
		return def
	}
	switch v := n.Attrs[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return def
}

func (n *Node) flag(k string) bool {
	if n == nil || n.Attrs == nil {
		return false
	}
	b, _ := n.Attrs[k].(bool)
	return b
}

func (m Mark) str(k string) string {
	if s, ok := m.Attrs[k].(string); ok {
		return s
	}
	return ""
}

func (n *Node) hasMark(t string) (Mark, bool) {
	for _, m := range n.Marks {
		if m.Type == t {
			return m, true
		}
	}
	return Mark{}, false
}

// Page is the page setup a document carries, with the defaults Docs gives a new one.
type Page struct {
	Pageless       bool
	W, H           float64 // inches, as the sheet lies
	MT, MB, ML, MR float64
	Color          string
	Start          int
	Header, Footer Bar
	Landscape      bool
}

// Bar is a header or a footer.
type Bar struct {
	Text, First, Even  string
	DiffFirst, OddEven bool
	Align              string
	Margin             float64 // inches from the sheet edge to the header or footer, half an inch unless set
	Off                bool    // the header or footer was removed
}

var paper = map[string][2]float64{
	"letter": {8.5, 11}, "legal": {8.5, 14}, "tabloid": {11, 17}, "a3": {11.69, 16.54}, "a4": {8.27, 11.69}, "a5": {5.83, 8.27}, "executive": {7.25, 10.5},
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// PageOf reads the page setup of a document, falling back to Letter, portrait and one inch margins the way the editor does.
func PageOf(doc *Node) Page {
	p := Page{W: 8.5, H: 11, MT: 1, MB: 1, ML: 1, MR: 1, Start: 1, Header: Bar{Align: "left", Margin: 0.5}, Footer: Bar{Align: "center", Margin: 0.5}}
	raw, _ := doc.Attrs["page"].(map[string]any)
	if raw == nil {
		return p
	}
	get := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
	f := func(m map[string]any, k string, def, lo, hi float64) float64 {
		if v, ok := m[k].(float64); ok {
			return clamp(v, lo, hi)
		}
		return def
	}
	p.Pageless = get(raw, "view") == "pageless"
	size := get(raw, "size")
	if sz, ok := paper[size]; ok {
		p.W, p.H = sz[0], sz[1]
	} else {
		p.W, p.H = f(raw, "w", 8.5, 2, 40), f(raw, "h", 11, 2, 60)
	}
	if get(raw, "orient") == "landscape" {
		p.Landscape = true
		p.W, p.H = p.H, p.W
	}
	p.MT, p.MB, p.ML, p.MR = f(raw, "mt", 1, 0, 5), f(raw, "mb", 1, 0, 5), f(raw, "ml", 1, 0, 5), f(raw, "mr", 1, 0, 5)
	if c := get(raw, "color"); len(c) == 7 && c[0] == '#' {
		p.Color = c
	}
	if v, ok := raw["start"].(float64); ok {
		p.Start = int(clamp(v, 0, 9999))
	}
	bar := func(k string, def Bar) Bar {
		m, _ := raw[k].(map[string]any)
		if m == nil {
			return def
		}
		b := Bar{Text: get(m, "text"), First: get(m, "first"), Even: get(m, "even"), Align: get(m, "align")}
		b.DiffFirst, _ = m["diffFirst"].(bool)
		b.OddEven, _ = m["oddEven"].(bool)
		b.Off, _ = m["off"].(bool)
		b.Margin = f(m, "margin", 0.5, 0, 5)
		if b.Off {
			b.Text, b.First, b.Even = "", "", ""
		}
		if b.Align != "left" && b.Align != "center" && b.Align != "right" {
			b.Align = def.Align
		}
		return b
	}
	p.Header, p.Footer = bar("header", p.Header), bar("footer", p.Footer)
	return p
}

// barText is what a header or footer says on page n: the first page and even pages may say something else.
func (b Bar) barText(n int) string {
	switch {
	case b.DiffFirst && n == 1:
		return b.First
	case b.OddEven && n%2 == 0:
		return b.Even
	}
	return b.Text
}

// fill puts the page number and the count into a header or footer line.
func fill(tpl string, n, total, start int) string {
	tpl = strings.NewReplacer("{page}", fmt.Sprint(n+start-1), "{PAGE}", fmt.Sprint(n+start-1), "{pages}", fmt.Sprint(total), "{PAGES}", fmt.Sprint(total)).Replace(tpl)
	return tpl
}

// Images fetches a picture a document refers to by its address. A nil Images means no pictures can be fetched.
type Images interface {
	Fetch(src string) (data []byte, contentType string, ok bool)
}

// Image is a picture read out of an imported file. The document refers to it as "import:N", the Nth of Result.Images.
type Image struct {
	Name, Type string
	Data       []byte
}

// footnotes lists the footnote texts of a document in order.
func footnotes(doc *Node) []string {
	var out []string
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Type == "footnote" {
			out = append(out, n.str("text"))
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// visible reports whether a run of text is part of the document as it reads with every suggestion accepted: what somebody proposed to
// delete is out, and what somebody proposed to add is in.
func visible(n *Node) bool {
	_, del := n.hasMark("suggestDelete")
	return !del
}

// plain is the text of a block, with a footnote as a number.
func plain(n *Node) string {
	var b strings.Builder
	var walk func(x *Node)
	walk = func(x *Node) {
		switch x.Type {
		case "text":
			if visible(x) {
				b.WriteString(x.Text)
			}
		case "hardBreak":
			b.WriteByte('\n')
		case "image":
			b.WriteString("[picture]")
		default:
			for _, c := range x.Content {
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

// SignLabel is how a signature field reads in a file that cannot draw it: "Signature: Ada" or "Date signed: Ada".
func SignLabel(n *Node) string {
	kind := map[string]string{"signature": "Signature", "initials": "Initials", "name": "Name", "text": "Text", "date": "Date signed"}[n.str("kind")]
	if kind == "" {
		kind = "Signature"
	}
	if n.str("kind") == "text" && n.str("hint") != "" {
		kind = n.str("hint")
	}
	if w := n.str("signer"); w != "" {
		return kind + ": signer " + w
	}
	return kind
}

// ParseWith reads a stored rich body and lets the caller change the tree before tabs and fields are turned into plain nodes. The eSignature code uses
// it to put each signer's values where their fields were.
func ParseWith(body string, change func(*Node)) (*Node, error) {
	var d Node
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		return nil, fmt.Errorf("docexport: not a document: %w", err)
	}
	if d.Type != "doc" {
		return nil, fmt.Errorf("docexport: not a document")
	}
	if change != nil {
		change(&d)
	}
	tabsAsHeadings(&d)
	return &d, nil
}

// Section is what one section of a document has of its own, read from the section breaks in order. Header and Footer are nil while the section is linked to
// the one before; Restart is nil while page numbers carry on.
type Section struct {
	Header, Footer *string
	Restart        *int
}

// Sections lists every section after the first, one for each section break, in document order.
func Sections(doc *Node) []Section {
	var out []Section
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Content {
			if c.Type == "pageBreak" && c.flag("section") {
				var sec Section
				if _, ok := c.Attrs["header"]; ok {
					v := c.str("header")
					sec.Header = &v
				}
				if _, ok := c.Attrs["footer"]; ok {
					v := c.str("footer")
					sec.Footer = &v
				}
				if _, ok := c.Attrs["restart"]; ok {
					v := int(c.num("restart", 1))
					sec.Restart = &v
				}
				out = append(out, sec)
				continue
			}
			walk(c)
		}
	}
	walk(doc)
	return out
}

// OwnText is the header or footer text section i (0 is the first) shows in place of the document's: its own, or the nearest earlier section's that has one.
// ok is false when the document's own applies.
func OwnText(secs []Section, i int, footer bool) (string, bool) {
	for k := i; k >= 1; k-- {
		if k-1 >= len(secs) {
			continue
		}
		sc := secs[k-1]
		v := sc.Header
		if footer {
			v = sc.Footer
		}
		if v != nil {
			return *v, true
		}
	}
	return "", false
}

package collab

// The document model scripts work on: a rich document is a list of top level blocks (paragraphs, headings, lists, tables, rules), and a script reads them as plain
// values and edits them with small operations. The operations change a working copy; DiffOp turns the whole run's change into one ProseMirror replace step over the
// blocks that differ, so the page and anyone else with the document open see it arrive as an ordinary edit. Offsets inside a block count UTF-16 units, as a
// script's strings do, and they line up with ProseMirror positions (a break or a chip is one unit), which is how a selection in the page maps to a block and offset.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
)

const maxModelBlocks = 5000

// ErrDocOp is an operation the document model refuses.
var ErrDocOp = errors.New("collab: that change to the document is not possible")

func docOpErr(f string, a ...any) error { return fmt.Errorf("%w: %s", ErrDocOp, fmt.Sprintf(f, a...)) }

func isTextBlock(n *pmNode) bool { return n.Type == "paragraph" || n.Type == "heading" }

// inlineText is the text of an inline run the way offsets count it: text as it is, a break as a newline, any other leaf as one placeholder unit.
func inlineText(n *pmNode) string {
	switch {
	case n.Type == "text":
		return n.Text
	case n.Type == "hardBreak":
		return "\n"
	case len(n.Content) == 0:
		return "\uFFFC"
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(inlineText(c))
	}
	return b.String()
}

func blockText(n *pmNode) string {
	if isTextBlock(n) {
		var b strings.Builder
		for _, c := range n.Content {
			b.WriteString(inlineText(c))
		}
		return b.String()
	}
	var parts []string
	var walk func(x *pmNode)
	walk = func(x *pmNode) {
		if isTextBlock(x) {
			parts = append(parts, blockText(x))
			return
		}
		for _, c := range x.Content {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(parts, "\n")
}

type markJSON struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

func marksOf(n *pmNode) []markJSON {
	var ms []markJSON
	if len(n.Marks) > 0 {
		_ = json.Unmarshal(n.Marks, &ms)
	}
	return ms
}

func setMarks(n *pmNode, ms []markJSON) {
	if len(ms) == 0 {
		n.Marks = nil
		return
	}
	n.Marks, _ = json.Marshal(ms)
}

func headingLevel(n *pmNode) int {
	if n.Type != "heading" {
		return 0
	}
	var a struct {
		Level float64 `json:"level"`
	}
	_ = json.Unmarshal(n.Attrs, &a)
	if a.Level < 1 {
		return 1
	}
	return int(a.Level)
}

func newText(s string, marks json.RawMessage) *pmNode {
	return &pmNode{Type: "text", Text: s, Marks: marks}
}

func newBlock(text string, heading int) *pmNode {
	n := &pmNode{Type: "paragraph", hasKids: true}
	if heading > 0 {
		n.Type = "heading"
		n.Attrs, _ = json.Marshal(map[string]any{"level": heading})
	}
	if text != "" {
		n.Content = []*pmNode{newText(text, nil)}
	}
	return n
}

func listItemNode(text string) *pmNode {
	return &pmNode{Type: "listItem", hasKids: true, Content: []*pmNode{newBlock(text, 0)}}
}

func tableNode(cells [][]string) *pmNode {
	t := &pmNode{Type: "table", hasKids: true}
	for _, row := range cells {
		r := &pmNode{Type: "tableRow", hasKids: true}
		for _, c := range row {
			r.Content = append(r.Content, &pmNode{Type: "tableCell", hasKids: true, Content: []*pmNode{newBlock(c, 0)}})
		}
		t.Content = append(t.Content, r)
	}
	return t
}

func cellRows(t *pmNode) [][]string {
	var rows [][]string
	for _, r := range t.Content {
		if r.Type != "tableRow" {
			continue
		}
		var cells []string
		for _, c := range r.Content {
			cells = append(cells, blockText(c))
		}
		rows = append(rows, cells)
	}
	return rows
}

type docRun struct {
	Text  string   `json:"text"`
	Marks []string `json:"marks,omitempty"`
	Href  string   `json:"href,omitempty"`
}

func runsOf(n *pmNode) []docRun {
	var out []docRun
	for _, c := range n.Content {
		r := docRun{Text: inlineText(c)}
		for _, m := range marksOf(c) {
			r.Marks = append(r.Marks, m.Type)
			if m.Type == "link" {
				r.Href, _ = m.Attrs["href"].(string)
			}
		}
		out = append(out, r)
	}
	return out
}

// DocSelection is what the page reports of the person's selection: ProseMirror positions.
type DocSelection struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// DocModel is the document as a script reads it: its top level blocks, and where the selection or the cursor is, if the page said.
func DocModel(body, selection string) (map[string]any, error) {
	d, err := parseDoc(body)
	if err != nil {
		return nil, err
	}
	if len(d.Content) > maxModelBlocks {
		return nil, docOpErr("a script reads at most %d blocks", maxModelBlocks)
	}
	var sel *DocSelection
	if strings.TrimSpace(selection) != "" {
		var s DocSelection
		if json.Unmarshal([]byte(selection), &s) == nil && s.From >= 0 && s.To >= s.From {
			sel = &s
		}
	}
	blocks := make([]map[string]any, 0, len(d.Content))
	var elements []map[string]any
	var cursor map[string]any
	pos := 0
	for i, b := range d.Content {
		size, serr := b.size()
		m := map[string]any{"type": b.Type, "text": blockText(b)}
		switch b.Type {
		case "paragraph", "heading":
			m["level"] = headingLevel(b)
			m["runs"] = runsOf(b)
		case "bulletList", "orderedList":
			var items []string
			for _, it := range b.Content {
				items = append(items, blockText(it))
			}
			m["items"] = items
		case "table":
			m["rows"] = cellRows(b)
		}
		blocks = append(blocks, m)
		if sel != nil && serr == nil {
			end := pos + size
			if sel.From == sel.To {
				if sel.From > pos && sel.From < end && cursor == nil {
					off := 0
					if isTextBlock(b) {
						off = sel.From - (pos + 1)
					}
					cursor = map[string]any{"block": i, "offset": max(off, 0)}
				}
			} else if sel.From < end && sel.To > pos {
				el := map[string]any{"block": i, "partial": false}
				if isTextBlock(b) {
					text := u16(blockText(b))
					s, e := max(sel.From-(pos+1), 0), min(sel.To-(pos+1), text)
					el["start"], el["end"] = s, e
					el["partial"] = s > 0 || e < text
				}
				elements = append(elements, el)
			}
		}
		pos += size
		if serr != nil && sel != nil {
			sel = nil // a block the model cannot size: positions after it cannot be trusted
		}
	}
	out := map[string]any{"blocks": blocks}
	if len(elements) > 0 {
		out["selection"] = elements
	}
	if cursor != nil {
		out["cursor"] = cursor
	}
	return out, nil
}

// utf16 slicing of a text node
func cut16(s string, from, to int) string {
	u := utf16.Encode([]rune(s))
	from, to = max(0, min(from, len(u))), max(0, min(to, len(u)))
	if to < from {
		to = from
	}
	return string(utf16.Decode(u[from:to]))
}

// splitInline cuts the inline content of a block so that offsets a and b fall on the edge of a node, and returns the index range of the nodes between them.
func splitInline(b *pmNode, a, z int) (int, int) {
	cut := func(at int) int {
		pos := 0
		for i := 0; i < len(b.Content); i++ {
			c := b.Content[i]
			w := u16(inlineText(c))
			if at <= pos {
				return i
			}
			if at < pos+w {
				if c.Type != "text" {
					return i + 1 // a leaf is not cut
				}
				l := &pmNode{Type: "text", Text: cut16(c.Text, 0, at-pos), Marks: c.Marks}
				r := &pmNode{Type: "text", Text: cut16(c.Text, at-pos, w), Marks: c.Marks}
				b.Content = append(b.Content[:i], append([]*pmNode{l, r}, b.Content[i+1:]...)...)
				return i + 1
			}
			pos += w
		}
		return len(b.Content)
	}
	i := cut(a)
	j := cut(z)
	return i, j
}

func mergeInline(b *pmNode) {
	var out []*pmNode
	for _, c := range b.Content {
		if c.Type == "text" && c.Text == "" {
			continue
		}
		if n := len(out); n > 0 && c.Type == "text" && out[n-1].Type == "text" && string(out[n-1].Marks) == string(c.Marks) {
			out[n-1].Text += c.Text
			continue
		}
		out = append(out, c)
	}
	b.Content = out
}

var markNames = map[string]bool{"bold": true, "italic": true, "underline": true, "strike": true, "link": true}

func formatInline(b *pmNode, from, to int, mark string, on bool, href string) error {
	if !isTextBlock(b) {
		return docOpErr("only a paragraph or heading has text to format")
	}
	if !markNames[mark] {
		return docOpErr("%q is not a format", mark)
	}
	total := u16(blockText(b))
	from, to = max(0, from), min(to, total)
	if to <= from {
		return nil
	}
	i, j := splitInline(b, from, to)
	for _, c := range b.Content[i:j] {
		if c.Type != "text" {
			continue
		}
		var ms []markJSON
		for _, m := range marksOf(c) {
			if m.Type != mark {
				ms = append(ms, m)
			}
		}
		if on {
			m := markJSON{Type: mark}
			if mark == "link" {
				if !regexp.MustCompile(`^(https?://|mailto:)`).MatchString(href) {
					return docOpErr("a link is an http, https or mailto address")
				}
				m.Attrs = map[string]any{"href": href}
			}
			ms = append(ms, m)
		}
		setMarks(c, ms)
	}
	mergeInline(b)
	return nil
}

func insertInline(b *pmNode, offset int, s string) error {
	if !isTextBlock(b) {
		return docOpErr("only a paragraph or heading holds text")
	}
	total := u16(blockText(b))
	offset = max(0, min(offset, total))
	i, _ := splitInline(b, offset, offset)
	var marks json.RawMessage
	if i > 0 && b.Content[i-1].Type == "text" {
		marks = b.Content[i-1].Marks
	} else if i < len(b.Content) && b.Content[i].Type == "text" {
		marks = b.Content[i].Marks
	}
	b.Content = append(b.Content[:i], append([]*pmNode{newText(s, marks)}, b.Content[i:]...)...)
	mergeInline(b)
	b.hasKids = true
	return nil
}

func deleteInline(b *pmNode, from, to int) error {
	if !isTextBlock(b) {
		return docOpErr("only a paragraph or heading holds text")
	}
	total := u16(blockText(b))
	from, to = max(0, from), min(to, total)
	if to <= from {
		return nil
	}
	i, j := splitInline(b, from, to)
	b.Content = append(b.Content[:i], b.Content[j:]...)
	mergeInline(b)
	return nil
}

type docEditor struct {
	d   *pmNode
	res []any
}

func (e *docEditor) block(at int) (*pmNode, error) {
	if at < 0 || at >= len(e.d.Content) {
		return nil, docOpErr("there is no block %d", at)
	}
	return e.d.Content[at], nil
}

func (e *docEditor) insertAt(at int, n *pmNode) int {
	if at < 0 || at > len(e.d.Content) {
		at = len(e.d.Content)
	}
	e.d.Content = append(e.d.Content[:at], append([]*pmNode{n}, e.d.Content[at:]...)...)
	return at
}

type docOpIn struct {
	Op          string     `json:"op"`
	At          int        `json:"at"`
	Text        string     `json:"text"`
	Heading     int        `json:"heading"`
	Ordered     bool       `json:"ordered"`
	Level       int        `json:"level"`
	From        int        `json:"from"`
	To          int        `json:"to"`
	Offset      int        `json:"offset"`
	Mark        string     `json:"mark"`
	On          bool       `json:"on"`
	Href        string     `json:"href"`
	Cells       [][]string `json:"cells"`
	Row         int        `json:"row"`
	Col         int        `json:"col"`
	Find        string     `json:"find"`
	With        string     `json:"with"`
	All         bool       `json:"all"`
	Pattern     string     `json:"pattern"`
	Replacement string     `json:"replacement"`
}

func (e *docEditor) apply(in docOpIn) (any, error) {
	if in.Heading < 0 || in.Heading > 6 || in.Level < 0 || in.Level > 6 {
		return nil, docOpErr("a heading level is 1 to 6")
	}
	if len(in.Text) > 1<<20 {
		return nil, docOpErr("that is too much text for one change")
	}
	switch in.Op {
	case "appendParagraph":
		return e.insertAt(-1, newBlock(in.Text, in.Heading)), nil
	case "insertParagraph":
		return e.insertAt(in.At, newBlock(in.Text, in.Heading)), nil
	case "appendParagraphs": // the document API's own append: blank lines separate paragraphs
		for _, p := range paragraphs(in.Text) {
			e.d.Content = append(e.d.Content, p)
		}
		return len(e.d.Content), nil
	case "appendListItem":
		kind := "bulletList"
		if in.Ordered {
			kind = "orderedList"
		}
		if n := len(e.d.Content); n > 0 && e.d.Content[n-1].Type == kind {
			e.d.Content[n-1].Content = append(e.d.Content[n-1].Content, listItemNode(in.Text))
			return n - 1, nil
		}
		return e.insertAt(-1, &pmNode{Type: kind, hasKids: true, Content: []*pmNode{listItemNode(in.Text)}}), nil
	case "appendRule":
		return e.insertAt(-1, &pmNode{Type: "horizontalRule"}), nil
	case "setText":
		b, err := e.block(in.At)
		if err != nil {
			return nil, err
		}
		if !isTextBlock(b) {
			return nil, docOpErr("only a paragraph or heading holds text")
		}
		b.Content = nil
		if in.Text != "" {
			b.Content = []*pmNode{newText(in.Text, nil)}
		}
		b.hasKids = true
		return nil, nil
	case "setHeading":
		b, err := e.block(in.At)
		if err != nil {
			return nil, err
		}
		if !isTextBlock(b) {
			return nil, docOpErr("only a paragraph can be a heading")
		}
		attrs := map[string]any{}
		if len(b.Attrs) > 0 {
			_ = json.Unmarshal(b.Attrs, &attrs)
		}
		if in.Level > 0 {
			b.Type = "heading"
			attrs["level"] = in.Level
		} else {
			b.Type = "paragraph"
			delete(attrs, "level")
		}
		b.Attrs = nil
		if len(attrs) > 0 {
			b.Attrs, _ = json.Marshal(attrs)
		}
		return nil, nil
	case "format":
		b, err := e.block(in.At)
		if err != nil {
			return nil, err
		}
		return nil, formatInline(b, in.From, in.To, in.Mark, in.On, in.Href)
	case "insertText":
		b, err := e.block(in.At)
		if err != nil {
			return nil, err
		}
		return nil, insertInline(b, in.Offset, in.Text)
	case "deleteText":
		b, err := e.block(in.At)
		if err != nil {
			return nil, err
		}
		return nil, deleteInline(b, in.From, in.To)
	case "removeBlock":
		if _, err := e.block(in.At); err != nil {
			return nil, err
		}
		e.d.Content = append(e.d.Content[:in.At], e.d.Content[in.At+1:]...)
		if len(e.d.Content) == 0 {
			e.d.Content = []*pmNode{newBlock("", 0)} // a document keeps one block
		}
		return nil, nil
	case "clear":
		e.d.Content = []*pmNode{newBlock("", 0)}
		return nil, nil
	case "appendTable", "insertTable":
		if len(in.Cells) == 0 || len(in.Cells) > 200 {
			return nil, docOpErr("a table has 1 to 200 rows")
		}
		w := 0
		for _, r := range in.Cells {
			w = max(w, len(r))
		}
		if w == 0 || w > 40 {
			return nil, docOpErr("a table has 1 to 40 columns")
		}
		rows := make([][]string, len(in.Cells))
		for i, r := range in.Cells {
			rows[i] = append(append([]string{}, r...), make([]string, w-len(r))...)
		}
		at := -1
		if in.Op == "insertTable" {
			at = in.At
		}
		return e.insertAt(at, tableNode(rows)), nil
	case "setCell", "appendRow", "removeRow":
		b, err := e.block(in.At)
		if err != nil {
			return nil, err
		}
		if b.Type != "table" {
			return nil, docOpErr("block %d is not a table", in.At)
		}
		switch in.Op {
		case "appendRow":
			w := 0
			if len(b.Content) > 0 {
				w = len(b.Content[0].Content)
			}
			row := append(append([]string{}, in.Cells[0]...), make([]string, max(0, w-len(in.Cells[0])))...)
			b.Content = append(b.Content, tableNode([][]string{row}).Content[0])
		case "removeRow":
			if in.Row < 0 || in.Row >= len(b.Content) || len(b.Content) < 2 {
				return nil, docOpErr("a table keeps at least one row, and row %d must exist", in.Row)
			}
			b.Content = append(b.Content[:in.Row], b.Content[in.Row+1:]...)
		default:
			if in.Row < 0 || in.Row >= len(b.Content) || in.Col < 0 || in.Col >= len(b.Content[in.Row].Content) {
				return nil, docOpErr("there is no cell at row %d, column %d", in.Row, in.Col)
			}
			c := b.Content[in.Row].Content[in.Col]
			c.Content = []*pmNode{newBlock(in.Text, 0)}
		}
		return nil, nil
	case "replace", "replaceText":
		var re *regexp.Regexp
		if in.Op == "replace" {
			if in.Find == "" {
				return nil, docOpErr("replace needs text to find")
			}
			re = regexp.MustCompile(regexp.QuoteMeta(in.Find))
			in.Replacement = strings.ReplaceAll(in.With, "$", "$$")
		} else {
			var err error
			if len(in.Pattern) > 500 {
				return nil, docOpErr("a pattern is at most 500 characters")
			}
			if re, err = regexp.Compile(in.Pattern); err != nil {
				return nil, docOpErr("that pattern is not valid")
			}
			in.All = true
		}
		return e.replaceAll(re, in.Replacement, in.All)
	}
	return nil, docOpErr("%q is not a change a script can make", in.Op)
}

// replaceAll replaces matches inside text runs (a match never spans two runs, so the marks stay where they are), and says how many places changed.
func (e *docEditor) replaceAll(re *regexp.Regexp, repl string, all bool) (any, error) {
	n := 0
	var walk func(x *pmNode)
	walk = func(x *pmNode) {
		kept := x.Content[:0]
		for _, c := range x.Content {
			if c.Type == "text" && (all || n == 0) {
				locs := re.FindAllStringSubmatchIndex(c.Text, -1)
				if !all && len(locs) > 1 {
					locs = locs[:1]
				}
				if len(locs) > 0 {
					var b strings.Builder
					last := 0
					for _, m := range locs {
						b.WriteString(c.Text[last:m[0]])
						b.Write(re.ExpandString(nil, repl, c.Text, m))
						last = m[1]
					}
					b.WriteString(c.Text[last:])
					c.Text = b.String()
					n += len(locs)
				}
			}
			if c.Type == "text" && c.Text == "" {
				continue
			}
			walk(c)
			kept = append(kept, c)
		}
		x.Content = kept
	}
	walk(e.d)
	return n, nil
}

// ApplyDocOps applies a script's changes, in order, to a copy of the document body and returns the new body and each operation's answer. Nothing is kept
// if one operation is refused.
func ApplyDocOps(body string, ops []json.RawMessage) (string, []any, error) {
	d, err := parseDoc(body)
	if err != nil {
		return "", nil, err
	}
	e := &docEditor{d: d}
	for _, raw := range ops {
		var in docOpIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return "", nil, docOpErr("a change is not readable")
		}
		r, err := e.apply(in)
		if err != nil {
			return "", nil, err
		}
		e.res = append(e.res, r)
		if len(e.d.Content) > maxModelBlocks*2 {
			return "", nil, docOpErr("the document is too long for a script to change")
		}
	}
	b, err := json.Marshal(d)
	return string(b), e.res, err
}

// DiffOp is one ProseMirror edit that takes the document from oldBody to newBody: a single replace over the top level blocks that differ. It returns nil when the
// two are the same.
func DiffOp(oldBody, newBody string) (json.RawMessage, error) {
	o, err := parseDoc(oldBody)
	if err != nil {
		return nil, err
	}
	n, err := parseDoc(newBody)
	if err != nil {
		return nil, err
	}
	key := func(b *pmNode) string { x, _ := json.Marshal(b); return string(x) }
	p := 0
	for p < len(o.Content) && p < len(n.Content) && key(o.Content[p]) == key(n.Content[p]) {
		p++
	}
	s := 0
	for s < len(o.Content)-p && s < len(n.Content)-p && key(o.Content[len(o.Content)-1-s]) == key(n.Content[len(n.Content)-1-s]) {
		s++
	}
	if p == len(o.Content) && p == len(n.Content) {
		return nil, nil
	}
	from := 0
	for _, b := range o.Content[:p] {
		w, err := b.size()
		if err != nil {
			return nil, err
		}
		from += w
	}
	to := from
	for _, b := range o.Content[p : len(o.Content)-s] {
		w, err := b.size()
		if err != nil {
			return nil, err
		}
		to += w
	}
	step := replaceStep{StepType: "replace", From: from, To: to}
	if mid := n.Content[p : len(n.Content)-s]; len(mid) > 0 {
		step.Slice = map[string]any{"content": mid}
	}
	return richEdit([]any{step}, n)
}

//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// The server's half of IMPORTDATA, IMPORTHTML, IMPORTXML, IMPORTFEED, IMPORTRANGE and AI: what each request fetches and
// how the answer is cut into rows. Everything that leaves the server goes through Resolver.Fetch (internal/safefetch in
// production), so a sheet can never make the server reach anything inside our network.

// Resolver answers requests.
type Resolver struct {
	// Fetch gets a web address.
	Fetch func(ctx context.Context, url string) ([]byte, error)
	// Range reads a block of another Hearth sheet as the person asking may see it; ref is the address or ID the formula
	// named and rng is "Tab!A1:C9" or "A1:C9".
	Range func(ctx context.Context, ref, rng string) ([][]any, error)
	// Ask puts a prompt to Hearth's own assistant.
	Ask func(ctx context.Context, prompt string) (string, error)
	// Customs are the functions the sheet's script defines, and Custom runs one: name in capitals, each argument a JSON value (a number, boolean, text,
	// or a list of rows for a range); it answers rows of values. A script that fails answers ErrBad, which the cell shows as #VALUE!.
	Customs []string
	Custom  func(ctx context.Context, name string, args []string) ([][]any, error)
}

// ErrNoSource is a request the server has nothing to answer with (the assistant is off, say).
var ErrNoSource = errors.New("not available")

// Answer works out one request.
func (r *Resolver) Answer(ctx context.Context, q Request) Answer {
	a := Answer{Key: q.Key}
	rows, err := r.rows(ctx, q)
	switch {
	case err == nil && len(rows) > 0:
		a.Rows = rows
	case err != nil && strings.HasPrefix(q.Fn, CustomPrefix):
		a.Err = ErrParse // a script that failed, as Google shows #ERROR!
	case errors.Is(err, ErrBad):
		a.Err = ErrValue
	case err != nil && q.Fn == "IMPORTRANGE":
		a.Err = ErrRef
	default:
		a.Err = ErrNA
	}
	return a
}

func (r *Resolver) rows(ctx context.Context, q Request) ([][]any, error) {
	arg := func(i int) string {
		if i < len(q.Args) {
			return strings.TrimSpace(q.Args[i])
		}
		return ""
	}
	if strings.HasPrefix(q.Fn, CustomPrefix) {
		if r.Custom == nil {
			return nil, ErrNoSource
		}
		return r.Custom(ctx, strings.TrimPrefix(q.Fn, CustomPrefix), q.Args)
	}
	switch q.Fn {
	case "IMPORTRANGE":
		if r.Range == nil {
			return nil, ErrNoSource
		}
		return r.Range(ctx, arg(0), arg(1))
	case "AI":
		if r.Ask == nil {
			return [][]any{{"Hearth's assistant is not turned on for this workspace."}}, nil
		}
		p := q.Args[0]
		if len(q.Args) > 1 && strings.TrimSpace(q.Args[1]) != "" {
			p += "\n\nData:\n" + q.Args[1]
		}
		if len(p) > 8000 {
			return nil, ErrBad
		}
		t, err := r.Ask(ctx, p)
		if err != nil {
			return [][]any{{"The assistant could not answer that right now."}}, nil
		}
		return [][]any{{strings.TrimSpace(t)}}, nil
	}
	if r.Fetch == nil {
		return nil, ErrNoSource
	}
	body, err := r.Fetch(ctx, arg(0))
	if err != nil {
		return nil, err
	}
	switch q.Fn {
	case "IMPORTDATA":
		return importData(body, arg(0), arg(1))
	case "IMPORTHTML":
		idx, err := strconv.Atoi(arg(2))
		if err != nil || idx < 1 {
			return nil, ErrBad
		}
		return importHTML(body, strings.ToLower(arg(1)), idx)
	case "IMPORTXML":
		return importXML(body, arg(1))
	case "IMPORTFEED":
		n := 20
		if v, err := strconv.Atoi(arg(3)); err == nil && v > 0 {
			n = min(v, 200)
		}
		return importFeed(body, strings.ToLower(arg(1)), strings.EqualFold(arg(2), "true"), n)
	}
	return nil, ErrBad
}

// cellOf makes a value of fetched text: a number when it reads as one, else the text.
func cellOf(s string) any {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	if f, err := strconv.ParseFloat(strings.ReplaceAll(t, ",", ""), 64); err == nil && !strings.ContainsAny(t, "xXnNiI") {
		return f
	}
	return s
}

func importData(body []byte, url, delim string) ([][]any, error) {
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	d := ','
	switch {
	case delim != "":
		d = []rune(delim)[0]
	case strings.HasSuffix(strings.ToLower(strings.SplitN(url, "?", 2)[0]), ".tsv"):
		d = '\t'
	}
	cr := csv.NewReader(bytes.NewReader(body))
	cr.Comma, cr.FieldsPerRecord, cr.LazyQuotes = d, -1, true
	var out [][]any
	for len(out) < 5000 {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		row := make([]any, len(rec))
		for i, s := range rec {
			row[i] = cellOf(s)
		}
		out = append(out, row)
	}
	return out, nil
}

// ---- HTML: tables and lists ----

func htmlText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func findAll(n *html.Node, tag string, out *[]*html.Node) {
	if n.Type == html.ElementNode && n.Data == tag {
		*out = append(*out, n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		findAll(c, tag, out)
	}
}

// ownRows are the rows of a table, not the rows of a table nested inside it.
func ownRows(t *html.Node) []*html.Node {
	var rows []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.Data {
			case "tr":
				rows = append(rows, c)
			case "table":
			default:
				walk(c)
			}
		}
	}
	walk(t)
	return rows
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func importHTML(body []byte, kind string, idx int) ([][]any, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	switch kind {
	case "table":
		var ts []*html.Node
		findAll(doc, "table", &ts)
		if idx > len(ts) {
			return nil, ErrBad
		}
		var out [][]any
		pending := map[int]int{} // column to rows still covered by a cell above it that spans down
		held := map[int]any{}
		for _, tr := range ownRows(ts[idx-1]) {
			var row []any
			col := 0
			put := func(v any) { row = append(row, v); col++ }
			fill := func() {
				for pending[col] > 0 {
					pending[col]--
					put(held[col])
				}
			}
			for c := tr.FirstChild; c != nil; c = c.NextSibling {
				if c.Type != html.ElementNode || (c.Data != "td" && c.Data != "th") {
					continue
				}
				fill()
				v := cellOf(htmlText(c))
				cs, _ := strconv.Atoi(attr(c, "colspan"))
				rs, _ := strconv.Atoi(attr(c, "rowspan"))
				for k := 0; k < max(cs, 1) && k < 50; k++ {
					if rs > 1 {
						pending[col], held[col] = min(rs, 200)-1, v
					}
					if k == 0 {
						put(v)
					} else {
						put(nil)
					}
				}
			}
			fill()
			if len(row) > 0 {
				out = append(out, row)
			}
			if len(out) >= 5000 {
				break
			}
		}
		return out, nil
	case "list":
		var ls []*html.Node
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode && (n.Data == "ul" || n.Data == "ol") {
				ls = append(ls, n)
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		if idx > len(ls) {
			return nil, ErrBad
		}
		var out [][]any
		for c := ls[idx-1].FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Data == "li" {
				out = append(out, []any{htmlText(c)})
			}
		}
		return out, nil
	}
	return nil, ErrBad
}

// ---- XML and HTML with a path ----

// xnode is an element of a document read for IMPORTXML, whether it was HTML or XML.
type xnode struct {
	name   string
	attrs  map[string]string
	text   string // text directly inside, in order, joined
	kids   []*xnode
	parent *xnode
}

func (n *xnode) allText() string {
	var b strings.Builder
	var walk func(*xnode)
	walk = func(x *xnode) {
		b.WriteString(x.text)
		b.WriteByte(' ')
		for _, k := range x.kids {
			walk(k)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func fromHTML(n *html.Node, parent *xnode) *xnode {
	x := &xnode{name: n.Data, attrs: map[string]string{}, parent: parent}
	for _, a := range n.Attr {
		x.attrs[a.Key] = a.Val
	}
	var txt []string
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.TextNode:
			txt = append(txt, c.Data)
		case c.Type == html.ElementNode && c.Data != "script" && c.Data != "style":
			x.kids = append(x.kids, fromHTML(c, x))
		}
	}
	x.text = strings.TrimSpace(strings.Join(txt, " "))
	return x
}

func fromXML(body []byte) (*xnode, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	dec.CharsetReader = func(label string, in io.Reader) (io.Reader, error) { return in, nil }
	root := &xnode{name: "#document", attrs: map[string]string{}}
	cur := root
	var txt = map[*xnode]*strings.Builder{}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(root.kids) > 0 {
				break
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			x := &xnode{name: t.Name.Local, attrs: map[string]string{}, parent: cur}
			for _, a := range t.Attr {
				x.attrs[a.Name.Local] = a.Value
			}
			cur.kids = append(cur.kids, x)
			cur = x
		case xml.EndElement:
			if b := txt[cur]; b != nil {
				cur.text = strings.TrimSpace(b.String())
			}
			if cur.parent != nil {
				cur = cur.parent
			}
		case xml.CharData:
			if txt[cur] == nil {
				txt[cur] = &strings.Builder{}
			}
			txt[cur].Write(t)
		}
	}
	return root, nil
}

// A small XPath: steps joined by / or //, a name, * , text(), @name, . and .., and predicates [n], [last()],
// [@a], [@a='v'], [contains(@a,'v')], [contains(.,'v')], [text()='v'] and [name='v'].
type xstep struct {
	deep  bool
	test  string // element name, "*", "text()", "@name", ".", ".."
	preds []string
}

func parseXPath(p string) ([]xstep, error) {
	p = strings.TrimSpace(p)
	if p == "" || p[0] != '/' {
		return nil, ErrBad
	}
	var out []xstep
	i := 0
	for i < len(p) {
		st := xstep{}
		if strings.HasPrefix(p[i:], "//") {
			st.deep, i = true, i+2
		} else if p[i] == '/' {
			i++
		} else {
			return nil, ErrBad
		}
		j := i
		depth := 0
		for j < len(p) && (depth > 0 || p[j] != '/') {
			if p[j] == '[' {
				depth++
			} else if p[j] == ']' {
				depth--
			} else if p[j] == '\'' || p[j] == '"' {
				q := p[j]
				j++
				for j < len(p) && p[j] != q {
					j++
				}
			}
			j++
		}
		seg := p[i:min(j, len(p))]
		i = j
		k := strings.IndexByte(seg, '[')
		if k < 0 {
			st.test = seg
		} else {
			st.test = seg[:k]
			rest := seg[k:]
			for len(rest) > 0 {
				if rest[0] != '[' {
					return nil, ErrBad
				}
				e := strings.IndexByte(rest, ']')
				if e < 0 {
					return nil, ErrBad
				}
				st.preds = append(st.preds, rest[1:e])
				rest = rest[e+1:]
			}
		}
		if st.test == "" {
			return nil, ErrBad
		}
		out = append(out, st)
		if len(out) > 20 {
			return nil, ErrBad
		}
	}
	return out, nil
}

func descendants(n *xnode, out *[]*xnode) {
	for _, k := range n.kids {
		*out = append(*out, k)
		descendants(k, out)
	}
}

func unq(s string) string { return strings.Trim(strings.TrimSpace(s), `'"`) }

func predOK(x *xnode, pred string, pos, total int) bool {
	pred = strings.TrimSpace(pred)
	if n, err := strconv.Atoi(pred); err == nil {
		return pos == n
	}
	if pred == "last()" {
		return pos == total
	}
	if strings.HasPrefix(pred, "contains(") && strings.HasSuffix(pred, ")") {
		a, b, ok := strings.Cut(pred[9:len(pred)-1], ",")
		if !ok {
			return false
		}
		a = strings.TrimSpace(a)
		var hay string
		switch {
		case a == ".":
			hay = x.allText()
		case a == "text()":
			hay = x.text
		case strings.HasPrefix(a, "@"):
			hay = x.attrs[a[1:]]
		default:
			return false
		}
		return strings.Contains(hay, unq(b))
	}
	if l, r, ok := strings.Cut(pred, "="); ok {
		l, r = strings.TrimSpace(l), unq(r)
		switch {
		case strings.HasPrefix(l, "@"):
			return x.attrs[l[1:]] == r
		case l == "text()" || l == ".":
			return x.allText() == r
		default:
			for _, k := range x.kids {
				if k.name == l && k.allText() == r {
					return true
				}
			}
			return false
		}
	}
	if strings.HasPrefix(pred, "@") {
		_, ok := x.attrs[pred[1:]]
		return ok
	}
	return false
}

func evalXPath(root *xnode, steps []xstep) []string {
	cur := []*xnode{root}
	for si, st := range steps {
		last := si == len(steps)-1
		switch {
		case st.test == "text()":
			var out []string
			for _, n := range cur {
				if n.text != "" {
					out = append(out, n.text)
				}
			}
			if !last {
				return nil
			}
			return out
		case strings.HasPrefix(st.test, "@"):
			var out []string
			for _, n := range cur {
				if v, ok := n.attrs[st.test[1:]]; ok {
					out = append(out, v)
				}
			}
			if !last {
				return nil
			}
			return out
		}
		var next []*xnode
		for _, n := range cur {
			var cands []*xnode
			switch {
			case st.test == ".":
				cands = []*xnode{n}
			case st.test == "..":
				if n.parent != nil {
					cands = []*xnode{n.parent}
				}
			case st.deep:
				descendants(n, &cands)
			default:
				cands = n.kids
			}
			var matched []*xnode
			for _, c := range cands {
				if st.test == "*" || st.test == "." || st.test == ".." || c.name == st.test {
					matched = append(matched, c)
				}
			}
			for _, pr := range st.preds {
				var kept []*xnode
				for i, m := range matched {
					if predOK(m, pr, i+1, len(matched)) {
						kept = append(kept, m)
					}
				}
				matched = kept
			}
			next = append(next, matched...)
		}
		cur = next
		if len(cur) == 0 {
			return nil
		}
	}
	out := make([]string, 0, len(cur))
	for _, n := range cur {
		out = append(out, n.allText())
	}
	return out
}

func importXML(body []byte, query string) ([][]any, error) {
	steps, err := parseXPath(query)
	if err != nil {
		return nil, err
	}
	var root *xnode
	if t := bytes.TrimSpace(body); bytes.HasPrefix(t, []byte("<?xml")) || bytes.HasPrefix(t, []byte("<rss")) || bytes.HasPrefix(t, []byte("<feed")) {
		root, err = fromXML(body)
		if err != nil {
			return nil, err
		}
	} else {
		doc, err := html.Parse(bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		root = &xnode{name: "#document", attrs: map[string]string{}}
		root.kids = []*xnode{fromHTML(doc, root)}
		if len(root.kids[0].kids) > 0 { // html.Parse wraps everything in a document node; the paths start at <html>
			root.kids = root.kids[0].kids
			for _, k := range root.kids {
				k.parent = root
			}
		}
	}
	vals := evalXPath(root, steps)
	if len(vals) > 5000 {
		vals = vals[:5000]
	}
	out := make([][]any, len(vals))
	for i, v := range vals {
		out[i] = []any{cellOf(v)}
	}
	return out, nil
}

// ---- RSS and Atom ----

type feedItem struct{ title, author, url, created, summary string }

func importFeed(body []byte, query string, headers bool, n int) ([][]any, error) {
	root, err := fromXML(body)
	if err != nil {
		return nil, err
	}
	kid := func(x *xnode, names ...string) *xnode {
		for _, k := range x.kids {
			for _, nm := range names {
				if k.name == nm {
					return k
				}
			}
		}
		return nil
	}
	txtOf := func(x *xnode, names ...string) string {
		if k := kid(x, names...); k != nil {
			return k.allText()
		}
		return ""
	}
	var ft feedItem
	var items []feedItem
	var chans *xnode
	switch {
	case kid(root, "rss") != nil:
		chans = kid(kid(root, "rss"), "channel")
	case kid(root, "feed") != nil:
		chans = kid(root, "feed")
	case kid(root, "RDF") != nil:
		chans = kid(root, "RDF")
	}
	if chans == nil {
		return nil, ErrBad
	}
	ch := chans
	ft.title = txtOf(ch, "title")
	ft.summary = txtOf(ch, "description", "subtitle")
	ft.author = txtOf(ch, "managingEditor", "author")
	if a := kid(ch, "author"); a != nil {
		ft.author = txtOf(a, "name")
	}
	ft.url = txtOf(ch, "link")
	if l := kid(ch, "link"); l != nil && l.attrs["href"] != "" {
		ft.url = l.attrs["href"]
	}
	itemsOf := func(x *xnode) []*xnode {
		var out []*xnode
		for _, k := range x.kids {
			if k.name == "item" || k.name == "entry" {
				out = append(out, k)
			}
		}
		return out
	}
	its := itemsOf(ch)
	if len(its) == 0 {
		its = itemsOf(root.kids[0])
	}
	for _, it := range its {
		fi := feedItem{title: txtOf(it, "title"), summary: txtOf(it, "description", "summary", "content", "encoded"), created: txtOf(it, "pubDate", "updated", "published", "date")}
		fi.author = txtOf(it, "author", "creator")
		if a := kid(it, "author"); a != nil && txtOf(a, "name") != "" {
			fi.author = txtOf(a, "name")
		}
		fi.url = txtOf(it, "link")
		if l := kid(it, "link"); l != nil && l.attrs["href"] != "" {
			fi.url = l.attrs["href"]
		}
		items = append(items, fi)
		if len(items) >= n {
			break
		}
	}
	if query == "" {
		query = "items"
	}
	what, field, _ := strings.Cut(query, " ")
	field = strings.TrimSpace(field)
	if what == "feed" {
		switch field {
		case "", "title":
			return [][]any{{ft.title}}, nil
		case "author":
			return [][]any{{ft.author}}, nil
		case "description":
			return [][]any{{ft.summary}}, nil
		case "url":
			return [][]any{{ft.url}}, nil
		}
		return nil, ErrBad
	}
	if what != "items" {
		return nil, ErrBad
	}
	cols := map[string]func(feedItem) string{"title": func(i feedItem) string { return i.title }, "author": func(i feedItem) string { return i.author },
		"url": func(i feedItem) string { return i.url }, "created": func(i feedItem) string { return i.created }, "summary": func(i feedItem) string { return i.summary }}
	names := []string{"title", "author", "url", "created", "summary"}
	if field != "" {
		if _, ok := cols[field]; !ok && field != "change" {
			return nil, ErrBad
		}
		if field == "change" {
			names = []string{"created"}
		} else {
			names = []string{field}
		}
	}
	var out [][]any
	if headers {
		var h []any
		for _, nm := range names {
			h = append(h, "Item "+nm)
		}
		out = append(out, h)
	}
	for _, it := range items {
		row := make([]any, len(names))
		for i, nm := range names {
			row[i] = cols[nm](it)
		}
		out = append(out, row)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no items", ErrBad)
	}
	return out, nil
}

// ResolveFeeds answers what the formulas of g ask for, up to a few rounds (an answer can be the address of the next
// request), and leaves the answers on g, so an export shows the cells as the page does.
func ResolveFeeds(ctx context.Context, g *Grid, r *Resolver) *Feeds {
	f := NewFeeds()
	f.SetCustoms(r.Customs)
	g.WithFeeds(f)
	for round := 0; round < 3; round++ {
		f.want = map[string]Request{}
		for _, t := range g.All() {
			e := NewTabEval(g, t.ID)
			for a := range t.Cells {
				e.Cell(a)
			}
		}
		w := f.Wanted()
		if len(w) == 0 {
			break
		}
		if len(w) > 40 {
			w = w[:40]
		}
		for _, q := range w {
			f.Set(r.Answer(ctx, q))
		}
	}
	return f
}

// ReadRange is the values of a block of g: rng is "Tab!A1:C9" or "A1:C9" (the first tab), as the sheet works them out.
func ReadRange(g *Grid, rng string) ([][]any, error) {
	tab := g
	if i := strings.LastIndex(rng, "!"); i >= 0 {
		name := strings.Trim(strings.TrimSpace(rng[:i]), "'")
		tab = g.ByName(name)
		rng = rng[i+1:]
	}
	if tab == nil {
		return nil, ErrBad
	}
	rects := parseRanges(strings.ToUpper(strings.TrimSpace(rng)))
	if len(rects) != 1 || (rects[0].r2-rects[0].r1+1)*(rects[0].c2-rects[0].c1+1) > 20000 {
		return nil, ErrBad
	}
	r := rects[0]
	e := NewTabEval(g, tab.ID)
	var out [][]any
	for row := r.r1; row <= r.r2; row++ {
		line := make([]any, 0, r.c2-r.c1+1)
		for c := r.c1; c <= r.c2; c++ {
			v := e.Cell(Addr(row, c))
			switch v.K {
			case 'n':
				line = append(line, v.N)
			case 'b':
				line = append(line, v.N != 0)
			case 's', 'e':
				line = append(line, v.Text())
			default:
				line = append(line, nil)
			}
		}
		out = append(out, line)
	}
	return out, nil
}

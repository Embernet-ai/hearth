package sheets

import (
	"encoding/json"
	"sort"
	"strings"
)

// IMPORTRANGE, IMPORTDATA, IMPORTHTML, IMPORTXML, IMPORTFEED and AI need something from outside the sheet: another
// sheet, a web page, Hearth's assistant. The formula engine never reaches out. A call works out a key from its
// arguments and looks for an answer the page or the server has already fetched; with none, it says "Loading..." and puts
// the request on a list. Whoever drives the engine (the page, or an export on the server) reads that list, fetches each
// request (imports.go does, on the server, through internal/safefetch), hands the answers back and asks again. One
// engine, so the page and an exported file show the same cells.

// Request is one thing a formula asked for.
type Request struct {
	Key  string   `json:"k"`
	Fn   string   `json:"fn"`
	Args []string `json:"args"`
}

// FeedKey names a request: the function and its arguments, as the formula worked them out.
func FeedKey(fn string, args []string) string { return fn + "\x1f" + strings.Join(args, "\x1f") }

// Answer is what came back for a request: rows of values, or the error code the cell shows.
type Answer struct {
	Key  string  `json:"k"`
	Rows [][]any `json:"rows,omitempty"` // each cell a number, text, boolean or null
	Err  string  `json:"err,omitempty"`
}

// Feeds holds the answers and the requests still open.
type Feeds struct {
	data map[string]Answer
	want map[string]Request
	// customs are the names of the functions the sheet's script defines, in capitals (customfuncs.go).
	customs map[string]bool
}

// NewFeeds starts an empty set.
func NewFeeds() *Feeds { return &Feeds{data: map[string]Answer{}, want: map[string]Request{}} }

// Set stores an answer and closes its request.
func (f *Feeds) Set(a Answer) {
	if len(a.Rows) > 5000 {
		a.Rows = a.Rows[:5000]
	}
	f.data[a.Key] = a
	delete(f.want, a.Key)
}

// Wanted lists the open requests, in a steady order.
func (f *Feeds) Wanted() []Request {
	out := make([]Request, 0, len(f.want))
	for _, r := range f.want {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Has says whether a request has an answer.
func (f *Feeds) Has(key string) bool { _, ok := f.data[key]; return ok }

func anyVal(x any) Val {
	switch v := x.(type) {
	case float64:
		return num(v)
	case bool:
		return boolean(v)
	case string:
		return txt(v)
	}
	return Val{}
}

// feedValue is what a formula shows for a request: the answer, "Loading..." while it is out, or an error.
func (e *Eval) feedValue(fn string, args []string) Val {
	key := FeedKey(fn, args)
	var f *Feeds
	if e.tabs != nil {
		f = e.tabs.root.feeds
	}
	if f == nil {
		return errv(ErrNA)
	}
	a, ok := f.data[key]
	if !ok {
		f.want[key] = Request{Key: key, Fn: fn, Args: args}
		return txt("Loading...")
	}
	if a.Err != "" {
		return errv(a.Err)
	}
	r := len(a.Rows)
	c := 0
	for _, row := range a.Rows {
		c = max(c, len(row))
	}
	if r == 0 || c == 0 {
		return errv(ErrNA)
	}
	if r == 1 && c == 1 {
		return anyVal(a.Rows[0][0])
	}
	vs := make([]Val, r*c)
	for i, row := range a.Rows {
		for j, x := range row {
			vs[i*c+j] = anyVal(x)
		}
	}
	return arrOf(r, c, vs)
}

func init() {
	// feedArgs reads a call's arguments as text; the range or number of IMPORTHTML and the like are text to the server.
	feedArgs := func(e *Eval, n *node, lo, hi int) ([]string, string) {
		if len(n.args) < lo || len(n.args) > hi {
			return nil, ErrValue
		}
		out := make([]string, 0, len(n.args))
		for i := range n.args {
			v := e.eval(n.args[i])
			if v.K == 'e' {
				return nil, v.S
			}
			if v.K == 'a' && v.A != nil { // a range as an argument (AI's data): its cells, rows by tabs and line breaks
				var b strings.Builder
				for r := 0; r < v.A.R; r++ {
					for c := 0; c < v.A.C; c++ {
						if c > 0 {
							b.WriteByte('\t')
						}
						b.WriteString(v.A.at(r, c).Text())
					}
					b.WriteByte('\n')
				}
				out = append(out, strings.TrimRight(b.String(), "\n"))
				continue
			}
			out = append(out, v.Text())
		}
		return out, ""
	}
	for name, lim := range map[string][2]int{"IMPORTRANGE": {2, 2}, "IMPORTDATA": {1, 3}, "IMPORTHTML": {3, 4}, "IMPORTXML": {2, 3}, "IMPORTFEED": {1, 4}, "AI": {1, 2}} {
		name, lim := name, lim
		registry[name] = func(e *Eval, n *node) Val {
			args, er := feedArgs(e, n, lim[0], lim[1])
			if er != "" {
				return errv(er)
			}
			return e.feedValue(name, args)
		}
	}
}

// Wanted is the session's open requests as JSON, for the page to fetch.
func (s *Session) Wanted() string {
	if s.feeds == nil {
		return "[]"
	}
	b, _ := json.Marshal(s.feeds.Wanted())
	return string(b)
}

// Feed stores answers (a JSON list) and forgets every worked out cell, so the formulas that asked see them.
func (s *Session) Feed(answers string) {
	var as []Answer
	if json.Unmarshal([]byte(answers), &as) != nil {
		return
	}
	for _, a := range as {
		s.feeds.Set(a)
	}
	s.restart()
}

// UsesFeeds says whether any formula of the sheet may ask for something from outside it, so an export fetches only then.
func UsesFeeds(g *Grid) bool {
	for _, t := range g.All() {
		for _, c := range t.Cells {
			if len(c.V) > 3 && c.V[0] == '=' {
				u := strings.ToUpper(c.V)
				if strings.Contains(u, "IMPORT") || strings.Contains(u, "AI(") {
					return true
				}
			}
		}
	}
	return false
}

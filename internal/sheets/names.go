package sheets

import "strings"

// Named ranges. A name stands for a range (written with its tab, like Data!B2:B99) anywhere a formula takes one, so
// =SUM(Sales) reads the same on every tab. Names belong to the whole sheet and move with the rows and columns they name.

// Named is one named range.
type Named struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Range string `json:"range"`
}

// MaxNames bounds the named ranges of one sheet.
const MaxNames = 500

// ValidName says whether a name may be used: letters, digits, underscores and dots, starting with a letter or an
// underscore, not a cell address, and not TRUE or FALSE.
func ValidName(s string) bool {
	if s == "" || len(s) > 250 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c == '_' || c == '.' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !ok || (i == 0 && c >= '0' && c <= '9') || (i == 0 && c == '.') {
			return false
		}
	}
	if n := scanRef(strings.ToUpper(s)); n == len(s) {
		return false
	}
	u := strings.ToUpper(s)
	return u != "TRUE" && u != "FALSE"
}

func (g *Grid) setNamed(op Op) error {
	id := op.ID
	if op.Named != nil {
		id = op.Named.ID
		if op.ID != "" {
			id = op.ID
		}
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if op.Named != nil {
		if !ValidName(op.Named.Name) || len(parseRanges(strings.TrimSpace(afterBang(op.Named.Range)))) != 1 {
			return ErrBad
		}
		for _, x := range g.Names {
			if x.ID != id && strings.EqualFold(x.Name, op.Named.Name) {
				return ErrBad
			}
		}
	}
	var out []Named
	replaced := false
	for _, x := range g.Names {
		if x.ID != id {
			out = append(out, x)
			continue
		}
		replaced = true
		if op.Named != nil {
			n := *op.Named
			n.ID = id
			out = append(out, n)
		}
	}
	if !replaced && op.Named != nil {
		if len(out) >= MaxNames {
			return ErrBad
		}
		n := *op.Named
		n.ID = id
		out = append(out, n)
	}
	g.Names = out
	return nil
}

func afterBang(s string) string {
	if i := strings.LastIndexByte(s, '!'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// moveNames carries named ranges along when rows or columns of the tab t move, and follows a tab's removal.
func (g *Grid) moveNames(row, del bool, at, n int, tab string) {
	var out []Named
	for _, x := range g.Names {
		x.Range = rewriteRefsFor(x.Range, row, del, at, n, false, tab)
		if !strings.Contains(x.Range, "#REF!") {
			out = append(out, x)
		}
	}
	g.Names = out
}

// resolveNames puts each name in a formula's tree where a range stands, so functions that read ranges see one.
func (e *Eval) resolveNames(n *node) *node {
	if n == nil || e.tabs == nil || len(e.tabs.root.Names) == 0 {
		return n
	}
	if r, ok := e.nm[n]; ok {
		return r
	}
	out := n
	switch {
	case n.k == 'v':
		for i := len(e.env) - 1; i >= 0; i-- {
			if _, ok := e.env[i][strings.ToUpper(n.s)]; ok {
				return n
			}
		}
		for _, x := range e.tabs.root.Names {
			if strings.EqualFold(x.Name, n.s) {
				p := &parser{s: x.Range}
				if t := p.cmp(); !p.err && p.i == len(p.s) && (t.k == 'r' || t.k == 'g') {
					out = t
				}
			}
		}
	case n.a != nil || n.b != nil || len(n.args) > 0:
		a, b := e.resolveNames(n.a), e.resolveNames(n.b)
		args := n.args
		for i, x := range n.args {
			if y := e.resolveNames(x); y != x {
				if &args[0] == &n.args[0] {
					args = append([]*node(nil), n.args...)
				}
				args[i] = y
			}
		}
		if a != n.a || b != n.b || (len(args) > 0 && &args[0] != &n.args[0]) {
			c := *n
			c.a, c.b, c.args = a, b, args
			out = &c
		}
	}
	if e.nm == nil {
		e.nm = map[*node]*node{}
	}
	e.nm[n] = out
	return out
}

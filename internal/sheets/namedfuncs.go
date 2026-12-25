package sheets

import "strings"

// Named functions (Data > Named functions): a formula the sheet's author names, with arguments, that any cell then
// calls like a built in: =MARKUP(A2, 0.2). The first tab holds them for every tab. A call works out the body with
// the arguments bound, the way LAMBDA does.

// NamedFunc is one named function.
type NamedFunc struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Desc string   `json:"desc,omitempty"`
	Args []string `json:"args,omitempty"` // argument names
	Body string   `json:"body"`           // the formula, written without the leading =
}

// MaxFuncs bounds the named functions of one sheet.
const MaxFuncs = 200

func (g *Grid) setFunc(op Op) error {
	id := op.ID
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if f := op.Func; f != nil {
		if !ValidName(f.Name) || len(f.Body) == 0 || len(f.Body) > 5000 || len(f.Desc) > 300 || len(f.Args) > 20 {
			return ErrBad
		}
		for _, b := range FunctionNames() {
			if strings.EqualFold(b, f.Name) {
				return ErrBad // a built in keeps its name
			}
		}
		seen := map[string]bool{}
		for _, a := range f.Args {
			if !ValidName(a) || seen[strings.ToUpper(a)] {
				return ErrBad
			}
			seen[strings.ToUpper(a)] = true
		}
		for _, x := range g.Funcs {
			if x.ID != id && strings.EqualFold(x.Name, f.Name) {
				return ErrBad
			}
		}
	}
	var out []NamedFunc
	replaced := false
	for _, x := range g.Funcs {
		if x.ID != id {
			out = append(out, x)
			continue
		}
		replaced = true
		if op.Func != nil {
			n := *op.Func
			n.ID = id
			out = append(out, n)
		}
	}
	if !replaced && op.Func != nil {
		if len(out) >= MaxFuncs {
			return ErrBad
		}
		n := *op.Func
		n.ID = id
		out = append(out, n)
	}
	g.Funcs = out
	return nil
}

// callNamed works out a call to a named function; ok is false when no such function exists.
func (e *Eval) callNamed(n *node) (Val, bool) {
	if e.tabs == nil {
		return Val{}, false
	}
	var fn *NamedFunc
	for i := range e.tabs.root.Funcs {
		if strings.EqualFold(e.tabs.root.Funcs[i].Name, n.s) {
			fn = &e.tabs.root.Funcs[i]
			break
		}
	}
	if fn == nil {
		return Val{}, false
	}
	if len(n.args) > len(fn.Args) {
		return errv(ErrNA), true
	}
	if e.depth > 60 {
		return errv(ErrValue), true // a function that calls itself without end
	}
	key := "\x00fn:" + fn.Body
	body, ok := e.asts[key]
	if !ok {
		p := &parser{s: fn.Body}
		body = p.cmp()
		p.ws()
		if p.err || p.i < len(p.s) {
			body = &node{k: 'x', s: ErrParse}
		}
		e.asts[key] = body
	}
	body = e.resolveNames(body)
	l := &lambda{body: body}
	vals := make([]Val, len(fn.Args))
	e.arr++
	for i := range fn.Args {
		l.params = append(l.params, strings.ToUpper(fn.Args[i]))
		if i < len(n.args) {
			vals[i] = e.eval(n.args[i])
		} // an argument left off is empty
	}
	e.arr--
	e.depth++
	v := e.call1(Val{K: 'l', L: l}, vals...)
	e.depth--
	return v, true
}

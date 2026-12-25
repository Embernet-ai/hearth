package sheets

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Val is what a cell holds once it is worked out.
type Val struct {
	K byte // 0 empty, 'n' number, 's' text, 'b' boolean, 'e' error, 'a' array, 'l' lambda
	N float64
	S string
	A *Arr
	L *lambda
	// Fmt is a number format the value carries to where it shows, as QUERY's format clause hands one to each cell it fills.
	Fmt string
}

func num(n float64) Val { return Val{K: 'n', N: n} }
func txt(s string) Val  { return Val{K: 's', S: s} }
func boolean(b bool) Val {
	v := Val{K: 'b'}
	if b {
		v.N = 1
	}
	return v
}
func errv(c string) Val { return Val{K: 'e', S: c} }

// Error codes a formula can answer.
const (
	ErrDiv   = "#DIV/0!"
	ErrValue = "#VALUE!"
	ErrRef   = "#REF!"
	ErrName  = "#NAME?"
	ErrNum   = "#NUM!"
	ErrCirc  = "#CIRC!"
	ErrNA    = "#N/A"
	ErrParse = "#ERROR!"
)

// FromTyped reads what somebody typed in a cell that is not a formula.
func FromTyped(s string) Val {
	t := strings.TrimSpace(s)
	switch {
	case s == "":
		return Val{}
	case isNumber(t):
		f, err := strconv.ParseFloat(t, 64)
		if err == nil {
			return num(f)
		}
	case strings.EqualFold(t, "true"):
		return boolean(true)
	case strings.EqualFold(t, "false"):
		return boolean(false)
	}
	return txt(s)
}

// FormatNum writes a number the way a cell with no format shows it.
func FormatNum(f float64) string {
	if f == 0 {
		return "0"
	}
	a := math.Abs(f)
	if a >= 1e15 || a < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		return s
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// Text is the value as text.
func (v Val) Text() string {
	switch v.K {
	case 'n':
		return FormatNum(v.N)
	case 's':
		return Show(v.S)
	case 'e':
		return v.S
	case 'b':
		if v.N != 0 {
			return "TRUE"
		}
		return "FALSE"
	}
	return ""
}

func (v Val) number() (float64, string) {
	switch v.K {
	case 0:
		return 0, ""
	case 'n', 'b':
		return v.N, ""
	case 'e':
		return 0, v.S
	}
	t := strings.TrimSpace(v.S)
	if isNumber(t) {
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return f, ""
		}
	}
	return 0, ErrValue
}

func (v Val) truth() (bool, string) {
	switch v.K {
	case 0:
		return false, ""
	case 'n', 'b':
		return v.N != 0, ""
	case 'e':
		return false, v.S
	}
	if strings.EqualFold(v.S, "true") {
		return true, ""
	}
	if strings.EqualFold(v.S, "false") {
		return false, ""
	}
	return false, ErrValue
}

// ---- parsing ----

type node struct {
	k    byte // n number, s string, b bool, r ref, g range, u unary, p percent, o binary, f call
	n    float64
	s    string
	a, b *node
	args []*node
	r1   string // ref or range ends
	r2   string
	val  *Val   // a worked out value standing in the tree
	sh   string // the tab a reference names, "" for the formula's own
	nr   int    // rows of an array written in braces
	nc   int
}

type parser struct {
	s   string
	i   int
	err bool
}

func (p *parser) ws() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *parser) peek(t string) bool {
	p.ws()
	return strings.HasPrefix(p.s[p.i:], t)
}

func (p *parser) eat(t string) bool {
	if p.peek(t) {
		p.i += len(t)
		return true
	}
	return false
}

func (p *parser) cmp() *node {
	l := p.cat()
	for {
		op := ""
		for _, c := range []string{"<=", ">=", "<>", "=", "<", ">"} {
			if p.peek(c) {
				op = c
				break
			}
		}
		if op == "" {
			return l
		}
		p.i += len(op)
		l = &node{k: 'o', s: op, a: l, b: p.cat()}
	}
}

func (p *parser) cat() *node {
	l := p.add()
	for p.eat("&") {
		l = &node{k: 'o', s: "&", a: l, b: p.add()}
	}
	return l
}

func (p *parser) add() *node {
	l := p.mul()
	for {
		switch {
		case p.eat("+"):
			l = &node{k: 'o', s: "+", a: l, b: p.mul()}
		case p.eat("-"):
			l = &node{k: 'o', s: "-", a: l, b: p.mul()}
		default:
			return l
		}
	}
}

func (p *parser) mul() *node {
	l := p.pow()
	for {
		switch {
		case p.eat("*"):
			l = &node{k: 'o', s: "*", a: l, b: p.pow()}
		case p.eat("/"):
			l = &node{k: 'o', s: "/", a: l, b: p.pow()}
		default:
			return l
		}
	}
}

func (p *parser) pow() *node {
	l := p.unary()
	for p.eat("^") {
		l = &node{k: 'o', s: "^", a: l, b: p.unary()}
	}
	return l
}

func (p *parser) unary() *node {
	if p.eat("-") {
		return &node{k: 'u', s: "-", a: p.unary()}
	}
	if p.eat("+") {
		return p.unary()
	}
	return p.postfix()
}

func (p *parser) postfix() *node {
	n := p.atom()
	for p.eat("%") {
		n = &node{k: 'p', a: n}
	}
	return n
}

// qualRefAt gives how many bytes of s are a tab name and its "!" when a cell or range follows, else 0.
func qualRefAt(s string) int {
	var l int
	switch {
	case len(s) > 0 && s[0] == '\'':
		j := 1
		for j < len(s) {
			if s[j] == '\'' {
				if j+1 < len(s) && s[j+1] == '\'' {
					j += 2
					continue
				}
				break
			}
			j++
		}
		if j+1 >= len(s) || s[j+1] != '!' {
			return 0
		}
		l = j + 2
	default:
		j := 0
		for j < len(s) && isNameChar(s[j]) {
			j++
		}
		if j == 0 || j >= len(s) || s[j] != '!' {
			return 0
		}
		l = j + 1
	}
	if scanRef(s[l:]) == 0 {
		return 0
	}
	return l
}

func (p *parser) atom() *node {
	p.ws()
	if p.i >= len(p.s) {
		p.err = true
		return &node{k: 'n'}
	}
	rest := p.s[p.i:]
	switch {
	case rest[0] == '(':
		p.i++
		n := p.cmp()
		if !p.eat(")") {
			p.err = true
		}
		return n
	case rest[0] == '"':
		var b strings.Builder
		j := 1
		for j < len(rest) {
			if rest[j] == '"' {
				if j+1 < len(rest) && rest[j+1] == '"' {
					b.WriteByte('"')
					j += 2
					continue
				}
				p.i += j + 1
				return &node{k: 's', s: b.String()}
			}
			b.WriteByte(rest[j])
			j++
		}
		p.err = true
		p.i = len(p.s)
		return &node{k: 's'}
	case qualRefAt(rest) > 0:
		l := qualRefAt(rest)
		q := rest[:l-1]
		name := q
		if strings.HasPrefix(q, "'") {
			name = strings.ReplaceAll(q[1:len(q)-1], "''", "'")
		}
		p.i += l
		n := p.atom()
		if n.k != 'r' && n.k != 'g' {
			p.err = true
			return n
		}
		n.sh = name
		return n
	case rest[0] == '{':
		p.i++
		n := &node{k: 'A', nr: 1, nc: 1}
		col, cols := 1, 1
		for {
			n.args = append(n.args, p.cmp())
			if p.eat(",") {
				col++
				continue
			}
			if p.eat(";") {
				cols = max(cols, col)
				col = 1
				n.nr++
				continue
			}
			if !p.eat("}") {
				p.err = true
			}
			break
		}
		cols = max(cols, col)
		n.nc = cols
		if len(n.args) != n.nr*n.nc {
			p.err = true
		}
		return n
	case strings.HasPrefix(rest, "#REF!"):
		p.i += 5
		return &node{k: 'x', s: ErrRef}
	}
	if n := scanNum(rest); n > 0 {
		m := rest[:n]
		p.i += len(m)
		f, _ := strconv.ParseFloat(m, 64)
		return &node{k: 'n', n: f}
	}
	if n := scanRef(rest); n > 0 && (len(rest) == n || !isNameChar(rest[n]) && rest[n] != '(') {
		m := rest[:n]
		p.i += len(m)
		a := strings.ToUpper(strings.ReplaceAll(m, "$", ""))
		if p.peek(":") {
			save := p.i
			p.i++
			if n2 := scanRef(p.s[p.i:]); n2 > 0 {
				m2 := p.s[p.i : p.i+n2]
				p.i += n2
				return &node{k: 'g', r1: a, r2: strings.ToUpper(strings.ReplaceAll(m2, "$", ""))}
			}
			p.i = save
		}
		return &node{k: 'r', r1: a}
	}
	if n := scanName(rest); n > 0 {
		m := rest[:n]
		p.i += n
		up := strings.ToUpper(m)
		if p.eat("(") {
			var args []*node
			if !p.eat(")") {
				for {
					args = append(args, p.cmp())
					if p.eat(",") {
						continue
					}
					if !p.eat(")") {
						p.err = true
					}
					break
				}
			}
			return &node{k: 'f', s: up, args: args}
		}
		switch up {
		case "TRUE":
			return &node{k: 'b', n: 1}
		case "FALSE":
			return &node{k: 'b'}
		}
		return &node{k: 'v', s: m}
	}
	p.err = true
	p.i = len(p.s)
	return &node{k: 'x', s: ErrParse}
}

func isNameChar(b byte) bool {
	return b == '_' || b == '.' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// ---- evaluating ----

// Eval works out the cells of one sheet.
type tabSet struct {
	root *Grid
	ev   map[*Grid]*Eval
}

func (t *tabSet) eval(g *Grid) *Eval {
	if e, ok := t.ev[g]; ok {
		return e
	}
	e := &Eval{g: g, memo: map[string]Val{}, stack: map[string]bool{}, asts: map[string]*node{}, tabs: t}
	t.ev[g] = e
	return e
}

type Eval struct {
	tabs  *tabSet
	g     *Grid
	memo  map[string]Val
	stack map[string]bool
	asts  map[string]*node
	env   []map[string]Val // the names a LAMBDA or LET has bound, innermost last
	spill map[string]Val   // cells an array formula filled beside its own
	arr   int              // above 0 while inside ARRAYFORMULA, where a range is an array
	prep  bool
	depth int             // how deep named functions call each other
	nm    map[*node]*node // formula trees with the sheet's names put in
	// makers, when set, lists the cells whose formulas fill others, so prepare need not look at every cell
	makers map[string]bool
}

// NewEval starts working out g.
func NewEval(g *Grid) *Eval {
	return (&tabSet{root: g, ev: map[*Grid]*Eval{}}).eval(g)
}

// NewTabEval works out one tab of a sheet that has several; formulas on it may name the others.
func NewTabEval(root *Grid, tab string) *Eval {
	t := root.Tab(tab)
	if t == nil {
		t = root
	}
	return (&tabSet{root: root, ev: map[*Grid]*Eval{}}).eval(t)
}

// forNode is the evaluator for the tab a reference points at: this one unless the reference names another.
func (e *Eval) forNode(n *node) *Eval {
	if n.sh == "" || e.tabs == nil {
		return e
	}
	t := e.tabs.root.ByName(n.sh)
	if t == nil {
		return nil
	}
	return e.tabs.eval(t)
}

// Cell is the worked out value at an address.
func (e *Eval) Cell(a string) Val {
	if !e.prep {
		e.prep = true
		e.prepare()
	}
	if v, ok := e.memo[a]; ok {
		if v.K == '~' { // asked for again while being worked out
			return errv(ErrCirc)
		}
		return v
	}
	c := e.g.Cells[a]
	if c == nil || c.V == "" {
		if v, ok := e.spill[a]; ok {
			return v
		}
		return Val{}
	}
	if !strings.HasPrefix(c.V, "=") {
		v := FromTyped(c.V)
		e.memo[a] = v
		return v
	}
	e.memo[a] = Val{K: '~'}
	v := e.formula(c.V[1:])
	if v.K == 'a' {
		v = e.spillOut(a, v.A)
	}
	if v.K == 'l' {
		v = errv(ErrValue)
	}
	if v.K == 0 { // a formula that points at an empty cell shows 0
		v = num(0)
	}
	e.memo[a] = v
	return v
}

func (e *Eval) formula(src string) Val {
	n, ok := e.asts[src]
	if !ok {
		p := &parser{s: src}
		n = p.cmp()
		p.ws()
		if p.err || p.i < len(p.s) {
			n = &node{k: 'x', s: ErrParse}
		}
		e.asts[src] = n
	}
	n = e.resolveNames(n)
	if n.k == 'g' { // a bare range as a formula shows the whole block
		e.arr++
		defer func() { e.arr-- }()
	}
	return e.eval(n)
}

func (e *Eval) eval(n *node) Val {
	switch n.k {
	case 'n':
		return num(n.n)
	case 's':
		return txt(n.s)
	case 'b':
		return boolean(n.n != 0)
	case 'x':
		return errv(n.s)
	case 'r':
		ev := e.forNode(n)
		if ev == nil {
			return errv(ErrRef)
		}
		return ev.Cell(n.r1)
	case 'g':
		if e.arr > 0 {
			vs, r, c := e.cells(n)
			return Val{K: 'a', A: &Arr{R: r, C: c, V: vs}}
		}
		return errv(ErrValue)
	case 'A':
		vs := make([]Val, len(n.args))
		for i, a := range n.args {
			vs[i] = e.eval(a)
		}
		return Val{K: 'a', A: &Arr{R: n.nr, C: n.nc, V: vs}}
	case 'V':
		return *n.val
	case 'v':
		for i := len(e.env) - 1; i >= 0; i-- {
			if v, ok := e.env[i][strings.ToUpper(n.s)]; ok {
				return v
			}
		}
		return errv(ErrName)
	case 'p':
		v := e.eval(n.a)
		if v.K == 'a' {
			return mapArr(v.A, func(x Val) Val {
				f, er := x.number()
				if er != "" {
					return errv(er)
				}
				return num(f / 100)
			})
		}
		f, er := v.number()
		if er != "" {
			return errv(er)
		}
		return num(f / 100)
	case 'u':
		v := e.eval(n.a)
		if v.K == 'a' {
			return mapArr(v.A, func(x Val) Val {
				f, er := x.number()
				if er != "" {
					return errv(er)
				}
				return num(-f)
			})
		}
		f, er := v.number()
		if er != "" {
			return errv(er)
		}
		return num(-f)
	case 'o':
		return e.binary(n)
	case 'f':
		return e.call(n)
	}
	return errv(ErrParse)
}

func compare(a, b Val) int {
	rank := func(v Val) int {
		switch v.K {
		case 0, 'n':
			return 0
		case 's':
			return 1
		}
		return 2
	}
	ra, rb := rank(a), rank(b)
	if ra != rb {
		return ra - rb
	}
	switch ra {
	case 0:
		return cmpF(a.N, b.N)
	case 1:
		return strings.Compare(strings.ToLower(a.S), strings.ToLower(b.S))
	}
	return cmpF(a.N, b.N)
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (e *Eval) binary(n *node) Val {
	a, b := e.eval(n.a), e.eval(n.b)
	if a.K == 'a' || b.K == 'a' {
		return broadcast(a, b, func(x, y Val) Val { return e.binaryVals(n.s, x, y) })
	}
	return e.binaryVals(n.s, a, b)
}

func (e *Eval) binaryVals(op string, a, b Val) Val {
	if a.K == 'e' {
		return a
	}
	if b.K == 'e' {
		return b
	}
	n := &node{s: op}
	switch n.s {
	case "&":
		return txt(a.Text() + b.Text())
	case "=", "<>", "<", ">", "<=", ">=":
		c := compare(a, b)
		switch n.s {
		case "=":
			return boolean(c == 0)
		case "<>":
			return boolean(c != 0)
		case "<":
			return boolean(c < 0)
		case ">":
			return boolean(c > 0)
		case "<=":
			return boolean(c <= 0)
		}
		return boolean(c >= 0)
	}
	x, er := a.number()
	if er != "" {
		return errv(er)
	}
	y, er := b.number()
	if er != "" {
		return errv(er)
	}
	switch n.s {
	case "+":
		return num(x + y)
	case "-":
		return num(x - y)
	case "*":
		return num(x * y)
	case "/":
		if y == 0 {
			return errv(ErrDiv)
		}
		return num(x / y)
	case "^":
		r := math.Pow(x, y)
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return errv(ErrNum)
		}
		return num(r)
	}
	return errv(ErrParse)
}

// cells lists the values of a range, row by row.
func (e *Eval) cells(n *node) ([]Val, int, int) {
	ev := e.forNode(n)
	if ev == nil {
		return []Val{errv(ErrRef)}, 1, 1
	}
	if ev != e {
		return ev.cells(&node{k: n.k, r1: n.r1, r2: n.r2})
	}
	r1, c1, ok1 := ParseAddr(n.r1)
	r2, c2, ok2 := ParseAddr(n.r2)
	if !ok1 || !ok2 {
		return []Val{errv(ErrRef)}, 1, 1
	}
	if r1 > r2 {
		r1, r2 = r2, r1
	}
	if c1 > c2 {
		c1, c2 = c2, c1
	}
	if (r2-r1+1)*(c2-c1+1) > 250000 {
		return []Val{errv(ErrValue)}, 1, 1
	}
	var out []Val
	for r := r1; r <= r2; r++ {
		for c := c1; c <= c2; c++ {
			out = append(out, e.Cell(Addr(r, c)))
		}
	}
	return out, r2 - r1 + 1, c2 - c1 + 1
}

// flat gathers the arguments of an aggregate: ranges give their numbers, plain arguments are coerced.
func (e *Eval) flat(args []*node, nums bool) ([]Val, string) {
	var out []Val
	for _, a := range args {
		if a.k == 'g' {
			vs, _, _ := e.cells(a)
			for _, v := range vs {
				if v.K == 'e' {
					return nil, v.S
				}
				if nums && v.K != 'n' {
					continue
				}
				if !nums && v.K == 0 {
					continue
				}
				out = append(out, v)
			}
			continue
		}
		v := e.eval(a)
		if v.K == 'a' {
			for _, x := range v.A.V {
				if x.K == 'e' {
					return nil, x.S
				}
				if nums && x.K != 'n' {
					continue
				}
				if !nums && x.K == 0 {
					continue
				}
				out = append(out, x)
			}
			continue
		}
		if v.K == 'e' {
			return nil, v.S
		}
		if nums {
			if v.K == 0 {
				continue
			}
			f, er := v.number()
			if er != "" {
				return nil, er
			}
			v = num(f)
		}
		out = append(out, v)
	}
	return out, ""
}

func (e *Eval) numArg(n *node) (float64, string) { return e.eval(n).number() }

func (e *Eval) call(n *node) Val {
	arg := func(i int) *node {
		if i < len(n.args) {
			return n.args[i]
		}
		return nil
	}
	if e.arr > 0 && liftable[n.s] {
		if v, ok := e.lift(n); ok {
			return v
		}
	}
	switch n.s {
	case "SUM", "AVERAGE", "MIN", "MAX", "PRODUCT", "MEDIAN", "COUNT", "COUNTA":
		vs, er := e.flat(n.args, n.s != "COUNTA")
		if er != "" {
			return errv(er)
		}
		if n.s == "COUNT" || n.s == "COUNTA" {
			return num(float64(len(vs)))
		}
		if len(vs) == 0 {
			if n.s == "SUM" {
				return num(0)
			}
			if n.s == "PRODUCT" {
				return num(0)
			}
			return errv(ErrDiv)
		}
		switch n.s {
		case "SUM", "AVERAGE":
			t := 0.0
			for _, v := range vs {
				t += v.N
			}
			if n.s == "AVERAGE" {
				t /= float64(len(vs))
			}
			return num(t)
		case "PRODUCT":
			t := 1.0
			for _, v := range vs {
				t *= v.N
			}
			return num(t)
		case "MIN":
			t := vs[0].N
			for _, v := range vs {
				t = math.Min(t, v.N)
			}
			return num(t)
		case "MAX":
			t := vs[0].N
			for _, v := range vs {
				t = math.Max(t, v.N)
			}
			return num(t)
		}
		f := make([]float64, len(vs))
		for i, v := range vs {
			f[i] = v.N
		}
		sort.Float64s(f)
		if len(f)%2 == 1 {
			return num(f[len(f)/2])
		}
		return num((f[len(f)/2-1] + f[len(f)/2]) / 2)
	case "IF":
		if arg(0) == nil {
			return errv(ErrValue)
		}
		c, er := e.eval(arg(0)).truth()
		if er != "" {
			return errv(er)
		}
		if c {
			if arg(1) == nil {
				return boolean(true)
			}
			return e.eval(arg(1))
		}
		if arg(2) == nil {
			return boolean(false)
		}
		return e.eval(arg(2))
	case "IFERROR":
		if arg(0) == nil || arg(1) == nil {
			return errv(ErrValue)
		}
		v := e.eval(arg(0))
		if v.K == 'e' {
			return e.eval(arg(1))
		}
		return v
	case "AND", "OR":
		t := n.s == "AND"
		for _, a := range n.args {
			vs := []Val{}
			if a.k == 'g' {
				vs, _, _ = e.cells(a)
			} else {
				vs = append(vs, e.eval(a))
			}
			for _, v := range vs {
				if v.K == 0 {
					continue
				}
				b, er := v.truth()
				if er != "" {
					return errv(er)
				}
				if n.s == "AND" {
					t = t && b
				} else {
					t = t || b
				}
			}
		}
		return boolean(t)
	case "NOT":
		if arg(0) == nil {
			return errv(ErrValue)
		}
		b, er := e.eval(arg(0)).truth()
		if er != "" {
			return errv(er)
		}
		return boolean(!b)
	case "ABS", "SQRT", "INT", "ROUND", "POWER", "MOD":
		if arg(0) == nil {
			return errv(ErrValue)
		}
		x, er := e.numArg(arg(0))
		if er != "" {
			return errv(er)
		}
		y, ys := 0.0, ""
		if arg(1) != nil {
			y, ys = e.numArg(arg(1))
			if ys != "" {
				return errv(ys)
			}
		}
		switch n.s {
		case "ABS":
			return num(math.Abs(x))
		case "SQRT":
			if x < 0 {
				return errv(ErrNum)
			}
			return num(math.Sqrt(x))
		case "INT":
			return num(math.Floor(x))
		case "ROUND":
			p := math.Pow(10, y)
			return num(math.Round(x*p) / p)
		case "POWER":
			r := math.Pow(x, y)
			if math.IsNaN(r) || math.IsInf(r, 0) {
				return errv(ErrNum)
			}
			return num(r)
		}
		if y == 0 {
			return errv(ErrDiv)
		}
		return num(x - y*math.Floor(x/y))
	case "CONCAT", "CONCATENATE":
		var b strings.Builder
		for _, a := range n.args {
			if a.k == 'g' {
				vs, _, _ := e.cells(a)
				for _, v := range vs {
					if v.K == 'e' {
						return v
					}
					b.WriteString(v.Text())
				}
				continue
			}
			v := e.eval(a)
			if v.K == 'e' {
				return v
			}
			b.WriteString(v.Text())
		}
		return txt(b.String())
	case "LEN", "UPPER", "LOWER", "TRIM", "LEFT", "RIGHT", "MID":
		if arg(0) == nil {
			return errv(ErrValue)
		}
		v := e.eval(arg(0))
		if v.K == 'e' {
			return v
		}
		s := v.Text()
		r := []rune(s)
		cnt := func(i, def int) (int, string) {
			if arg(i) == nil {
				return def, ""
			}
			f, er := e.numArg(arg(i))
			if er != "" || f < 0 {
				return 0, ErrValue
			}
			return int(f), ""
		}
		switch n.s {
		case "LEN":
			return num(float64(len(r)))
		case "UPPER":
			return txt(strings.ToUpper(s))
		case "LOWER":
			return txt(strings.ToLower(s))
		case "TRIM":
			return txt(strings.Join(strings.Fields(s), " "))
		case "LEFT", "RIGHT":
			k, er := cnt(1, 1)
			if er != "" {
				return errv(er)
			}
			k = min(k, len(r))
			if n.s == "LEFT" {
				return txt(string(r[:k]))
			}
			return txt(string(r[len(r)-k:]))
		}
		st, er := cnt(1, 1)
		if er != "" || st < 1 {
			return errv(ErrValue)
		}
		ln, er := cnt(2, 0)
		if er != "" {
			return errv(er)
		}
		st--
		if st >= len(r) {
			return txt("")
		}
		return txt(string(r[st:min(len(r), st+ln)]))
	case "ISBLANK", "ISNUMBER", "ISTEXT":
		if arg(0) == nil {
			return errv(ErrValue)
		}
		var v Val
		if arg(0).k == 'r' {
			ev := e.forNode(arg(0))
			if ev == nil {
				return errv(ErrRef)
			}
			if c := ev.g.Cells[arg(0).r1]; c == nil || c.V == "" {
				v = Val{}
			} else {
				v = ev.Cell(arg(0).r1)
			}
		} else {
			v = e.eval(arg(0))
		}
		switch n.s {
		case "ISBLANK":
			return boolean(v.K == 0)
		case "ISNUMBER":
			return boolean(v.K == 'n')
		}
		return boolean(v.K == 's')
	case "SUMIF", "COUNTIF":
		if arg(0) == nil || arg(1) == nil || arg(0).k != 'g' {
			return errv(ErrValue)
		}
		rng, _, _ := e.cells(arg(0))
		crit := e.eval(arg(1))
		if crit.K == 'e' {
			return crit
		}
		sums := rng
		if n.s == "SUMIF" && arg(2) != nil && arg(2).k == 'g' {
			sums, _, _ = e.cells(arg(2))
		}
		t, c := 0.0, 0
		for i, v := range rng {
			if matches(v, crit) {
				c++
				if i < len(sums) && sums[i].K == 'n' {
					t += sums[i].N
				}
			}
		}
		if n.s == "COUNTIF" {
			return num(float64(c))
		}
		return num(t)
	case "VLOOKUP":
		if len(n.args) < 3 || n.args[1].k != 'g' {
			return errv(ErrValue)
		}
		key := e.eval(n.args[0])
		if key.K == 'e' {
			return key
		}
		tbl, rows, cols := e.cells(n.args[1])
		ci, er := e.numArg(n.args[2])
		if er != "" || int(ci) < 1 || int(ci) > cols {
			return errv(ErrRef)
		}
		exact := false
		if len(n.args) > 3 {
			b, er := e.eval(n.args[3]).truth()
			if er != "" {
				return errv(er)
			}
			exact = !b
		}
		hit := -1
		for r := 0; r < rows; r++ {
			v := tbl[r*cols]
			if exact {
				if compare(v, key) == 0 && v.K == key.K {
					hit = r
					break
				}
			} else if v.K == key.K && compare(v, key) <= 0 {
				hit = r
			}
		}
		if hit < 0 {
			return errv(ErrNA)
		}
		return tbl[hit*cols+int(ci)-1]
	}
	if f, ok := registry[n.s]; ok {
		return f(e, n)
	}
	if v, ok := e.callNamed(n); ok {
		return v
	}
	if v, ok := e.customCall(n); ok {
		return v
	}
	return errv(ErrName)
}

var critRE = regexp.MustCompile(`^(<=|>=|<>|=|<|>)(.*)$`)

func matches(v, crit Val) bool {
	if crit.K == 's' {
		if m := critRE.FindStringSubmatch(crit.S); m != nil {
			want := FromTyped(m[2])
			c := compare(v, want)
			sameKind := (v.K == 'n') == (want.K == 'n')
			switch m[1] {
			case "=":
				return sameKind && c == 0
			case "<>":
				return !sameKind || c != 0
			case "<":
				return sameKind && c < 0
			case ">":
				return sameKind && c > 0
			case "<=":
				return sameKind && c <= 0
			}
			return sameKind && c >= 0
		}
	}
	return v.K == crit.K && compare(v, crit) == 0
}

// ---- how a value shows ----

// Display is the value as the cell shows it, with the cell's number format.
func Display(v Val, f *Format) string {
	t, _ := DisplayColor(v, f)
	return t
}

// DisplayColor is Display and the color a format like [Red]0 asks the cell to show it in.
func DisplayColor(v Val, f *Format) (string, string) { return DisplayColorIn(v, f, "") }

// DisplayIn is Display under a sheet locale (File > Settings).
func DisplayIn(v Val, f *Format, locale string) string {
	t, _ := DisplayColorIn(v, f, locale)
	return t
}

// DisplayColorIn is DisplayColor under a sheet locale.
func DisplayColorIn(v Val, f *Format, locale string) (string, string) {
	if (f == nil || f.Fmt == "") && v.Fmt != "" && v.K == 'n' {
		return FormatNumberIn(v.Fmt, v.N, locale) // a number a formula carries its own format for, as QUERY's format clause gives
	}
	if f == nil || f.Fmt == "" {
		return v.Text(), ""
	}
	switch v.K {
	case 'n':
		return FormatNumberIn(f.Fmt, v.N, locale)
	case 's':
		return FormatText(f.Fmt, v.S), ""
	}
	return v.Text(), ""
}

func group(x float64, dec int, thousands bool, pre, post string) string {
	neg := x < 0
	// round half away from zero, the way a spreadsheet shows it
	p := math.Pow(10, float64(dec))
	r := math.Round(math.Abs(x)*p) / p
	s := strconv.FormatFloat(r, 'f', dec, 64)
	if thousands {
		ip, fp, _ := strings.Cut(s, ".")
		var b []byte
		for i := range ip {
			if i > 0 && (len(ip)-i)%3 == 0 {
				b = append(b, ',')
			}
			b = append(b, ip[i])
		}
		s = string(b)
		if dec > 0 {
			s += "." + fp
		}
	}
	if neg && r != 0 {
		return "-" + pre + s + post
	}
	return pre + s + post
}

// FormulaValues works out every formula cell of the sheet once, for a client that would rather be handed the answers
// than compute them cell by cell. Typed cells are left out: the client reads those itself.
func FormulaValues(g *Grid) map[string]Val { return formulaValuesOn(NewEval(g)) }

func formulaValuesOn(e *Eval) map[string]Val {
	g := e.g
	type at struct {
		a    string
		r, c int
	}
	var order []at
	for a, c := range g.Cells {
		if c != nil && strings.HasPrefix(c.V, "=") {
			r, col, _ := ParseAddr(a)
			order = append(order, at{a, r, col})
		}
	}
	// top to bottom, so a running total that points at the row above is worked out one step at a time and a long
	// column of them never nests thousands of calls deep
	sort.Slice(order, func(i, j int) bool {
		if order[i].r != order[j].r {
			return order[i].r < order[j].r
		}
		return order[i].c < order[j].c
	})
	out := make(map[string]Val, len(order))
	for _, o := range order {
		out[o.a] = e.Cell(o.a)
	}
	for a, v := range e.spill {
		if _, taken := out[a]; !taken {
			if c := g.Cells[a]; c == nil || c.V == "" {
				out[a] = v
			}
		}
	}
	return out
}

// TabValues works out every formula cell of every tab, keyed by tab ID ("" for the first).
func TabValues(root *Grid) map[string]map[string]Val {
	ts := &tabSet{root: root, ev: map[*Grid]*Eval{}}
	out := map[string]map[string]Val{}
	for _, t := range root.All() {
		out[t.ID] = formulaValuesOn(ts.eval(t))
	}
	return out
}

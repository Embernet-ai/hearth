package sheets

import (
	"math"
	"math/rand"
	"sort"
	"strings"
)

// Arr is a block of values: what FILTER, SORT, {1,2;3,4} and a range inside ARRAYFORMULA give.
type Arr struct {
	R, C int
	V    []Val // row by row
}

func (a *Arr) at(r, c int) Val { return a.V[r*a.C+c] }

type lambda struct {
	params []string
	body   *node
}

func arrOf(r, c int, vs []Val) Val { return Val{K: 'a', A: &Arr{R: r, C: c, V: vs}} }

func mapArr(a *Arr, f func(Val) Val) Val {
	out := make([]Val, len(a.V))
	for i, v := range a.V {
		out[i] = f(v)
	}
	return arrOf(a.R, a.C, out)
}

// broadcast applies f over two values where either may be an array; a one row or one column array stretches, as in Sheets.
func broadcast(a, b Val, f func(x, y Val) Val) Val {
	aa, ba := toArr(a), toArr(b)
	r, c := max(aa.R, ba.R), max(aa.C, ba.C)
	if (aa.R != r && aa.R != 1) || (ba.R != r && ba.R != 1) || (aa.C != c && aa.C != 1) || (ba.C != c && ba.C != 1) {
		return errv(ErrNA)
	}
	out := make([]Val, r*c)
	for i := 0; i < r; i++ {
		for j := 0; j < c; j++ {
			out[i*c+j] = f(aa.at(i%aa.R, j%aa.C), ba.at(i%ba.R, j%ba.C))
		}
	}
	return arrOf(r, c, out)
}

func toArr(v Val) *Arr {
	if v.K == 'a' {
		return v.A
	}
	return &Arr{R: 1, C: 1, V: []Val{v}}
}

// spillOut writes an array answer into the cells under and beside its anchor. The anchor shows the first value. If
// a cell in the way holds something, Sheets refuses to overwrite it and so does this: the anchor reads #REF!.
func (e *Eval) spillOut(a string, ar *Arr) Val {
	r0, c0, ok := ParseAddr(a)
	if !ok || ar.R == 0 || ar.C == 0 {
		return errv(ErrRef)
	}
	if r0+ar.R > MaxRows || c0+ar.C > MaxCols {
		return errv(ErrRef)
	}
	for i := 0; i < ar.R; i++ {
		for j := 0; j < ar.C; j++ {
			if i == 0 && j == 0 {
				continue
			}
			t := Addr(r0+i, c0+j)
			if c := e.g.Cells[t]; c != nil && c.V != "" {
				return errv(ErrRef)
			}
			if _, taken := e.spill[t]; taken {
				return errv(ErrRef)
			}
		}
	}
	if e.spill == nil {
		e.spill = map[string]Val{}
	}
	for i := 0; i < ar.R; i++ {
		for j := 0; j < ar.C; j++ {
			if i == 0 && j == 0 {
				continue
			}
			e.spill[Addr(r0+i, c0+j)] = ar.at(i, j)
		}
	}
	return ar.V[0]
}

var arrayMakers = map[string]bool{
	"FILTER": true, "SORT": true, "SORTN": true, "UNIQUE": true, "TRANSPOSE": true, "SEQUENCE": true, "RANDARRAY": true,
	"SPLIT": true, "FLATTEN": true, "TOCOL": true, "TOROW": true, "HSTACK": true, "VSTACK": true, "CHOOSECOLS": true,
	"CHOOSEROWS": true, "WRAPCOLS": true, "WRAPROWS": true, "ARRAY_CONSTRAIN": true, "MMULT": true, "MINVERSE": true,
	"MUNIT": true, "FREQUENCY": true, "TREND": true, "GROWTH": true, "LINEST": true, "LOGEST": true, "MAP": true,
	"SCAN": true, "MAKEARRAY": true, "BYROW": true, "BYCOL": true, "ARRAYFORMULA": true, "QUERY": true, "PIVOTTABLE": true, "MODE.MULT": true,
	"LET": true, "LAMBDA": true, "OFFSET": true, "INDEX": true, "XLOOKUP": true, "IMPORTRANGE": true, "IMPORTDATA": true, "IMPORTHTML": true, "IMPORTXML": true, "IMPORTFEED": true,
}

// makesArray says whether a formula can fill cells beside its own: an array written in braces, a function that makes
// one, or a bare range as the whole formula. A range inside SUM or IF fills nothing, and counting it here made every
// SUM over a column run before the first cell was shown.
func makesArray(n *node) bool {
	return n != nil && (n.k == 'g' || makesArrayIn(n))
}

func makesArrayIn(n *node) bool {
	if n == nil {
		return false
	}
	switch n.k {
	case 'A':
		return true
	case 'f':
		if arrayMakers[n.s] {
			return true
		}
	}
	if makesArrayIn(n.a) || makesArrayIn(n.b) {
		return true
	}
	for _, a := range n.args {
		if makesArrayIn(a) {
			return true
		}
	}
	return false
}

// mayMakeArray is a cheap look at a formula's text that rules out the ones that cannot make an array: no range, no
// array literal and no function that makes one. A formula it lets through is read properly by makesArray, so this never
// changes an answer, it only keeps a sheet of thousands of plain formulas from being read twice.
func mayMakeArray(src string) bool {
	if strings.IndexByte(src, '{') >= 0 || isBareRange(src) {
		return true
	}
	for i := 0; i < len(src); {
		if !isAlpha(src[i]) && src[i] != '_' {
			i++
			continue
		}
		j := i
		for j < len(src) && isNameChar(src[j]) {
			j++
		}
		if j < len(src) && src[j] == '(' && arrayMakers[strings.ToUpper(src[i:j])] {
			return true
		}
		i = j
	}
	return false
}

// formulaMakesArray says whether the text of a cell is a formula that can fill cells beside its own.
func (e *Eval) formulaMakesArray(v string) bool {
	if !strings.HasPrefix(v, "=") {
		return false
	}
	src := v[1:]
	if !mayMakeArray(src) {
		return false
	}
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
	return makesArray(n)
}

// prepare works out the cells whose formulas make arrays, top to bottom, before anything else is asked, so that a
// cell that reads one the array filled finds it there.
func (e *Eval) prepare() {
	type at struct {
		a    string
		r, c int
	}
	var order []at
	add := func(a string) {
		r, col, _ := ParseAddr(a)
		order = append(order, at{a, r, col})
	}
	if e.makers != nil { // a session keeps the list between edits, so an edit does not look at every cell again
		for a := range e.makers {
			add(a)
		}
	} else {
		for a, c := range e.g.Cells {
			if c != nil && e.formulaMakesArray(c.V) {
				add(a)
			}
		}
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].r != order[j].r {
			return order[i].r < order[j].r
		}
		return order[i].c < order[j].c
	})
	for _, o := range order {
		e.Cell(o.a)
	}
}

// ---- lifting a scalar function over arrays inside ARRAYFORMULA ----

var liftable = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`IF IFERROR IFNA ABS SQRT INT ROUND POWER MOD UPPER LOWER TRIM LEFT RIGHT MID LEN ISBLANK ISNUMBER ISTEXT
		SIGN EXP LN LOG LOG10 SIN COS TAN ASIN ACOS ATAN DEGREES RADIANS FACT TRUNC ROUNDUP ROUNDDOWN CEILING FLOOR MROUND QUOTIENT EVEN ODD
		ISEVEN ISODD EXACT FIND SEARCH SUBSTITUTE REPLACE REPT PROPER CLEAN VALUE T N CHAR CODE UNICODE REGEXMATCH REGEXEXTRACT REGEXREPLACE
		TEXT DOLLAR ISERROR ISERR ISNA ISLOGICAL ISNONTEXT NOT YEAR MONTH DAY HOUR MINUTE SECOND WEEKDAY DATEVALUE EDATE EOMONTH DAYS DATE
		TIME ISEMAIL ISURL HYPERLINK ADD MINUS MULTIPLY DIVIDE POW EQ NE GT GTE LT LTE UMINUS ENCODEURL DEC2BIN DEC2HEX HEX2DEC BIN2DEC`) {
		liftable[k] = true
	}
}

// lift runs a scalar function once per element when any argument is an array.
func (e *Eval) lift(n *node) (Val, bool) {
	vals := make([]Val, len(n.args))
	var shape *Arr
	any := false
	for i, a := range n.args {
		vals[i] = e.eval(a)
		if vals[i].K == 'a' {
			any = true
		}
	}
	if !any {
		return Val{}, false
	}
	r, c := 1, 1
	for _, v := range vals {
		if v.K == 'a' {
			if shape == nil {
				shape = v.A
			}
			r, c = max(r, v.A.R), max(c, v.A.C)
		}
	}
	for _, v := range vals {
		if v.K == 'a' && ((v.A.R != r && v.A.R != 1) || (v.A.C != c && v.A.C != 1)) {
			return errv(ErrNA), true
		}
	}
	out := make([]Val, r*c)
	for i := 0; i < r; i++ {
		for j := 0; j < c; j++ {
			args := make([]*node, len(vals))
			for k, v := range vals {
				if v.K == 'a' {
					v = v.A.at(i%v.A.R, j%v.A.C)
				}
				args[k] = &node{k: 'V', val: &v}
			}
			cell := e.call(&node{k: 'f', s: n.s, args: args})
			if cell.K == 'a' {
				cell = cell.A.V[0]
			}
			out[i*c+j] = cell
		}
	}
	return arrOf(r, c, out), true
}

// ---- helpers ----

func (e *Eval) aval(n *node, i int) Val {
	if i >= len(n.args) {
		return errv(ErrValue)
	}
	e.arr++
	v := e.eval(n.args[i])
	e.arr--
	return v
}

func (e *Eval) arrArg(n *node, i int) (*Arr, string) {
	v := e.aval(n, i)
	if v.K == 'e' {
		return nil, v.S
	}
	return toArr(v), ""
}

func (e *Eval) call1(l Val, args ...Val) Val {
	if l.K != 'l' {
		return errv(ErrValue)
	}
	if len(args) != len(l.L.params) {
		return errv(ErrNA)
	}
	env := map[string]Val{}
	for i, p := range l.L.params {
		env[p] = args[i]
	}
	e.env = append(e.env, env)
	e.arr++
	v := e.eval(l.L.body)
	e.arr--
	e.env = e.env[:len(e.env)-1]
	if v.K == 'a' && len(v.A.V) > 0 && v.A.R == 1 && v.A.C == 1 {
		return v.A.V[0]
	}
	return v
}

func rowOf(a *Arr, r int) []Val { return a.V[r*a.C : (r+1)*a.C] }
func colOf(a *Arr, c int) []Val {
	out := make([]Val, a.R)
	for i := range out {
		out[i] = a.at(i, c)
	}
	return out
}

func truthy(v Val) bool { b, _ := v.truth(); return b }

func init() {
	r := registry
	r["ARRAYFORMULA"] = func(e *Eval, n *node) Val {
		if len(n.args) != 1 {
			return errv(ErrValue)
		}
		return e.aval(n, 0)
	}
	r["LAMBDA"] = func(e *Eval, n *node) Val {
		if len(n.args) < 1 {
			return errv(ErrValue)
		}
		l := &lambda{body: n.args[len(n.args)-1]}
		for _, p := range n.args[:len(n.args)-1] {
			if p.k != 'v' {
				return errv(ErrName)
			}
			l.params = append(l.params, strings.ToUpper(p.s))
		}
		return Val{K: 'l', L: l}
	}
	r["LET"] = func(e *Eval, n *node) Val {
		if len(n.args) < 3 || len(n.args)%2 == 0 {
			return errv(ErrValue)
		}
		env := map[string]Val{}
		e.env = append(e.env, env)
		defer func() { e.env = e.env[:len(e.env)-1] }()
		for i := 0; i+1 < len(n.args)-1+1 && i < len(n.args)-1; i += 2 {
			if n.args[i].k != 'v' {
				return errv(ErrName)
			}
			env[strings.ToUpper(n.args[i].s)] = e.aval(n, i+1)
		}
		return e.aval(n, len(n.args)-1)
	}
	r["TRANSPOSE"] = func(e *Eval, n *node) Val {
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		out := make([]Val, len(a.V))
		for i := 0; i < a.R; i++ {
			for j := 0; j < a.C; j++ {
				out[j*a.R+i] = a.at(i, j)
			}
		}
		return arrOf(a.C, a.R, out)
	}
	r["SEQUENCE"] = func(e *Eval, n *node) Val {
		rows, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		cols, _ := e.fnumDef(n, 1, 1)
		start, _ := e.fnumDef(n, 2, 1)
		step, _ := e.fnumDef(n, 3, 1)
		if rows < 1 || cols < 1 || rows*cols > 250000 {
			return errv(ErrValue)
		}
		out := make([]Val, int(rows*cols))
		for i := range out {
			out[i] = num(start + step*float64(i))
		}
		return arrOf(int(rows), int(cols), out)
	}
	r["RANDARRAY"] = func(e *Eval, n *node) Val {
		rows, _ := e.fnumDef(n, 0, 1)
		cols, _ := e.fnumDef(n, 1, 1)
		if rows < 1 || cols < 1 || rows*cols > 250000 {
			return errv(ErrValue)
		}
		out := make([]Val, int(rows*cols))
		for i := range out {
			out[i] = num(rand.Float64())
		}
		return arrOf(int(rows), int(cols), out)
	}
	r["FLATTEN"] = func(e *Eval, n *node) Val {
		var out []Val
		for i := range n.args {
			a, er := e.arrArg(n, i)
			if er != "" {
				return errv(er)
			}
			for c := 0; c < a.C; c++ {
				out = append(out, colOf(a, c)...)
			}
		}
		for len(out) > 1 && out[len(out)-1].K == 0 {
			out = out[:len(out)-1]
		}
		return arrOf(len(out), 1, out)
	}
	tocol := func(byRow bool) fn {
		return func(e *Eval, n *node) Val {
			a, er := e.arrArg(n, 0)
			if er != "" {
				return errv(er)
			}
			ignore, _ := e.fnumDef(n, 1, 0)
			byCol, _ := e.fnumDef(n, 2, 0)
			var out []Val
			add := func(v Val) {
				if (ignore == 1 || ignore == 3) && v.K == 0 {
					return
				}
				if (ignore == 2 || ignore == 3) && v.K == 'e' {
					return
				}
				out = append(out, v)
			}
			if byCol != 0 {
				for c := 0; c < a.C; c++ {
					for rr := 0; rr < a.R; rr++ {
						add(a.at(rr, c))
					}
				}
			} else {
				for _, v := range a.V {
					add(v)
				}
			}
			if len(out) == 0 {
				return errv(ErrNA)
			}
			if byRow {
				return arrOf(1, len(out), out)
			}
			return arrOf(len(out), 1, out)
		}
	}
	r["TOCOL"], r["TOROW"] = tocol(false), tocol(true)
	r["VSTACK"] = func(e *Eval, n *node) Val { return stack(e, n, true) }
	r["HSTACK"] = func(e *Eval, n *node) Val { return stack(e, n, false) }
	r["CHOOSECOLS"] = func(e *Eval, n *node) Val { return choose(e, n, false) }
	r["CHOOSEROWS"] = func(e *Eval, n *node) Val { return choose(e, n, true) }
	r["ARRAY_CONSTRAIN"] = func(e *Eval, n *node) Val {
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		rr, er2 := e.fnum(n, 1)
		cc, er3 := e.fnum(n, 2)
		if er2 != "" || er3 != "" || rr < 1 || cc < 1 {
			return errv(ErrValue)
		}
		R, C := min(int(rr), a.R), min(int(cc), a.C)
		out := make([]Val, 0, R*C)
		for i := 0; i < R; i++ {
			out = append(out, rowOf(a, i)[:C]...)
		}
		return arrOf(R, C, out)
	}
	wrap := func(byRow bool) fn {
		return func(e *Eval, n *node) Val {
			a, er := e.arrArg(n, 0)
			if er != "" {
				return errv(er)
			}
			if a.R != 1 && a.C != 1 {
				return errv(ErrValue)
			}
			k, er2 := e.fnum(n, 1)
			if er2 != "" || k < 1 {
				return errv(ErrValue)
			}
			pad := errv(ErrNA)
			if len(n.args) > 2 {
				pad = e.eval(n.args[2])
			}
			w := int(k)
			chunks := (len(a.V) + w - 1) / w
			out := make([]Val, chunks*w)
			for i := range out {
				if i < len(a.V) {
					out[i] = a.V[i]
				} else {
					out[i] = pad
				}
			}
			if byRow { // chunks run along rows
				return arrOf(chunks, w, out)
			}
			t := make([]Val, len(out))
			for i := 0; i < chunks; i++ {
				for j := 0; j < w; j++ {
					t[j*chunks+i] = out[i*w+j]
				}
			}
			return arrOf(w, chunks, t)
		}
	}
	r["WRAPROWS"], r["WRAPCOLS"] = wrap(true), wrap(false)
	r["UNIQUE"] = func(e *Eval, n *node) Val {
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		byCol := false
		if len(n.args) > 1 {
			byCol = truthy(e.eval(n.args[1]))
		}
		exactlyOnce := false
		if len(n.args) > 2 {
			exactlyOnce = truthy(e.eval(n.args[2]))
		}
		lines := func(i int) []Val {
			if byCol {
				return colOf(a, i)
			}
			return rowOf(a, i)
		}
		N := a.R
		if byCol {
			N = a.C
		}
		key := func(vs []Val) string {
			var b strings.Builder
			for _, v := range vs {
				b.WriteByte(v.K)
				b.WriteString(strings.ToLower(v.Text()))
				b.WriteByte(0)
			}
			return b.String()
		}
		count := map[string]int{}
		for i := 0; i < N; i++ {
			count[key(lines(i))]++
		}
		seen := map[string]bool{}
		var keep []int
		for i := 0; i < N; i++ {
			k := key(lines(i))
			if seen[k] {
				continue
			}
			seen[k] = true
			if exactlyOnce && count[k] > 1 {
				continue
			}
			keep = append(keep, i)
		}
		if len(keep) == 0 {
			return errv(ErrNA)
		}
		return pick(a, keep, byCol)
	}
	r["FILTER"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		byRow := true
		var keep []bool
		for i := 1; i < len(n.args); i++ {
			c, er := e.arrArg(n, i)
			if er != "" {
				return errv(er)
			}
			if c.C == 1 && c.R == a.R {
				byRow = true
			} else if c.R == 1 && c.C == a.C {
				byRow = false
			} else {
				return errv(ErrValue)
			}
			if keep == nil {
				keep = make([]bool, len(c.V))
				for j := range keep {
					keep[j] = true
				}
			}
			for j, v := range c.V {
				if v.K == 'e' {
					return v
				}
				if !truthy(v) || v.K == 's' && v.S == "" {
					keep[j] = false
				}
			}
		}
		var idx []int
		for j, k := range keep {
			if k {
				idx = append(idx, j)
			}
		}
		if len(idx) == 0 {
			return errv(ErrNA)
		}
		return pick(a, idx, !byRow)
	}
	sortBy := func(a *Arr, e *Eval, n *node, from int) ([]int, string) {
		type key struct {
			col  []Val
			desc bool
		}
		var keys []key
		for i := from; i < len(n.args); i += 2 {
			kv := e.aval(n, i)
			if kv.K == 'e' {
				return nil, kv.S
			}
			var col []Val
			if kv.K == 'a' {
				col = kv.A.V
			} else {
				ix := int(kv.N)
				if kv.K != 'n' || ix < 1 || ix > a.C {
					return nil, ErrValue
				}
				col = colOf(a, ix-1)
			}
			if len(col) != a.R {
				return nil, ErrValue
			}
			desc := false
			if i+1 < len(n.args) {
				desc = !truthy(e.eval(n.args[i+1]))
			}
			keys = append(keys, key{col, desc})
		}
		idx := make([]int, a.R)
		for i := range idx {
			idx[i] = i
		}
		sort.SliceStable(idx, func(x, y int) bool {
			for _, k := range keys {
				c := compareSort(k.col[idx[x]], k.col[idx[y]])
				if c == 0 {
					continue
				}
				if k.desc {
					return c > 0
				}
				return c < 0
			}
			return false
		})
		return idx, ""
	}
	r["SORT"] = func(e *Eval, n *node) Val {
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		if len(n.args) == 1 {
			n = &node{args: []*node{n.args[0], {k: 'n', n: 1}, {k: 'b', n: 1}}}
		}
		idx, er := sortBy(a, e, n, 1)
		if er != "" {
			return errv(er)
		}
		return pick(a, idx, false)
	}
	r["SORTN"] = func(e *Eval, n *node) Val {
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		cnt, _ := e.fnumDef(n, 1, 1)
		ties, _ := e.fnumDef(n, 2, 0)
		rest := &node{args: []*node{n.args[0]}}
		if len(n.args) > 3 {
			rest.args = append(rest.args, n.args[3:]...)
		} else {
			rest.args = append(rest.args, &node{k: 'n', n: 1}, &node{k: 'b', n: 1})
		}
		idx, er := sortBy(a, e, rest, 1)
		if er != "" {
			return errv(er)
		}
		take := int(cnt)
		if take < 1 {
			take = 1
		}
		mode := int(ties)
		if mode >= 2 { // drop rows that repeat an earlier one
			seen := map[string]bool{}
			var kept []int
			for _, i := range idx {
				k := rowKey(rowOf(a, i))
				if !seen[k] {
					seen[k] = true
					kept = append(kept, i)
				}
			}
			idx = kept
		}
		if take > len(idx) {
			take = len(idx)
		}
		if mode == 1 && take > 0 && take < len(idx) { // keep the rows tied with the last one taken, on the first sort column
			col := 0
			if len(n.args) > 3 {
				if c, er := e.fnum(n, 3); er == "" && int(c) >= 1 && int(c) <= a.C {
					col = int(c) - 1
				}
			}
			last := a.at(idx[take-1], col)
			for take < len(idx) && compareSort(a.at(idx[take], col), last) == 0 {
				take++
			}
		}
		return pick(a, idx[:take], false)
	}
	r["SPLIT"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		d, er := e.fstr(n, 1)
		if er != "" {
			return errv(er)
		}
		each, rm := true, true
		if len(n.args) > 2 {
			each = truthy(e.eval(n.args[2]))
		}
		if len(n.args) > 3 {
			rm = truthy(e.eval(n.args[3]))
		}
		var parts []string
		if d == "" {
			parts = []string{s}
		} else if each {
			parts = strings.FieldsFunc(s, func(c rune) bool { return strings.ContainsRune(d, c) })
			if !rm {
				parts = splitKeep(s, func(c rune) bool { return strings.ContainsRune(d, c) })
			}
		} else {
			parts = strings.Split(s, d)
			if rm {
				var k []string
				for _, p := range parts {
					if p != "" {
						k = append(k, p)
					}
				}
				parts = k
			}
		}
		if len(parts) == 0 {
			return errv(ErrValue)
		}
		out := make([]Val, len(parts))
		for i, p := range parts {
			out[i] = FromTyped(p)
		}
		return arrOf(1, len(out), out)
	}
	r["MMULT"] = func(e *Eval, n *node) Val {
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := e.arrArg(n, 1)
		if er != "" {
			return errv(er)
		}
		if a.C != b.R {
			return errv(ErrValue)
		}
		out := make([]Val, a.R*b.C)
		for i := 0; i < a.R; i++ {
			for j := 0; j < b.C; j++ {
				t := 0.0
				for k := 0; k < a.C; k++ {
					x, e1 := a.at(i, k).number()
					y, e2 := b.at(k, j).number()
					if e1 != "" || e2 != "" {
						return errv(ErrValue)
					}
					t += x * y
				}
				out[i*b.C+j] = num(t)
			}
		}
		return arrOf(a.R, b.C, out)
	}
	r["MUNIT"] = func(e *Eval, n *node) Val {
		k, er := e.fnum(n, 0)
		if er != "" || k < 1 || k > 500 {
			return errv(ErrValue)
		}
		m := int(k)
		out := make([]Val, m*m)
		for i := range out {
			out[i] = num(0)
		}
		for i := 0; i < m; i++ {
			out[i*m+i] = num(1)
		}
		return arrOf(m, m, out)
	}
	r["MDETERM"] = func(e *Eval, n *node) Val {
		m, er := matArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		d, _ := gauss(m)
		return fin(d)
	}
	r["MINVERSE"] = func(e *Eval, n *node) Val {
		m, er := matArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		k := len(m)
		aug := make([][]float64, k)
		for i := range aug {
			aug[i] = append(append([]float64{}, m[i]...), make([]float64, k)...)
			aug[i][k+i] = 1
		}
		for c := 0; c < k; c++ {
			p := c
			for i := c + 1; i < k; i++ {
				if math.Abs(aug[i][c]) > math.Abs(aug[p][c]) {
					p = i
				}
			}
			if math.Abs(aug[p][c]) < 1e-12 {
				return errv(ErrNum)
			}
			aug[c], aug[p] = aug[p], aug[c]
			d := aug[c][c]
			for j := range aug[c] {
				aug[c][j] /= d
			}
			for i := 0; i < k; i++ {
				if i != c {
					f := aug[i][c]
					for j := range aug[i] {
						aug[i][j] -= f * aug[c][j]
					}
				}
			}
		}
		out := make([]Val, k*k)
		for i := 0; i < k; i++ {
			for j := 0; j < k; j++ {
				out[i*k+j] = num(aug[i][k+j])
			}
		}
		return arrOf(k, k, out)
	}
	r["FREQUENCY"] = func(e *Eval, n *node) Val {
		d, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := xs(e, n, 1)
		if er != "" {
			return errv(er)
		}
		sort.Float64s(b)
		out := make([]Val, len(b)+1)
		cnt := make([]int, len(b)+1)
		for _, x := range d {
			i := sort.SearchFloat64s(b, x) // first bin whose bound is at least x
			cnt[i]++
		}
		for i, c := range cnt {
			out[i] = num(float64(c))
		}
		return arrOf(len(out), 1, out)
	}
	trend := func(log bool) fn {
		return func(e *Eval, n *node) Val {
			y, er := xs(e, n, 0)
			if er != "" || len(y) < 2 {
				return errv(ErrValue)
			}
			x := make([]float64, len(y))
			for i := range x {
				x[i] = float64(i + 1)
			}
			if len(n.args) > 1 {
				if x, er = xs(e, n, 1); er != "" || len(x) != len(y) {
					return errv(ErrValue)
				}
			}
			nx := x
			if len(n.args) > 2 {
				if nx, er = xs(e, n, 2); er != "" {
					return errv(er)
				}
			}
			if log {
				for i := range y {
					if y[i] <= 0 {
						return errv(ErrNum)
					}
					y[i] = math.Log(y[i])
				}
			}
			sl, ic, ok := fit(x, y)
			if !ok {
				return errv(ErrDiv)
			}
			out := make([]Val, len(nx))
			for i, v := range nx {
				t := ic + sl*v
				if log {
					t = math.Exp(t)
				}
				out[i] = num(t)
			}
			return arrOf(len(out), 1, out)
		}
	}
	r["TREND"], r["GROWTH"] = trend(false), trend(true)
	lin := func(log bool) fn {
		return func(e *Eval, n *node) Val {
			y, er := xs(e, n, 0)
			if er != "" || len(y) < 2 {
				return errv(ErrValue)
			}
			x := make([]float64, len(y))
			for i := range x {
				x[i] = float64(i + 1)
			}
			if len(n.args) > 1 {
				if x, er = xs(e, n, 1); er != "" || len(x) != len(y) {
					return errv(ErrValue)
				}
			}
			if log {
				for i := range y {
					if y[i] <= 0 {
						return errv(ErrNum)
					}
					y[i] = math.Log(y[i])
				}
			}
			sl, ic, ok := fit(x, y)
			if !ok {
				return errv(ErrDiv)
			}
			if log {
				sl, ic = math.Exp(sl), math.Exp(ic)
			}
			return arrOf(1, 2, []Val{num(sl), num(ic)})
		}
	}
	r["LINEST"], r["LOGEST"] = lin(false), lin(true)
	r["MODE.MULT"] = func(e *Eval, n *node) Val {
		a, er := e.nums(n, 0)
		if er != "" {
			return errv(er)
		}
		cnt := map[float64]int{}
		best := 0
		for _, x := range a {
			cnt[x]++
			best = max(best, cnt[x])
		}
		if best < 2 {
			return errv(ErrNA)
		}
		var out []Val
		seen := map[float64]bool{}
		for _, x := range a {
			if cnt[x] == best && !seen[x] {
				seen[x] = true
				out = append(out, num(x))
			}
		}
		return arrOf(len(out), 1, out)
	}
	// lambda helpers
	r["MAP"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		l := e.eval(n.args[len(n.args)-1])
		var arrs []*Arr
		for i := 0; i < len(n.args)-1; i++ {
			a, er := e.arrArg(n, i)
			if er != "" {
				return errv(er)
			}
			arrs = append(arrs, a)
		}
		for _, a := range arrs {
			if a.R != arrs[0].R || a.C != arrs[0].C {
				return errv(ErrNA)
			}
		}
		out := make([]Val, len(arrs[0].V))
		for i := range out {
			args := make([]Val, len(arrs))
			for k, a := range arrs {
				args[k] = a.V[i]
			}
			out[i] = e.call1(l, args...)
		}
		return arrOf(arrs[0].R, arrs[0].C, out)
	}
	r["REDUCE"] = func(e *Eval, n *node) Val {
		if len(n.args) != 3 {
			return errv(ErrValue)
		}
		acc := e.aval(n, 0)
		a, er := e.arrArg(n, 1)
		if er != "" {
			return errv(er)
		}
		l := e.eval(n.args[2])
		for _, v := range a.V {
			acc = e.call1(l, acc, v)
		}
		return acc
	}
	r["SCAN"] = func(e *Eval, n *node) Val {
		if len(n.args) != 3 {
			return errv(ErrValue)
		}
		acc := e.aval(n, 0)
		a, er := e.arrArg(n, 1)
		if er != "" {
			return errv(er)
		}
		l := e.eval(n.args[2])
		out := make([]Val, len(a.V))
		for i, v := range a.V {
			acc = e.call1(l, acc, v)
			out[i] = acc
		}
		return arrOf(a.R, a.C, out)
	}
	r["MAKEARRAY"] = func(e *Eval, n *node) Val {
		if len(n.args) != 3 {
			return errv(ErrValue)
		}
		rr, er := e.fnum(n, 0)
		cc, er2 := e.fnum(n, 1)
		if er != "" || er2 != "" || rr < 1 || cc < 1 || rr*cc > 250000 {
			return errv(ErrValue)
		}
		l := e.eval(n.args[2])
		R, C := int(rr), int(cc)
		out := make([]Val, R*C)
		for i := 0; i < R; i++ {
			for j := 0; j < C; j++ {
				out[i*C+j] = e.call1(l, num(float64(i+1)), num(float64(j+1)))
			}
		}
		return arrOf(R, C, out)
	}
	by := func(rows bool) fn {
		return func(e *Eval, n *node) Val {
			if len(n.args) != 2 {
				return errv(ErrValue)
			}
			a, er := e.arrArg(n, 0)
			if er != "" {
				return errv(er)
			}
			l := e.eval(n.args[1])
			N := a.C
			if rows {
				N = a.R
			}
			out := make([]Val, N)
			for i := 0; i < N; i++ {
				var line []Val
				if rows {
					line = rowOf(a, i)
				} else {
					line = colOf(a, i)
				}
				lr, lc := 1, len(line)
				if !rows {
					lr, lc = len(line), 1
				}
				out[i] = e.call1(l, arrOf(lr, lc, line))
			}
			if rows {
				return arrOf(N, 1, out)
			}
			return arrOf(1, N, out)
		}
	}
	r["BYROW"], r["BYCOL"] = by(true), by(false)
}

func rowKey(vs []Val) string {
	var b strings.Builder
	for _, v := range vs {
		b.WriteString(v.Text())
		b.WriteByte(0)
	}
	return b.String()
}

func splitKeep(s string, f func(rune) bool) []string {
	var out []string
	cur := []rune{}
	for _, c := range s {
		if f(c) {
			out = append(out, string(cur))
			cur = cur[:0]
			continue
		}
		cur = append(cur, c)
	}
	return append(out, string(cur))
}

// compareSort orders values the way SORT does: numbers, then text, then booleans, blanks last.
func compareSort(a, b Val) int {
	rank := func(v Val) int {
		switch v.K {
		case 'n':
			return 0
		case 's':
			return 1
		case 'b':
			return 2
		case 'e':
			return 3
		}
		return 4
	}
	ra, rb := rank(a), rank(b)
	if ra != rb {
		return ra - rb
	}
	switch ra {
	case 0, 2:
		return cmpF(a.N, b.N)
	case 1:
		return strings.Compare(strings.ToLower(a.S), strings.ToLower(b.S))
	}
	return 0
}

func pick(a *Arr, idx []int, byCol bool) Val {
	if byCol {
		out := make([]Val, 0, len(idx)*a.R)
		for r := 0; r < a.R; r++ {
			for _, c := range idx {
				out = append(out, a.at(r, c))
			}
		}
		return arrOf(a.R, len(idx), out)
	}
	out := make([]Val, 0, len(idx)*a.C)
	for _, r := range idx {
		out = append(out, rowOf(a, r)...)
	}
	return arrOf(len(idx), a.C, out)
}

func stack(e *Eval, n *node, vertical bool) Val {
	var parts []*Arr
	for i := range n.args {
		a, er := e.arrArg(n, i)
		if er != "" {
			return errv(er)
		}
		parts = append(parts, a)
	}
	if len(parts) == 0 {
		return errv(ErrValue)
	}
	if vertical {
		C := 0
		R := 0
		for _, p := range parts {
			C = max(C, p.C)
			R += p.R
		}
		out := make([]Val, 0, R*C)
		for _, p := range parts {
			for i := 0; i < p.R; i++ {
				for j := 0; j < C; j++ {
					if j < p.C {
						out = append(out, p.at(i, j))
					} else {
						out = append(out, errv(ErrNA))
					}
				}
			}
		}
		return arrOf(R, C, out)
	}
	R, C := 0, 0
	for _, p := range parts {
		R = max(R, p.R)
		C += p.C
	}
	out := make([]Val, 0, R*C)
	for i := 0; i < R; i++ {
		for _, p := range parts {
			for j := 0; j < p.C; j++ {
				if i < p.R {
					out = append(out, p.at(i, j))
				} else {
					out = append(out, errv(ErrNA))
				}
			}
		}
	}
	return arrOf(R, C, out)
}

func choose(e *Eval, n *node, rows bool) Val {
	a, er := e.arrArg(n, 0)
	if er != "" {
		return errv(er)
	}
	var idx []int
	lim := a.C
	if rows {
		lim = a.R
	}
	for i := 1; i < len(n.args); i++ {
		x, er := e.fnum(n, i)
		if er != "" {
			return errv(er)
		}
		k := int(x)
		if k < 0 {
			k = lim + k + 1
		}
		if k < 1 || k > lim {
			return errv(ErrValue)
		}
		idx = append(idx, k-1)
	}
	if len(idx) == 0 {
		return errv(ErrValue)
	}
	return pick(a, idx, !rows)
}

func matArg(e *Eval, n *node, i int) ([][]float64, string) {
	a, er := e.arrArg(n, i)
	if er != "" {
		return nil, er
	}
	if a.R != a.C {
		return nil, ErrValue
	}
	m := make([][]float64, a.R)
	for r := range m {
		m[r] = make([]float64, a.C)
		for c := range m[r] {
			x, er := a.at(r, c).number()
			if er != "" || a.at(r, c).K == 0 {
				return nil, ErrValue
			}
			m[r][c] = x
		}
	}
	return m, ""
}

func gauss(m [][]float64) (float64, bool) {
	k := len(m)
	a := make([][]float64, k)
	for i := range a {
		a[i] = append([]float64{}, m[i]...)
	}
	det := 1.0
	for c := 0; c < k; c++ {
		p := c
		for i := c + 1; i < k; i++ {
			if math.Abs(a[i][c]) > math.Abs(a[p][c]) {
				p = i
			}
		}
		if a[p][c] == 0 {
			return 0, false
		}
		if p != c {
			a[p], a[c] = a[c], a[p]
			det = -det
		}
		det *= a[c][c]
		for i := c + 1; i < k; i++ {
			f := a[i][c] / a[c][c]
			for j := c; j < k; j++ {
				a[i][j] -= f * a[c][j]
			}
		}
	}
	return det, true
}

func fit(x, y []float64) (slope, icpt float64, ok bool) {
	mx, my := mean(x), mean(y)
	sxy, sxx := 0.0, 0.0
	for i := range x {
		sxy += (x[i] - mx) * (y[i] - my)
		sxx += (x[i] - mx) * (x[i] - mx)
	}
	if sxx == 0 {
		return 0, 0, false
	}
	slope = sxy / sxx
	return slope, my - slope*mx, true
}

func init() {
	registry["QUERY"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		a, er := e.arrArg(n, 0)
		if er != "" {
			return errv(er)
		}
		q, er := e.fstr(n, 1)
		if er != "" {
			return errv(er)
		}
		hdr := guessHeaders(a)
		if len(n.args) > 2 {
			h, er := e.fnum(n, 2)
			if er != "" {
				return errv(er)
			}
			if h >= 0 {
				hdr = int(h)
			}
		}
		res, er := RunQuery(a, q, hdr)
		if er != "" {
			return errv(er)
		}
		return Val{K: 'a', A: res}
	}
}

// guessHeaders is what QUERY does when it is not told: the first row is a header when it is text over columns that are not.
func guessHeaders(a *Arr) int {
	if a.R < 2 {
		return 0
	}
	for c := 0; c < a.C; c++ {
		if a.at(0, c).K != 's' {
			return 0
		}
	}
	for c := 0; c < a.C; c++ {
		if a.at(1, c).K == 'n' || a.at(1, c).K == 'b' {
			return 1
		}
	}
	return 0
}

// isBareRange is true for a formula that is nothing but a range, like B2:D9, the only range that fills cells by itself.
func isBareRange(src string) bool {
	src = strings.TrimSpace(src)
	return strings.IndexByte(src, ':') > 0 && strings.IndexAny(src, "()+-*/^&=<>,\"") < 0
}

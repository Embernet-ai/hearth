package sheets

import (
	"math"
	"math/rand"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// fn is one worksheet function that works on already evaluated pieces.
type fn func(e *Eval, n *node) Val

var registry = map[string]fn{}

func init() {
	registerMath()
	registerStats()
	registerText()
	registerLogic()
	registerDate()
	registerLookup()
	registerFinance()
	registerEng()
}

// FunctionNames lists every function the engine knows, for the formula bar's help and for the parity count.
func FunctionNames() []string {
	base := []string{"SUM", "AVERAGE", "MIN", "MAX", "PRODUCT", "MEDIAN", "COUNT", "COUNTA", "IF", "IFERROR", "AND", "OR", "NOT",
		"ABS", "SQRT", "INT", "ROUND", "POWER", "MOD", "CONCAT", "CONCATENATE", "LEN", "UPPER", "LOWER", "TRIM", "LEFT", "RIGHT", "MID",
		"ISBLANK", "ISNUMBER", "ISTEXT", "SUMIF", "COUNTIF", "VLOOKUP"}
	for k := range registry {
		base = append(base, k)
	}
	sort.Strings(base)
	return base
}

// ---- argument helpers ----

func (e *Eval) sc(n *node, i int) (Val, bool) {
	if i >= len(n.args) {
		return Val{}, false
	}
	return e.eval(n.args[i]), true
}

func (e *Eval) fnum(n *node, i int) (float64, string) {
	if i >= len(n.args) {
		return 0, ErrValue
	}
	return e.eval(n.args[i]).number()
}

func (e *Eval) fnumDef(n *node, i int, def float64) (float64, string) {
	if i >= len(n.args) {
		return def, ""
	}
	return e.fnum(n, i)
}

func (e *Eval) fstr(n *node, i int) (string, string) {
	if i >= len(n.args) {
		return "", ErrValue
	}
	v := e.eval(n.args[i])
	if v.K == 'e' {
		return "", v.S
	}
	return v.Text(), ""
}

// rng reads an argument as a block of values: a range gives its cells, anything else a block of one.
func (e *Eval) rng(n *node, i int) ([]Val, int, int) {
	if i >= len(n.args) {
		return []Val{errv(ErrValue)}, 1, 1
	}
	if n.args[i].k == 'g' {
		return e.cells(n.args[i])
	}
	e.arr++
	v := e.eval(n.args[i])
	e.arr--
	if v.K == 'a' {
		return v.A.V, v.A.R, v.A.C
	}
	return []Val{v}, 1, 1
}

// nums gathers every number in the arguments from index from on, the way SUM does.
func (e *Eval) nums(n *node, from int) ([]float64, string) {
	vs, er := e.flat(n.args[min(from, len(n.args)):], true)
	if er != "" {
		return nil, er
	}
	out := make([]float64, len(vs))
	for i, v := range vs {
		out[i] = v.N
	}
	return out, ""
}

func fin(x float64) Val {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return errv(ErrNum)
	}
	return num(x)
}

// m1 builds a function of one number.
func m1(f func(float64) float64) fn {
	return func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		return fin(f(x))
	}
}

// m2 builds a function of two numbers, the second with a default.
func m2(def float64, f func(a, b float64) Val) fn {
	return func(e *Eval, n *node) Val {
		a, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := e.fnumDef(n, 1, def)
		if er != "" {
			return errv(er)
		}
		return f(a, b)
	}
}

// ---- math ----

func registerMath() {
	r := registry
	r["SIGN"] = m1(func(x float64) float64 {
		switch {
		case x > 0:
			return 1
		case x < 0:
			return -1
		}
		return 0
	})
	r["EXP"] = m1(math.Exp)
	r["LN"] = m1(math.Log)
	r["LOG10"] = m1(math.Log10)
	r["SIN"] = m1(math.Sin)
	r["COS"] = m1(math.Cos)
	r["TAN"] = m1(math.Tan)
	r["ASIN"] = m1(math.Asin)
	r["ACOS"] = m1(math.Acos)
	r["ATAN"] = m1(math.Atan)
	r["SINH"] = m1(math.Sinh)
	r["COSH"] = m1(math.Cosh)
	r["TANH"] = m1(math.Tanh)
	r["ASINH"] = m1(math.Asinh)
	r["ACOSH"] = m1(math.Acosh)
	r["ATANH"] = m1(math.Atanh)
	r["DEGREES"] = m1(func(x float64) float64 { return x * 180 / math.Pi })
	r["RADIANS"] = m1(func(x float64) float64 { return x * math.Pi / 180 })
	r["FACT"] = m1(func(x float64) float64 {
		if x < 0 || x > 170 {
			return math.NaN()
		}
		return math.Gamma(math.Floor(x) + 1)
	})
	r["PI"] = func(e *Eval, n *node) Val { return num(math.Pi) }
	r["RAND"] = func(e *Eval, n *node) Val { return num(rand.Float64()) }
	r["RANDBETWEEN"] = func(e *Eval, n *node) Val {
		a, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		a, b = math.Ceil(a), math.Floor(b)
		if b < a {
			return errv(ErrNum)
		}
		return num(a + math.Floor(rand.Float64()*(b-a+1)))
	}
	r["ATAN2"] = m2(0, func(a, b float64) Val { return fin(math.Atan2(b, a)) })
	r["LOG"] = m2(10, func(a, b float64) Val {
		if a <= 0 || b <= 0 || b == 1 {
			return errv(ErrNum)
		}
		return fin(math.Log(a) / math.Log(b))
	})
	r["TRUNC"] = m2(0, func(a, b float64) Val {
		p := math.Pow(10, b)
		return fin(math.Trunc(a*p) / p)
	})
	r["ROUNDUP"] = m2(0, func(a, b float64) Val {
		p := math.Pow(10, b)
		return fin(math.Copysign(math.Ceil(math.Abs(a)*p-1e-9), a) / p)
	})
	r["ROUNDDOWN"] = m2(0, func(a, b float64) Val {
		p := math.Pow(10, b)
		return fin(math.Trunc(a*p) / p)
	})
	r["CEILING"] = m2(1, func(a, b float64) Val {
		if b == 0 {
			return num(0)
		}
		return fin(math.Ceil(a/b) * b)
	})
	r["FLOOR"] = m2(1, func(a, b float64) Val {
		if b == 0 {
			return errv(ErrDiv)
		}
		return fin(math.Floor(a/b) * b)
	})
	r["MROUND"] = m2(1, func(a, b float64) Val {
		if b == 0 {
			return num(0)
		}
		if a*b < 0 {
			return errv(ErrNum)
		}
		return fin(math.Round(a/b) * b)
	})
	r["QUOTIENT"] = m2(1, func(a, b float64) Val {
		if b == 0 {
			return errv(ErrDiv)
		}
		return fin(math.Trunc(a / b))
	})
	r["EVEN"] = m1(func(x float64) float64 {
		v := 2 * math.Ceil(math.Abs(x)/2)
		return math.Copysign(v, x)
	})
	r["ODD"] = m1(func(x float64) float64 {
		v := math.Ceil(math.Abs(x))
		if math.Mod(v, 2) == 0 {
			v++
		}
		return math.Copysign(v, x)
	})
	r["ISEVEN"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		return boolean(math.Mod(math.Floor(math.Abs(x)), 2) == 0)
	}
	r["ISODD"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		return boolean(math.Mod(math.Floor(math.Abs(x)), 2) == 1)
	}
	r["COMBIN"] = m2(0, func(a, b float64) Val {
		a, b = math.Floor(a), math.Floor(b)
		if a < 0 || b < 0 || b > a {
			return errv(ErrNum)
		}
		return fin(math.Round(math.Exp(lg(a+1) - lg(b+1) - lg(a-b+1))))
	})
	r["PERMUT"] = m2(0, func(a, b float64) Val {
		a, b = math.Floor(a), math.Floor(b)
		if a < 0 || b < 0 || b > a {
			return errv(ErrNum)
		}
		return fin(math.Round(math.Exp(lg(a+1) - lg(a-b+1))))
	})
	r["GCD"] = func(e *Eval, n *node) Val { return gcdlcm(e, n, true) }
	r["LCM"] = func(e *Eval, n *node) Val { return gcdlcm(e, n, false) }
	r["SUMSQ"] = func(e *Eval, n *node) Val {
		xs, er := e.nums(n, 0)
		if er != "" {
			return errv(er)
		}
		t := 0.0
		for _, x := range xs {
			t += x * x
		}
		return num(t)
	}
	r["SUMPRODUCT"] = func(e *Eval, n *node) Val {
		var blocks [][]Val
		for i := range n.args {
			b, _, _ := e.rng(n, i)
			if len(blocks) > 0 && len(b) != len(blocks[0]) {
				return errv(ErrValue)
			}
			blocks = append(blocks, b)
		}
		if len(blocks) == 0 {
			return errv(ErrValue)
		}
		t := 0.0
		for i := range blocks[0] {
			p := 1.0
			for _, b := range blocks {
				if b[i].K == 'e' {
					return b[i]
				}
				if b[i].K == 'n' || b[i].K == 'b' {
					p *= b[i].N
				} else {
					p = 0
				}
			}
			t += p
		}
		return num(t)
	}
	r["COUNTBLANK"] = func(e *Eval, n *node) Val {
		vs, _, _ := e.rng(n, 0)
		c := 0
		for _, v := range vs {
			if v.K == 0 || (v.K == 's' && v.S == "") {
				c++
			}
		}
		return num(float64(c))
	}
	r["SUMIFS"] = func(e *Eval, n *node) Val { return ifs(e, n, "SUM", 0, 1) }
	r["COUNTIFS"] = func(e *Eval, n *node) Val { return ifs(e, n, "COUNT", -1, 0) }
	r["AVERAGEIFS"] = func(e *Eval, n *node) Val { return ifs(e, n, "AVG", 0, 1) }
	r["MAXIFS"] = func(e *Eval, n *node) Val { return ifs(e, n, "MAX", 0, 1) }
	r["MINIFS"] = func(e *Eval, n *node) Val { return ifs(e, n, "MIN", 0, 1) }
	r["AVERAGEIF"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		args := []*node{}
		if len(n.args) > 2 {
			args = append(args, n.args[2])
		} else {
			args = append(args, n.args[0])
		}
		args = append(args, n.args[0], n.args[1])
		return ifs(e, &node{args: args}, "AVG", 0, 1)
	}
	r["SUBTOTAL"] = func(e *Eval, n *node) Val {
		code, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		c := int(code) % 100
		names := map[int]string{1: "AVERAGE", 2: "COUNT", 3: "COUNTA", 4: "MAX", 5: "MIN", 6: "PRODUCT", 7: "STDEV", 8: "STDEVP", 9: "SUM", 10: "VAR", 11: "VARP"}
		nm, ok := names[c]
		if !ok {
			return errv(ErrValue)
		}
		return e.call(&node{k: 'f', s: nm, args: n.args[1:]})
	}
	r["ROMAN"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x < 0 || x > 3999 {
			return errv(ErrValue)
		}
		v := int(x)
		var b strings.Builder
		for _, p := range []struct {
			n int
			s string
		}{{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"}, {100, "C"}, {90, "XC"}, {50, "L"}, {40, "XL"}, {10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"}} {
			for v >= p.n {
				b.WriteString(p.s)
				v -= p.n
			}
		}
		return txt(b.String())
	}
	r["ARABIC"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		vals := map[rune]int{'I': 1, 'V': 5, 'X': 10, 'L': 50, 'C': 100, 'D': 500, 'M': 1000}
		t, prev := 0, 0
		for _, c := range reverse([]rune(strings.ToUpper(s))) {
			v, ok := vals[c]
			if !ok {
				return errv(ErrValue)
			}
			if v < prev {
				t -= v
			} else {
				t += v
				prev = v
			}
		}
		return num(float64(t))
	}
}

func reverse(r []rune) []rune {
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return r
}

func lg(x float64) float64 { v, _ := math.Lgamma(x); return v }

func gcdlcm(e *Eval, n *node, g bool) Val {
	xs, er := e.nums(n, 0)
	if er != "" {
		return errv(er)
	}
	if len(xs) == 0 {
		return errv(ErrValue)
	}
	acc := int64(0)
	if !g {
		acc = 1
	}
	for _, x := range xs {
		if x < 0 {
			return errv(ErrNum)
		}
		v := int64(x)
		if g {
			a, b := acc, v
			for b != 0 {
				a, b = b, a%b
			}
			acc = a
		} else {
			if v == 0 {
				return num(0)
			}
			a, b := acc, v
			for b != 0 {
				a, b = b, a%b
			}
			acc = acc / a * v
		}
	}
	return num(float64(acc))
}

// ifs is the family behind SUMIFS, COUNTIFS, AVERAGEIFS, MAXIFS and MINIFS. sumArg is the argument holding the values
// (-1 for none) and first is where the range and criterion pairs start.
func ifs(e *Eval, n *node, mode string, sumArg, first int) Val {
	if len(n.args) < first+2 || (len(n.args)-first)%2 != 0 {
		return errv(ErrValue)
	}
	var vals []Val
	if sumArg >= 0 {
		vals, _, _ = e.rng(n, sumArg)
	}
	var keep []bool
	size := -1
	for i := first; i < len(n.args); i += 2 {
		rg, _, _ := e.rng(n, i)
		crit := e.eval(n.args[i+1])
		if crit.K == 'e' {
			return crit
		}
		if size >= 0 && len(rg) != size {
			return errv(ErrValue)
		}
		if size < 0 {
			size = len(rg)
			keep = make([]bool, size)
			for j := range keep {
				keep[j] = true
			}
		}
		for j, v := range rg {
			if !matches(v, crit) {
				keep[j] = false
			}
		}
	}
	if sumArg >= 0 && len(vals) != size {
		return errv(ErrValue)
	}
	cnt, t := 0, 0.0
	mx, mn := math.Inf(-1), math.Inf(1)
	for j, k := range keep {
		if !k {
			continue
		}
		if sumArg < 0 {
			cnt++
			continue
		}
		if vals[j].K != 'n' {
			continue
		}
		cnt++
		t += vals[j].N
		mx, mn = math.Max(mx, vals[j].N), math.Min(mn, vals[j].N)
	}
	switch mode {
	case "COUNT":
		return num(float64(cnt))
	case "SUM":
		return num(t)
	case "AVG":
		if cnt == 0 {
			return errv(ErrDiv)
		}
		return num(t / float64(cnt))
	case "MAX":
		if cnt == 0 {
			return num(0)
		}
		return num(mx)
	}
	if cnt == 0 {
		return num(0)
	}
	return num(mn)
}

// ---- statistics ----

func variance(xs []float64, sample bool) (float64, bool) {
	n := float64(len(xs))
	if n == 0 || (sample && n < 2) {
		return 0, false
	}
	m := 0.0
	for _, x := range xs {
		m += x
	}
	m /= n
	s := 0.0
	for _, x := range xs {
		s += (x - m) * (x - m)
	}
	if sample {
		return s / (n - 1), true
	}
	return s / n, true
}

func registerStats() {
	r := registry
	vr := func(sample, root bool) fn {
		return func(e *Eval, n *node) Val {
			xs, er := e.nums(n, 0)
			if er != "" {
				return errv(er)
			}
			v, ok := variance(xs, sample)
			if !ok {
				return errv(ErrDiv)
			}
			if root {
				v = math.Sqrt(v)
			}
			return num(v)
		}
	}
	for _, k := range []string{"VAR", "VAR.S"} {
		r[k] = vr(true, false)
	}
	for _, k := range []string{"VARP", "VAR.P"} {
		r[k] = vr(false, false)
	}
	for _, k := range []string{"STDEV", "STDEV.S"} {
		r[k] = vr(true, true)
	}
	for _, k := range []string{"STDEVP", "STDEV.P"} {
		r[k] = vr(false, true)
	}
	r["AVERAGEA"] = func(e *Eval, n *node) Val {
		vs, er := e.flat(n.args, false)
		if er != "" {
			return errv(er)
		}
		if len(vs) == 0 {
			return errv(ErrDiv)
		}
		t := 0.0
		for _, v := range vs {
			if v.K == 'n' || v.K == 'b' {
				t += v.N
			}
		}
		return num(t / float64(len(vs)))
	}
	r["GEOMEAN"] = func(e *Eval, n *node) Val {
		xs, er := e.nums(n, 0)
		if er != "" || len(xs) == 0 {
			return errv(ErrNum)
		}
		t := 0.0
		for _, x := range xs {
			if x <= 0 {
				return errv(ErrNum)
			}
			t += math.Log(x)
		}
		return num(math.Exp(t / float64(len(xs))))
	}
	r["HARMEAN"] = func(e *Eval, n *node) Val {
		xs, er := e.nums(n, 0)
		if er != "" || len(xs) == 0 {
			return errv(ErrNum)
		}
		t := 0.0
		for _, x := range xs {
			if x <= 0 {
				return errv(ErrNum)
			}
			t += 1 / x
		}
		return num(float64(len(xs)) / t)
	}
	r["MODE"] = func(e *Eval, n *node) Val {
		xs, er := e.nums(n, 0)
		if er != "" {
			return errv(er)
		}
		cnt := map[float64]int{}
		best, bc := 0.0, 1
		for _, x := range xs {
			cnt[x]++
		}
		for _, x := range xs {
			if cnt[x] > bc {
				best, bc = x, cnt[x]
			}
		}
		if bc < 2 {
			return errv(ErrNA)
		}
		return num(best)
	}
	r["MODE.SNGL"] = r["MODE"]
	kth := func(large bool) fn {
		return func(e *Eval, n *node) Val {
			if len(n.args) < 2 {
				return errv(ErrValue)
			}
			vs, _, _ := e.rng(n, 0)
			var f []float64
			for _, v := range vs {
				if v.K == 'e' {
					return v
				}
				if v.K == 'n' {
					f = append(f, v.N)
				}
			}
			k, er := e.fnum(n, 1)
			if er != "" {
				return errv(er)
			}
			if int(k) < 1 || int(k) > len(f) {
				return errv(ErrNum)
			}
			sort.Float64s(f)
			if large {
				return num(f[len(f)-int(k)])
			}
			return num(f[int(k)-1])
		}
	}
	r["LARGE"] = kth(true)
	r["SMALL"] = kth(false)
	pct := func(e *Eval, n *node, p float64, exc bool) Val {
		vs, _, _ := e.rng(n, 0)
		var f []float64
		for _, v := range vs {
			if v.K == 'e' {
				return v
			}
			if v.K == 'n' {
				f = append(f, v.N)
			}
		}
		if len(f) == 0 || p < 0 || p > 1 {
			return errv(ErrNum)
		}
		sort.Float64s(f)
		var pos float64
		if exc {
			pos = p*float64(len(f)+1) - 1
			if pos < 0 || pos > float64(len(f)-1) {
				return errv(ErrNum)
			}
		} else {
			pos = p * float64(len(f)-1)
		}
		lo := int(math.Floor(pos))
		hi := min(lo+1, len(f)-1)
		return num(f[lo] + (pos-float64(lo))*(f[hi]-f[lo]))
	}
	pc := func(exc bool) fn {
		return func(e *Eval, n *node) Val {
			p, er := e.fnum(n, 1)
			if er != "" {
				return errv(er)
			}
			return pct(e, n, p, exc)
		}
	}
	r["PERCENTILE"], r["PERCENTILE.INC"], r["PERCENTILE.EXC"] = pc(false), pc(false), pc(true)
	qt := func(exc bool) fn {
		return func(e *Eval, n *node) Val {
			q, er := e.fnum(n, 1)
			if er != "" || q < 0 || q > 4 || q != math.Floor(q) {
				return errv(ErrNum)
			}
			return pct(e, n, q/4, exc)
		}
	}
	r["QUARTILE"], r["QUARTILE.INC"], r["QUARTILE.EXC"] = qt(false), qt(false), qt(true)
	r["RANK"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		vs, _, _ := e.rng(n, 1)
		asc := false
		if len(n.args) > 2 {
			a, er := e.fnum(n, 2)
			if er != "" {
				return errv(er)
			}
			asc = a != 0
		}
		rank, found := 1, false
		for _, v := range vs {
			if v.K != 'n' {
				continue
			}
			if v.N == x {
				found = true
			}
			if (asc && v.N < x) || (!asc && v.N > x) {
				rank++
			}
		}
		if !found {
			return errv(ErrNA)
		}
		return num(float64(rank))
	}
	r["RANK.EQ"] = r["RANK"]
	pairs := func(e *Eval, n *node) (xs, ys []float64, er string) {
		a, _, _ := e.rng(n, 0)
		b, _, _ := e.rng(n, 1)
		if len(a) != len(b) {
			return nil, nil, ErrNA
		}
		for i := range a {
			if a[i].K == 'e' {
				return nil, nil, a[i].S
			}
			if b[i].K == 'e' {
				return nil, nil, b[i].S
			}
			if a[i].K == 'n' && b[i].K == 'n' {
				xs, ys = append(xs, a[i].N), append(ys, b[i].N)
			}
		}
		if len(xs) < 2 {
			return nil, nil, ErrDiv
		}
		return xs, ys, ""
	}
	reg := func(kind string) fn {
		return func(e *Eval, n *node) Val {
			ys, xs, er := pairs(e, n)
			if kind == "FORECAST" {
				// FORECAST(x, known_y, known_x) keeps its own order
				if len(n.args) < 3 {
					return errv(ErrValue)
				}
				ys, xs, er = pairs(&Eval{g: e.g, memo: e.memo, stack: e.stack, asts: e.asts}, &node{args: n.args[1:]})
			}
			if er != "" {
				return errv(er)
			}
			// for SLOPE/INTERCEPT/RSQ/CORREL the first range is y and the second x, except CORREL which is symmetric
			mx, my := 0.0, 0.0
			for i := range xs {
				mx += xs[i]
				my += ys[i]
			}
			cnt := float64(len(xs))
			mx /= cnt
			my /= cnt
			sxy, sxx, syy := 0.0, 0.0, 0.0
			for i := range xs {
				sxy += (xs[i] - mx) * (ys[i] - my)
				sxx += (xs[i] - mx) * (xs[i] - mx)
				syy += (ys[i] - my) * (ys[i] - my)
			}
			if sxx == 0 || (kind == "CORREL" || kind == "RSQ") && syy == 0 {
				return errv(ErrDiv)
			}
			sl := sxy / sxx
			switch kind {
			case "SLOPE":
				return num(sl)
			case "INTERCEPT":
				return num(my - sl*mx)
			case "CORREL":
				return num(sxy / math.Sqrt(sxx*syy))
			case "RSQ":
				return num(sxy * sxy / (sxx * syy))
			}
			x, er := e.fnum(n, 0)
			if er != "" {
				return errv(er)
			}
			return num(my - sl*mx + sl*x)
		}
	}
	for _, k := range []string{"SLOPE", "INTERCEPT", "CORREL", "RSQ", "FORECAST"} {
		r[k] = reg(k)
	}
	r["PEARSON"] = r["CORREL"]
	r["COUNTUNIQUE"] = func(e *Eval, n *node) Val {
		vs, er := e.flat(n.args, false)
		if er != "" {
			return errv(er)
		}
		seen := map[string]bool{}
		for _, v := range vs {
			seen[string(v.K)+v.Text()] = true
		}
		return num(float64(len(seen)))
	}
}

// ---- text ----

func registerText() {
	r := registry
	r["EXACT"] = func(e *Eval, n *node) Val {
		a, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := e.fstr(n, 1)
		if er != "" {
			return errv(er)
		}
		return boolean(a == b)
	}
	find := func(ci bool) fn {
		return func(e *Eval, n *node) Val {
			what, er := e.fstr(n, 0)
			if er != "" {
				return errv(er)
			}
			in, er := e.fstr(n, 1)
			if er != "" {
				return errv(er)
			}
			st, er := e.fnumDef(n, 2, 1)
			if er != "" {
				return errv(er)
			}
			hay := []rune(in)
			if int(st) < 1 || int(st) > len(hay)+1 {
				return errv(ErrValue)
			}
			sub := string(hay[int(st)-1:])
			if ci {
				if strings.ContainsAny(what, "*?") {
					re := regexp.MustCompile("(?is)" + wildToRE(what))
					loc := re.FindStringIndex(sub)
					if loc == nil {
						return errv(ErrValue)
					}
					return num(float64(len([]rune(sub[:loc[0]])) + int(st)))
				}
				sub, what = strings.ToLower(sub), strings.ToLower(what)
			}
			i := strings.Index(sub, what)
			if i < 0 {
				return errv(ErrValue)
			}
			return num(float64(len([]rune(sub[:i])) + int(st)))
		}
	}
	r["FIND"], r["SEARCH"] = find(false), find(true)
	r["SUBSTITUTE"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		old, er := e.fstr(n, 1)
		if er != "" {
			return errv(er)
		}
		nw, er := e.fstr(n, 2)
		if er != "" {
			return errv(er)
		}
		if old == "" {
			return txt(s)
		}
		if len(n.args) > 3 {
			k, er := e.fnum(n, 3)
			if er != "" || k < 1 {
				return errv(ErrValue)
			}
			idx, from := 0, 0
			for i := 0; i < int(k); i++ {
				j := strings.Index(s[from:], old)
				if j < 0 {
					return txt(s)
				}
				idx = from + j
				from = idx + len(old)
			}
			return txt(s[:idx] + nw + s[idx+len(old):])
		}
		return txt(strings.ReplaceAll(s, old, nw))
	}
	r["REPLACE"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		st, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		ln, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		nw, er := e.fstr(n, 3)
		if er != "" {
			return errv(er)
		}
		rs := []rune(s)
		if st < 1 || ln < 0 {
			return errv(ErrValue)
		}
		a := min(int(st)-1, len(rs))
		b := min(a+int(ln), len(rs))
		return txt(string(rs[:a]) + nw + string(rs[b:]))
	}
	r["REPT"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		k, er := e.fnum(n, 1)
		if er != "" || k < 0 || float64(len(s))*k > 100000 {
			return errv(ErrValue)
		}
		return txt(strings.Repeat(s, int(k)))
	}
	r["PROPER"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		out := []rune(strings.ToLower(s))
		up := true
		for i, c := range out {
			if unicode.IsLetter(c) {
				if up {
					out[i] = unicode.ToUpper(c)
				}
				up = false
			} else {
				up = true
			}
		}
		return txt(string(out))
	}
	r["CLEAN"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		return txt(strings.Map(func(c rune) rune {
			if c < 32 {
				return -1
			}
			return c
		}, s))
	}
	r["VALUE"] = func(e *Eval, n *node) Val {
		v, ok := e.sc(n, 0)
		if !ok {
			return errv(ErrValue)
		}
		if v.K == 'e' || v.K == 'n' {
			return v
		}
		s := strings.TrimSpace(strings.NewReplacer(",", "", "$", "").Replace(v.Text()))
		if strings.HasSuffix(s, "%") {
			if f, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64); err == nil {
				return num(f / 100)
			}
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return num(f)
		}
		if d, ok := parseDateIn(s, e.locale()); ok {
			return num(d)
		}
		return errv(ErrValue)
	}
	r["T"] = func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		if v.K == 's' {
			return v
		}
		if v.K == 'e' {
			return v
		}
		return txt("")
	}
	r["N"] = func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		switch v.K {
		case 'n', 'b':
			return num(v.N)
		case 'e':
			return v
		}
		return num(0)
	}
	r["CHAR"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x < 1 || x > 1114111 {
			return errv(ErrValue)
		}
		return txt(string(rune(int(x))))
	}
	r["UNICHAR"] = r["CHAR"]
	code := func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" || s == "" {
			return errv(ErrValue)
		}
		return num(float64([]rune(s)[0]))
	}
	r["CODE"], r["UNICODE"] = code, code
	r["TEXTJOIN"] = func(e *Eval, n *node) Val {
		d, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		skip, er := e.eval(n.args[min(1, len(n.args)-1)]).truth()
		if er != "" {
			return errv(er)
		}
		var parts []string
		for i := 2; i < len(n.args); i++ {
			vs, _, _ := e.rng(n, i)
			for _, v := range vs {
				if v.K == 'e' {
					return v
				}
				if skip && (v.K == 0 || v.Text() == "") {
					continue
				}
				parts = append(parts, v.Text())
			}
		}
		return txt(strings.Join(parts, d))
	}
	r["JOIN"] = func(e *Eval, n *node) Val {
		d, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		var parts []string
		for i := 1; i < len(n.args); i++ {
			vs, _, _ := e.rng(n, i)
			for _, v := range vs {
				if v.K == 'e' {
					return v
				}
				if v.K != 0 {
					parts = append(parts, v.Text())
				}
			}
		}
		return txt(strings.Join(parts, d))
	}
	re := func(e *Eval, n *node) (string, *regexp.Regexp, string) {
		s, er := e.fstr(n, 0)
		if er != "" {
			return "", nil, er
		}
		p, er := e.fstr(n, 1)
		if er != "" {
			return "", nil, er
		}
		c, err := regexp.Compile(p)
		if err != nil {
			return "", nil, ErrValue
		}
		return s, c, ""
	}
	r["REGEXMATCH"] = func(e *Eval, n *node) Val {
		s, c, er := re(e, n)
		if er != "" {
			return errv(er)
		}
		return boolean(c.MatchString(s))
	}
	r["REGEXEXTRACT"] = func(e *Eval, n *node) Val {
		s, c, er := re(e, n)
		if er != "" {
			return errv(er)
		}
		m := c.FindStringSubmatch(s)
		if m == nil {
			return errv(ErrNA)
		}
		if len(m) > 1 {
			return txt(m[1])
		}
		return txt(m[0])
	}
	r["REGEXREPLACE"] = func(e *Eval, n *node) Val {
		s, c, er := re(e, n)
		if er != "" {
			return errv(er)
		}
		rep, er := e.fstr(n, 2)
		if er != "" {
			return errv(er)
		}
		rep = regexp.MustCompile(`\$(\d)`).ReplaceAllString(rep, "${$1}")
		return txt(c.ReplaceAllString(s, rep))
	}
	r["TEXT"] = func(e *Eval, n *node) Val {
		v, ok := e.sc(n, 0)
		f, er := e.fstr(n, 1)
		if !ok || er != "" {
			return errv(ErrValue)
		}
		if v.K == 'e' {
			return v
		}
		if v.K != 'n' && v.K != 'b' {
			x, er := v.number()
			if er != "" {
				return txt(v.Text())
			}
			v = num(x)
		}
		if ld := localeOf(e.locale()); ld != nil {
			t, _ := FormatNumberIn(f, v.N, e.locale())
			return txt(t)
		}
		return txt(formatText(v.N, f))
	}
	r["DOLLAR"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		d, er := e.fnumDef(n, 1, 2)
		if er != "" {
			return errv(er)
		}
		return txt(group(x, int(d), true, "$", ""))
	}
	r["FIXED"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		d, er := e.fnumDef(n, 1, 2)
		if er != "" {
			return errv(er)
		}
		nc := false
		if len(n.args) > 2 {
			nc, _ = e.eval(n.args[2]).truth()
		}
		return txt(group(x, int(d), !nc, "", ""))
	}
	r["ISEMAIL"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		return boolean(regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]{2,}$`).MatchString(s))
	}
	r["ISURL"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		return boolean(regexp.MustCompile(`^(https?|ftp)://[^\s/$.?#][^\s]*$`).MatchString(s))
	}
	r["HYPERLINK"] = func(e *Eval, n *node) Val {
		u, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		if len(n.args) > 1 {
			l, er := e.fstr(n, 1)
			if er != "" {
				return errv(er)
			}
			return txt(l)
		}
		return txt(u)
	}
}

func wildToRE(w string) string {
	var b strings.Builder
	for _, c := range w {
		switch c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}

// formatText is TEXT(): dates by their letters, numbers by their digits.
func formatText(x float64, f string) string {
	lf := strings.ToLower(f)
	if strings.ContainsAny(lf, "ymdh") && !strings.ContainsAny(lf, "0#") {
		t := serialTime(x)
		rep := strings.NewReplacer("yyyy", "2006", "yy", "06", "mmmm", "January", "mmm", "Jan", "mm", "01", "dddd", "Monday", "ddd", "Mon", "dd", "02", "hh", "15", "ss", "05")
		lay := lf
		// minutes after hours are mm too
		lay = strings.ReplaceAll(lay, "hh:mm", "hh:04")
		lay = rep.Replace(lay)
		lay = strings.NewReplacer("m", "1", "d", "2").Replace(lay)
		return t.Format(lay)
	}
	pct := strings.HasSuffix(f, "%")
	core := strings.TrimSuffix(f, "%")
	pre := ""
	if strings.HasPrefix(core, "$") {
		pre, core = "$", core[1:]
	}
	dec := 0
	if i := strings.Index(core, "."); i >= 0 {
		dec = len(core) - i - 1
	}
	if pct {
		x *= 100
	}
	if strings.Count(core, "0")+strings.Count(core, "#") == 0 {
		return f
	}
	post := ""
	if pct {
		post = "%"
	}
	return group(x, dec, strings.Contains(core, ","), pre, post)
}

// ---- logic and information ----

func registerLogic() {
	r := registry
	r["IFS"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 || len(n.args)%2 != 0 {
			return errv(ErrValue)
		}
		for i := 0; i < len(n.args); i += 2 {
			c, er := e.eval(n.args[i]).truth()
			if er != "" {
				return errv(er)
			}
			if c {
				return e.eval(n.args[i+1])
			}
		}
		return errv(ErrNA)
	}
	r["SWITCH"] = func(e *Eval, n *node) Val {
		if len(n.args) < 3 {
			return errv(ErrValue)
		}
		x := e.eval(n.args[0])
		if x.K == 'e' {
			return x
		}
		i := 1
		for ; i+1 < len(n.args); i += 2 {
			c := e.eval(n.args[i])
			if c.K == x.K && compare(c, x) == 0 {
				return e.eval(n.args[i+1])
			}
		}
		if i < len(n.args) {
			return e.eval(n.args[i])
		}
		return errv(ErrNA)
	}
	r["XOR"] = func(e *Eval, n *node) Val {
		vs, er := e.flat(n.args, false)
		if er != "" {
			return errv(er)
		}
		t := false
		for _, v := range vs {
			b, er := v.truth()
			if er != "" {
				return errv(er)
			}
			t = t != b
		}
		return boolean(t)
	}
	r["IFNA"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		v := e.eval(n.args[0])
		if v.K == 'e' && v.S == ErrNA {
			return e.eval(n.args[1])
		}
		return v
	}
	r["TRUE"] = func(e *Eval, n *node) Val { return boolean(true) }
	r["FALSE"] = func(e *Eval, n *node) Val { return boolean(false) }
	r["NA"] = func(e *Eval, n *node) Val { return errv(ErrNA) }
	is := func(f func(Val) bool) fn {
		return func(e *Eval, n *node) Val {
			v, ok := e.sc(n, 0)
			if !ok {
				return errv(ErrValue)
			}
			return boolean(f(v))
		}
	}
	r["ISERROR"] = is(func(v Val) bool { return v.K == 'e' })
	r["ISERR"] = is(func(v Val) bool { return v.K == 'e' && v.S != ErrNA })
	r["ISNA"] = is(func(v Val) bool { return v.K == 'e' && v.S == ErrNA })
	r["ISLOGICAL"] = is(func(v Val) bool { return v.K == 'b' })
	r["ISNONTEXT"] = is(func(v Val) bool { return v.K != 's' })
	r["ISREF"] = func(e *Eval, n *node) Val {
		return boolean(len(n.args) > 0 && (n.args[0].k == 'r' || n.args[0].k == 'g'))
	}
	r["ERROR.TYPE"] = func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		codes := map[string]float64{ErrNum: 6, ErrDiv: 2, ErrValue: 3, ErrRef: 4, ErrName: 5, ErrNA: 7, ErrParse: 8, ErrCirc: 9}
		if c, ok := codes[v.S]; ok && v.K == 'e' {
			return num(c)
		}
		return errv(ErrNA)
	}
	r["TYPE"] = func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		return num(map[byte]float64{'n': 1, 's': 2, 'b': 4, 'e': 16, 0: 1}[v.K])
	}
	r["CHOOSE"] = func(e *Eval, n *node) Val {
		i, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		k := int(i)
		if k < 1 || k >= len(n.args) {
			return errv(ErrValue)
		}
		return e.eval(n.args[k])
	}
}

// ---- dates ----

var epoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

func serialTime(x float64) time.Time {
	d := math.Floor(x)
	frac := x - d
	return epoch.AddDate(0, 0, int(d)).Add(time.Duration(math.Round(frac*86400)) * time.Second)
}

func serial(t time.Time) float64 {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	days := math.Round(d.Sub(epoch).Hours() / 24)
	return days + float64(t.Hour()*3600+t.Minute()*60+t.Second())/86400
}

func parseDate(s string) (float64, bool) { return parseDateIn(s, "") }

var numericDateRE = regexp.MustCompile(`^(\d{1,4})[./\-](\d{1,2})[./\-](\d{1,4})\.?$`)

// parseDateIn reads a date the way the sheet's locale writes it: 31.12.2026 in de-DE, 31/12/2026 in en-GB, 2026/12/31 in
// ja-JP, and a month written out in the locale's own words.
func parseDateIn(s, locale string) (float64, bool) {
	if ld := localeOf(locale); ld != nil {
		t := strings.TrimSpace(s)
		if m := numericDateRE.FindStringSubmatch(t); m != nil {
			var y, mo, d int
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			c, _ := strconv.Atoi(m[3])
			switch ld.Order {
			case "DMY":
				d, mo, y = a, b, c
			case "YMD":
				y, mo, d = a, b, c
			default:
				mo, d, y = a, b, c
			}
			if y < 100 {
				y += 2000
			}
			if mo >= 1 && mo <= 12 && d >= 1 && d <= 31 && (len(m[1]) == 4 || len(m[3]) == 4 || len(m[3]) == 2) {
				if dt := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC); dt.Day() == d {
					return serial(dt), true
				}
			}
		}
		// a month in the locale's words, longest first so "März" is not read as "Mär"
		for i := 11; i >= 0; i-- {
			for _, w := range []string{ld.Months[i], ld.MonthsShort[i]} {
				if w != "" && strings.Contains(strings.ToLower(t), strings.ToLower(w)) {
					idx := strings.Index(strings.ToLower(t), strings.ToLower(w))
					en := monthNames[i]
					return parseDate(t[:idx] + en + t[idx+len(w):])
				}
			}
		}
	}
	for _, l := range []string{"2006-01-02", "2006-01-02 15:04:05", "2006-01-02 15:04", "1/2/2006", "01/02/2006", "January 2, 2006", "Jan 2, 2006", "2 Jan 2006", "2 January 2006", "15:04:05", "15:04"} {
		if t, err := time.Parse(l, strings.TrimSpace(s)); err == nil {
			if strings.HasPrefix(l, "15") {
				return float64(t.Hour()*3600+t.Minute()*60+t.Second()) / 86400, true
			}
			return serial(t), true
		}
	}
	return 0, false
}

func registerDate() {
	r := registry
	r["TODAY"] = func(e *Eval, n *node) Val { return num(math.Floor(serial(e.now()))) }
	r["NOW"] = func(e *Eval, n *node) Val { return num(serial(e.now())) }
	r["DATE"] = func(e *Eval, n *node) Val {
		y, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		m, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		d, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		t := time.Date(int(y), time.Month(int(m)), int(d), 0, 0, 0, 0, time.UTC)
		return num(serial(t))
	}
	r["TIME"] = func(e *Eval, n *node) Val {
		h, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		m, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		s, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		x := (h*3600 + m*60 + s) / 86400
		return num(x - math.Floor(x))
	}
	part := func(f func(t time.Time) int) fn {
		return func(e *Eval, n *node) Val {
			x, er := dateArg(e, n, 0)
			if er != "" {
				return errv(er)
			}
			return num(float64(f(serialTime(x))))
		}
	}
	r["YEAR"] = part(func(t time.Time) int { return t.Year() })
	r["MONTH"] = part(func(t time.Time) int { return int(t.Month()) })
	r["DAY"] = part(func(t time.Time) int { return t.Day() })
	r["HOUR"] = part(func(t time.Time) int { return t.Hour() })
	r["MINUTE"] = part(func(t time.Time) int { return t.Minute() })
	r["SECOND"] = part(func(t time.Time) int { return t.Second() })
	r["ISOWEEKNUM"] = part(func(t time.Time) int { _, w := t.ISOWeek(); return w })
	r["WEEKNUM"] = part(func(t time.Time) int {
		jan1 := time.Date(t.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		return (t.YearDay()+int(jan1.Weekday())-1)/7 + 1
	})
	r["WEEKDAY"] = func(e *Eval, n *node) Val {
		x, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		ty, er := e.fnumDef(n, 1, 1)
		if er != "" {
			return errv(er)
		}
		w := int(serialTime(x).Weekday()) // Sunday 0
		switch int(ty) {
		case 1:
			return num(float64(w + 1))
		case 2:
			return num(float64((w+6)%7 + 1))
		case 3:
			return num(float64((w + 6) % 7))
		}
		return errv(ErrNum)
	}
	r["DATEVALUE"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		d, ok := parseDateIn(s, e.locale())
		if !ok {
			return errv(ErrValue)
		}
		return num(math.Floor(d))
	}
	r["TIMEVALUE"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		d, ok := parseDate(s)
		if !ok {
			return errv(ErrValue)
		}
		return num(d - math.Floor(d))
	}
	r["EDATE"] = func(e *Eval, n *node) Val {
		x, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		k, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		return num(serial(addMonths(serialTime(x), int(k))))
	}
	r["EOMONTH"] = func(e *Eval, n *node) Val {
		x, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		k, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		t := serialTime(x)
		t = time.Date(t.Year(), t.Month()+time.Month(int(k))+1, 0, 0, 0, 0, 0, time.UTC)
		return num(serial(t))
	}
	r["DAYS"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		return num(math.Floor(a) - math.Floor(b))
	}
	r["DAYS360"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		s, t := serialTime(a), serialTime(b)
		d1, d2 := s.Day(), t.Day()
		if d1 == 31 {
			d1 = 30
		}
		if d2 == 31 && d1 >= 30 {
			d2 = 30
		}
		return num(float64((t.Year()-s.Year())*360 + (int(t.Month())-int(s.Month()))*30 + d2 - d1))
	}
	r["DATEDIF"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		u, er := e.fstr(n, 2)
		if er != "" {
			return errv(er)
		}
		s, t := serialTime(a), serialTime(b)
		if t.Before(s) {
			return errv(ErrNum)
		}
		months := (t.Year()-s.Year())*12 + int(t.Month()) - int(s.Month())
		if t.Day() < s.Day() {
			months--
		}
		switch strings.ToUpper(u) {
		case "D":
			return num(math.Floor(b) - math.Floor(a))
		case "M":
			return num(float64(months))
		case "Y":
			return num(float64(months / 12))
		case "MD":
			d := t.Day() - s.Day()
			if d < 0 {
				d += time.Date(t.Year(), t.Month(), 0, 0, 0, 0, 0, time.UTC).Day()
			}
			return num(float64(d))
		case "YM":
			return num(float64(months % 12))
		case "YD":
			ys := time.Date(t.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.UTC)
			if ys.After(t) {
				ys = ys.AddDate(-1, 0, 0)
			}
			return num(math.Floor(serial(t) - serial(ys)))
		}
		return errv(ErrNum)
	}
	r["YEARFRAC"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		basis, er := e.fnumDef(n, 2, 0)
		if er != "" {
			return errv(er)
		}
		if a > b {
			a, b = b, a
		}
		switch int(basis) {
		case 0, 4:
			s, t := serialTime(a), serialTime(b)
			d1, d2 := s.Day(), t.Day()
			if d1 == 31 {
				d1 = 30
			}
			if d2 == 31 && d1 >= 30 {
				d2 = 30
			}
			return num(float64((t.Year()-s.Year())*360+(int(t.Month())-int(s.Month()))*30+d2-d1) / 360)
		case 2:
			return num((b - a) / 360)
		case 3:
			return num((b - a) / 365)
		}
		return num((b - a) / 365.25)
	}
	nw := func(e *Eval, n *node, a, b float64) (map[int]bool, string) {
		hol := map[int]bool{}
		if len(n.args) > 2 {
			vs, _, _ := e.rng(n, 2)
			for _, v := range vs {
				if v.K == 'n' {
					hol[int(math.Floor(v.N))] = true
				}
			}
		}
		return hol, ""
	}
	r["NETWORKDAYS"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		hol, _ := nw(e, n, a, b)
		sign := 1.0
		if a > b {
			a, b, sign = b, a, -1
		}
		c := 0
		for d := int(math.Floor(a)); d <= int(math.Floor(b)); d++ {
			wd := serialTime(float64(d)).Weekday()
			if wd != time.Saturday && wd != time.Sunday && !hol[d] {
				c++
			}
		}
		return num(sign * float64(c))
	}
	r["WORKDAY"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		k, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		hol, _ := nw(e, n, a, a)
		step := 1
		if k < 0 {
			step = -1
		}
		d := int(math.Floor(a))
		for left := int(math.Abs(k)); left > 0; {
			d += step
			wd := serialTime(float64(d)).Weekday()
			if wd != time.Saturday && wd != time.Sunday && !hol[d] {
				left--
			}
		}
		return num(float64(d))
	}
}

func addMonths(t time.Time, k int) time.Time {
	y, m, d := t.Year(), int(t.Month())+k, t.Day()
	r := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(r.Year(), r.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(r.Year(), r.Month(), min(d, last), 0, 0, 0, 0, time.UTC)
}

// dateArg reads an argument as a date serial, taking a date written as text too.
func dateArg(e *Eval, n *node, i int) (float64, string) {
	if i >= len(n.args) {
		return 0, ErrValue
	}
	v := e.eval(n.args[i])
	if v.K == 's' {
		if d, ok := parseDate(v.S); ok {
			return d, ""
		}
	}
	return v.number()
}

// ---- lookup ----

func registerLookup() {
	r := registry
	idx := func(e *Eval, n *node, i int) (tbl []Val, rows, cols int) {
		return e.rng(n, i)
	}
	r["HLOOKUP"] = func(e *Eval, n *node) Val {
		if len(n.args) < 3 {
			return errv(ErrValue)
		}
		key := e.eval(n.args[0])
		if key.K == 'e' {
			return key
		}
		tbl, rows, cols := idx(e, n, 1)
		ri, er := e.fnum(n, 2)
		if er != "" || int(ri) < 1 || int(ri) > rows {
			return errv(ErrRef)
		}
		exact := false
		if len(n.args) > 3 {
			b, _ := e.eval(n.args[3]).truth()
			exact = !b
		}
		hit := -1
		for c := 0; c < cols; c++ {
			v := tbl[c]
			if exact {
				if v.K == key.K && compare(v, key) == 0 {
					hit = c
					break
				}
			} else if v.K == key.K && compare(v, key) <= 0 {
				hit = c
			}
		}
		if hit < 0 {
			return errv(ErrNA)
		}
		return tbl[(int(ri)-1)*cols+hit]
	}
	r["INDEX"] = func(e *Eval, n *node) Val {
		tbl, rows, cols := idx(e, n, 0)
		ri, er := e.fnumDef(n, 1, 0)
		if er != "" {
			return errv(er)
		}
		ci, er := e.fnumDef(n, 2, 0)
		if er != "" {
			return errv(er)
		}
		if rows == 1 && len(n.args) == 2 { // a single row indexed by one number
			ri, ci = 1, ri
		}
		if ri < 1 {
			ri = 1
		}
		if ci < 1 {
			ci = 1
		}
		if int(ri) > rows || int(ci) > cols {
			return errv(ErrRef)
		}
		return tbl[(int(ri)-1)*cols+int(ci)-1]
	}
	match := func(e *Eval, key Val, hay []Val, mode int) int {
		hit := -1
		for i, v := range hay {
			switch {
			case mode == 0:
				if key.K == 's' && strings.ContainsAny(key.S, "*?") {
					if v.K == 's' && regexp.MustCompile("(?is)^"+wildToRE(key.S)+"$").MatchString(v.S) {
						return i
					}
				} else if v.K == key.K && compare(v, key) == 0 {
					return i
				}
			case mode == 1:
				if v.K == key.K && compare(v, key) <= 0 {
					hit = i
				}
			default:
				if v.K == key.K && compare(v, key) >= 0 {
					hit = i
				}
			}
		}
		return hit
	}
	r["MATCH"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		key := e.eval(n.args[0])
		if key.K == 'e' {
			return key
		}
		hay, _, _ := e.rng(n, 1)
		mt, er := e.fnumDef(n, 2, 1)
		if er != "" {
			return errv(er)
		}
		m := 1
		if mt == 0 {
			m = 0
		} else if mt < 0 {
			m = -1
		}
		i := match(e, key, hay, m)
		if i < 0 {
			return errv(ErrNA)
		}
		return num(float64(i + 1))
	}
	r["XMATCH"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		key := e.eval(n.args[0])
		hay, _, _ := e.rng(n, 1)
		mt, _ := e.fnumDef(n, 2, 0)
		i := xfind(e, key, hay, int(mt), n, 3)
		if i < 0 {
			return errv(ErrNA)
		}
		return num(float64(i + 1))
	}
	r["XLOOKUP"] = func(e *Eval, n *node) Val {
		if len(n.args) < 3 {
			return errv(ErrValue)
		}
		key := e.eval(n.args[0])
		if key.K == 'e' {
			return key
		}
		hay, _, _ := e.rng(n, 1)
		out, orows, ocols := e.rng(n, 2)
		mt, _ := e.fnumDef(n, 4, 0)
		i := xfind(e, key, hay, int(mt), n, 5)
		if i < 0 {
			if len(n.args) > 3 {
				return e.eval(n.args[3])
			}
			return errv(ErrNA)
		}
		if orows == 1 || ocols == 1 {
			if i < len(out) {
				return out[i]
			}
			return errv(ErrRef)
		}
		return errv(ErrValue)
	}
	r["LOOKUP"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 {
			return errv(ErrValue)
		}
		key := e.eval(n.args[0])
		hay, _, _ := e.rng(n, 1)
		out := hay
		if len(n.args) > 2 {
			out, _, _ = e.rng(n, 2)
		}
		i := match(e, key, hay, 1)
		if i < 0 || i >= len(out) {
			return errv(ErrNA)
		}
		return out[i]
	}
	r["ROW"] = func(e *Eval, n *node) Val {
		if len(n.args) == 0 || (n.args[0].k != 'r' && n.args[0].k != 'g') {
			return errv(ErrValue)
		}
		row, _, _ := ParseAddr(n.args[0].r1)
		return num(float64(row + 1))
	}
	r["COLUMN"] = func(e *Eval, n *node) Val {
		if len(n.args) == 0 || (n.args[0].k != 'r' && n.args[0].k != 'g') {
			return errv(ErrValue)
		}
		_, c, _ := ParseAddr(n.args[0].r1)
		return num(float64(c + 1))
	}
	r["ROWS"] = func(e *Eval, n *node) Val { _, rows, _ := e.rng(n, 0); return num(float64(rows)) }
	r["COLUMNS"] = func(e *Eval, n *node) Val { _, _, cols := e.rng(n, 0); return num(float64(cols)) }
	r["ADDRESS"] = func(e *Eval, n *node) Val {
		row, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		col, er := e.fnum(n, 1)
		if er != "" || row < 1 || col < 1 {
			return errv(ErrValue)
		}
		ab, _ := e.fnumDef(n, 2, 1)
		c, rr := ColName(int(col)-1), strconv.Itoa(int(row))
		switch int(ab) {
		case 2:
			return txt(c + "$" + rr)
		case 3:
			return txt("$" + c + rr)
		case 4:
			return txt(c + rr)
		}
		return txt("$" + c + "$" + rr)
	}
	r["INDIRECT"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "$", ""))
		ev := e
		if i := strings.LastIndexByte(s, '!'); i > 0 { // Tab!A1
			name := strings.Trim(s[:i], "'")
			t := e.tabs.root.ByName(name)
			if t == nil {
				return errv(ErrRef)
			}
			ev, s = e.tabs.eval(t), s[i+1:]
		}
		if _, _, ok := ParseAddr(s); !ok {
			return errv(ErrRef)
		}
		return ev.Cell(s)
	}
}

// xfind is the search behind XLOOKUP and XMATCH: mode 0 exact, -1 exact or next smaller, 1 exact or next larger, 2 wildcard;
// the search mode in argument si picks first to last (1), last to first (-1).
func xfind(e *Eval, key Val, hay []Val, mode int, n *node, si int) int {
	rev := false
	if si < len(n.args) {
		s, _ := e.fnum(n, si)
		rev = s < 0
	}
	order := make([]int, len(hay))
	for i := range order {
		order[i] = i
		if rev {
			order[i] = len(hay) - 1 - i
		}
	}
	for _, i := range order {
		v := hay[i]
		if mode == 2 && key.K == 's' {
			if v.K == 's' && regexp.MustCompile("(?is)^"+wildToRE(key.S)+"$").MatchString(v.S) {
				return i
			}
		} else if v.K == key.K && compare(v, key) == 0 {
			return i
		}
	}
	if mode == 0 || mode == 2 {
		return -1
	}
	best := -1
	for i, v := range hay {
		if v.K != key.K {
			continue
		}
		c := compare(v, key)
		if mode < 0 && c < 0 && (best < 0 || compare(v, hay[best]) > 0) {
			best = i
		}
		if mode > 0 && c > 0 && (best < 0 || compare(v, hay[best]) < 0) {
			best = i
		}
	}
	return best
}

// ---- financial ----

func registerFinance() {
	r := registry
	pmtF := func(rate, nper, pv, fv, typ float64) float64 {
		if rate == 0 {
			return -(pv + fv) / nper
		}
		p := math.Pow(1+rate, nper)
		return -(rate * (pv*p + fv)) / ((1 + rate*typ) * (p - 1))
	}
	five := func(e *Eval, n *node, defs ...float64) ([]float64, string) {
		out := make([]float64, len(defs))
		for i := range defs {
			x, er := e.fnumDef(n, i, defs[i])
			if er != "" {
				return nil, er
			}
			out[i] = x
		}
		return out, ""
	}
	r["PMT"] = func(e *Eval, n *node) Val {
		a, er := five(e, n, 0, 0, 0, 0, 0)
		if er != "" || len(n.args) < 3 {
			return errv(ErrValue)
		}
		return fin(pmtF(a[0], a[1], a[2], a[3], a[4]))
	}
	fvF := func(rate, nper, pmt, pv, typ float64) float64 {
		if rate == 0 {
			return -(pv + pmt*nper)
		}
		p := math.Pow(1+rate, nper)
		return -(pv*p + pmt*(1+rate*typ)*(p-1)/rate)
	}
	r["FV"] = func(e *Eval, n *node) Val {
		a, er := five(e, n, 0, 0, 0, 0, 0)
		if er != "" || len(n.args) < 3 {
			return errv(ErrValue)
		}
		return fin(fvF(a[0], a[1], a[2], a[3], a[4]))
	}
	r["PV"] = func(e *Eval, n *node) Val {
		a, er := five(e, n, 0, 0, 0, 0, 0)
		if er != "" || len(n.args) < 3 {
			return errv(ErrValue)
		}
		rate, nper, pmt, fv, typ := a[0], a[1], a[2], a[3], a[4]
		if rate == 0 {
			return fin(-(fv + pmt*nper))
		}
		p := math.Pow(1+rate, nper)
		return fin(-(fv + pmt*(1+rate*typ)*(p-1)/rate) / p)
	}
	r["NPER"] = func(e *Eval, n *node) Val {
		a, er := five(e, n, 0, 0, 0, 0, 0)
		if er != "" || len(n.args) < 3 {
			return errv(ErrValue)
		}
		rate, pmt, pv, fv, typ := a[0], a[1], a[2], a[3], a[4]
		if rate == 0 {
			return fin(-(pv + fv) / pmt)
		}
		z := pmt * (1 + rate*typ) / rate
		return fin(math.Log((z-fv)/(z+pv)) / math.Log(1+rate))
	}
	r["RATE"] = func(e *Eval, n *node) Val {
		a, er := five(e, n, 0, 0, 0, 0, 0, 0.1)
		if er != "" || len(n.args) < 3 {
			return errv(ErrValue)
		}
		nper, pmt, pv, fv, typ, g := a[0], a[1], a[2], a[3], a[4], a[5]
		f := func(r float64) float64 {
			if math.Abs(r) < 1e-12 {
				return pv + pmt*nper + fv
			}
			p := math.Pow(1+r, nper)
			return pv*p + pmt*(1+r*typ)*(p-1)/r + fv
		}
		return newton(f, g)
	}
	r["IPMT"] = func(e *Eval, n *node) Val { return ippmt(e, n, true, pmtF, fvF) }
	r["PPMT"] = func(e *Eval, n *node) Val { return ippmt(e, n, false, pmtF, fvF) }
	r["NPV"] = func(e *Eval, n *node) Val {
		rate, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		xs, er := e.nums(n, 1)
		if er != "" {
			return errv(er)
		}
		t := 0.0
		for i, x := range xs {
			t += x / math.Pow(1+rate, float64(i+1))
		}
		return fin(t)
	}
	r["IRR"] = func(e *Eval, n *node) Val {
		xs, er := e.nums(n, 0)
		if er != "" || len(xs) < 2 {
			return errv(ErrNum)
		}
		if len(n.args) > 1 {
			xs, _ = e.nums(&node{args: n.args[:1]}, 0)
		}
		g, _ := e.fnumDef(n, 1, 0.1)
		return newton(func(r float64) float64 {
			t := 0.0
			for i, x := range xs {
				t += x / math.Pow(1+r, float64(i))
			}
			return t
		}, g)
	}
	r["SLN"] = func(e *Eval, n *node) Val {
		a, er := five(e, n, 0, 0, 0)
		if er != "" || a[2] == 0 {
			return errv(ErrNum)
		}
		return num((a[0] - a[1]) / a[2])
	}
	r["DDB"] = func(e *Eval, n *node) Val {
		a, er := five(e, n, 0, 0, 0, 0, 2)
		if er != "" || len(n.args) < 4 {
			return errv(ErrValue)
		}
		cost, salv, life, per, f := a[0], a[1], a[2], a[3], a[4]
		book, dep := cost, 0.0
		for i := 1; i <= int(math.Ceil(per)); i++ {
			dep = math.Min(book*f/life, math.Max(0, book-salv))
			book -= dep
		}
		return fin(dep)
	}
	r["EFFECT"] = m2(1, func(a, b float64) Val { return fin(math.Pow(1+a/b, b) - 1) })
	r["NOMINAL"] = m2(1, func(a, b float64) Val { return fin(b * (math.Pow(1+a, 1/b) - 1)) })
}

func ippmt(e *Eval, n *node, interest bool, pmtF, fvF func(a, b, c, d, f float64) float64) Val {
	v := make([]float64, 6)
	defs := []float64{0, 0, 0, 0, 0, 0}
	for i := range v {
		x, er := e.fnumDef(n, i, defs[i])
		if er != "" {
			return errv(er)
		}
		v[i] = x
	}
	if len(n.args) < 4 {
		return errv(ErrValue)
	}
	rate, per, nper, pv, fv, typ := v[0], v[1], v[2], v[3], v[4], v[5]
	if per < 1 || per > nper {
		return errv(ErrNum)
	}
	pay := pmtF(rate, nper, pv, fv, typ)
	ip := fvF(rate, per-1, pay, pv, typ) * rate
	if typ == 1 {
		ip /= 1 + rate
		if per == 1 {
			ip = 0
		}
	}
	if interest {
		return fin(ip)
	}
	return fin(pay - ip)
}

func newton(f func(float64) float64, guess float64) Val {
	x := guess
	for i := 0; i < 100; i++ {
		y := f(x)
		h := 1e-7
		d := (f(x+h) - y) / h
		if d == 0 || math.IsNaN(d) {
			return errv(ErrNum)
		}
		nx := x - y/d
		if math.Abs(nx-x) < 1e-12 {
			return fin(nx)
		}
		x = nx
	}
	return errv(ErrNum)
}

// ---- engineering ----

func registerEng() {
	r := registry
	cv := func(base, to int) fn {
		return func(e *Eval, n *node) Val {
			v, ok := e.sc(n, 0)
			if !ok || v.K == 'e' {
				return v
			}
			if to == 10 {
				i, err := strconv.ParseInt(strings.TrimSpace(v.Text()), base, 64)
				if err != nil {
					return errv(ErrNum)
				}
				return num(float64(i))
			}
			x, er := v.number()
			if er != "" {
				return errv(er)
			}
			out := strings.ToUpper(strconv.FormatInt(int64(x), to))
			if len(n.args) > 1 {
				p, er := e.fnum(n, 1)
				if er != "" || int(p) < len(out) {
					return errv(ErrNum)
				}
				out = strings.Repeat("0", int(p)-len(out)) + out
			}
			return txt(out)
		}
	}
	r["BIN2DEC"], r["HEX2DEC"], r["OCT2DEC"] = cv(2, 10), cv(16, 10), cv(8, 10)
	r["DEC2BIN"], r["DEC2HEX"], r["DEC2OCT"] = cv(10, 2), cv(10, 16), cv(10, 8)
	bit := func(f func(a, b uint64) uint64) fn {
		return func(e *Eval, n *node) Val {
			a, er := e.fnum(n, 0)
			if er != "" {
				return errv(er)
			}
			b, er := e.fnum(n, 1)
			if er != "" || a < 0 || b < 0 {
				return errv(ErrNum)
			}
			return num(float64(f(uint64(a), uint64(b))))
		}
	}
	r["BITAND"] = bit(func(a, b uint64) uint64 { return a & b })
	r["BITOR"] = bit(func(a, b uint64) uint64 { return a | b })
	r["BITXOR"] = bit(func(a, b uint64) uint64 { return a ^ b })
	r["BITLSHIFT"] = bit(func(a, b uint64) uint64 { return a << b })
	r["BITRSHIFT"] = bit(func(a, b uint64) uint64 { return a >> b })
	r["DELTA"] = m2(0, func(a, b float64) Val { return boolNum(a == b) })
	r["GESTEP"] = m2(0, func(a, b float64) Val { return boolNum(a >= b) })
}

func boolNum(b bool) Val {
	if b {
		return num(1)
	}
	return num(0)
}

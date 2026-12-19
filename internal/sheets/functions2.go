package sheets

import (
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerOperators()
	registerMore()
}

func b2(f func(a, b Val) Val) fn {
	return func(e *Eval, n *node) Val {
		if len(n.args) != 2 {
			return errv(ErrValue)
		}
		a, b := e.eval(n.args[0]), e.eval(n.args[1])
		if a.K == 'e' {
			return a
		}
		if b.K == 'e' {
			return b
		}
		return f(a, b)
	}
}

func registerOperators() {
	r := registry
	arith := func(f func(a, b float64) Val) fn {
		return b2(func(a, b Val) Val {
			x, er := a.number()
			if er != "" {
				return errv(er)
			}
			y, er := b.number()
			if er != "" {
				return errv(er)
			}
			return f(x, y)
		})
	}
	r["ADD"] = arith(func(a, b float64) Val { return num(a + b) })
	r["MINUS"] = arith(func(a, b float64) Val { return num(a - b) })
	r["MULTIPLY"] = arith(func(a, b float64) Val { return num(a * b) })
	r["DIVIDE"] = arith(func(a, b float64) Val {
		if b == 0 {
			return errv(ErrDiv)
		}
		return num(a / b)
	})
	r["POW"] = arith(func(a, b float64) Val { return fin(math.Pow(a, b)) })
	cmp := func(f func(c int) bool) fn {
		return b2(func(a, b Val) Val { return boolean(f(compare(a, b))) })
	}
	r["EQ"] = b2(func(a, b Val) Val { return boolean(a.K == b.K && compare(a, b) == 0) })
	r["NE"] = b2(func(a, b Val) Val { return boolean(!(a.K == b.K && compare(a, b) == 0)) })
	r["GT"], r["GTE"] = cmp(func(c int) bool { return c > 0 }), cmp(func(c int) bool { return c >= 0 })
	r["LT"], r["LTE"] = cmp(func(c int) bool { return c < 0 }), cmp(func(c int) bool { return c <= 0 })
	r["UMINUS"] = m1(func(x float64) float64 { return -x })
	r["UPLUS"] = m1(func(x float64) float64 { return x })
	r["UNARY_PERCENT"] = m1(func(x float64) float64 { return x / 100 })
	r["ISBETWEEN"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		lo, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		hi, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		loIn, hiIn := true, true
		if len(n.args) > 3 {
			loIn, _ = e.eval(n.args[3]).truth()
		}
		if len(n.args) > 4 {
			hiIn, _ = e.eval(n.args[4]).truth()
		}
		if lo > hi {
			lo, hi = hi, lo
		}
		okLo := x > lo || (loIn && x == lo)
		okHi := x < hi || (hiIn && x == hi)
		return boolean(okLo && okHi)
	}
}

// erf by the Go library; the distributions below are written from their textbook definitions.
func normCDF(z float64) float64 { return 0.5 * math.Erfc(-z/math.Sqrt2) }

func normInv(p float64) float64 { return math.Sqrt2 * math.Erfinv(2*p-1) }

func regIncGamma(a, x float64) float64 { // lower regularized P(a,x)
	if x <= 0 {
		return 0
	}
	if x < a+1 {
		sum, term := 1/a, 1/a
		for i := 1; i < 500; i++ {
			term *= x / (a + float64(i))
			sum += term
			if math.Abs(term) < math.Abs(sum)*1e-16 {
				break
			}
		}
		return sum * math.Exp(-x+a*math.Log(x)-lg(a))
	}
	// continued fraction for Q
	b := x + 1 - a
	c := 1e300
	d := 1 / b
	h := d
	for i := 1; i < 500; i++ {
		an := -float64(i) * (float64(i) - a)
		b += 2
		d = an*d + b
		if math.Abs(d) < 1e-300 {
			d = 1e-300
		}
		c = b + an/c
		if math.Abs(c) < 1e-300 {
			c = 1e-300
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < 1e-15 {
			break
		}
	}
	return 1 - math.Exp(-x+a*math.Log(x)-lg(a))*h
}

func regIncBeta(a, b, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	bt := math.Exp(lg(a+b) - lg(a) - lg(b) + a*math.Log(x) + b*math.Log(1-x))
	if x < (a+1)/(a+b+2) {
		return bt * betacf(a, b, x) / a
	}
	return 1 - bt*betacf(b, a, 1-x)/b
}

func betacf(a, b, x float64) float64 {
	qab, qap, qam := a+b, a+1, a-1
	c, d := 1.0, 1-qab*x/qap
	if math.Abs(d) < 1e-300 {
		d = 1e-300
	}
	d = 1 / d
	h := d
	for m := 1; m <= 500; m++ {
		fm := float64(m)
		m2 := 2 * fm
		aa := fm * (b - fm) * x / ((qam + m2) * (a + m2))
		d = 1 + aa*d
		if math.Abs(d) < 1e-300 {
			d = 1e-300
		}
		c = 1 + aa/c
		if math.Abs(c) < 1e-300 {
			c = 1e-300
		}
		d = 1 / d
		h *= d * c
		aa = -(a + fm) * (qab + fm) * x / ((a + m2) * (qap + m2))
		d = 1 + aa*d
		if math.Abs(d) < 1e-300 {
			d = 1e-300
		}
		c = 1 + aa/c
		if math.Abs(c) < 1e-300 {
			c = 1e-300
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < 1e-15 {
			break
		}
	}
	return h
}

func tCDF(t, df float64) float64 {
	x := df / (df + t*t)
	p := 0.5 * regIncBeta(df/2, 0.5, x)
	if t > 0 {
		return 1 - p
	}
	return p
}

// invert finds x with f(x)=p for an increasing f on [lo,hi].
func invert(f func(float64) float64, p, lo, hi float64) float64 {
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		if f(mid) < p {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

func xs(e *Eval, n *node, i int) ([]float64, string) {
	vs, _, _ := e.rng(n, i)
	var out []float64
	for _, v := range vs {
		if v.K == 'e' {
			return nil, v.S
		}
		if v.K == 'n' {
			out = append(out, v.N)
		}
	}
	return out, ""
}

func mean(a []float64) float64 {
	t := 0.0
	for _, x := range a {
		t += x
	}
	return t / float64(len(a))
}

func registerMore() {
	r := registry
	nn := func(name string, k int, f func(a []float64) Val) {
		r[name] = func(e *Eval, n *node) Val {
			a := make([]float64, k)
			for i := range a {
				x, er := e.fnum(n, i)
				if er != "" {
					return errv(er)
				}
				a[i] = x
			}
			return f(a)
		}
	}
	// reciprocal trig
	r["COT"] = m1(func(x float64) float64 { return 1 / math.Tan(x) })
	r["COTH"] = m1(func(x float64) float64 { return 1 / math.Tanh(x) })
	r["CSC"] = m1(func(x float64) float64 { return 1 / math.Sin(x) })
	r["CSCH"] = m1(func(x float64) float64 { return 1 / math.Sinh(x) })
	r["SEC"] = m1(func(x float64) float64 { return 1 / math.Cos(x) })
	r["SECH"] = m1(func(x float64) float64 { return 1 / math.Cosh(x) })
	r["ACOT"] = m1(func(x float64) float64 { return math.Atan(1 / x) })
	r["ACOTH"] = m1(func(x float64) float64 { return math.Atanh(1 / x) })
	r["SQRTPI"] = m1(func(x float64) float64 { return math.Sqrt(x * math.Pi) })
	r["ERF"], r["ERF.PRECISE"] = m1(math.Erf), m1(math.Erf)
	r["ERFC"], r["ERFC.PRECISE"] = m1(math.Erfc), m1(math.Erfc)
	r["GAMMALN"], r["GAMMALN.PRECISE"] = m1(lg), m1(lg)
	r["GAMMA"] = m1(math.Gamma)
	r["FACTDOUBLE"] = m1(func(x float64) float64 {
		x = math.Floor(x)
		if x < -1 {
			return math.NaN()
		}
		t := 1.0
		for ; x > 1; x -= 2 {
			t *= x
		}
		return t
	})
	r["CEILING.MATH"] = m2(1, func(a, b float64) Val {
		if b == 0 {
			return num(0)
		}
		b = math.Abs(b)
		return fin(math.Ceil(a/b) * b)
	})
	r["CEILING.PRECISE"], r["ISO.CEILING"] = r["CEILING.MATH"], r["CEILING.MATH"]
	r["FLOOR.MATH"] = m2(1, func(a, b float64) Val {
		if b == 0 {
			return num(0)
		}
		b = math.Abs(b)
		return fin(math.Floor(a/b) * b)
	})
	r["FLOOR.PRECISE"] = r["FLOOR.MATH"]
	nn("COMBINA", 2, func(a []float64) Val {
		if a[0] < 0 || a[1] < 0 {
			return errv(ErrNum)
		}
		return fin(math.Round(math.Exp(lg(a[0]+a[1]) - lg(a[1]+1) - lg(a[0]))))
	})
	nn("PERMUTATIONA", 2, func(a []float64) Val { return fin(math.Pow(math.Floor(a[0]), math.Floor(a[1]))) })
	r["MULTINOMIAL"] = func(e *Eval, n *node) Val {
		a, er := e.nums(n, 0)
		if er != "" {
			return errv(er)
		}
		s, d := 0.0, 0.0
		for _, x := range a {
			s += x
			d += lg(x + 1)
		}
		return fin(math.Round(math.Exp(lg(s+1) - d)))
	}
	r["BASE"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := e.fnum(n, 1)
		if er != "" || b < 2 || b > 36 || x < 0 {
			return errv(ErrNum)
		}
		s := strings.ToUpper(strconv.FormatInt(int64(x), int(b)))
		if len(n.args) > 2 {
			p, _ := e.fnum(n, 2)
			if int(p) > len(s) {
				s = strings.Repeat("0", int(p)-len(s)) + s
			}
		}
		return txt(s)
	}
	r["DECIMAL"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := e.fnum(n, 1)
		if er != "" || b < 2 || b > 36 {
			return errv(ErrNum)
		}
		v, err := strconv.ParseInt(strings.TrimSpace(s), int(b), 64)
		if err != nil {
			return errv(ErrNum)
		}
		return num(float64(v))
	}
	r["SERIESSUM"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		p, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		st, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		c, er := xs(e, n, 3)
		if er != "" {
			return errv(er)
		}
		t := 0.0
		for i, a := range c {
			t += a * math.Pow(x, p+float64(i)*st)
		}
		return fin(t)
	}
	// base conversion beyond the first set
	r["BIN2HEX"], r["BIN2OCT"] = radix(2, 16), radix(2, 8)
	r["HEX2BIN"], r["HEX2OCT"] = radix(16, 2), radix(16, 8)
	r["OCT2BIN"], r["OCT2HEX"] = radix(8, 2), radix(8, 16)

	// statistics
	one := func(name string, f func(a []float64) Val) {
		r[name] = func(e *Eval, n *node) Val {
			a, er := e.nums(n, 0)
			if er != "" {
				return errv(er)
			}
			if len(a) == 0 {
				return errv(ErrNum)
			}
			return f(a)
		}
	}
	one("AVEDEV", func(a []float64) Val {
		m, t := mean(a), 0.0
		for _, x := range a {
			t += math.Abs(x - m)
		}
		return num(t / float64(len(a)))
	})
	one("DEVSQ", func(a []float64) Val {
		m, t := mean(a), 0.0
		for _, x := range a {
			t += (x - m) * (x - m)
		}
		return num(t)
	})
	moment := func(a []float64) (m, s2, s3, s4 float64) {
		m = mean(a)
		for _, x := range a {
			d := x - m
			s2 += d * d
			s3 += d * d * d
			s4 += d * d * d * d
		}
		return
	}
	one("SKEW", func(a []float64) Val {
		n := float64(len(a))
		if n < 3 {
			return errv(ErrDiv)
		}
		_, s2, s3, _ := moment(a)
		sd := math.Sqrt(s2 / (n - 1))
		if sd == 0 {
			return errv(ErrDiv)
		}
		return num(n / ((n - 1) * (n - 2)) * s3 / (sd * sd * sd))
	})
	one("SKEW.P", func(a []float64) Val {
		n := float64(len(a))
		_, s2, s3, _ := moment(a)
		sd := math.Sqrt(s2 / n)
		if sd == 0 {
			return errv(ErrDiv)
		}
		return num(s3 / n / (sd * sd * sd))
	})
	one("KURT", func(a []float64) Val {
		n := float64(len(a))
		if n < 4 {
			return errv(ErrDiv)
		}
		_, s2, _, s4 := moment(a)
		v := s2 / (n - 1)
		if v == 0 {
			return errv(ErrDiv)
		}
		return num(n*(n+1)/((n-1)*(n-2)*(n-3))*s4/(v*v) - 3*(n-1)*(n-1)/((n-2)*(n-3)))
	})
	r["TRIMMEAN"] = func(e *Eval, n *node) Val {
		a, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		p, er := e.fnum(n, 1)
		if er != "" || p < 0 || p >= 1 || len(a) == 0 {
			return errv(ErrNum)
		}
		sort.Float64s(a)
		k := int(math.Floor(float64(len(a)) * p / 2))
		return num(mean(a[k : len(a)-k]))
	}
	r["AVERAGE.WEIGHTED"] = func(e *Eval, n *node) Val {
		v, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		w, er := xs(e, n, 1)
		if er != "" || len(v) != len(w) || len(v) == 0 {
			return errv(ErrValue)
		}
		t, s := 0.0, 0.0
		for i := range v {
			t += v[i] * w[i]
			s += w[i]
		}
		if s == 0 {
			return errv(ErrDiv)
		}
		return num(t / s)
	}
	cov := func(sample bool) fn {
		return func(e *Eval, n *node) Val {
			a, er := xs(e, n, 0)
			if er != "" {
				return errv(er)
			}
			b, er := xs(e, n, 1)
			if er != "" || len(a) != len(b) || len(a) == 0 {
				return errv(ErrNA)
			}
			ma, mb, t := mean(a), mean(b), 0.0
			for i := range a {
				t += (a[i] - ma) * (b[i] - mb)
			}
			d := float64(len(a))
			if sample {
				if d < 2 {
					return errv(ErrDiv)
				}
				d--
			}
			return num(t / d)
		}
	}
	r["COVAR"], r["COVARIANCE.P"], r["COVARIANCE.S"] = cov(false), cov(false), cov(true)
	r["FORECAST.LINEAR"] = r["FORECAST"]
	r["STEYX"] = func(e *Eval, n *node) Val {
		y, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		x, er := xs(e, n, 1)
		if er != "" || len(x) != len(y) || len(x) < 3 {
			return errv(ErrDiv)
		}
		mx, my := mean(x), mean(y)
		sxy, sxx, syy := 0.0, 0.0, 0.0
		for i := range x {
			sxy += (x[i] - mx) * (y[i] - my)
			sxx += (x[i] - mx) * (x[i] - mx)
			syy += (y[i] - my) * (y[i] - my)
		}
		if sxx == 0 {
			return errv(ErrDiv)
		}
		return num(math.Sqrt((syy - sxy*sxy/sxx) / float64(len(x)-2)))
	}
	nn("STANDARDIZE", 3, func(a []float64) Val {
		if a[2] <= 0 {
			return errv(ErrNum)
		}
		return num((a[0] - a[1]) / a[2])
	})
	aVal := func(sample, root, pop bool) fn { // the A variants count text as 0 and TRUE as 1
		return func(e *Eval, n *node) Val {
			vs, er := e.flat(n.args, false)
			if er != "" {
				return errv(er)
			}
			var a []float64
			for _, v := range vs {
				switch v.K {
				case 'n', 'b':
					a = append(a, v.N)
				case 's':
					a = append(a, 0)
				}
			}
			s, ok := variance(a, sample)
			if !ok {
				return errv(ErrDiv)
			}
			if root {
				s = math.Sqrt(s)
			}
			return num(s)
		}
	}
	r["VARA"], r["VARPA"] = aVal(true, false, false), aVal(false, false, true)
	r["STDEVA"], r["STDEVPA"] = aVal(true, true, false), aVal(false, true, true)
	ext := func(mx bool) fn {
		return func(e *Eval, n *node) Val {
			vs, er := e.flat(n.args, false)
			if er != "" {
				return errv(er)
			}
			best, got := 0.0, false
			for _, v := range vs {
				x := 0.0
				switch v.K {
				case 'n', 'b':
					x = v.N
				case 's':
				}
				if !got || (mx && x > best) || (!mx && x < best) {
					best, got = x, true
				}
			}
			return num(best)
		}
	}
	r["MAXA"], r["MINA"] = ext(true), ext(false)
	pr := func(e *Eval, n *node, mode string) Val {
		a, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		x, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		sort.Float64s(a)
		if len(a) == 0 || x < a[0] || x > a[len(a)-1] {
			return errv(ErrNA)
		}
		below := 0
		for _, v := range a {
			if v < x {
				below++
			}
		}
		den := float64(len(a) - 1)
		if mode == "exc" {
			den = float64(len(a) + 1)
			return num(math.Floor((float64(below)+1)/den*1e3) / 1e3)
		}
		return num(math.Floor(float64(below)/den*1e3) / 1e3)
	}
	r["PERCENTRANK"] = func(e *Eval, n *node) Val { return pr(e, n, "inc") }
	r["PERCENTRANK.INC"] = r["PERCENTRANK"]
	r["PERCENTRANK.EXC"] = func(e *Eval, n *node) Val { return pr(e, n, "exc") }
	r["RANK.AVG"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		a, er := xs(e, n, 1)
		if er != "" {
			return errv(er)
		}
		asc := false
		if len(n.args) > 2 {
			v, _ := e.fnum(n, 2)
			asc = v != 0
		}
		lt, eq := 0, 0
		for _, v := range a {
			if v == x {
				eq++
			} else if (asc && v < x) || (!asc && v > x) {
				lt++
			}
		}
		if eq == 0 {
			return errv(ErrNA)
		}
		return num(float64(lt) + (float64(eq)+1)/2)
	}
	sq := func(f func(a, b float64) float64) fn {
		return func(e *Eval, n *node) Val {
			a, er := xs(e, n, 0)
			if er != "" {
				return errv(er)
			}
			b, er := xs(e, n, 1)
			if er != "" || len(a) != len(b) {
				return errv(ErrNA)
			}
			t := 0.0
			for i := range a {
				t += f(a[i], b[i])
			}
			return num(t)
		}
	}
	r["SUMX2MY2"] = sq(func(a, b float64) float64 { return a*a - b*b })
	r["SUMX2PY2"] = sq(func(a, b float64) float64 { return a*a + b*b })
	r["SUMXMY2"] = sq(func(a, b float64) float64 { return (a - b) * (a - b) })
	r["FISHER"] = m1(func(x float64) float64 { return math.Atanh(x) })
	r["FISHERINV"] = m1(math.Tanh)
	r["PHI"] = m1(func(x float64) float64 { return math.Exp(-x*x/2) / math.Sqrt(2*math.Pi) })
	r["GAUSS"] = m1(func(x float64) float64 { return normCDF(x) - 0.5 })
	r["NORM.S.DIST"] = func(e *Eval, n *node) Val {
		z, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		cum := true
		if len(n.args) > 1 {
			cum, _ = e.eval(n.args[1]).truth()
		}
		if cum {
			return num(normCDF(z))
		}
		return num(math.Exp(-z*z/2) / math.Sqrt(2*math.Pi))
	}
	r["NORMSDIST"] = m1(normCDF)
	r["NORM.S.INV"] = m1(func(p float64) float64 { return normInv(p) })
	r["NORMSINV"] = r["NORM.S.INV"]
	nd := func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		m, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		s, er := e.fnum(n, 2)
		if er != "" || s <= 0 {
			return errv(ErrNum)
		}
		cum := true
		if len(n.args) > 3 {
			cum, _ = e.eval(n.args[3]).truth()
		}
		z := (x - m) / s
		if cum {
			return num(normCDF(z))
		}
		return num(math.Exp(-z*z/2) / (s * math.Sqrt(2*math.Pi)))
	}
	r["NORM.DIST"], r["NORMDIST"] = nd, nd
	ni := func(e *Eval, n *node) Val {
		p, er := e.fnum(n, 0)
		if er != "" || p <= 0 || p >= 1 {
			return errv(ErrNum)
		}
		m, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		s, er := e.fnum(n, 2)
		if er != "" || s <= 0 {
			return errv(ErrNum)
		}
		return num(m + s*normInv(p))
	}
	r["NORM.INV"], r["NORMINV"] = ni, ni
	r["LOGNORM.DIST"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x <= 0 {
			return errv(ErrNum)
		}
		m, _ := e.fnum(n, 1)
		s, er := e.fnum(n, 2)
		if er != "" || s <= 0 {
			return errv(ErrNum)
		}
		cum := true
		if len(n.args) > 3 {
			cum, _ = e.eval(n.args[3]).truth()
		}
		z := (math.Log(x) - m) / s
		if cum {
			return num(normCDF(z))
		}
		return num(math.Exp(-z*z/2) / (x * s * math.Sqrt(2*math.Pi)))
	}
	r["LOGNORMDIST"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x <= 0 {
			return errv(ErrNum)
		}
		m, _ := e.fnumDef(n, 1, 0)
		s, _ := e.fnumDef(n, 2, 1)
		return num(normCDF((math.Log(x) - m) / s))
	}
	li := func(e *Eval, n *node) Val {
		p, er := e.fnum(n, 0)
		if er != "" || p <= 0 || p >= 1 {
			return errv(ErrNum)
		}
		m, _ := e.fnumDef(n, 1, 0)
		s, _ := e.fnumDef(n, 2, 1)
		return fin(math.Exp(m + s*normInv(p)))
	}
	r["LOGNORM.INV"], r["LOGINV"] = li, li
	ex := func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x < 0 {
			return errv(ErrNum)
		}
		l, er := e.fnum(n, 1)
		if er != "" || l <= 0 {
			return errv(ErrNum)
		}
		cum, _ := e.eval(n.args[min(2, len(n.args)-1)]).truth()
		if cum {
			return num(1 - math.Exp(-l*x))
		}
		return num(l * math.Exp(-l*x))
	}
	r["EXPON.DIST"], r["EXPONDIST"] = ex, ex
	po := func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x < 0 {
			return errv(ErrNum)
		}
		m, er := e.fnum(n, 1)
		if er != "" || m < 0 {
			return errv(ErrNum)
		}
		cum, _ := e.eval(n.args[min(2, len(n.args)-1)]).truth()
		x = math.Floor(x)
		if cum {
			return num(1 - regIncGamma(x+1, m))
		}
		return num(math.Exp(-m + x*math.Log(m) - lg(x+1)))
	}
	r["POISSON"], r["POISSON.DIST"] = po, po
	bd := func(e *Eval, n *node) Val {
		k, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		t, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		p, er := e.fnum(n, 2)
		if er != "" || p < 0 || p > 1 || k < 0 || k > t {
			return errv(ErrNum)
		}
		cum, _ := e.eval(n.args[min(3, len(n.args)-1)]).truth()
		k, t = math.Floor(k), math.Floor(t)
		pm := func(i float64) float64 {
			return math.Exp(lg(t+1) - lg(i+1) - lg(t-i+1) + i*math.Log(p) + (t-i)*math.Log(1-p))
		}
		if !cum {
			if p == 0 || p == 1 {
				if (p == 0 && k == 0) || (p == 1 && k == t) {
					return num(1)
				}
				return num(0)
			}
			return num(pm(k))
		}
		s := 0.0
		for i := 0.0; i <= k; i++ {
			if p == 0 {
				s = 1
				break
			}
			if p == 1 {
				if i == t {
					s = 1
				}
				continue
			}
			s += pm(i)
		}
		return num(math.Min(1, s))
	}
	r["BINOM.DIST"], r["BINOMDIST"] = bd, bd
	r["BINOM.INV"] = func(e *Eval, n *node) Val {
		t, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		p, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		a, er := e.fnum(n, 2)
		if er != "" || p < 0 || p > 1 || a < 0 || a > 1 {
			return errv(ErrNum)
		}
		s := 0.0
		for i := 0.0; i <= t; i++ {
			s += math.Exp(lg(t+1) - lg(i+1) - lg(t-i+1) + i*math.Log(p) + (t-i)*math.Log(1-p))
			if s >= a-1e-12 {
				return num(i)
			}
		}
		return num(t)
	}
	r["CRITBINOM"] = r["BINOM.INV"]
	we := func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x < 0 {
			return errv(ErrNum)
		}
		a, er := e.fnum(n, 1)
		if er != "" || a <= 0 {
			return errv(ErrNum)
		}
		b, er := e.fnum(n, 2)
		if er != "" || b <= 0 {
			return errv(ErrNum)
		}
		cum, _ := e.eval(n.args[min(3, len(n.args)-1)]).truth()
		if cum {
			return num(1 - math.Exp(-math.Pow(x/b, a)))
		}
		return num(a / math.Pow(b, a) * math.Pow(x, a-1) * math.Exp(-math.Pow(x/b, a)))
	}
	r["WEIBULL"], r["WEIBULL.DIST"] = we, we
	gd := func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x < 0 {
			return errv(ErrNum)
		}
		a, er := e.fnum(n, 1)
		if er != "" || a <= 0 {
			return errv(ErrNum)
		}
		b, er := e.fnum(n, 2)
		if er != "" || b <= 0 {
			return errv(ErrNum)
		}
		cum, _ := e.eval(n.args[min(3, len(n.args)-1)]).truth()
		if cum {
			return num(regIncGamma(a, x/b))
		}
		return num(math.Exp((a-1)*math.Log(x) - x/b - lg(a) - a*math.Log(b)))
	}
	r["GAMMA.DIST"], r["GAMMADIST"] = gd, gd
	gi := func(e *Eval, n *node) Val {
		p, er := e.fnum(n, 0)
		if er != "" || p < 0 || p >= 1 {
			return errv(ErrNum)
		}
		a, er := e.fnum(n, 1)
		if er != "" || a <= 0 {
			return errv(ErrNum)
		}
		b, er := e.fnum(n, 2)
		if er != "" || b <= 0 {
			return errv(ErrNum)
		}
		return num(b * invert(func(x float64) float64 { return regIncGamma(a, x) }, p, 0, 1e4))
	}
	r["GAMMA.INV"], r["GAMMAINV"] = gi, gi
	cs := func(rt bool) fn {
		return func(e *Eval, n *node) Val {
			x, er := e.fnum(n, 0)
			if er != "" || x < 0 {
				return errv(ErrNum)
			}
			df, er := e.fnum(n, 1)
			if er != "" || df < 1 {
				return errv(ErrNum)
			}
			cum := true
			if len(n.args) > 2 {
				cum, _ = e.eval(n.args[2]).truth()
			}
			if !cum {
				return num(math.Exp((df/2-1)*math.Log(x) - x/2 - (df/2)*math.Log(2) - lg(df/2)))
			}
			p := regIncGamma(df/2, x/2)
			if rt {
				p = 1 - p
			}
			return num(p)
		}
	}
	r["CHISQ.DIST"] = cs(false)
	rtail := func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" || x < 0 {
			return errv(ErrNum)
		}
		df, er := e.fnum(n, 1)
		if er != "" || df < 1 {
			return errv(ErrNum)
		}
		return num(1 - regIncGamma(df/2, x/2))
	}
	r["CHISQ.DIST.RT"], r["CHIDIST"] = rtail, rtail
	ci := func(rt bool) fn {
		return func(e *Eval, n *node) Val {
			p, er := e.fnum(n, 0)
			if er != "" || p < 0 || p > 1 {
				return errv(ErrNum)
			}
			df, er := e.fnum(n, 1)
			if er != "" || df < 1 {
				return errv(ErrNum)
			}
			if rt {
				p = 1 - p
			}
			return num(2 * invert(func(x float64) float64 { return regIncGamma(df/2, x) }, p, 0, 1e5))
		}
	}
	r["CHISQ.INV"], r["CHISQ.INV.RT"], r["CHIINV"] = ci(false), ci(true), ci(true)
	td := func(mode string) fn {
		return func(e *Eval, n *node) Val {
			x, er := e.fnum(n, 0)
			if er != "" {
				return errv(er)
			}
			df, er := e.fnum(n, 1)
			if er != "" || df < 1 {
				return errv(ErrNum)
			}
			switch mode {
			case "dist":
				cum := true
				if len(n.args) > 2 {
					cum, _ = e.eval(n.args[2]).truth()
				}
				if cum {
					return num(tCDF(x, df))
				}
				return num(math.Exp(lg((df+1)/2)-lg(df/2)) / math.Sqrt(df*math.Pi) * math.Pow(1+x*x/df, -(df+1)/2))
			case "rt":
				return num(1 - tCDF(x, df))
			}
			if x < 0 {
				return errv(ErrNum)
			}
			return num(2 * (1 - tCDF(x, df)))
		}
	}
	r["T.DIST"], r["T.DIST.RT"], r["T.DIST.2T"] = td("dist"), td("rt"), td("2t")
	r["TDIST"] = func(e *Eval, n *node) Val {
		tails, er := e.fnum(n, 2)
		if er != "" || (tails != 1 && tails != 2) {
			return errv(ErrNum)
		}
		v := td("rt")(e, n)
		if v.K == 'n' && tails == 2 {
			v.N *= 2
		}
		return v
	}
	r["T.INV"] = func(e *Eval, n *node) Val {
		p, er := e.fnum(n, 0)
		if er != "" || p <= 0 || p >= 1 {
			return errv(ErrNum)
		}
		df, er := e.fnum(n, 1)
		if er != "" || df < 1 {
			return errv(ErrNum)
		}
		return num(invert(func(x float64) float64 { return tCDF(x, df) }, p, -1e4, 1e4))
	}
	tin2 := func(e *Eval, n *node) Val {
		p, er := e.fnum(n, 0)
		if er != "" || p <= 0 || p > 1 {
			return errv(ErrNum)
		}
		df, er := e.fnum(n, 1)
		if er != "" || df < 1 {
			return errv(ErrNum)
		}
		return num(invert(func(x float64) float64 { return tCDF(x, df) }, 1-p/2, 0, 1e4))
	}
	r["T.INV.2T"], r["TINV"] = tin2, tin2
	fd := func(e *Eval, n *node) (x, d1, d2 float64, er string) {
		x, er = e.fnum(n, 0)
		if er != "" || x < 0 {
			return 0, 0, 0, ErrNum
		}
		d1, er = e.fnum(n, 1)
		if er != "" || d1 < 1 {
			return 0, 0, 0, ErrNum
		}
		d2, er = e.fnum(n, 2)
		if er != "" || d2 < 1 {
			return 0, 0, 0, ErrNum
		}
		return
	}
	r["F.DIST"] = func(e *Eval, n *node) Val {
		x, d1, d2, er := fd(e, n)
		if er != "" {
			return errv(er)
		}
		return num(regIncBeta(d1/2, d2/2, d1*x/(d1*x+d2)))
	}
	frt := func(e *Eval, n *node) Val {
		x, d1, d2, er := fd(e, n)
		if er != "" {
			return errv(er)
		}
		return num(1 - regIncBeta(d1/2, d2/2, d1*x/(d1*x+d2)))
	}
	r["F.DIST.RT"], r["FDIST"] = frt, frt
	beta := func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		a, er := e.fnum(n, 1)
		if er != "" || a <= 0 {
			return errv(ErrNum)
		}
		b, er := e.fnum(n, 2)
		if er != "" || b <= 0 {
			return errv(ErrNum)
		}
		cum, _ := e.eval(n.args[min(3, len(n.args)-1)]).truth()
		if cum {
			return num(regIncBeta(a, b, x))
		}
		return num(math.Exp(lg(a+b)-lg(a)-lg(b)) * math.Pow(x, a-1) * math.Pow(1-x, b-1))
	}
	r["BETA.DIST"] = beta
	r["BETADIST"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		a, _ := e.fnum(n, 1)
		b, _ := e.fnum(n, 2)
		return num(regIncBeta(a, b, x))
	}
	r["CONFIDENCE.NORM"] = func(e *Eval, n *node) Val {
		a, er := e.fnum(n, 0)
		if er != "" || a <= 0 || a >= 1 {
			return errv(ErrNum)
		}
		s, er := e.fnum(n, 1)
		if er != "" || s <= 0 {
			return errv(ErrNum)
		}
		sz, er := e.fnum(n, 2)
		if er != "" || sz < 1 {
			return errv(ErrNum)
		}
		return num(-normInv(a/2) * s / math.Sqrt(sz))
	}
	r["CONFIDENCE"] = r["CONFIDENCE.NORM"]
	r["CONFIDENCE.T"] = func(e *Eval, n *node) Val {
		a, er := e.fnum(n, 0)
		if er != "" || a <= 0 || a >= 1 {
			return errv(ErrNum)
		}
		s, er := e.fnum(n, 1)
		if er != "" || s <= 0 {
			return errv(ErrNum)
		}
		sz, er := e.fnum(n, 2)
		if er != "" || sz < 2 {
			return errv(ErrNum)
		}
		q := invert(func(x float64) float64 { return tCDF(x, sz-1) }, 1-a/2, 0, 1e4)
		return num(q * s / math.Sqrt(sz))
	}
	r["MARGINOFERROR"] = func(e *Eval, n *node) Val {
		a, er := xs(e, n, 0)
		if er != "" || len(a) < 2 {
			return errv(ErrNum)
		}
		c, er := e.fnum(n, 1)
		if er != "" || c <= 0 || c >= 1 {
			return errv(ErrNum)
		}
		v, _ := variance(a, true)
		return num(-normInv((1-c)/2) * math.Sqrt(v) / math.Sqrt(float64(len(a))))
	}
	zt := func(e *Eval, n *node) Val {
		a, er := xs(e, n, 0)
		if er != "" || len(a) == 0 {
			return errv(ErrNA)
		}
		x, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		sd := 0.0
		if len(n.args) > 2 {
			sd, _ = e.fnum(n, 2)
		} else {
			v, ok := variance(a, true)
			if !ok {
				return errv(ErrDiv)
			}
			sd = math.Sqrt(v)
		}
		if sd == 0 {
			return errv(ErrDiv)
		}
		return num(1 - normCDF((mean(a)-x)/(sd/math.Sqrt(float64(len(a))))))
	}
	r["Z.TEST"], r["ZTEST"] = zt, zt

	// text
	for _, p := range [][2]string{{"LEFTB", "LEFT"}, {"RIGHTB", "RIGHT"}, {"MIDB", "MID"}, {"LENB", "LEN"}, {"FINDB", "FIND"}, {"SEARCHB", "SEARCH"}, {"REPLACEB", "REPLACE"}} {
		to := p[1]
		r[p[0]] = func(e *Eval, n *node) Val { return e.call(&node{k: 'f', s: to, args: n.args}) }
	}
	r["ASC"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		return txt(strings.Map(func(c rune) rune {
			if c >= 0xFF01 && c <= 0xFF5E {
				return c - 0xFEE0
			}
			if c == 0x3000 {
				return ' '
			}
			return c
		}, s))
	}
	r["ENCODEURL"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		return txt(strings.ReplaceAll(url.QueryEscape(s), "+", "%20"))
	}
	r["ISDATE"] = func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		if v.K == 's' {
			_, ok := parseDate(v.S)
			return boolean(ok)
		}
		return boolean(false)
	}
	r["ISFORMULA"] = func(e *Eval, n *node) Val {
		if len(n.args) == 0 || n.args[0].k != 'r' {
			return errv(ErrValue)
		}
		ev := e.forNode(n.args[0])
		if ev == nil {
			return errv(ErrRef)
		}
		c := ev.g.Cells[n.args[0].r1]
		return boolean(c != nil && strings.HasPrefix(c.V, "="))
	}
	r["FORMULATEXT"] = func(e *Eval, n *node) Val {
		if len(n.args) == 0 || n.args[0].k != 'r' {
			return errv(ErrValue)
		}
		ev := e.forNode(n.args[0])
		if ev == nil {
			return errv(ErrRef)
		}
		c := ev.g.Cells[n.args[0].r1]
		if c == nil || !strings.HasPrefix(c.V, "=") {
			return errv(ErrNA)
		}
		return txt(c.V)
	}
	r["TO_TEXT"] = func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		if v.K == 'e' {
			return v
		}
		return txt(v.Text())
	}
	r["TO_PURE_NUMBER"] = func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		x, er := v.number()
		if er != "" {
			return errv(er)
		}
		return num(x)
	}
	r["TO_DATE"], r["TO_DOLLARS"], r["TO_PERCENT"] = r["TO_PURE_NUMBER"], r["TO_PURE_NUMBER"], r["TO_PURE_NUMBER"]
	r["EPOCHTODATE"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		u, _ := e.fnumDef(n, 1, 1)
		div := map[int]float64{1: 1, 2: 1e3, 3: 1e6}[int(u)]
		if div == 0 {
			return errv(ErrNum)
		}
		return num(serial(time.Unix(int64(x/div), 0).UTC()))
	}

	// financial, the ones that need only arithmetic
	nn("SYD", 4, func(a []float64) Val {
		if a[2] <= 0 || a[3] < 1 || a[3] > a[2] {
			return errv(ErrNum)
		}
		return num((a[0] - a[1]) * (a[2] - a[3] + 1) * 2 / (a[2] * (a[2] + 1)))
	})
	nn("RRI", 3, func(a []float64) Val {
		if a[0] <= 0 {
			return errv(ErrNum)
		}
		return fin(math.Pow(a[2]/a[1], 1/a[0]) - 1)
	})
	nn("PDURATION", 3, func(a []float64) Val {
		if a[0] <= 0 || a[1] <= 0 || a[2] <= 0 {
			return errv(ErrNum)
		}
		return fin((math.Log(a[2]) - math.Log(a[1])) / math.Log(1+a[0]))
	})
	nn("ISPMT", 4, func(a []float64) Val { return num(a[3] * a[0] * (a[1]/a[2] - 1)) })
	nn("DOLLARDE", 2, func(a []float64) Val {
		if a[1] < 1 {
			return errv(ErrNum)
		}
		ip, fp := math.Modf(a[0])
		return num(ip + fp*math.Pow(10, math.Ceil(math.Log10(a[1])))/a[1])
	})
	nn("DOLLARFR", 2, func(a []float64) Val {
		if a[1] < 1 {
			return errv(ErrNum)
		}
		ip, fp := math.Modf(a[0])
		return num(ip + fp*a[1]/math.Pow(10, math.Ceil(math.Log10(a[1]))))
	})
	r["FVSCHEDULE"] = func(e *Eval, n *node) Val {
		p, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		a, er := xs(e, n, 1)
		if er != "" {
			return errv(er)
		}
		for _, x := range a {
			p *= 1 + x
		}
		return num(p)
	}
	r["DB"] = func(e *Eval, n *node) Val {
		cost, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		salv, _ := e.fnum(n, 1)
		life, _ := e.fnum(n, 2)
		per, _ := e.fnum(n, 3)
		mon, _ := e.fnumDef(n, 4, 12)
		if cost <= 0 || life <= 0 || per < 1 {
			return errv(ErrNum)
		}
		rate := math.Round((1-math.Pow(salv/cost, 1/life))*1000) / 1000
		total, dep := 0.0, 0.0
		for i := 1; i <= int(per); i++ {
			switch {
			case i == 1:
				dep = cost * rate * mon / 12
			case float64(i) == life+1:
				dep = (cost - total) * rate * (12 - mon) / 12
			default:
				dep = (cost - total) * rate
			}
			total += dep
		}
		return fin(dep)
	}
	r["MIRR"] = func(e *Eval, n *node) Val {
		a, er := xs(e, n, 0)
		if er != "" || len(a) < 2 {
			return errv(ErrNum)
		}
		fr, _ := e.fnum(n, 1)
		rr, _ := e.fnum(n, 2)
		var pos, neg float64
		for i, x := range a {
			if x >= 0 {
				pos += x * math.Pow(1+rr, float64(len(a)-1-i))
			} else {
				neg += x / math.Pow(1+fr, float64(i))
			}
		}
		if neg == 0 || pos == 0 {
			return errv(ErrDiv)
		}
		return fin(math.Pow(pos/-neg, 1/float64(len(a)-1)) - 1)
	}
	cum := func(interest bool) fn {
		return func(e *Eval, n *node) Val {
			v := make([]float64, 6)
			for i := range v {
				x, er := e.fnum(n, i)
				if er != "" {
					return errv(er)
				}
				v[i] = x
			}
			rate, nper, pv, s, en, typ := v[0], v[1], v[2], v[3], v[4], v[5]
			if rate <= 0 || nper <= 0 || pv <= 0 || s < 1 || en < s || en > nper {
				return errv(ErrNum)
			}
			t := 0.0
			for p := s; p <= en; p++ {
				args := []*node{{k: 'n', n: rate}, {k: 'n', n: p}, {k: 'n', n: nper}, {k: 'n', n: pv}, {k: 'n', n: 0}, {k: 'n', n: typ}}
				name := "PPMT"
				if interest {
					name = "IPMT"
				}
				x := registry[name](e, &node{args: args})
				if x.K != 'n' {
					return x
				}
				t += x.N
			}
			return num(t)
		}
	}
	r["CUMIPMT"], r["CUMPRINC"] = cum(true), cum(false)
	xn := func(npv bool) fn {
		return func(e *Eval, n *node) Val {
			off := 0
			rate := 0.0
			if npv {
				x, er := e.fnum(n, 0)
				if er != "" {
					return errv(er)
				}
				rate, off = x, 1
			}
			cf, er := xs(e, n, off)
			if er != "" {
				return errv(er)
			}
			dv, _, _ := e.rng(n, off+1)
			var ds []float64
			for _, v := range dv {
				x, er := v.number()
				if er != "" {
					return errv(er)
				}
				ds = append(ds, x)
			}
			if len(cf) != len(ds) || len(cf) == 0 {
				return errv(ErrNum)
			}
			f := func(r float64) float64 {
				t := 0.0
				for i := range cf {
					t += cf[i] / math.Pow(1+r, (ds[i]-ds[0])/365)
				}
				return t
			}
			if npv {
				return fin(f(rate))
			}
			g, _ := e.fnumDef(n, 3, 0.1)
			return newton(f, g)
		}
	}
	r["XNPV"], r["XIRR"] = xn(true), xn(false)
}

func radix(from, to int) fn {
	return func(e *Eval, n *node) Val {
		v, _ := e.sc(n, 0)
		if v.K == 'e' {
			return v
		}
		i, err := strconv.ParseInt(strings.TrimSpace(v.Text()), from, 64)
		if err != nil {
			return errv(ErrNum)
		}
		out := strings.ToUpper(strconv.FormatInt(i, to))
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

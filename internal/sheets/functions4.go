package sheets

import (
	"math"
	"time"
)

func init() { registerBonds() }

// ---- day counts ----

func days30(a, b time.Time, european bool) float64 {
	d1, d2 := a.Day(), b.Day()
	if european {
		if d1 == 31 {
			d1 = 30
		}
		if d2 == 31 {
			d2 = 30
		}
	} else {
		lastFeb := func(t time.Time) bool { return t.Month() == time.February && t.AddDate(0, 0, 1).Month() == time.March }
		if lastFeb(a) && lastFeb(b) {
			d2 = 30
		}
		if lastFeb(a) {
			d1 = 30
		}
		if d2 == 31 && d1 >= 30 {
			d2 = 30
		}
		if d1 == 31 {
			d1 = 30
		}
	}
	return float64((b.Year()-a.Year())*360 + (int(b.Month())-int(a.Month()))*30 + d2 - d1)
}

func dayDiff(a, b float64, basis int) float64 {
	ta, tb := serialTime(math.Floor(a)), serialTime(math.Floor(b))
	switch basis {
	case 0:
		return days30(ta, tb, false)
	case 4:
		return days30(ta, tb, true)
	}
	return math.Floor(b) - math.Floor(a)
}

func yearBasis(basis int, a, b float64) float64 {
	switch basis {
	case 0, 2, 4:
		return 360
	case 3:
		return 365
	}
	ya, yb := serialTime(a).Year(), serialTime(b).Year()
	if ya == yb {
		if isLeap(ya) {
			return 366
		}
		return 365
	}
	t := 0.0
	for y := ya; y <= yb; y++ {
		if isLeap(y) {
			t += 366
		} else {
			t += 365
		}
	}
	return t / float64(yb-ya+1)
}

func isLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// couponDates gives the coupon date at or before and the one after settle, found by stepping back from maturity.
func couponDates(settle, mat float64, freq int) (pcd, ncd float64, n int) {
	step := 12 / freq
	mt := serialTime(mat)
	eom := mt.AddDate(0, 0, 1).Month() != mt.Month()
	at := func(k int) float64 {
		t := addMonths(mt, -k*step)
		if eom {
			t = time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		}
		return serial(t)
	}
	k := 0
	for at(k) > settle {
		k++
		if k > 5000 {
			break
		}
	}
	// at(k) is on or before settle, at(k-1) after it
	return at(k), at(k - 1), k
}

type bondArgs struct {
	settle, mat, freq, basis float64
}

func bondDates(e *Eval, n *node, si, mi int) (float64, float64, string) {
	s, er := dateArg(e, n, si)
	if er != "" {
		return 0, 0, er
	}
	m, er := dateArg(e, n, mi)
	if er != "" {
		return 0, 0, er
	}
	s, m = math.Floor(s), math.Floor(m)
	if s >= m {
		return 0, 0, ErrNum
	}
	return s, m, ""
}

func coupDays(settle, mat float64, freq, basis int) (bs, d, nc float64, n int) {
	pcd, ncd, k := couponDates(settle, mat, freq)
	switch basis {
	case 1:
		d = ncd - pcd
		bs, nc = settle-pcd, ncd-settle
	case 3:
		d = 365 / float64(freq)
		bs, nc = settle-pcd, ncd-settle
	case 2:
		d = 360 / float64(freq)
		bs, nc = settle-pcd, ncd-settle
	case 4:
		d = 360 / float64(freq)
		bs = dayDiff(pcd, settle, 4)
		nc = dayDiff(settle, ncd, 4)
	default:
		d = 360 / float64(freq)
		bs = dayDiff(pcd, settle, 0)
		nc = d - bs
	}
	return bs, d, nc, k
}

func bondPrice(settle, mat, rate, yld, red float64, freq, basis int) (float64, bool) {
	a, e, dsc, n := coupDays(settle, mat, freq, basis)
	if e == 0 || n < 1 {
		return 0, false
	}
	f := float64(freq)
	c := 100 * rate / f
	if n == 1 {
		return (red+c)/(1+(dsc/e)*yld/f) - c*a/e, true
	}
	p := red / math.Pow(1+yld/f, float64(n-1)+dsc/e)
	for k := 1; k <= n; k++ {
		p += c / math.Pow(1+yld/f, float64(k-1)+dsc/e)
	}
	return p - c*a/e, true
}

func registerBonds() {
	r := registry
	basisArg := func(e *Eval, n *node, i int) (int, string) {
		b, er := e.fnumDef(n, i, 0)
		if er != "" || b < 0 || b > 4 {
			return 0, ErrNum
		}
		return int(b), ""
	}
	freqArg := func(e *Eval, n *node, i int) (int, string) {
		f, er := e.fnum(n, i)
		if er != "" || (f != 1 && f != 2 && f != 4) {
			return 0, ErrNum
		}
		return int(f), ""
	}
	// securities priced by discount: settle, maturity, a, b, basis
	disc := func(name string, f func(dsm, b, x, y float64) float64) {
		r[name] = func(e *Eval, n *node) Val {
			s, m, er := bondDates(e, n, 0, 1)
			if er != "" {
				return errv(er)
			}
			x, er := e.fnum(n, 2)
			if er != "" {
				return errv(er)
			}
			y, er := e.fnum(n, 3)
			if er != "" {
				return errv(er)
			}
			basis, er := basisArg(e, n, 4)
			if er != "" {
				return errv(er)
			}
			if x <= 0 || y <= 0 {
				return errv(ErrNum)
			}
			dsm := dayDiff(s, m, basis)
			return fin(f(dsm, yearBasis(basis, s, m), x, y))
		}
	}
	disc("DISC", func(dsm, b, pr, red float64) float64 { return (red - pr) / red * b / dsm })
	disc("PRICEDISC", func(dsm, b, d, red float64) float64 { return red - d*red*dsm/b })
	disc("RECEIVED", func(dsm, b, inv, d float64) float64 { return inv / (1 - d*dsm/b) })
	disc("INTRATE", func(dsm, b, inv, red float64) float64 { return (red - inv) / inv * b / dsm })
	disc("YIELDDISC", func(dsm, b, pr, red float64) float64 { return (red/pr - 1) * b / dsm })
	tb := func(name string, f func(dsm, x float64) float64) {
		r[name] = func(e *Eval, n *node) Val {
			s, m, er := bondDates(e, n, 0, 1)
			if er != "" {
				return errv(er)
			}
			x, er := e.fnum(n, 2)
			if er != "" || x <= 0 {
				return errv(ErrNum)
			}
			dsm := m - s
			if dsm > 365 {
				return errv(ErrNum)
			}
			return fin(f(dsm, x))
		}
	}
	tb("TBILLPRICE", func(dsm, d float64) float64 { return 100 * (1 - d*dsm/360) })
	tb("TBILLYIELD", func(dsm, pr float64) float64 { return (100 - pr) / pr * 360 / dsm })
	tb("TBILLEQ", func(dsm, d float64) float64 {
		if dsm <= 182 {
			return 365 * d / (360 - d*dsm)
		}
		y := 365.0
		price := 1 - d*dsm/360
		a := dsm/(2*y) - 0.25
		b := dsm / y
		c := (price - 1) / price
		return (-b + math.Sqrt(b*b-4*a*c)) / (2 * a)
	})
	r["ACCRINTM"] = func(e *Eval, n *node) Val {
		s, m, er := bondDates(e, n, 0, 1)
		if er != "" {
			return errv(er)
		}
		rate, er := e.fnum(n, 2)
		if er != "" || rate <= 0 {
			return errv(ErrNum)
		}
		par, er := e.fnumDef(n, 3, 1000)
		if er != "" || par <= 0 {
			return errv(ErrNum)
		}
		basis, er := basisArg(e, n, 4)
		if er != "" {
			return errv(er)
		}
		return fin(par * rate * dayDiff(s, m, basis) / yearBasis(basis, s, m))
	}
	r["PRICEMAT"] = func(e *Eval, n *node) Val {
		s, m, er := bondDates(e, n, 0, 1)
		if er != "" {
			return errv(er)
		}
		iss, er := dateArg(e, n, 2)
		if er != "" {
			return errv(er)
		}
		rate, er := e.fnum(n, 3)
		if er != "" {
			return errv(er)
		}
		yld, er := e.fnum(n, 4)
		if er != "" {
			return errv(er)
		}
		basis, er := basisArg(e, n, 5)
		if er != "" {
			return errv(er)
		}
		b := yearBasis(basis, iss, m)
		dim, dsm, a := dayDiff(iss, m, basis), dayDiff(s, m, basis), dayDiff(iss, s, basis)
		return fin((100+dim/b*rate*100)/(1+dsm/b*yld) - a/b*rate*100)
	}
	r["YIELDMAT"] = func(e *Eval, n *node) Val {
		s, m, er := bondDates(e, n, 0, 1)
		if er != "" {
			return errv(er)
		}
		iss, er := dateArg(e, n, 2)
		if er != "" {
			return errv(er)
		}
		rate, er := e.fnum(n, 3)
		if er != "" {
			return errv(er)
		}
		pr, er := e.fnum(n, 4)
		if er != "" {
			return errv(er)
		}
		basis, er := basisArg(e, n, 5)
		if er != "" {
			return errv(er)
		}
		b := yearBasis(basis, iss, m)
		dim, dsm, a := dayDiff(iss, m, basis), dayDiff(s, m, basis), dayDiff(iss, s, basis)
		x := pr/100 + a/b*rate
		return fin(((1 + dim/b*rate) - x) / x * b / dsm)
	}
	coup := func(name string, f func(s, m float64, freq, basis int) Val) {
		r[name] = func(e *Eval, n *node) Val {
			s, m, er := bondDates(e, n, 0, 1)
			if er != "" {
				return errv(er)
			}
			freq, er := freqArg(e, n, 2)
			if er != "" {
				return errv(er)
			}
			basis, er := basisArg(e, n, 3)
			if er != "" {
				return errv(er)
			}
			return f(s, m, freq, basis)
		}
	}
	coup("COUPNUM", func(s, m float64, f, b int) Val { _, _, k := couponDates(s, m, f); return num(float64(k)) })
	coup("COUPPCD", func(s, m float64, f, b int) Val { p, _, _ := couponDates(s, m, f); return num(p) })
	coup("COUPNCD", func(s, m float64, f, b int) Val { _, c, _ := couponDates(s, m, f); return num(c) })
	coup("COUPDAYBS", func(s, m float64, f, b int) Val { a, _, _, _ := coupDays(s, m, f, b); return num(a) })
	coup("COUPDAYS", func(s, m float64, f, b int) Val { _, d, _, _ := coupDays(s, m, f, b); return num(d) })
	coup("COUPDAYSNC", func(s, m float64, f, b int) Val { _, _, c, _ := coupDays(s, m, f, b); return num(c) })
	r["PRICE"] = func(e *Eval, n *node) Val {
		s, m, er := bondDates(e, n, 0, 1)
		if er != "" {
			return errv(er)
		}
		rate, er := e.fnum(n, 2)
		if er != "" || rate < 0 {
			return errv(ErrNum)
		}
		yld, er := e.fnum(n, 3)
		if er != "" || yld < 0 {
			return errv(ErrNum)
		}
		red, er := e.fnum(n, 4)
		if er != "" || red <= 0 {
			return errv(ErrNum)
		}
		freq, er := freqArg(e, n, 5)
		if er != "" {
			return errv(er)
		}
		basis, er := basisArg(e, n, 6)
		if er != "" {
			return errv(er)
		}
		p, ok := bondPrice(s, m, rate, yld, red, freq, basis)
		if !ok {
			return errv(ErrNum)
		}
		return fin(p)
	}
	r["YIELD"] = func(e *Eval, n *node) Val {
		s, m, er := bondDates(e, n, 0, 1)
		if er != "" {
			return errv(er)
		}
		rate, er := e.fnum(n, 2)
		if er != "" || rate < 0 {
			return errv(ErrNum)
		}
		pr, er := e.fnum(n, 3)
		if er != "" || pr <= 0 {
			return errv(ErrNum)
		}
		red, er := e.fnum(n, 4)
		if er != "" || red <= 0 {
			return errv(ErrNum)
		}
		freq, er := freqArg(e, n, 5)
		if er != "" {
			return errv(er)
		}
		basis, er := basisArg(e, n, 6)
		if er != "" {
			return errv(er)
		}
		return newton(func(y float64) float64 {
			p, _ := bondPrice(s, m, rate, y, red, freq, basis)
			return p - pr
		}, 0.1)
	}
	dur := func(modified bool) fn {
		return func(e *Eval, n *node) Val {
			s, m, er := bondDates(e, n, 0, 1)
			if er != "" {
				return errv(er)
			}
			rate, er := e.fnum(n, 2)
			if er != "" || rate < 0 {
				return errv(ErrNum)
			}
			yld, er := e.fnum(n, 3)
			if er != "" || yld < 0 {
				return errv(ErrNum)
			}
			freq, er := freqArg(e, n, 4)
			if er != "" {
				return errv(er)
			}
			basis, er := basisArg(e, n, 5)
			if er != "" {
				return errv(er)
			}
			_, e2, dsc, k := coupDays(s, m, freq, basis)
			f := float64(freq)
			c := 100 * rate / f
			t0 := dsc / e2
			pv, wt := 0.0, 0.0
			for i := 1; i <= k; i++ {
				cf := c
				if i == k {
					cf += 100
				}
				tt := float64(i-1) + t0
				x := cf / math.Pow(1+yld/f, tt)
				pv += x
				wt += x * tt / f
			}
			d := wt / pv
			if modified {
				d /= 1 + yld/f
			}
			return fin(d)
		}
	}
	r["DURATION"], r["MDURATION"] = dur(false), dur(true)
	r["ACCRINT"] = func(e *Eval, n *node) Val {
		iss, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		first, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		set, er := dateArg(e, n, 2)
		if er != "" {
			return errv(er)
		}
		rate, er := e.fnum(n, 3)
		if er != "" || rate <= 0 {
			return errv(ErrNum)
		}
		par, er := e.fnumDef(n, 4, 1000)
		if er != "" || par <= 0 {
			return errv(ErrNum)
		}
		freq, er := freqArg(e, n, 5)
		if er != "" {
			return errv(er)
		}
		basis, er := basisArg(e, n, 6)
		if er != "" {
			return errv(er)
		}
		iss, first, set = math.Floor(iss), math.Floor(first), math.Floor(set)
		if iss >= set {
			return errv(ErrNum)
		}
		// coupon periods run from first_interest in both directions; add up what share of each lies between issue and settlement
		step := 12 / freq
		fm := serialTime(first)
		at := func(k int) float64 { return serial(addMonths(fm, k*step)) }
		k := 0
		for at(k) > iss {
			k--
		}
		total := 0.0
		for ; at(k) < set; k++ {
			p0, p1 := at(k), at(k+1)
			lo, hi := math.Max(p0, iss), math.Min(p1, set)
			if hi <= lo {
				continue
			}
			nl := 360 / float64(freq)
			switch basis {
			case 1:
				nl = p1 - p0
			case 3:
				nl = 365 / float64(freq)
			}
			total += dayDiff(lo, hi, basis) / nl
		}
		return fin(par * rate / float64(freq) * total)
	}
	r["AMORLINC"] = func(e *Eval, n *node) Val {
		cost, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		pur, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		first, er := dateArg(e, n, 2)
		if er != "" {
			return errv(er)
		}
		salv, er := e.fnum(n, 3)
		if er != "" {
			return errv(er)
		}
		per, er := e.fnum(n, 4)
		if er != "" || per < 0 {
			return errv(ErrNum)
		}
		rate, er := e.fnum(n, 5)
		if er != "" || rate <= 0 {
			return errv(ErrNum)
		}
		basis, er := basisArg(e, n, 6)
		if er != "" {
			return errv(er)
		}
		full := cost * rate
		firstDep := math.Round(dayDiff(pur, first, basis)/yearBasis(basis, pur, first)*rate*cost*1e9) / 1e9
		rem := cost - salv
		if per == 0 {
			return fin(math.Min(firstDep, rem))
		}
		rem -= firstDep
		for p := 1.0; p <= per; p++ {
			d := math.Min(full, math.Max(rem, 0))
			if p == per {
				return fin(d)
			}
			rem -= d
		}
		return num(0)
	}
	r["VDB"] = func(e *Eval, n *node) Val {
		cost, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		salv, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		life, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		st, er := e.fnum(n, 3)
		if er != "" {
			return errv(er)
		}
		en, er := e.fnum(n, 4)
		if er != "" {
			return errv(er)
		}
		fac, er := e.fnumDef(n, 5, 2)
		if er != "" {
			return errv(er)
		}
		noSwitch := false
		if len(n.args) > 6 {
			noSwitch = truthy(e.eval(n.args[6]))
		}
		if cost < 0 || salv < 0 || life <= 0 || st < 0 || en < st || en > life || fac <= 0 {
			return errv(ErrNum)
		}
		book, total := cost, 0.0
		for i := 0.0; i < math.Ceil(en); i++ {
			dep := book * fac / life
			if !noSwitch {
				if sl := (book - salv) / (life - i); sl > dep {
					dep = sl
				}
			}
			dep = math.Min(dep, math.Max(book-salv, 0))
			lo, hi := math.Max(i, st), math.Min(i+1, en)
			if hi > lo {
				total += dep * (hi - lo)
			}
			book -= dep
		}
		return fin(total)
	}
}

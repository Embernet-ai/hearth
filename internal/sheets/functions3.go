package sheets

import (
	"math"
	"math/cmplx"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func init() {
	registerDatabase()
	registerComplex()
	registerMisc()
	registerStats3()
}

// ---- database functions: DSUM(database, field, criteria) and the rest ----

func registerDatabase() {
	r := registry
	pick := func(e *Eval, n *node) (rows [][]Val, field int, er string) {
		db, dr, dc := e.rng(n, 0)
		if dr < 2 {
			return nil, 0, ErrValue
		}
		head := db[:dc]
		fv := e.eval(n.args[1])
		field = -1
		if fv.K == 'n' {
			field = int(fv.N) - 1
		} else {
			for i, h := range head {
				if strings.EqualFold(h.Text(), fv.Text()) {
					field = i
				}
			}
		}
		if field < 0 || field >= dc {
			return nil, 0, ErrValue
		}
		cr, crr, crc := e.rng(n, 2)
		if crr < 1 || crc < 1 {
			return nil, 0, ErrValue
		}
		cheads := cr[:crc]
		for i := 1; i < dr; i++ {
			row := db[i*dc : (i+1)*dc]
			ok := crr == 1                    // no criteria rows means every record
			for k := 1; k < crr && !ok; k++ { // criteria rows are ORed
				all := true
				for j := 0; j < crc; j++ {
					cv := cr[k*crc+j]
					if cv.K == 0 || (cv.K == 's' && cv.S == "") {
						continue
					}
					col := -1
					for hi, h := range head {
						if strings.EqualFold(h.Text(), cheads[j].Text()) {
							col = hi
						}
					}
					if col < 0 || !matches(row[col], cv) {
						all = false
						break
					}
				}
				if all {
					ok = true
				}
			}
			if ok {
				rows = append(rows, row)
			}
		}
		return rows, field, ""
	}
	agg := func(name string, f func(vals []float64, all []Val) Val) {
		r[name] = func(e *Eval, n *node) Val {
			if len(n.args) != 3 {
				return errv(ErrValue)
			}
			rows, field, er := pick(e, n)
			if er != "" {
				return errv(er)
			}
			var nums []float64
			var all []Val
			for _, row := range rows {
				all = append(all, row[field])
				if row[field].K == 'n' {
					nums = append(nums, row[field].N)
				}
			}
			return f(nums, all)
		}
	}
	agg("DSUM", func(v []float64, _ []Val) Val {
		t := 0.0
		for _, x := range v {
			t += x
		}
		return num(t)
	})
	agg("DCOUNT", func(v []float64, _ []Val) Val { return num(float64(len(v))) })
	agg("DCOUNTA", func(_ []float64, a []Val) Val {
		c := 0
		for _, x := range a {
			if x.K != 0 {
				c++
			}
		}
		return num(float64(c))
	})
	agg("DAVERAGE", func(v []float64, _ []Val) Val {
		if len(v) == 0 {
			return errv(ErrDiv)
		}
		return num(mean(v))
	})
	agg("DMAX", func(v []float64, _ []Val) Val {
		if len(v) == 0 {
			return num(0)
		}
		m := v[0]
		for _, x := range v {
			m = math.Max(m, x)
		}
		return num(m)
	})
	agg("DMIN", func(v []float64, _ []Val) Val {
		if len(v) == 0 {
			return num(0)
		}
		m := v[0]
		for _, x := range v {
			m = math.Min(m, x)
		}
		return num(m)
	})
	agg("DPRODUCT", func(v []float64, _ []Val) Val {
		t := 1.0
		for _, x := range v {
			t *= x
		}
		return num(t)
	})
	agg("DGET", func(_ []float64, a []Val) Val {
		switch len(a) {
		case 0:
			return errv(ErrValue)
		case 1:
			return a[0]
		}
		return errv(ErrNum)
	})
	for name, kind := range map[string][2]bool{"DSTDEV": {true, true}, "DSTDEVP": {false, true}, "DVAR": {true, false}, "DVARP": {false, false}} {
		sample, root := kind[0], kind[1]
		agg(name, func(v []float64, _ []Val) Val {
			s, ok := variance(v, sample)
			if !ok {
				return errv(ErrDiv)
			}
			if root {
				s = math.Sqrt(s)
			}
			return num(s)
		})
	}
}

// ---- complex numbers, kept as text the way Sheets keeps them: "3+4i" ----

func parseComplex(s string) (complex128, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if s == "" {
		return 0, false
	}
	suffix := "i"
	if strings.HasSuffix(s, "j") {
		suffix = "j"
	}
	if !strings.HasSuffix(s, suffix) {
		f, err := strconv.ParseFloat(s, 64)
		return complex(f, 0), err == nil
	}
	body := strings.TrimSuffix(s, suffix)
	split := -1
	for i := len(body) - 1; i > 0; i-- {
		if (body[i] == '+' || body[i] == '-') && body[i-1] != 'e' && body[i-1] != 'E' {
			split = i
			break
		}
	}
	re, im := "0", body
	if split > 0 {
		re, im = body[:split], body[split:]
	}
	if im == "" || im == "+" {
		im = "1"
	} else if im == "-" {
		im = "-1"
	}
	a, e1 := strconv.ParseFloat(re, 64)
	b, e2 := strconv.ParseFloat(im, 64)
	return complex(a, b), e1 == nil && e2 == nil
}

func fmtComplex(c complex128, suffix string) string {
	if math.IsNaN(real(c)) || math.IsNaN(imag(c)) {
		return ErrNum
	}
	round := func(x float64) float64 { return math.Round(x*1e12) / 1e12 }
	re, im := round(real(c)), round(imag(c))
	switch {
	case im == 0:
		return FormatNum(re)
	case re == 0 && im == 1:
		return suffix
	case re == 0 && im == -1:
		return "-" + suffix
	case re == 0:
		return FormatNum(im) + suffix
	}
	sgn := "+"
	if im < 0 {
		sgn, im = "-", -im
	}
	is := FormatNum(im)
	if im == 1 {
		is = ""
	}
	return FormatNum(re) + sgn + is + suffix
}

func registerComplex() {
	r := registry
	cx := func(e *Eval, n *node, i int) (complex128, string) {
		if i >= len(n.args) {
			return 0, ErrValue
		}
		v := e.eval(n.args[i])
		if v.K == 'e' {
			return 0, v.S
		}
		c, ok := parseComplex(v.Text())
		if !ok {
			return 0, ErrNum
		}
		return c, ""
	}
	suf := func(e *Eval, n *node, i int) string {
		if i < len(n.args) {
			if s, _ := e.fstr(n, i); s == "j" {
				return "j"
			}
		}
		return "i"
	}
	un := func(name string, f func(complex128) complex128) {
		r[name] = func(e *Eval, n *node) Val {
			c, er := cx(e, n, 0)
			if er != "" {
				return errv(er)
			}
			s := fmtComplex(f(c), "i")
			if strings.HasPrefix(s, "#") {
				return errv(s)
			}
			return txt(s)
		}
	}
	num1 := func(name string, f func(complex128) float64) {
		r[name] = func(e *Eval, n *node) Val {
			c, er := cx(e, n, 0)
			if er != "" {
				return errv(er)
			}
			return fin(f(c))
		}
	}
	un("IMCONJUGATE", cmplx.Conj)
	un("IMEXP", cmplx.Exp)
	un("IMLN", cmplx.Log)
	un("IMLOG10", cmplx.Log10)
	un("IMLOG", cmplx.Log)
	un("IMLOG2", func(c complex128) complex128 { return cmplx.Log(c) / complex(math.Ln2, 0) })
	un("IMSQRT", cmplx.Sqrt)
	un("IMSIN", cmplx.Sin)
	un("IMCOS", cmplx.Cos)
	un("IMTAN", cmplx.Tan)
	un("IMSINH", cmplx.Sinh)
	un("IMCOSH", cmplx.Cosh)
	un("IMTANH", cmplx.Tanh)
	un("IMCSC", func(c complex128) complex128 { return 1 / cmplx.Sin(c) })
	un("IMSEC", func(c complex128) complex128 { return 1 / cmplx.Cos(c) })
	un("IMCOT", func(c complex128) complex128 { return 1 / cmplx.Tan(c) })
	un("IMCSCH", func(c complex128) complex128 { return 1 / cmplx.Sinh(c) })
	un("IMSECH", func(c complex128) complex128 { return 1 / cmplx.Cosh(c) })
	un("IMCOTH", func(c complex128) complex128 { return 1 / cmplx.Tanh(c) })
	num1("IMABS", cmplx.Abs)
	num1("IMREAL", func(c complex128) float64 { return real(c) })
	num1("IMAGINARY", func(c complex128) float64 { return imag(c) })
	num1("IMARGUMENT", cmplx.Phase)
	two := func(name string, f func(a, b complex128) complex128) {
		r[name] = func(e *Eval, n *node) Val {
			a, er := cx(e, n, 0)
			if er != "" {
				return errv(er)
			}
			b, er := cx(e, n, 1)
			if er != "" {
				return errv(er)
			}
			s := fmtComplex(f(a, b), "i")
			if strings.HasPrefix(s, "#") {
				return errv(s)
			}
			return txt(s)
		}
	}
	two("IMDIV", func(a, b complex128) complex128 { return a / b })
	two("IMSUB", func(a, b complex128) complex128 { return a - b })
	r["IMPOWER"] = func(e *Eval, n *node) Val {
		c, er := cx(e, n, 0)
		if er != "" {
			return errv(er)
		}
		p, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		return txt(fmtComplex(cmplx.Pow(c, complex(p, 0)), "i"))
	}
	sum := func(prod bool) fn {
		return func(e *Eval, n *node) Val {
			acc := complex(0, 0)
			if prod {
				acc = 1
			}
			for i := range n.args {
				vs, _, _ := e.rng(n, i)
				for _, v := range vs {
					if v.K == 'e' {
						return v
					}
					if v.K == 0 {
						continue
					}
					c, ok := parseComplex(v.Text())
					if !ok {
						return errv(ErrNum)
					}
					if prod {
						acc *= c
					} else {
						acc += c
					}
				}
			}
			return txt(fmtComplex(acc, "i"))
		}
	}
	r["IMSUM"], r["IMPRODUCT"] = sum(false), sum(true)
	r["COMPLEX"] = func(e *Eval, n *node) Val {
		a, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		return txt(fmtComplex(complex(a, b), suf(e, n, 2)))
	}
}

// ---- the rest: spreadsheet bookkeeping, units, working days ----

var unitTable = map[string][2]interface{}{ // unit -> {family, factor to the family's base}
	"m": {"length", 1.0}, "km": {"length", 1000.0}, "cm": {"length", 0.01}, "mm": {"length", 0.001}, "in": {"length", 0.0254},
	"ft": {"length", 0.3048}, "yd": {"length", 0.9144}, "mi": {"length", 1609.344}, "nmi": {"length", 1852.0},
	"g": {"mass", 1.0}, "kg": {"mass", 1000.0}, "mg": {"mass", 0.001}, "lbm": {"mass", 453.59237}, "oz": {"mass", 28.349523125}, "ozm": {"mass", 28.349523125},
	"sec": {"time", 1.0}, "s": {"time", 1.0}, "min": {"time", 60.0}, "hr": {"time", 3600.0}, "day": {"time", 86400.0}, "yr": {"time", 31557600.0},
	"l": {"volume", 1.0}, "ml": {"volume", 0.001}, "gal": {"volume", 3.785411784}, "qt": {"volume", 0.946352946}, "pt": {"volume", 0.473176473},
	"cup": {"volume", 0.2365882365}, "tsp": {"volume", 0.00492892159375}, "tbs": {"volume", 0.01478676478125},
	"j": {"energy", 1.0}, "kj": {"energy", 1000.0}, "cal": {"energy", 4.184}, "kcal": {"energy", 4184.0}, "wh": {"energy", 3600.0}, "kwh": {"energy", 3600000.0}, "btu": {"energy", 1055.05585262},
	"w": {"power", 1.0}, "kw": {"power", 1000.0}, "hp": {"power", 745.69987158227},
	"pa": {"pressure", 1.0}, "kpa": {"pressure", 1000.0}, "bar": {"pressure", 100000.0}, "atm": {"pressure", 101325.0}, "psi": {"pressure", 6894.757293168}, "mmhg": {"pressure", 133.322387415},
	"n": {"force", 1.0}, "lbf": {"force", 4.4482216152605},
	"m/s": {"speed", 1.0}, "km/h": {"speed", 1.0 / 3.6}, "mph": {"speed", 0.44704}, "kn": {"speed", 0.514444444444},
	"bit": {"info", 1.0}, "byte": {"info", 8.0}, "kbyte": {"info", 8000.0}, "mbyte": {"info", 8e6}, "gbyte": {"info", 8e9},
}

func convertUnit(x float64, from, to string) (float64, bool) {
	// temperatures are offsets, not factors
	temp := map[string]bool{"C": true, "F": true, "K": true, "cel": true, "fah": true, "kel": true}
	if temp[from] && temp[to] {
		k := 0.0
		switch from {
		case "C", "cel":
			k = x + 273.15
		case "F", "fah":
			k = (x-32)*5/9 + 273.15
		default:
			k = x
		}
		switch to {
		case "C", "cel":
			return k - 273.15, true
		case "F", "fah":
			return (k-273.15)*9/5 + 32, true
		}
		return k, true
	}
	a, ok1 := unitTable[from]
	b, ok2 := unitTable[to]
	if !ok1 || !ok2 || a[0] != b[0] {
		if !ok1 {
			a, ok1 = unitTable[strings.ToLower(from)]
		}
		if !ok2 {
			b, ok2 = unitTable[strings.ToLower(to)]
		}
		if !ok1 || !ok2 || a[0] != b[0] {
			return 0, false
		}
	}
	return x * a[1].(float64) / b[1].(float64), true
}

func weekendMask(e *Eval, n *node, i int) ([7]bool, string) {
	var m [7]bool // Sunday is 0
	m[time.Saturday], m[time.Sunday] = true, true
	if i >= len(n.args) {
		return m, ""
	}
	v := e.eval(n.args[i])
	if v.K == 'e' {
		return m, v.S
	}
	if v.K == 's' && len(v.S) == 7 { // "0000011", Monday first
		m = [7]bool{}
		for k, c := range v.S {
			m[(k+1)%7] = c == '1'
		}
		return m, ""
	}
	x, er := v.number()
	if er != "" {
		return m, er
	}
	m = [7]bool{}
	switch k := int(x); {
	case k >= 1 && k <= 7: // two days: 1 Sat+Sun, 2 Sun+Mon, ... 7 Fri+Sat
		a := (k + 5) % 7 // the first of the pair, as a Go weekday
		m[a], m[(a+1)%7] = true, true
		if k == 1 {
			m = [7]bool{}
			m[time.Saturday], m[time.Sunday] = true, true
		}
	case k >= 11 && k <= 17: // one day: 11 Sunday ... 17 Saturday
		m[(k-11)%7] = true
	default:
		return m, ErrNum
	}
	return m, ""
}

func registerMisc() {
	r := registry
	r["SHEET"] = func(e *Eval, n *node) Val { return num(1) }
	r["SHEETS"] = func(e *Eval, n *node) Val { return num(1) }
	r["CONVERT"] = func(e *Eval, n *node) Val {
		x, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		a, er := e.fstr(n, 1)
		if er != "" {
			return errv(er)
		}
		b, er := e.fstr(n, 2)
		if er != "" {
			return errv(er)
		}
		v, ok := convertUnit(x, a, b)
		if !ok {
			return errv(ErrNA)
		}
		return fin(v)
	}
	r["CELL"] = func(e *Eval, n *node) Val {
		kind, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		var ref *node
		if len(n.args) > 1 {
			ref = n.args[1]
		}
		if ref == nil || (ref.k != 'r' && ref.k != 'g') {
			return errv(ErrRef)
		}
		row, col, _ := ParseAddr(ref.r1)
		switch strings.ToLower(kind) {
		case "address":
			return txt("$" + ColName(col) + "$" + strconv.Itoa(row+1))
		case "row":
			return num(float64(row + 1))
		case "col":
			return num(float64(col + 1))
		case "contents":
			if ev := e.forNode(ref); ev != nil {
				return ev.Cell(ref.r1)
			}
			return errv(ErrRef)
		case "type":
			ev := e.forNode(ref)
			if ev == nil {
				return errv(ErrRef)
			}
			v := ev.Cell(ref.r1)
			switch v.K {
			case 0:
				return txt("b")
			case 's':
				return txt("l")
			}
			return txt("v")
		}
		return errv(ErrValue)
	}
	r["OFFSET"] = func(e *Eval, n *node) Val {
		if len(n.args) < 3 || (n.args[0].k != 'r' && n.args[0].k != 'g') {
			return errv(ErrValue)
		}
		dr, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		dc, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		r0, c0, _ := ParseAddr(n.args[0].r1)
		h, w := 1, 1
		if n.args[0].k == 'g' {
			r2, c2, _ := ParseAddr(n.args[0].r2)
			h, w = r2-r0+1, c2-c0+1
		}
		if len(n.args) > 3 {
			x, er := e.fnum(n, 3)
			if er != "" || x < 1 {
				return errv(ErrRef)
			}
			h = int(x)
		}
		if len(n.args) > 4 {
			x, er := e.fnum(n, 4)
			if er != "" || x < 1 {
				return errv(ErrRef)
			}
			w = int(x)
		}
		r1, c1 := r0+int(dr), c0+int(dc)
		if r1 < 0 || c1 < 0 || r1+h > MaxRows || c1+w > MaxCols {
			return errv(ErrRef)
		}
		ev := e.forNode(n.args[0])
		if ev == nil {
			return errv(ErrRef)
		}
		if h == 1 && w == 1 {
			return ev.Cell(Addr(r1, c1))
		}
		out := make([]Val, 0, h*w)
		for i := 0; i < h; i++ {
			for j := 0; j < w; j++ {
				out = append(out, ev.Cell(Addr(r1+i, c1+j)))
			}
		}
		return arrOf(h, w, out)
	}
	r["NETWORKDAYS.INTL"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := dateArg(e, n, 1)
		if er != "" {
			return errv(er)
		}
		mask, er := weekendMask(e, n, 2)
		if er != "" {
			return errv(er)
		}
		hol := map[int]bool{}
		if len(n.args) > 3 {
			vs, _, _ := e.rng(n, 3)
			for _, v := range vs {
				if v.K == 'n' {
					hol[int(math.Floor(v.N))] = true
				}
			}
		}
		sign := 1.0
		if a > b {
			a, b, sign = b, a, -1
		}
		c := 0
		for d := int(math.Floor(a)); d <= int(math.Floor(b)); d++ {
			if !mask[serialTime(float64(d)).Weekday()] && !hol[d] {
				c++
			}
		}
		return num(sign * float64(c))
	}
	r["WORKDAY.INTL"] = func(e *Eval, n *node) Val {
		a, er := dateArg(e, n, 0)
		if er != "" {
			return errv(er)
		}
		k, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		mask, er := weekendMask(e, n, 2)
		if er != "" {
			return errv(er)
		}
		hol := map[int]bool{}
		if len(n.args) > 3 {
			vs, _, _ := e.rng(n, 3)
			for _, v := range vs {
				if v.K == 'n' {
					hol[int(math.Floor(v.N))] = true
				}
			}
		}
		step := 1
		if k < 0 {
			step = -1
		}
		d := int(math.Floor(a))
		for left := int(math.Abs(k)); left > 0; {
			d += step
			if !mask[serialTime(float64(d)).Weekday()] && !hol[d] {
				left--
			}
		}
		return num(float64(d))
	}
	r["DETECTLANGUAGE"] = func(e *Eval, n *node) Val {
		s, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		return txt(detectLanguage(s))
	}
}

// ---- language detection, local: the script decides first, then common words ----

var stopWords = map[string]string{}

func init() {
	for lang, words := range map[string]string{
		"en": "the and of to in is that it for was on are with as be this have from or by not but what all were when your can said there use an each which she do how their if will up other about out many then them these so some her would make like him into time has look two more write go see number no way could people my than first water been call who oil its now find long down day did get come made may part",
		"es": "el la de que y en los se del las un por con no una su para es al lo como más pero sus le ya o este sí porque esta entre cuando muy sin sobre también me hasta hay donde quien desde todo nos durante todos uno les ni contra otros ese eso ante ellos e esto mí antes algunos qué unos yo otro otras otra él tanto esa estos mucho quienes nada muchos cual poco ella estar estas algunas algo nosotros",
		"fr": "le de un être et à il avoir ne je son que se qui ce dans en du elle au pour pas que vous par sur faire plus dire me on mon lui nous comme mais pouvoir avec tout y aller voir en bien où sans tu ou leur homme si deux mari moi vouloir te femme venir quand grand celui si notre devoir là jour prendre même votre rien petit encore aussi quelque dont tout mer",
		"de": "der die und in den von zu das mit sich des auf für ist im dem nicht ein eine als auch es an werden aus er hat dass sie nach wird bei einer um am sind noch wie einem über einen so zum war haben nur oder aber vor zur bis mehr durch man sein wurde sei prozent hatte kann gegen vom können schon wenn habe seine mark ihre dann unter wir soll ich eines es jahr zwei jahren diese dieser wieder keine uns",
		"it": "il di che è e la per un in con non una sono mi ho ma lo ha le si cosa se io come ti tu questo no qui hai del bene perché sì al della te mio più tutto gli ci da cui sei era anche quando molto dei fare ancora solo nel essere noi quello niente così casa mia lei dove dire loro sua adesso questa tutti",
		"pt": "de a o que e do da em um para é com não uma os no se na por mais as dos como mas foi ao ele das tem à seu sua ou ser quando muito há nos já está eu também só pelo pela até isso ela entre era depois sem mesmo aos ter seus quem nas me esse eles estão você tinha foram essa num nem suas meu às minha têm numa",
		"nl": "de en van ik te dat die in een hij het niet zijn is was op aan met als voor had er maar om hem dan zou of wat mijn men dit zo door over ze zich bij ook tot je mij uit der daar haar naar heb hoe heeft hebben deze u want nog zal me zij nu ge geen omdat iets worden toch al waren veel meer doen toen moet ben zonder kan hun dus alles onder ja eens hier wie werd altijd doch wordt wezen kunnen ons zelf tegen na reeds wil kon niets uw iemand geweest andere",
		"pl": "i w nie na to się z do że jest o jak ale co po tak za od przez tylko już czy dla ten tym jego go ma te są być był mnie mi tu gdy sobie bardzo ich jej które który też bo będzie przy lub przed jeszcze",
		"sv": "och att det som en är av för med har den till inte om ett på jag var men de vi så kan man när år från ska eller hade sin vid sig här nu även blir över efter mycket utan denna dessa mellan samt",
		"tr": "ve bir bu da de için ile çok daha ne gibi ama en o var olarak mı mi kadar sonra ben sen biz siz onlar her değil şey ki ya hem ancak",
	} {
		for _, w := range strings.Fields(words) {
			if cur, ok := stopWords[w]; ok && cur != lang {
				stopWords[w] = "" // shared by two languages, carries no vote
				continue
			}
			stopWords[w] = lang
		}
	}
}

func detectLanguage(s string) string {
	var han, kana, hangul, cyr, arab, hebr, deva, thai, greek, latin int
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Cyrillic, r):
			cyr++
		case unicode.Is(unicode.Arabic, r):
			arab++
		case unicode.Is(unicode.Hebrew, r):
			hebr++
		case unicode.Is(unicode.Devanagari, r):
			deva++
		case unicode.Is(unicode.Thai, r):
			thai++
		case unicode.Is(unicode.Greek, r):
			greek++
		case unicode.IsLetter(r):
			latin++
		}
	}
	best, lang := 0, ""
	for _, c := range []struct {
		n int
		l string
	}{{kana, "ja"}, {hangul, "ko"}, {han, "zh"}, {cyr, "ru"}, {arab, "ar"}, {hebr, "he"}, {deva, "hi"}, {thai, "th"}, {greek, "el"}} {
		if c.n > best {
			best, lang = c.n, c.l
		}
	}
	if best > latin {
		if lang == "zh" && kana > 0 {
			return "ja"
		}
		return lang
	}
	votes := map[string]int{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if l := stopWords[w]; l != "" {
			votes[l]++
		}
	}
	best, lang = 0, ""
	for l, v := range votes {
		if v > best || (v == best && l < lang) {
			best, lang = v, l
		}
	}
	if lang == "" {
		return "en"
	}
	return lang
}

// ---- the statistics that were left ----

func registerStats3() {
	r := registry
	bi := func(e *Eval, n *node) Val {
		p, er := e.fnum(n, 0)
		if er != "" || p <= 0 || p >= 1 {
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
		lo, _ := e.fnumDef(n, 3, 0)
		hi, _ := e.fnumDef(n, 4, 1)
		return num(lo + (hi-lo)*invert(func(x float64) float64 { return regIncBeta(a, b, x) }, p, 0, 1))
	}
	r["BETA.INV"], r["BETAINV"] = bi, bi
	finv := func(rt bool) fn {
		return func(e *Eval, n *node) Val {
			p, er := e.fnum(n, 0)
			if er != "" || p <= 0 || p >= 1 {
				return errv(ErrNum)
			}
			d1, er := e.fnum(n, 1)
			if er != "" || d1 < 1 {
				return errv(ErrNum)
			}
			d2, er := e.fnum(n, 2)
			if er != "" || d2 < 1 {
				return errv(ErrNum)
			}
			if rt {
				p = 1 - p
			}
			return num(invert(func(x float64) float64 { return regIncBeta(d1/2, d2/2, d1*x/(d1*x+d2)) }, p, 0, 1e6))
		}
	}
	r["F.INV"], r["F.INV.RT"], r["FINV"] = finv(false), finv(true), finv(true)
	r["HYPGEOM.DIST"] = func(e *Eval, n *node) Val {
		s, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		ns, _ := e.fnum(n, 1)
		ps, _ := e.fnum(n, 2)
		np, er := e.fnum(n, 3)
		if er != "" || s < 0 || s > ns || s > ps || ns-s > np-ps || ns > np || ps > np {
			return errv(ErrNum)
		}
		cum := false
		if len(n.args) > 4 {
			cum = truthy(e.eval(n.args[4]))
		}
		pm := func(k float64) float64 {
			return math.Exp(lc(ps, k) + lc(np-ps, ns-k) - lc(np, ns))
		}
		if !cum {
			return num(pm(math.Floor(s)))
		}
		t := 0.0
		for k := 0.0; k <= math.Floor(s); k++ {
			if k <= ps && ns-k <= np-ps && ns-k >= 0 {
				t += pm(k)
			}
		}
		return num(t)
	}
	r["HYPGEOMDIST"] = func(e *Eval, n *node) Val {
		args := append(append([]*node{}, n.args...), &node{k: 'b'})
		return registry["HYPGEOM.DIST"](e, &node{args: args})
	}
	nb := func(e *Eval, n *node) Val {
		f, er := e.fnum(n, 0)
		if er != "" {
			return errv(er)
		}
		s, er := e.fnum(n, 1)
		if er != "" {
			return errv(er)
		}
		p, er := e.fnum(n, 2)
		if er != "" || p < 0 || p > 1 || f < 0 || s < 1 {
			return errv(ErrNum)
		}
		f = math.Floor(f)
		cum := false
		if len(n.args) > 3 {
			cum = truthy(e.eval(n.args[3]))
		}
		pm := func(k float64) float64 { return math.Exp(lc(k+s-1, k) + s*math.Log(p) + k*math.Log(1-p)) }
		if !cum {
			return num(pm(f))
		}
		t := 0.0
		for k := 0.0; k <= f; k++ {
			t += pm(k)
		}
		return num(t)
	}
	r["NEGBINOM.DIST"], r["NEGBINOMDIST"] = nb, nb
	r["PROB"] = func(e *Eval, n *node) Val {
		x, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		p, er := xs(e, n, 1)
		if er != "" || len(x) != len(p) || len(x) == 0 {
			return errv(ErrNA)
		}
		lo, er := e.fnum(n, 2)
		if er != "" {
			return errv(er)
		}
		hi := lo
		if len(n.args) > 3 {
			hi, _ = e.fnum(n, 3)
		}
		t, tot := 0.0, 0.0
		for i := range x {
			if p[i] < 0 || p[i] > 1 {
				return errv(ErrNum)
			}
			tot += p[i]
			if x[i] >= lo && x[i] <= hi {
				t += p[i]
			}
		}
		if math.Abs(tot-1) > 1e-9 {
			return errv(ErrNum)
		}
		return num(t)
	}
	r["CHISQ.TEST"] = func(e *Eval, n *node) Val {
		o, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		x, er := xs(e, n, 1)
		if er != "" || len(o) != len(x) || len(o) < 2 {
			return errv(ErrNA)
		}
		_, rows, cols := e.rng(n, 0)
		df := float64((rows - 1) * (cols - 1))
		if rows == 1 || cols == 1 {
			df = float64(len(o) - 1)
		}
		t := 0.0
		for i := range o {
			if x[i] == 0 {
				return errv(ErrDiv)
			}
			t += (o[i] - x[i]) * (o[i] - x[i]) / x[i]
		}
		return num(1 - regIncGamma(df/2, t/2))
	}
	r["CHITEST"] = r["CHISQ.TEST"]
	r["F.TEST"] = func(e *Eval, n *node) Val {
		a, er := xs(e, n, 0)
		if er != "" || len(a) < 2 {
			return errv(ErrDiv)
		}
		b, er := xs(e, n, 1)
		if er != "" || len(b) < 2 {
			return errv(ErrDiv)
		}
		va, _ := variance(a, true)
		vb, _ := variance(b, true)
		if va == 0 || vb == 0 {
			return errv(ErrDiv)
		}
		f, d1, d2 := va/vb, float64(len(a)-1), float64(len(b)-1)
		p := regIncBeta(d1/2, d2/2, d1*f/(d1*f+d2))
		return num(2 * math.Min(p, 1-p))
	}
	r["FTEST"] = r["F.TEST"]
	tt := func(e *Eval, n *node) Val {
		a, er := xs(e, n, 0)
		if er != "" {
			return errv(er)
		}
		b, er := xs(e, n, 1)
		if er != "" {
			return errv(er)
		}
		tails, er := e.fnum(n, 2)
		if er != "" || (tails != 1 && tails != 2) {
			return errv(ErrNum)
		}
		typ, er := e.fnum(n, 3)
		if er != "" {
			return errv(er)
		}
		var t, df float64
		switch int(typ) {
		case 1:
			if len(a) != len(b) || len(a) < 2 {
				return errv(ErrNA)
			}
			d := make([]float64, len(a))
			for i := range a {
				d[i] = a[i] - b[i]
			}
			v, _ := variance(d, true)
			if v == 0 {
				return errv(ErrDiv)
			}
			t, df = mean(d)/math.Sqrt(v/float64(len(d))), float64(len(d)-1)
		case 2, 3:
			if len(a) < 2 || len(b) < 2 {
				return errv(ErrDiv)
			}
			va, _ := variance(a, true)
			vb, _ := variance(b, true)
			na, nb := float64(len(a)), float64(len(b))
			if int(typ) == 2 {
				sp := ((na-1)*va + (nb-1)*vb) / (na + nb - 2)
				t, df = (mean(a)-mean(b))/math.Sqrt(sp*(1/na+1/nb)), na+nb-2
			} else {
				se := va/na + vb/nb
				t = (mean(a) - mean(b)) / math.Sqrt(se)
				df = se * se / ((va/na)*(va/na)/(na-1) + (vb/nb)*(vb/nb)/(nb-1))
			}
		default:
			return errv(ErrNum)
		}
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return errv(ErrDiv)
		}
		p := 1 - tCDF(math.Abs(t), df)
		return num(p * tails)
	}
	r["T.TEST"], r["TTEST"] = tt, tt
}

// lc is the log of the number of ways to choose k of n.
func lc(n, k float64) float64 { return lg(n+1) - lg(k+1) - lg(n-k+1) }

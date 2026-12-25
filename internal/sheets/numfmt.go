package sheets

import (
	"math"
	"strconv"
	"strings"
)

// Number formats in the spreadsheet's own code language: sections for positive, negative, zero and text split by
// semicolons; 0, # and ? for digits; a comma for thousands; a point for decimals; % to scale by a hundred; E+00 for
// scientific; "quoted" and \escaped text; [Red] colors; and y m d h s with AM/PM for dates and times. This is the code
// language Sheets writes in Format > Number > Custom number format, so a format copied from there reads the same.

// NumberFormats are the formats the Format menu offers by name; a cell stores the code.
var NumberFormats = []struct{ Name, Code string }{
	{"Automatic", ""},
	{"Plain text", "@"},
	{"Number", "#,##0.00"},
	{"Percent", "0.00%"},
	{"Scientific", "0.00E+00"},
	{"Accounting", `_($* #,##0.00_);_($* (#,##0.00);_($* "-"??_);_(@_)`},
	{"Financial", "#,##0.00;(#,##0.00)"},
	{"Currency", "$#,##0.00"},
	{"Currency rounded", "$#,##0"},
	{"Date", "m/d/yyyy"},
	{"Time", "h:mm:ss AM/PM"},
	{"Date time", "m/d/yyyy h:mm:ss"},
	{"Duration", "[h]:mm:ss"},
}

type fmtTok struct {
	kind byte // 'l' literal, 'd' digit placeholder (0 # ?), '.' point, ',' comma, '%' percent, 'E' exponent, 't' date or time part, '@' text, 'g' General, '/' fraction bar
	s    string
}

// splitSections cuts a code at semicolons that are not inside quotes or brackets.
func splitSections(code string) []string {
	var out []string
	start, inq, inb := 0, false, false
	for i := 0; i < len(code); i++ {
		switch c := code[i]; {
		case c == '\\' && !inq:
			i++
		case c == '"':
			inq = !inq
		case c == '[' && !inq:
			inb = true
		case c == ']' && !inq:
			inb = false
		case c == ';' && !inq && !inb:
			out = append(out, code[start:i])
			start = i + 1
		}
	}
	return append(out, code[start:])
}

var colorNames = map[string]bool{"black": true, "blue": true, "cyan": true, "green": true, "magenta": true, "red": true, "white": true, "yellow": true}

// tokenize reads one section. It also answers the color the section asks for and whether it is a date or time.
func tokenize(sec string) (toks []fmtTok, color string, isDate bool) {
	lit := func(s string) { toks = append(toks, fmtTok{'l', s}) }
	for i := 0; i < len(sec); {
		c := sec[i]
		switch {
		case c == '"':
			j := strings.IndexByte(sec[i+1:], '"')
			if j < 0 {
				lit(sec[i+1:])
				i = len(sec)
			} else {
				lit(sec[i+1 : i+1+j])
				i += j + 2
			}
		case c == '\\' && i+1 < len(sec):
			lit(sec[i+1 : i+2])
			i += 2
		case c == '_' && i+1 < len(sec):
			lit(" ")
			i += 2
		case c == '*' && i+1 < len(sec):
			lit(" ")
			i += 2
		case c == '[':
			j := strings.IndexByte(sec[i:], ']')
			if j < 0 {
				i = len(sec)
				break
			}
			in := sec[i+1 : i+j]
			low := strings.ToLower(in)
			switch {
			case colorNames[low]:
				color = low
			case strings.HasPrefix(low, "color"):
				color = low
			case low == "h" || low == "hh" || low == "m" || low == "mm" || low == "s" || low == "ss":
				toks = append(toks, fmtTok{'t', "[" + low + "]"})
				isDate = true
			case strings.HasPrefix(in, "$"): // [$€-407]: the currency sign before the dash
				sign, _, _ := strings.Cut(in[1:], "-")
				if sign != "" {
					lit(sign)
				}
			}
			i += j + 1
		case c == '0' || c == '#' || c == '?':
			toks = append(toks, fmtTok{'d', string(c)})
			i++
		case c == '.':
			toks = append(toks, fmtTok{'.', "."})
			i++
		case c == ',':
			toks = append(toks, fmtTok{',', ","})
			i++
		case c == '%':
			toks = append(toks, fmtTok{'%', "%"})
			i++
		case c == '@':
			toks = append(toks, fmtTok{'@', "@"})
			i++
		case c == '/':
			toks = append(toks, fmtTok{'/', "/"})
			i++
		case (c == 'E' || c == 'e') && i+1 < len(sec) && (sec[i+1] == '+' || sec[i+1] == '-'):
			toks = append(toks, fmtTok{'E', string(sec[i+1])})
			i += 2
		case strings.HasPrefix(strings.ToLower(sec[i:]), "general"):
			toks = append(toks, fmtTok{'g', ""})
			i += 7
		case strings.HasPrefix(strings.ToUpper(sec[i:]), "AM/PM"):
			toks = append(toks, fmtTok{'t', "AM/PM"})
			isDate = true
			i += 5
		case strings.HasPrefix(strings.ToUpper(sec[i:]), "A/P"):
			toks = append(toks, fmtTok{'t', "A/P"})
			isDate = true
			i += 3
		case strings.IndexByte("yYmMdDhHsS", c) >= 0:
			j := i
			for j < len(sec) && (sec[j]|0x20) == (c|0x20) {
				j++
			}
			toks = append(toks, fmtTok{'t', strings.ToLower(sec[i:j])})
			isDate = true
			i = j
		default:
			lit(string(c))
			i++
		}
	}
	return
}

// FormatNumber writes a number with a format code. The second answer is the color the code asks for, or "".
func FormatNumber(code string, x float64) (string, string) { return FormatNumberIn(code, x, "") }

// FormatNumberIn is FormatNumber under a sheet locale: the built in date, time and currency codes take the locale's
// style, month and day names are the locale's, and numbers carry its decimal and thousands marks. An empty or unknown
// locale is US English.
func FormatNumberIn(code string, x float64, locale string) (string, string) {
	ld := localeOf(locale)
	if ld != nil {
		code = ld.localizeCode(code)
	}
	t, c := formatNumber(code, x, ld)
	if ld != nil && ld.Dec != "." && !codeIsDate(code) {
		t = ld.swapMarks(t)
		if strings.Contains(ld.Cur, ".") { // a symbol such as р. keeps its dot, which the marks swap turned into the decimal mark
			t = strings.Replace(t, ld.swapMarks(ld.Cur), ld.Cur, 1)
		}
		if ld.Minus != "" && x < 0 && strings.HasPrefix(t, "-") { // the true minus where Google writes it
			t = ld.Minus + t[1:]
		}
	}
	return t, c
}

func codeIsDate(code string) bool {
	for _, sec := range splitSections(code) {
		if _, _, d := tokenize(sec); d {
			return true
		}
	}
	return false
}

func formatNumber(code string, x float64, ld *localeData) (string, string) {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return FormatNum(x), ""
	}
	secs := splitSections(code)
	idx, useAbs := 0, false
	switch {
	case len(secs) == 1:
		useAbs = false
	case len(secs) == 2:
		if x < 0 {
			idx, useAbs = 1, true
		}
	default:
		if x < 0 {
			idx, useAbs = 1, true
		} else if x == 0 {
			idx = 2
		}
	}
	toks, color, isDate := tokenize(secs[idx])
	if isDate {
		return renderDate(toks, x, ld), color
	}
	out := renderNumber(toks, x, useAbs)
	return out, color
}

// FormatText writes a text value through the text section of a code (the fourth, or the only one holding @).
func FormatText(code, s string) string {
	secs := splitSections(code)
	sec := ""
	switch {
	case len(secs) >= 4:
		sec = secs[3]
	case len(secs) == 1 && strings.Contains(secs[0], "@"):
		sec = secs[0]
	default:
		return s
	}
	toks, _, _ := tokenize(sec)
	var b strings.Builder
	for _, t := range toks {
		if t.kind == '@' {
			b.WriteString(s)
		} else if t.kind == 'l' {
			b.WriteString(t.s)
		}
	}
	return b.String()
}

func renderNumber(toks []fmtTok, x float64, abs bool) string {
	for _, t := range toks {
		if t.kind == 'g' {
			return FormatNum(x)
		}
	}
	neg := x < 0
	x = math.Abs(x)
	lastDigit := lastDigitIndex(toks)
	for _, t := range toks {
		if t.kind == '%' {
			x *= 100
		}
	}
	// a comma after the last digit placeholder divides by a thousand; one between digit placeholders groups thousands
	thousands := false
	var kept []fmtTok
	for i, t := range toks {
		if t.kind == ',' {
			if lastDigit >= 0 && i > lastDigit {
				x /= 1000
			} else if lastDigit >= 0 && i < lastDigit && firstDigitIndex(toks) < i {
				thousands = true
			}
			continue
		}
		kept = append(kept, t)
	}
	toks = kept
	for i, t := range toks {
		if t.kind == '/' && i > 0 && i+1 < len(toks) && toks[i-1].kind == 'd' && toks[i+1].kind == 'd' {
			return renderFraction(toks, x, neg && !abs)
		}
	}
	expAt := -1
	for i, t := range toks {
		if t.kind == 'E' {
			expAt = i
			break
		}
	}
	exp := 0
	if expAt >= 0 {
		intPh := 0
		for _, t := range toks[:expAt] {
			if t.kind == '.' {
				break
			}
			if t.kind == 'd' {
				intPh++
			}
		}
		if x != 0 {
			exp = int(math.Floor(math.Log10(x)))
			if intPh > 1 { // ##0.0E+0 steps the exponent by its digit count: engineering notation
				exp = int(math.Floor(float64(exp)/float64(intPh))) * intPh
			}
			x /= math.Pow(10, float64(exp))
		}
	}
	end := len(toks)
	if expAt >= 0 {
		end = expAt
	}
	dec, intPh, zeroInt := 0, 0, false
	seen := false
	for _, t := range toks[:end] {
		switch {
		case t.kind == '.':
			seen = true
		case t.kind == 'd' && seen:
			dec++
		case t.kind == 'd':
			intPh++
			if t.s == "0" {
				zeroInt = true
			}
		}
	}
	p := math.Pow(10, float64(dec))
	r := math.Round(x*p) / p
	ip, fp, _ := strings.Cut(strconv.FormatFloat(r, 'f', dec, 64), ".")
	if r == 0 {
		neg = false
	}
	if ip == "0" && !zeroInt {
		ip = ""
	}
	var b strings.Builder
	if neg && !abs {
		b.WriteByte('-')
	}
	emit := func(ch byte, pos int) {
		b.WriteByte(ch)
		if thousands && pos > 0 && pos%3 == 0 {
			b.WriteByte(',')
		}
	}
	j, fi := 0, 0
	seen = false
	for i, t := range toks {
		if i >= end {
			break
		}
		switch t.kind {
		case 'l':
			b.WriteString(t.s)
		case '%':
			b.WriteByte('%')
		case '.':
			seen = true
			// a point with no digit after it is not written
			if strings.Trim(fp, "0") == "" && !hasZeroFrac(toks[i+1:end]) {
				fi = -1
			} else {
				b.WriteByte('.')
			}
		case 'd':
			if !seen {
				pos := intPh - 1 - j
				if j == 0 && len(ip) > intPh {
					for k := 0; k < len(ip)-intPh; k++ {
						emit(ip[k], intPh+len(ip)-intPh-1-k)
					}
				}
				idx := len(ip) - (intPh - j)
				switch {
				case idx >= 0:
					emit(ip[idx], pos)
				case t.s == "0":
					emit('0', pos)
				case t.s == "?":
					b.WriteByte(' ')
				}
				j++
			} else if fi >= 0 {
				ch := byte('0')
				if fi < len(fp) {
					ch = fp[fi]
				}
				fi++
				if ch == '0' && t.s != "0" && strings.Trim(fp[min(fi, len(fp)):], "0") == "" {
					if t.s == "?" {
						b.WriteByte(' ')
					}
					continue
				}
				b.WriteByte(ch)
			}
		}
	}
	if expAt >= 0 {
		digits := 0
		for _, t := range toks[expAt+1:] {
			if t.kind == 'd' {
				digits++
			}
		}
		sign := ""
		if exp < 0 {
			sign = "-"
		} else if toks[expAt].s == "+" {
			sign = "+"
		}
		e := strconv.Itoa(int(math.Abs(float64(exp))))
		for len(e) < digits {
			e = "0" + e
		}
		b.WriteString("E" + sign + e)
		for _, t := range toks[expAt+1:] {
			if t.kind == 'l' {
				b.WriteString(t.s)
			}
		}
	}
	return b.String()
}

func hasZeroFrac(toks []fmtTok) bool {
	for _, t := range toks {
		if t.kind == 'd' && t.s != "#" {
			return true
		}
	}
	return false
}

func firstDigitIndex(toks []fmtTok) int {
	for i, t := range toks {
		if t.kind == 'd' {
			return i
		}
	}
	return -1
}

func lastDigitIndex(toks []fmtTok) int {
	l := -1
	for i, t := range toks {
		if t.kind == 'd' {
			l = i
		}
	}
	return l
}

// renderFraction writes # ?/? and # ??/?? and a fixed denominator like ?/8.
func renderFraction(toks []fmtTok, x float64, neg bool) string {
	slash := -1
	for i, t := range toks {
		if t.kind == '/' {
			slash = i
		}
	}
	numDigits, denDigits := 0, 0
	for _, t := range toks[:slash] {
		if t.kind == 'd' {
			numDigits++
		}
	}
	fixed := ""
	for _, t := range toks[slash+1:] {
		if t.kind == 'd' {
			if t.s == "0" || t.s == "#" || t.s == "?" {
				denDigits++
			}
		}
	}
	_ = numDigits
	whole := math.Floor(x)
	frac := x - whole
	maxDen := int(math.Pow(10, float64(denDigits))) - 1
	if maxDen < 1 {
		maxDen = 9
	}
	bestN, bestD, bestErr := 0, 1, math.Abs(frac)
	for d := 1; d <= maxDen; d++ {
		n := int(math.Round(frac * float64(d)))
		e := math.Abs(frac - float64(n)/float64(d))
		if e < bestErr-1e-12 {
			bestN, bestD, bestErr = n, d, e
		}
	}
	if bestN == bestD {
		whole++
		bestN = 0
	}
	_ = fixed
	sign := ""
	if neg {
		sign = "-"
	}
	if bestN == 0 {
		return sign + strconv.Itoa(int(whole))
	}
	hasWhole := false
	for _, t := range toks[:slash] {
		if t.kind == 'l' && strings.Contains(t.s, " ") {
			hasWhole = true
		}
	}
	if !hasWhole && whole == 0 || !hasWhole {
		return sign + strconv.Itoa(int(whole)*bestD+bestN) + "/" + strconv.Itoa(bestD)
	}
	if whole == 0 {
		return sign + strconv.Itoa(bestN) + "/" + strconv.Itoa(bestD)
	}
	return sign + strconv.Itoa(int(whole)) + " " + strconv.Itoa(bestN) + "/" + strconv.Itoa(bestD)
}

var monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
var dayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

func renderDate(toks []fmtTok, x float64, ld *localeData) string {
	months, mshort, days, dshort := monthNames, shorts(monthNames), dayNames, shorts(dayNames)
	if ld != nil {
		months, mshort, days, dshort = ld.Months[:], ld.MonthsShort[:], ld.Days[:], ld.DaysShort[:]
	}
	neg := x < 0
	t := serialTime(math.Abs(x))
	ampm := false
	for _, k := range toks {
		if k.kind == 't' && (k.s == "AM/PM" || k.s == "A/P") {
			ampm = true
		}
	}
	// m is a minute when it follows an hour or comes before seconds
	isMin := make([]bool, len(toks))
	for i, k := range toks {
		if k.kind != 't' || (k.s != "m" && k.s != "mm") {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if toks[j].kind == 't' {
				isMin[i] = strings.HasPrefix(toks[j].s, "h") || toks[j].s == "[h]"
				break
			}
		}
		if !isMin[i] {
			for j := i + 1; j < len(toks); j++ {
				if toks[j].kind == 't' {
					isMin[i] = strings.HasPrefix(toks[j].s, "s")
					break
				}
			}
		}
	}
	two := func(n int) string {
		if n < 10 {
			return "0" + strconv.Itoa(n)
		}
		return strconv.Itoa(n)
	}
	totalSecs := math.Round(math.Abs(x) * 86400)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, k := range toks {
		if k.kind == 'l' {
			b.WriteString(k.s)
			continue
		}
		if k.kind == '.' || k.kind == '/' || k.kind == ',' || k.kind == '%' {
			b.WriteString(k.s)
			continue
		}
		if k.kind == 'd' && k.s == "0" {
			// fractions of a second after the point
			ms := int(math.Round((math.Abs(x)*86400 - math.Floor(math.Abs(x)*86400)) * 1000))
			b.WriteString(strconv.Itoa(ms / 100))
			continue
		}
		if k.kind != 't' {
			continue
		}
		switch k.s {
		case "yyyy":
			b.WriteString(strconv.Itoa(t.Year()))
		case "yy", "y":
			b.WriteString(two(t.Year() % 100))
		case "mmmmm":
			b.WriteString(string([]rune(months[t.Month()-1])[:1]))
		case "mmmm":
			if isMin[i] {
				b.WriteString(two(t.Minute()))
			} else {
				b.WriteString(months[t.Month()-1])
			}
		case "mmm":
			b.WriteString(mshort[t.Month()-1])
		case "mm":
			if isMin[i] {
				b.WriteString(two(t.Minute()))
			} else {
				b.WriteString(two(int(t.Month())))
			}
		case "m":
			if isMin[i] {
				b.WriteString(strconv.Itoa(t.Minute()))
			} else {
				b.WriteString(strconv.Itoa(int(t.Month())))
			}
		case "dddd":
			b.WriteString(days[t.Weekday()])
		case "ddd":
			b.WriteString(dshort[t.Weekday()])
		case "dd":
			b.WriteString(two(t.Day()))
		case "d":
			b.WriteString(strconv.Itoa(t.Day()))
		case "hh", "h":
			h := t.Hour()
			if ampm {
				h %= 12
				if h == 0 {
					h = 12
				}
			}
			if k.s == "hh" {
				b.WriteString(two(h))
			} else {
				b.WriteString(strconv.Itoa(h))
			}
		case "ss":
			b.WriteString(two(t.Second()))
		case "s":
			b.WriteString(strconv.Itoa(t.Second()))
		case "AM/PM":
			am, pm := "AM", "PM"
			if ld != nil && ld.AM != "" {
				am, pm = ld.AM, ld.PM
			}
			if t.Hour() < 12 {
				b.WriteString(am)
			} else {
				b.WriteString(pm)
			}
		case "A/P":
			if t.Hour() < 12 {
				b.WriteString("A")
			} else {
				b.WriteString("P")
			}
		case "[h]":
			b.WriteString(strconv.Itoa(int(totalSecs / 3600)))
		case "[hh]":
			b.WriteString(two(int(totalSecs / 3600)))
		case "[m]":
			b.WriteString(strconv.Itoa(int(totalSecs / 60)))
		case "[mm]":
			b.WriteString(two(int(totalSecs / 60)))
		case "[s]":
			b.WriteString(strconv.Itoa(int(totalSecs)))
		case "[ss]":
			b.WriteString(two(int(totalSecs)))
		}
	}
	return b.String()
}

func shorts(l []string) []string {
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = x[:3]
	}
	return out
}

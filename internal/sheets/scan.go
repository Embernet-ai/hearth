package sheets

// Hand-written scanners for the formula reader's hot paths. They match exactly what the regular expressions they
// replaced matched (scan_test.go holds those expressions as the oracle), without the regexp machinery, which is the
// slowest part of reading 30,000 formulas in the browser.

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
func isAlpha(b byte) bool { return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') }

// scanExp reads an optional exponent (e, optional sign, digits) at s[i:] and returns the end.
func scanExp(s string, i int) int {
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && isDigit(s[k]) {
			k++
		}
		if k > j {
			return k
		}
	}
	return i
}

// scanNum is the length of the number at the start of s: digits, optional point and digits, or a point and digits,
// then an optional exponent. Zero when there is none.
func scanNum(s string) int {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	if i > 0 {
		if i < len(s) && s[i] == '.' {
			i++
			for i < len(s) && isDigit(s[i]) {
				i++
			}
		}
		return scanExp(s, i)
	}
	if len(s) > 1 && s[0] == '.' && isDigit(s[1]) {
		i = 1
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		return scanExp(s, i)
	}
	return 0
}

// isNumber reports whether all of s is a number with an optional sign.
func isNumber(s string) bool {
	if s != "" && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	n := scanNum(s)
	return n > 0 && n == len(s)
}

// scanRef is the length of a cell reference ($A$1 style, any case) at the start of s, zero when there is none.
func scanRef(s string) int {
	i := 0
	if i < len(s) && s[i] == '$' {
		i++
	}
	l := i
	for i < len(s) && i-l < 3 && isAlpha(s[i]) {
		i++
	}
	if i == l {
		return 0
	}
	if i < len(s) && s[i] == '$' {
		i++
	}
	d := i
	for i < len(s) && i-d < 6 && isDigit(s[i]) {
		i++
	}
	if i == d {
		return 0
	}
	return i
}

// scanName is the length of a name (letter or underscore, then letters, digits, underscores and points).
func scanName(s string) int {
	if s == "" || !(isAlpha(s[0]) || s[0] == '_') {
		return 0
	}
	i := 1
	for i < len(s) && isNameChar(s[i]) {
		i++
	}
	return i
}

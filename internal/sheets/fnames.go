package sheets

import (
	"strings"
	"sync"
	"unicode"
)

// Function names in other languages (File > Settings > Locale, and Google's "Always use English function names"). A formula
// is stored in English whatever the locale is, so a sheet reads the same for everyone; the formula bar shows the names, the
// argument separator and the decimal mark of the sheet's locale, and what somebody types there is read back into English.

// FunctionLanguage is the language Google's function list writes names in for a locale tag, "" when that locale uses the
// English names.
func FunctionLanguage(locale string) string {
	switch locale {
	case "es-MX", "es-419":
		return "es-419"
	case "fr-CA":
		return "fr-CA"
	case "nb-NO":
		return "nb"
	case "pt-BR", "pt-PT":
		return locale
	}
	base := strings.SplitN(locale, "-", 2)[0]
	if _, ok := fnameTable[base]; ok {
		return base
	}
	return ""
}

var (
	backOnce sync.Once
	backTab  map[string]map[string]string // language -> local name -> English
)

func back(lang string) map[string]string {
	backOnce.Do(func() {
		backTab = map[string]map[string]string{}
		for l, m := range fnameTable {
			b := make(map[string]string, len(m))
			for e, x := range m {
				b[strings.ToUpper(x)] = e
			}
			backTab[l] = b
		}
	})
	return backTab[lang]
}

func identRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' }

// commaDecimal is whether the locale writes 1,5 for one and a half, so its formulas separate arguments with a semicolon.
func commaDecimal(locale string) bool {
	ld := localeOf(locale)
	return ld != nil && ld.Dec == ","
}

// FormulaToLocale writes a stored (English) formula the way the sheet's locale types it. englishNames keeps the function
// names in English ("Always use English function names").
func FormulaToLocale(f, locale string, englishNames bool) string {
	return convertFormula(f, locale, englishNames, true)
}

// FormulaFromLocale reads what was typed under the locale back into the stored English formula. Names that are already
// English stay, so a formula typed with English names works under any locale.
func FormulaFromLocale(f, locale string, englishNames bool) string {
	return convertFormula(f, locale, englishNames, false)
}

func convertFormula(f, locale string, englishNames, toLocal bool) string {
	if !strings.HasPrefix(f, "=") {
		return f
	}
	lang := ""
	if !englishNames {
		lang = FunctionLanguage(locale)
	}
	comma := commaDecimal(locale)
	if lang == "" && !comma {
		return f
	}
	var to map[string]string
	if toLocal {
		to = fnameTable[lang]
	} else {
		to = back(lang)
	}
	rs := []rune(f)
	var b strings.Builder
	depth := 0 // braces: an array literal is left as it was typed
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '"' || r == '\'':
			j := i + 1
			for j < len(rs) {
				if rs[j] == r {
					if j+1 < len(rs) && rs[j+1] == r { // a doubled quote is a quote inside
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(rs) {
				j = len(rs) - 1
			}
			b.WriteString(string(rs[i : j+1]))
			i = j
		case r == '{':
			depth++
			b.WriteRune(r)
		case r == '}':
			if depth > 0 {
				depth--
			}
			b.WriteRune(r)
		case depth > 0:
			b.WriteRune(r)
		case unicode.IsLetter(r) || r == '_':
			j := i
			for j < len(rs) && identRune(rs[j]) {
				j++
			}
			word := string(rs[i:j])
			// a few names are written with a hyphen (RATA-RATA in Indonesian); take it when the whole is such a name
			if !toLocal && to != nil && j < len(rs) && rs[j] == '-' {
				m := j + 1
				for m < len(rs) && identRune(rs[m]) {
					m++
				}
				if m < len(rs) && rs[m] == '(' {
					if _, ok := to[strings.ToUpper(string(rs[i:m]))]; ok {
						word, j = string(rs[i:m]), m
					}
				}
			}
			k := j
			for k < len(rs) && rs[k] == ' ' {
				k++
			}
			if k < len(rs) && rs[k] == '(' && to != nil {
				key := strings.ToUpper(word)
				if toLocal {
					if x, ok := to[key]; ok {
						word = x
					}
				} else if e, ok := to[key]; ok {
					word = e
				}
			}
			b.WriteString(word)
			i = j - 1
		case unicode.IsDigit(r) && comma:
			// a number: its decimal mark is the locale's when typed, a point when stored
			j := i
			mark, seen := '.', false // the one decimal mark a number of this side carries
			if !toLocal {
				mark = ','
			}
			for j < len(rs) && (unicode.IsDigit(rs[j]) || (rs[j] == mark && !seen && j+1 < len(rs) && unicode.IsDigit(rs[j+1]))) {
				if rs[j] == mark {
					seen = true
				}
				j++
			}
			num := string(rs[i:j])
			if j < len(rs) && (rs[j] == '!' || identRune(rs[j])) && !unicode.IsDigit(rs[j]) && rs[j] != '.' && rs[j] != ',' {
				// it is part of a name such as A1 or Sheet2!, not a number
				b.WriteString(num)
				i = j - 1
				continue
			}
			if i > 0 && (unicode.IsLetter(rs[i-1]) || rs[i-1] == '$' || rs[i-1] == '_') {
				b.WriteString(num)
				i = j - 1
				continue
			}
			if toLocal {
				num = strings.Replace(num, ".", ",", 1)
			} else {
				num = strings.Replace(num, ",", ".", 1)
			}
			b.WriteString(num)
			i = j - 1
		case r == ',' && comma && toLocal:
			b.WriteRune(';')
		case r == ';' && comma && !toLocal:
			b.WriteRune(',')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

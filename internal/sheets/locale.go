package sheets

import "strings"

// localeData is what one sheet locale writes dates, times, numbers and money with (localedata.go, from CLDR).
type localeData struct {
	Months, MonthsShort  [12]string
	Days, DaysShort      [7]string
	DatePat, TimePat     string // the codes of Format > Number > Date and Time in this locale
	Order                string // the order a typed numeric date is read in: DMY, MDY or YMD
	Dec, Group           string
	Cur, CurCode, CurGap string
	CurAfter             bool // the symbol follows the number (1.234,50 EUR style)
	CurDigits            int
	DateTimePat          string // when a locale writes its date and time together differently from the two joined
	AM, PM               string // the day period words, empty for AM and PM
	Minus                string // the sign a negative number starts with when the locale writes the true minus U+2212 (Google does for sv, nb, fi and sl), empty for the hyphen
}

// SheetLocales lists the locale tags a sheet can be set to, in the order the Settings page shows them.
func SheetLocales() []string {
	return []string{"en-US", "en-GB", "en-CA", "en-AU", "de-DE", "fr-FR", "fr-CA", "es-ES", "es-MX", "es-419", "it-IT", "pt-BR", "pt-PT", "nl-NL", "sv-SE", "da-DK", "nb-NO", "fi-FI", "cs-CZ", "sk-SK", "hu-HU", "pl-PL", "ru-RU", "tr-TR", "id-ID", "ja-JP", "zh-CN", "ko-KR", "he-IL", "ar-SA", "et-EE", "ms-MY", "sl-SI", "uk-UA"}
}

// localeOf is the data of a locale, nil for US English or one it does not know (US English is what the code language writes).
func localeOf(tag string) *localeData {
	if tag == "" || tag == "en-US" {
		return nil
	}
	if d, ok := localeTable[tag]; ok {
		return &d
	}
	return nil
}

// swapMarks rewrites 1,234.50 with the locale's own marks.
func (d *localeData) swapMarks(s string) string {
	var b strings.Builder
	quoted := false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
			b.WriteRune(r)
		case quoted: // a symbol such as р. is text and keeps its own dot
			b.WriteRune(r)
		case r == '.':
			b.WriteString(d.Dec)
		case r == ',':
			b.WriteString(d.Group)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// money writes the Currency formats of the Format menu in the locale's currency: the symbol, where it stands and how many
// decimals it keeps.
func (d *localeData) money(digits bool) string {
	num := "#,##0"
	if digits && d.CurDigits > 0 {
		num += "." + strings.Repeat("0", d.CurDigits)
	}
	sym := `"` + d.Cur + d.CurGap + `"`
	if d.Cur == "$" && d.CurGap == "" {
		sym = "$"
	}
	if d.CurAfter {
		return num + `"` + d.CurGap + d.Cur + `"`
	}
	return sym + num
}

// localizeCode rewrites the built in date, time and currency codes into the locale's style; any other code is the
// author's own and stays as written.
func (d *localeData) localizeCode(code string) string {
	switch code {
	case "m/d/yyyy":
		return d.DatePat
	case "h:mm:ss AM/PM":
		return d.TimePat
	case "m/d/yyyy h:mm:ss":
		if d.DateTimePat != "" {
			return d.DateTimePat
		}
		return d.DatePat + " " + d.TimePat
	case "$#,##0.00":
		return d.money(true)
	case "$#,##0":
		return d.money(false)
	case `_($* #,##0.00_);_($* (#,##0.00);_($* "-"??_);_(@_)`:
		if d.CurAfter {
			return `_(* #,##0.00_)"` + d.CurGap + d.Cur + `";_(* (#,##0.00)"` + d.CurGap + d.Cur + `";_(* "-"??_)"` + d.CurGap + d.Cur + `";_(@_)`
		}
		sym := `"` + d.Cur + `"`
		return strings.ReplaceAll(code, "$", sym)
	}
	return code
}

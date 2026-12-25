package sheets

// Where Google's own sheets write a date, a time or money differently from the CLDR defaults in localedata.go, the locale takes Google's way.
// Read on 2026-12-25 from a live Google sheet set to each locale (Sheets API, a test account): the default Date, Time, Date time and Currency
// formats of A1 at 2026-03-04 15:05:09 and 2026-03-19 03:05:09, and 1234.5. Locales Google's sheets do not offer (es-419, et-EE, ms-MY) keep CLDR.
func init() {
	nb := "\u00a0"
	fix := func(tag, date, tm string, f func(d *localeData)) {
		d, ok := localeTable[tag]
		if !ok {
			return
		}
		d.DatePat, d.TimePat = date, tm
		if f != nil {
			f(&d)
		}
		localeTable[tag] = d
	}
	fix("cs-CZ", "d.m.yyyy", "h:mm:ss", nil)
	fix("da-DK", "dd/mm/yyyy", "hh.mm.ss", func(d *localeData) { d.Cur, d.CurAfter, d.CurGap = "kr", false, nb })
	fix("de-DE", "dd.mm.yyyy", "hh:mm:ss", nil)
	fix("en-AU", "dd/mm/yyyy", "hh:mm:ss", nil)
	fix("en-CA", "yyyy-mm-dd", "hh:mm:ss", func(d *localeData) { d.Cur = "CA$" })
	fix("en-GB", "dd/mm/yyyy", "hh:mm:ss", nil)
	fix("es-ES", "d/mm/yyyy", "h:mm:ss", nil)
	fix("es-MX", "d/m/yyyy", "h:mm:ss AM/PM", func(d *localeData) { d.AM, d.PM, d.DateTimePat = "a.m.", "p.m.", "d/m/yyyy h:mm:ss" })
	fix("fi-FI", "d.m.yyyy", `"klo "h.mm.ss`, nil)
	fix("fr-CA", "yyyy-mm-dd", "hh:mm:ss", nil)
	fix("he-IL", "dd/mm/yyyy", "hh:mm:ss", func(d *localeData) { d.CurAfter, d.CurGap = false, "" })
	fix("hu-HU", "yyyy.mm.dd.", "h:mm:ss", func(d *localeData) { d.CurDigits = 2 })
	fix("id-ID", "dd/mm/yyyy", "h:mm:ss", func(d *localeData) { d.CurAfter, d.CurGap, d.CurDigits = false, "", 2 })
	fix("it-IT", "dd/mm/yyyy", "h.mm.ss", func(d *localeData) { d.CurAfter, d.CurGap = false, nb })
	fix("ja-JP", "yyyy/mm/dd", "h:mm:ss", func(d *localeData) { d.Cur, d.CurDigits = "¥", 2 })
	fix("ko-KR", "yyyy. m. d", "AM/PM h:mm:ss", func(d *localeData) { d.AM, d.PM, d.CurDigits = "오전", "오후", 2 })
	fix("nb-NO", "dd.mm.yyyy", `"kl. "hh.mm.ss`, nil)
	fix("nl-NL", "d-m-yyyy", "h:mm:ss", nil)
	fix("pl-PL", "yyyy-mm-dd", "hh:mm:ss", nil)
	fix("pt-BR", "dd/mm/yyyy", "hh:mm:ss", nil)
	fix("pt-PT", "yyyy/mm/dd", "hh:mm:ss", nil)
	fix("ru-RU", "dd.mm.yyyy", "h:mm:ss", func(d *localeData) { d.Cur, d.CurAfter, d.CurGap = "р.", false, "" })
	fix("sk-SK", "d.m.yyyy", "h:mm:ss", nil)
	fix("sl-SI", "d. m. yyyy", "h:mm:ss", func(d *localeData) { d.CurAfter, d.CurGap = false, nb })
	fix("sv-SE", "yyyy-mm-dd", "hh.mm.ss", nil)
	fix("tr-TR", "dd.mm.yyyy", "hh:mm:ss", func(d *localeData) { d.Cur, d.CurAfter, d.CurGap = "TRY", true, nb })
	fix("uk-UA", "dd.mm.yyyy", "hh:mm:ss", func(d *localeData) { d.Cur, d.CurAfter, d.CurGap = "грн. ", true, nb })
	fix("zh-CN", "yyyy-m-d", "AM/PMhh:mm:ss", func(d *localeData) { d.AM, d.PM, d.Cur = "上午", "下午", "￥" })
}

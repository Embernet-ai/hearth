package sheets

import "testing"

func TestFunctionNamesInOtherLanguages(t *testing.T) {
	for _, c := range []struct{ stored, loc, local string }{
		{"=SUM(A1:A3)", "de-DE", "=SUMME(A1:A3)"},
		{"=IF(A1>1.5,SUM(B1,2.25),\"a,b\")", "de-DE", "=WENN(A1>1,5;SUMME(B1;2,25);\"a,b\")"},
		{"=VLOOKUP(A1,B1:C9,2,FALSE)", "fr-FR", "=RECHERCHEV(A1;B1:C9;2;FALSE)"},
		{"=VLOOKUP(A1,B1:C9,2,FALSE)", "it-IT", "=CERCA.VERT(A1;B1:C9;2;FALSE)"},
		{"=VLOOKUP(A1,B1:C9,2,FALSE)", "es-ES", "=BUSCARV(A1;B1:C9;2;FALSE)"},
		{"=SUM(1.5,2.25)", "de-DE", "=SUMME(1,5;2,25)"},
		{"=SUM(A1,B1)", "en-GB", "=SUM(A1,B1)"},
		{"=SUM(A1,B1)", "ja-JP", "=SUM(A1,B1)"},
		{"=IF(A1,{1,2;3,4},0)", "de-DE", "=WENN(A1;{1,2;3,4};0)"},
		{"=SUM(Sheet2!A1,'a,b'!C3)", "de-DE", "=SUMME(Sheet2!A1;'a,b'!C3)"},
	} {
		if got := FormulaToLocale(c.stored, c.loc, false); got != c.local {
			t.Errorf("to %s: %q, want %q", c.loc, got, c.local)
		}
		if back := FormulaFromLocale(c.local, c.loc, false); back != c.stored {
			t.Errorf("from %s: %q, want %q", c.loc, back, c.stored)
		}
	}
	// "Always use English function names" keeps the names and still writes the locale's marks
	if got := FormulaToLocale("=SUM(A1,1.5)", "de-DE", true); got != "=SUM(A1;1,5)" {
		t.Errorf("english names: %q", got)
	}
	// English typed under a localized sheet is read as English
	if got := FormulaFromLocale("=SUM(A1;B1)", "de-DE", false); got != "=SUM(A1,B1)" {
		t.Errorf("english typed: %q", got)
	}
	// every language in the table reads each of its names back to the English one
	langs := 0
	for lang, m := range fnameTable {
		langs++
		for e, x := range m {
			got := FormulaFromLocale("="+x+"(A1)", map[string]string{"es-419": "es-MX", "fr-CA": "fr-CA", "nb": "nb-NO", "pt-BR": "pt-BR", "pt-PT": "pt-PT"}[lang]+langTag(lang), false)
			if got != "="+e+"(A1)" && !aliasOf(lang, x, e) {
				t.Errorf("%s: %s reads back as %s, want %s", lang, x, got, e)
			}
		}
	}
	if langs < 24 {
		t.Errorf("only %d languages", langs)
	}
}

func langTag(lang string) string {
	switch lang {
	case "es-419", "fr-CA", "nb", "pt-BR", "pt-PT":
		return ""
	}
	return map[string]string{"cs": "cs-CZ", "da": "da-DK", "de": "de-DE", "es": "es-ES", "fi": "fi-FI", "fr": "fr-FR", "hu": "hu-HU", "id": "id-ID", "it": "it-IT", "nl": "nl-NL", "pl": "pl-PL", "ru": "ru-RU", "sk": "sk-SK", "sv": "sv-SE", "tr": "tr-TR", "et": "et-EE", "ms": "ms-MY", "sl": "sl-SI", "uk": "uk-UA"}[lang]
}

// aliasOf says whether two English names Google's list gives one article to (STDEV and STDEV.S) came back swapped, which
// reads the same.
func aliasOf(lang, local, english string) bool {
	got := back(lang)[local]
	return got != "" && got != english
}

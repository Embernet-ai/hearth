package scripting

import (
	"encoding/json"
	"regexp"
	"sort"
	"testing"
)

type apiMember struct {
	N   string `json:"n"`
	Sig string `json:"sig"`
	Ret string `json:"ret"`
}

type apiCatalogue struct {
	Globals []struct {
		N    string `json:"n"`
		Type string `json:"type"`
	} `json:"globals"`
	Types map[string][]apiMember `json:"types"`
}

func catalogue(t *testing.T) apiCatalogue {
	t.Helper()
	var c apiCatalogue
	if err := json.Unmarshal(APIJSON, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func names(ms []apiMember) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.N)
	}
	sort.Strings(out)
	return out
}

// The editor offers what api.json lists, so api.json must list exactly what the prelude defines: a method added to the runtime without the catalogue, or the
// other way round, fails here.
func TestCatalogueMatchesTheRuntime(t *testing.T) {
	c := catalogue(t)
	for prefix, typ := range map[string]string{"XP": "Spreadsheet", "SP": "Sheet", "RP": "Range"} {
		var want []string
		for _, m := range regexp.MustCompile(`\b`+prefix+`\.([A-Za-z]+) =`).FindAllStringSubmatch(preludeDoc, -1) {
			want = append(want, m[1])
		}
		sort.Strings(want)
		got := names(c.Types[typ])
		if len(want) == 0 || len(got) != len(want) {
			t.Fatalf("%s: runtime has %v, catalogue has %v", typ, want, got)
		}
		for i := range want {
			if want[i] != got[i] {
				t.Fatalf("%s: runtime has %v, catalogue has %v", typ, want, got)
			}
		}
	}
	// every other object: each name in the catalogue is defined by the runtime's source
	src := prelude + "\n" + preludeDoc
	for typ, ms := range c.Types {
		switch typ {
		case "Spreadsheet", "Sheet", "Range", "Menu", "Console", "Logger", "Sheets", "Docs":
			continue
		}
		for _, m := range ms {
			if !regexp.MustCompile(`\b` + regexp.QuoteMeta(m.N) + `\s*(:|=)`).MatchString(src) {
				t.Errorf("%s.%s is in the catalogue and not in the runtime", typ, m.N)
			}
		}
	}
	for _, g := range c.Globals {
		if _, ok := c.Types[g.Type]; !ok {
			t.Errorf("global %s has type %s, which the catalogue does not define", g.N, g.Type)
		}
		if !regexp.MustCompile(`g\.` + regexp.QuoteMeta(g.N) + ` =`).MatchString(src) {
			t.Errorf("global %s is not defined by the runtime", g.N)
		}
	}
	for typ, ms := range c.Types {
		for _, m := range ms {
			if r := m.Ret; r != "" {
				if r[len(r)-2:] == "[]" {
					r = r[:len(r)-2]
				}
				if _, ok := c.Types[r]; !ok {
					t.Errorf("%s.%s returns %s, which the catalogue does not define", typ, m.N, m.Ret)
				}
			}
		}
	}
}

func TestCustomDocsNeedTheTag(t *testing.T) {
	files := []File{{Name: "Code.js", Code: `/**
 * Triples a number.
 * @customfunction
 * @param {number} x
 */
function triple(x) { return x * 3; }

/** Not offered to cells. */
function plain(a, b) { return a; }

// no jsdoc
function bare() {}

/**
 * Adds tax.
 * @customfunction
 */
function WITHTAX(price,rate) { return price * (1 + rate); }

/** @customfunction */
function hidden_(x) { return x; }

/** @customfunction */
function onOpen() {}
`}}
	got := CustomDocs(files)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	if got[0].Name != "TRIPLE" || got[0].Sig != "TRIPLE(x)" || got[0].Doc != "Triples a number." {
		t.Fatalf("%+v", got[0])
	}
	if got[1].Name != "WITHTAX" || got[1].Sig != "WITHTAX(price, rate)" || got[1].Doc != "Adds tax." {
		t.Fatalf("%+v", got[1])
	}
}

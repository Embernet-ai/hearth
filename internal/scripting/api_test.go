package scripting

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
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
		case "Spreadsheet", "Sheet", "Range", "Menu", "Console", "Logger", "Sheets", "Docs", "ParagraphHeading":
			continue
		case "Document", "Body", "Paragraph", "Text", "List", "Table", "TableRow", "TableCell", "DocRange", "RangeElement", "Position":
			continue // held to the runtime itself by TestDocumentCatalogueMatchesTheRuntime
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

type docHost struct{}

func (docHost) Call(_ context.Context, name string, _ json.RawMessage) (any, error) {
	switch name {
	case "doc.model":
		return map[string]any{
			"blocks": []any{
				map[string]any{"type": "paragraph", "text": "Hello", "level": 0, "runs": []any{map[string]any{"text": "Hello"}}},
				map[string]any{"type": "table", "text": "a", "rows": []any{[]any{"a", "b"}}},
				map[string]any{"type": "bulletList", "text": "x", "items": []any{"x"}},
			},
			"selection": []any{map[string]any{"block": 0, "start": 0, "end": 2, "partial": true}},
			"cursor":    map[string]any{"block": 0, "offset": 1},
		}, nil
	case "doc.edit":
		return []any{0}, nil
	}
	return nil, nil
}

// Every method the document catalogue lists exists on the object the runtime builds, and the runtime has no method the catalogue lacks: the script editor's
// suggestions are the whole API and nothing else.
func TestDocumentCatalogueMatchesTheRuntime(t *testing.T) {
	c := catalogue(t)
	code := `function names(o) { var out = {}; for (var p = o; p && p !== Object.prototype; p = Object.getPrototypeOf(p)) { Object.getOwnPropertyNames(p).forEach(function (n) { if (n !== "constructor" && n.charAt(0) !== "_") { out[n] = true; } }); } return Object.keys(out).sort(); }
function probe() {
  var d = Docs.active(), b = d.getBody(), para = b.getChild(0), tbl = b.getChild(1), list = b.getChild(2), rng = d.getSelection();
  return { Document: names(d), Body: names(b), Paragraph: names(para), Text: names(para.editAsText()), Table: names(tbl), TableRow: names(tbl.getRow(0)), TableCell: names(tbl.getCell(0, 0)),
    List: names(list), DocRange: names(rng), RangeElement: names(rng.getRangeElements()[0]), Position: names(d.getCursor()), ParagraphHeading: Object.keys(Docs.ParagraphHeading).sort() };
}`
	l := LimitsMenu
	r := Run(context.Background(), Request{Files: []File{{Name: "Code.js", Code: code}}, Function: "probe", Granted: map[string]bool{ScopeDocRead: true}, Host: docHost{}, Limits: l})
	if r.Err != nil {
		t.Fatalf("%+v", r.Err)
	}
	var got map[string][]string
	if err := json.Unmarshal(r.Value, &got); err != nil {
		t.Fatal(err)
	}
	for typ, have := range got {
		var want []string
		if typ == "ParagraphHeading" {
			want = names(c.Types["ParagraphHeading"])
		} else {
			want = names(c.Types[typ])
		}
		if strings.Join(have, ",") != strings.Join(want, ",") {
			t.Errorf("%s: the runtime has\n  %v\nthe catalogue has\n  %v", typ, have, want)
		}
	}
	if len(got) != 12 {
		t.Fatalf("probed %d types", len(got))
	}
}

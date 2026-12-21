package docs

import "testing"

func TestIsBlank(t *testing.T) {
	rich := func(content string) string { return `{"type":"doc","content":[` + content + `]}` }
	para := func(txt string) string {
		if txt == "" {
			return `{"type":"paragraph"}`
		}
		return `{"type":"paragraph","content":[{"type":"text","text":"` + txt + `"}]}`
	}
	deck := func(slides, extra string) string {
		return `{"v":1,"w":1280,"h":720,"slides":[` + slides + `]` + extra + `}`
	}
	fresh := `{"id":"s1","els":[{"id":"e1","t":"text","x":1,"y":1,"w":1,"h":1,"text":"Untitled presentation"},{"id":"e2","t":"text","x":1,"y":1,"w":1,"h":1,"text":"Click to add a subtitle"}]}`

	cases := []struct {
		name                      string
		kind, format, title, body string
		want                      bool
	}{
		// documents
		{"doc empty body", KindDoc, "markdown", "", "", true},
		{"doc untitled default", KindDoc, "markdown", "Untitled document", "", true},
		{"doc single space", KindDoc, "markdown", "", " ", true},
		{"doc newlines and nbsp", KindDoc, "plain", "", "\n \u00a0\t\n", true},
		{"doc rich empty paragraph", KindDoc, "rich", "", rich(para("")), true},
		{"doc rich several empty paragraphs and a space", KindDoc, "rich", "", rich(para("") + "," + para(" ") + `,{"type":"heading","attrs":{"level":1}}`), true},
		{"doc rich hard break only", KindDoc, "rich", "", rich(`{"type":"paragraph","content":[{"type":"hardBreak"}]}`), true},
		{"doc text", KindDoc, "markdown", "", "a", false},
		{"doc rich text", KindDoc, "rich", "", rich(para("hello")), false},
		{"doc rich text after blank paragraphs", KindDoc, "rich", "", rich(para("") + para("x")), false},
		{"doc rich bullet list even if empty", KindDoc, "rich", "", rich(`{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph"}]}]}`), false},
		{"doc rich image", KindDoc, "rich", "", rich(`{"type":"image","attrs":{"src":"/x"}}`), false},
		{"doc rich table", KindDoc, "rich", "", rich(`{"type":"table"}`), false},
		{"doc rich marked space (a link or comment on a space)", KindDoc, "rich", "", rich(`{"type":"paragraph","marks":[{"type":"link"}]}`), false},
		{"doc rich unreadable is content", KindDoc, "rich", "", `{not json`, false},
		{"doc title only", KindDoc, "markdown", "Quarterly plan", "", false},
		{"doc title one letter", KindDoc, "markdown", "Q", "", false},
		// sheets
		{"sheet empty body", KindSheet, "plain", "Untitled sheet", "", true},
		{"sheet fresh grid", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{}}`, true},
		{"sheet cell holds a space", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{"A1":{"v":" "}}}`, true},
		{"sheet formatted empty cell", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{"A1":{"f":{"b":true}}}}`, true},
		{"sheet cell value", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{"B2":{"v":"1"}}}`, false},
		{"sheet formula", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{"B2":{"v":"=1+1"}}}`, false},
		{"sheet second tab", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{},"tabs":[{"id":"t2","rows":10,"cols":5,"cells":{}}]}`, false},
		{"sheet chart", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{},"charts":[{"id":"c","type":"bar","range":"A1:B2"}]}`, false},
		{"sheet note", KindSheet, "plain", "Untitled sheet", `{"rows":100,"cols":26,"cells":{},"notes":[{"cell":"A1","text":"x"}]}`, false},
		{"sheet title changed", KindSheet, "plain", "Budget", `{"rows":100,"cols":26,"cells":{}}`, false},
		{"sheet unreadable is content", KindSheet, "plain", "Untitled sheet", `{oops`, false},
		// decks
		{"deck empty body", KindDeck, "plain", "Untitled presentation", "", true},
		{"deck fresh", KindDeck, "plain", "Untitled presentation", deck(fresh, ""), true},
		{"deck fresh with the title it was made with and none", KindDeck, "plain", "", deck(`{"id":"s1","els":[{"id":"e1","t":"text","text":"Q4"}]}`, ""), false},
		{"deck slide emptied of text", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","els":[{"id":"e1","t":"text","text":""}]}`, ""), true},
		{"deck slide with no items", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","els":[]}`, ""), true},
		{"deck typed text", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","els":[{"id":"e1","t":"text","text":"Hello"}]}`, ""), false},
		{"deck shape", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","els":[{"id":"e1","t":"rect"}]}`, ""), false},
		{"deck picture", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","els":[{"id":"e1","t":"img","src":"data:x"}]}`, ""), false},
		{"deck notes", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","notes":"say hi","els":[]}`, ""), false},
		{"deck background", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","bg":"#000000","els":[]}`, ""), false},
		{"deck second slide", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","els":[]},{"id":"s2","els":[]}`, ""), false},
		{"deck master", KindDeck, "plain", "Untitled presentation", deck(`{"id":"s1","els":[]}`, `,"master":{"id":"m","els":[]}`), false},
		{"deck renamed", KindDeck, "plain", "Pitch", deck(`{"id":"s1","els":[]}`, ""), false},
		{"deck unreadable is content", KindDeck, "plain", "Untitled presentation", `nope`, false},
		// other kinds are never removed
		{"task", KindTask, "markdown", "", "", false},
		{"wiki", KindWiki, "markdown", "", "", false},
	}
	for _, c := range cases {
		if got := IsBlank(c.kind, c.format, c.title, c.body); got != c.want {
			t.Errorf("%s: IsBlank = %v, want %v", c.name, got, c.want)
		}
	}
}

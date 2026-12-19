package docs

import "testing"

func TestRichTextAndWordDiff(t *testing.T) {
	a := `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Scope"}]},{"type":"paragraph","content":[{"type":"text","text":"We ship on Friday"}]}]}`
	b := `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Scope"}]},{"type":"paragraph","content":[{"type":"text","text":"We ship on "},{"type":"text","text":"Monday","marks":[{"type":"bold"}]}]}]}`
	if got := RichText(a); got != "## Scope\nWe ship on Friday" {
		t.Fatalf("RichText = %q", got)
	}
	ops := DiffVersions(&Version{Body: a, BodyFormat: BodyRich}, &Version{Body: b, BodyFormat: BodyRich})
	var del, add string
	for _, o := range ops {
		for _, w := range o.Words {
			if w.Kind == "-" {
				del += w.Text
			}
			if w.Kind == "+" {
				add += w.Text
			}
		}
	}
	if del != "Friday" || add != "Monday" {
		t.Fatalf("word diff removed %q added %q, want Friday and Monday; ops %+v", del, add, ops)
	}
	if !Changed(ops) {
		t.Fatal("Changed should be true")
	}
}

// A Markdown snapshot has blank lines between blocks and a rich one does not; against each other, only the words differ.
func TestDiffAcrossFormatsIgnoresBlankLines(t *testing.T) {
	md := &Version{Body: "# Terms\n\nShip on Friday.\n\nPay in 30 days.", BodyFormat: "markdown"}
	rich := &Version{BodyFormat: BodyRich, Body: `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Terms"}]},{"type":"paragraph","content":[{"type":"text","text":"Ship on Monday."}]},{"type":"paragraph","content":[{"type":"text","text":"Pay in 30 days."}]}]}`}
	var changed int
	for _, o := range DiffVersions(md, rich) {
		if o.Kind != " " {
			changed++
		}
	}
	if changed != 2 {
		t.Fatalf("%d changed lines, want 2 (the Friday line out and the Monday line in)", changed)
	}
}

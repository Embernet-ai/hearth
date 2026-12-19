package collab

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func richOpJSON(t *testing.T, steps int, doc string) json.RawMessage {
	t.Helper()
	ss := make([]json.RawMessage, steps)
	for i := range ss {
		ss[i] = json.RawMessage(`{"stepType":"replace","from":1,"to":1}`)
	}
	b, err := json.Marshal(map[string]any{"steps": ss, "doc": json.RawMessage(doc), "client": "c1"})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRichApplyTakesTheDocumentTheBrowserSent(t *testing.T) {
	doc := `{"type":"doc", "content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`
	got, err := Rich{}.Apply("", richOpJSON(t, 1, doc))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, `{"type":"doc","content"`) || strings.Contains(got, " ") {
		t.Fatalf("body not compacted: %s", got)
	}
}

func TestRichApplyRefusesWhatIsNotADocument(t *testing.T) {
	for name, op := range map[string]json.RawMessage{
		"no steps":      richOpJSON(t, 0, `{"type":"doc"}`),
		"not a doc":     richOpJSON(t, 1, `{"type":"paragraph"}`),
		"no document":   json.RawMessage(`{"steps":[{"a":1}]}`),
		"not an object": json.RawMessage(`[1]`),
	} {
		if _, err := (Rich{}).Apply("", op); !errors.Is(err, ErrBadOp) {
			t.Errorf("%s: got %v, want ErrBadOp", name, err)
		}
	}
}

func TestRichLogKeepsStepsNotTheDocument(t *testing.T) {
	big := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + strings.Repeat("x", 100000) + `"}]}]}`
	c := Rich{}.Compact(richOpJSON(t, 2, big))
	if len(c) > 500 {
		t.Fatalf("log row is %d bytes, the document leaked into it", len(c))
	}
	var back struct {
		Steps  []json.RawMessage `json:"steps"`
		Client string            `json:"client"`
	}
	if err := json.Unmarshal(c, &back); err != nil || len(back.Steps) != 2 || back.Client != "c1" {
		t.Fatalf("%v %+v", err, back)
	}
}

func TestRichIsStrictAndNeverRebases(t *testing.T) {
	var k Kind = Rich{}
	if _, ok := k.(Strict); !ok {
		t.Fatal("Rich must be Strict so the engine rejects a stale edit")
	}
	if _, err := k.Transform(nil, nil); !errors.Is(err, ErrBehind) {
		t.Fatalf("Transform: %v", err)
	}
}

func TestKindForPicksRichByFormat(t *testing.T) {
	e := New(nil, nil, nil, nil)
	if _, ok := e.kindFor("doc", "rich").(Rich); !ok {
		t.Fatal("a rich doc must use Rich")
	}
	if _, ok := e.kindFor("doc", "markdown").(text); !ok {
		t.Fatal("a markdown doc must keep the text Kind")
	}
}

package collab

import (
	"encoding/json"
	"strings"
	"testing"
)

const sample = `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Title"}]},{"type":"paragraph","content":[{"type":"text","text":"Hello "},{"type":"text","marks":[{"type":"bold"}],"text":"brave"},{"type":"text","text":" world, hello again"}]},{"type":"paragraph"},{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]}]}]}]}`

func steps(t *testing.T, op json.RawMessage) []map[string]any {
	t.Helper()
	var o struct {
		Steps []map[string]any `json:"steps"`
	}
	if err := json.Unmarshal(op, &o); err != nil {
		t.Fatal(err)
	}
	return o.Steps
}

func TestAppendPosition(t *testing.T) {
	op, err := planAppend(sample, "First\n\nSecond")
	if err != nil {
		t.Fatal(err)
	}
	st := steps(t, op)
	// heading 7, paragraph 2+6+5+19=32, empty paragraph 2, list: 2 + listItem(2 + paragraph(2+3)) = 9
	if got := int(st[0]["from"].(float64)); got != 7+32+2+9 {
		t.Fatalf("append at %d", got)
	}
	if !strings.Contains(string(op), `"text":"Second"`) {
		t.Fatalf("op lacks the text: %s", op)
	}
}

func TestReplacePositions(t *testing.T) {
	op, n, err := planReplace(sample, "hello", "bye", true)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	st := steps(t, op)
	// "hello" lower case sits in the third run: heading 7, paragraph opens at 7, +1, "Hello " 6, "brave" 5 => run starts at 7+1+11, word at +8 (" world, ")
	if int(st[0]["from"].(float64)) != 7+1+11+8 {
		t.Fatalf("from %v", st[0]["from"])
	}
	if !strings.Contains(string(op), "bye again") {
		t.Fatalf("new doc: %s", op)
	}
	_, n, _ = planReplace(sample, "Hello", "x", false)
	if n != 1 {
		t.Fatalf("first only: %d", n)
	}
	_, n, _ = planReplace(sample, "zzz", "x", true)
	if n != 0 {
		t.Fatalf("no match: %d", n)
	}
}

func TestUnknownNodeRefused(t *testing.T) {
	odd := `{"type":"doc","content":[{"type":"mystery"}]}`
	if _, err := planAppend(odd, "x"); err != ErrUnsupported {
		t.Fatalf("got %v", err)
	}
}

func TestPlainText(t *testing.T) {
	got, err := PlainText(sample)
	if err != nil || !strings.HasPrefix(got, "Title\nHello brave world, hello again") {
		t.Fatalf("%q %v", got, err)
	}
}

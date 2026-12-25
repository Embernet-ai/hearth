package docassist

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/docexport"
)

// fake model: upper-cases every string in the list, as a stand-in for "translated"
func upper(_ context.Context, purpose, system, user string) (string, error) {
	var in []string
	if err := json.Unmarshal([]byte(user), &in); err != nil {
		return strings.ToUpper(user), nil
	}
	for i := range in {
		in[i] = strings.ToUpper(in[i])
	}
	b, _ := json.Marshal(in)
	return "```json\n" + string(b) + "\n```", nil
}

const body = `{"type":"doc","content":[
{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Plan"}]},
{"type":"paragraph","content":[{"type":"text","text":"Hello "},{"type":"text","text":"world","marks":[{"type":"bold"}]},{"type":"text","text":" now"}]},
{"type":"codeBlock","content":[{"type":"text","text":"keep()"}]},
{"type":"paragraph","content":[{"type":"footnote","attrs":{"text":"a note"}}]}]}`

func TestTranslateKeepsStructureAndMarks(t *testing.T) {
	doc, err := docexport.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	title, err := Translate(context.Background(), upper, doc, "My plan", "French")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(doc)
	s := string(b)
	for _, want := range []string{`"text":"PLAN"`, `"text":"HELLO "`, `"text":"WORLD"`, `"marks":[{"type":"bold"}]`, `"text":" NOW"`, `"text":"keep()"`, `"text":"A NOTE"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	if title != "MY PLAN" {
		t.Errorf("title %q", title)
	}
}

func TestTranslateSplitsAListThatComesBackShort(t *testing.T) {
	calls := 0
	short := func(ctx context.Context, p, sys, user string) (string, error) {
		calls++
		var in []string
		_ = json.Unmarshal([]byte(user), &in)
		if len(in) > 2 {
			return `["only one"]`, nil
		}
		return upper(ctx, p, sys, user)
	}
	doc, _ := docexport.Parse(body)
	if _, err := Translate(context.Background(), short, doc, "T", "German"); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(doc)
	if !strings.Contains(string(b), `"text":"WORLD"`) || calls < 3 {
		t.Errorf("not split: calls=%d %s", calls, b)
	}
}

func TestTranslateModelDown(t *testing.T) {
	down := func(context.Context, string, string, string) (string, error) { return "", errors.New("offline") }
	doc, _ := docexport.Parse(body)
	if _, err := Translate(context.Background(), down, doc, "T", "German"); err == nil {
		t.Fatal("a model that is down must be an error")
	}
}

func TestAssist(t *testing.T) {
	var gotSys, gotUser string
	c := func(_ context.Context, p, sys, user string) (string, error) {
		gotSys, gotUser = sys, user
		return "\"Short.\"", nil
	}
	out, err := Assist(context.Background(), c, Request{Action: "shorten", Text: "A long sentence here."})
	if err != nil || out != "Short." {
		t.Fatalf("%q %v", out, err)
	}
	if !strings.Contains(gotUser, "at most 2 words") {
		t.Errorf("no word limit for shorten: %s", gotUser)
	}
	if !strings.Contains(gotSys, "shorter") || !strings.Contains(gotSys, "stays one paragraph") || !strings.Contains(gotUser, "A long sentence here.") {
		t.Errorf("prompt: %s | %s", gotSys, gotUser)
	}
	for _, r := range []Request{{Action: "write"}, {Action: "refine", Prompt: "x"}, {Action: "shorten"}, {Action: "nope", Text: "x"}} {
		if _, err := Assist(context.Background(), c, r); err == nil {
			t.Errorf("%+v should be refused", r)
		}
	}
}

func TestReply(t *testing.T) {
	var gotUser string
	c := func(_ context.Context, p, sys, user string) (string, error) {
		gotUser = user
		return "Sure, I will add the figure.", nil
	}
	out, err := Reply(context.Background(), c, "Ann", "the budget", []Message{{"Liam", "Can you add the Q3 figure?"}}, "", "doc text")
	if err != nil || out == "" || !strings.Contains(gotUser, "Liam: Can you add the Q3 figure?") || !strings.Contains(gotUser, "the budget") {
		t.Fatalf("%q %v %s", out, err, gotUser)
	}
	if _, err := Reply(context.Background(), c, "Ann", "", nil, "", ""); err == nil {
		t.Error("an empty thread must be refused")
	}
}

func TestLanguages(t *testing.T) {
	if n, ok := LanguageName("fr"); !ok || n != "French" {
		t.Error("fr")
	}
	if _, ok := LanguageName("xx"); ok {
		t.Error("xx")
	}
}

// Smart Compose gives the next few words, never what is already written, and nothing for a sentence just begun.
func TestComplete(t *testing.T) {
	var gotUser string
	say := func(a string) Complete {
		return func(_ context.Context, p, sys, user string) (string, error) {
			gotUser = user
			if p != "assist.complete" {
				t.Errorf("purpose %q", p)
			}
			return a, nil
		}
	}
	out, err := Assist(context.Background(), say("the end of the quarter."), Request{Action: "complete", Text: "We expect to ship the new line by"})
	if err != nil || out != "the end of the quarter." || !strings.Contains(gotUser, "ship the new line by") {
		t.Fatalf("%q %v | %s", out, err, gotUser)
	}
	if out, _ := Assist(context.Background(), say("ship the new line by Friday"), Request{Action: "complete", Text: "We expect to ship the new line by"}); out != "Friday" {
		t.Errorf("a repeated tail is cut: %q", out)
	}
	if out, _ := Assist(context.Background(), say("one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen"), Request{Action: "complete", Text: "Here is a long sentence that"}); len(strings.Fields(out)) != MaxCompletionWords {
		t.Errorf("long answers are cut: %q", out)
	}
	if out, err := Assist(context.Background(), say("never asked"), Request{Action: "complete", Text: "Hello"}); out != "" || err != nil {
		t.Errorf("too little to go on: %q %v", out, err)
	}
	if out, _ := Assist(context.Background(), say("first line\nsecond line"), Request{Action: "complete", Text: "Here is some text that"}); out != "first line" {
		t.Errorf("one line only: %q", out)
	}
}

func TestDefineAsksForAMeaningOfTheSelectedWord(t *testing.T) {
	var sys, user string
	c := func(_ context.Context, p, s, u string) (string, error) {
		sys, user = s, u
		return "noun. 1. A fixed rule.", nil
	}
	out, err := Assist(context.Background(), c, Request{Action: "define", Text: "ledger"})
	if err != nil || out == "" {
		t.Fatalf("%q %v", out, err)
	}
	if !strings.Contains(sys, "dictionary") || !strings.Contains(user, "ledger") {
		t.Errorf("prompt: %s | %s", sys, user)
	}
	if _, err := Assist(context.Background(), c, Request{Action: "define"}); err == nil {
		t.Error("define with no word should be refused")
	}
}

func TestStyleSourcesPersonaReachTheModel(t *testing.T) {
	var sys, user string
	spy := func(_ context.Context, _, s, u string) (string, error) { sys, user = s, u; return "ok", nil }
	_, err := Assist(context.Background(), spy, Request{Action: "write", Prompt: "an intro", Style: "Short lines. Plain words.", Sources: []Source{{Title: "Plant manual", Text: "Belts get checked weekly."}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Short lines. Plain words.", "Plant manual", "Belts get checked weekly.", "Write only from what the sources say"} {
		if !strings.Contains(user, want) {
			t.Errorf("the model was not given %q: %s", want, user)
		}
	}
	if _, err := Assist(context.Background(), spy, Request{Action: "improve", Text: "A long wall of text.", Persona: "a plant manager", Prompt: "turn the list into a table"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(user, "a plant manager") || !strings.Contains(user, "turn the list into a table") || !strings.Contains(sys, "Improve the whole document") {
		t.Errorf("improve lost its persona or ask: %s / %s", sys, user)
	}
	if _, err := Assist(context.Background(), spy, Request{Action: "match", Text: "hi"}); err == nil {
		t.Error("match without a style sample should ask for one")
	}
	if _, err := Assist(context.Background(), spy, Request{Action: "improve"}); err == nil {
		t.Error("improve of an empty document should say so")
	}
}

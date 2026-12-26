package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

type fakeSpine struct {
	Spine
	made []docs.CreateParams
	have map[string]*docs.Document
}

func (f *fakeSpine) Create(_ context.Context, _ string, _ core.Subjects, p docs.CreateParams) (*docs.Document, error) {
	f.made = append(f.made, p)
	d := &docs.Document{ID: "d" + p.Kind, Kind: p.Kind, Title: p.Title}
	f.have[d.ID] = d
	return d, nil
}

func (f *fakeSpine) Get(_ context.Context, _ string, _ core.Subjects, id string) (*docs.Document, error) {
	if d, ok := f.have[id]; ok {
		return d, nil
	}
	return nil, docs.ErrNotFound
}

func halyardRig() (*Service, *fakeSpine, *[]string) {
	f := &fakeSpine{have: map[string]*docs.Document{"t1": {ID: "t1", Kind: docs.KindTask, Title: "Fix it"}, "p1": {ID: "p1", Kind: docs.KindPDF, Title: "Manual"}}}
	var sent []string
	s := &Service{docs: f}
	s.WithHalyardOpen(func(person, name, data string) { sent = append(sent, person+"|"+name+"|"+data) })
	return s, f, &sent
}

func call(t *testing.T, s *Service, c *agents.Caller, name string, a map[string]any) (string, error) {
	t.Helper()
	for _, x := range s.halyardTools() {
		if x.name == name {
			return x.run(s, context.Background(), c, a)
		}
	}
	t.Fatalf("no tool %s", name)
	return "", nil
}

func TestNewInHalyardMakesTheFileAndTellsThePersonsOwnStream(t *testing.T) {
	s, f, sent := halyardRig()
	c := &agents.Caller{OrgID: "o", AgentID: "person-jeff", Person: true}
	for kind, title := range map[string]string{"doc": "Untitled document", "sheet": "Untitled sheet", "deck": "Untitled presentation"} {
		out, err := call(t, s, c, "new_in_halyard", map[string]any{"kind": kind})
		if err != nil || !strings.Contains(out, title) {
			t.Fatalf("%s: %q %v", kind, out, err)
		}
	}
	body := map[string]string{}
	for _, m := range f.made {
		body[m.Kind] = m.Body
	}
	if len(f.made) != 3 || !strings.Contains(body["sheet"], `"rows"`) || !strings.Contains(body["deck"], `"slides"`) {
		t.Fatalf("a new sheet and deck start from their own empty body: %+v", f.made)
	}
	if len(*sent) != 3 {
		t.Fatalf("want one event per file, got %v", *sent)
	}
	parts := strings.SplitN((*sent)[0], "|", 3)
	var ev map[string]string
	if parts[0] != "person-jeff" || parts[1] != "open" || json.Unmarshal([]byte(parts[2]), &ev) != nil || ev["id"] == "" || ev["kind"] == "" {
		t.Fatalf("the event is not addressed to the person alone: %v", *sent)
	}
	if _, err := call(t, s, c, "new_in_halyard", map[string]any{"kind": "task"}); err == nil {
		t.Fatal("a task is not a file Halyard edits")
	}
}

func TestOpenInHalyardOpensOnlyFilesHalyardEditsAndOnlyForAPerson(t *testing.T) {
	s, _, sent := halyardRig()
	c := &agents.Caller{OrgID: "o", AgentID: "person-jeff", Person: true}
	if _, err := call(t, s, c, "open_in_halyard", map[string]any{"id": "p1"}); err != nil || len(*sent) != 1 {
		t.Fatalf("a PDF opens: %v %v", err, *sent)
	}
	if _, err := call(t, s, c, "open_in_halyard", map[string]any{"id": "t1"}); err == nil {
		t.Fatal("a task does not open in Halyard")
	}
	if _, err := call(t, s, c, "open_in_halyard", map[string]any{"id": "nope"}); err == nil {
		t.Fatal("a file the person cannot see does not open")
	}
	agent := &agents.Caller{OrgID: "o", AgentID: "agent-1"}
	if _, err := call(t, s, agent, "open_in_halyard", map[string]any{"id": "p1"}); err == nil || len(*sent) != 1 {
		t.Fatalf("an agent token has no Halyard: %v", err)
	}
}

func TestHalyardToolsAreOfferedOnlyWhereThereIsAStreamToSpeakTo(t *testing.T) {
	if got := (&Service{}).halyardTools(); got != nil {
		t.Fatalf("no stream, no tools: %v", got)
	}
}

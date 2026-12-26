package web

// Sheet and deck from a prompt in Documents (K34), against a real Postgres and a real HTTP model server: the model writes a table and an outline,
// Hearth files them as the person, a stranger is refused, and an encrypted document is closed to the route.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/realtime"
	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/slides"
)

func TestDocumentMakesASheetAndADeckFromAPrompt(t *testing.T) {
	f := newDeskFx(t)
	f.srv.hub = realtime.NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.mux.HandleFunc("POST /documents/{id}/make", f.srv.postDocMake)
	ctx := context.Background()
	d, err := f.srv.docs.CreateRich(ctx, f.org, f.subj(f.member), "Plan")
	if err != nil {
		t.Fatal(err)
	}
	base := "/documents/" + d.ID + "/make"
	rec := func(ctx context.Context, org, actor, action string, det map[string]any) error {
		return audit.Record(ctx, f.pool, audit.Entry{OrgID: org, ActorID: actor, Action: action, EntityType: "assistant", EntityID: org, After: det})
	}
	use := func(c assistant.Config) {
		svc, err := assistant.NewService(assistant.New(c), aiTools{}, rec)
		if err != nil {
			t.Fatal(err)
		}
		f.srv.ai = svc
	}
	use(assistant.Config{})
	if w := f.postJSON(f.member, base, map[string]string{"kind": "sheet", "prompt": "a budget"}); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no model: %d %s", w.Code, w.Body.String())
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []assistant.Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sys := req.Messages[0].Content
		out := "I could not."
		switch {
		case strings.Contains(sys, "spreadsheet"):
			out = "Here you go:\n```json\n{\"title\":\"Line budget\",\"rows\":[[\"Item\",\"Cost\"],[\"Belts\",\"400\"],[\"Rollers\",\"250\"],[\"Total\",\"=SUM(B2:B3)\"]]}\n```"
		case strings.Contains(sys, "slide presentation"):
			out = `{"title":"Safety week","subtitle":"Plant 3","slides":[{"title":"Why it matters","bullets":["Fewer stops","Safer shifts"],"notes":"Open with the story."},{"title":"What we do","bullets":["Inspect weekly"],"notes":""}]}`
		}
		o, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": out}}}})
		_, _ = w.Write(o)
	}))
	defer model.Close()
	use(assistant.Config{BaseURL: model.URL + "/v1", Model: "m"})

	w := f.postJSON(f.member, base, map[string]string{"kind": "sheet", "prompt": "a budget for the line"})
	if w.Code != 200 {
		t.Fatalf("sheet: %d %s", w.Code, w.Body.String())
	}
	var made struct{ ID, Title, URL string }
	_ = json.Unmarshal(w.Body.Bytes(), &made)
	got, err := f.srv.docs.Get(ctx, f.org, f.subj(f.member), made.ID)
	if err != nil || got.Kind != docs.KindSheet || made.Title != "Line budget" || !strings.HasPrefix(made.URL, "/sheets/") {
		t.Fatalf("sheet filed: %+v %+v %v", made, got, err)
	}
	g, err := sheets.Parse(got.Body)
	if err != nil || g.Cells["A1"].V != "Item" || g.Cells["A1"].F == nil || !g.Cells["A1"].F.B || g.Cells["B4"].V != "=SUM(B2:B3)" {
		t.Fatalf("sheet body: %v %v", g.Cells, err)
	}

	w = f.postJSON(f.member, base, map[string]string{"kind": "deck", "prompt": "a safety week talk"})
	if w.Code != 200 {
		t.Fatalf("deck: %d %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &made)
	got, err = f.srv.docs.Get(ctx, f.org, f.subj(f.member), made.ID)
	if err != nil || got.Kind != docs.KindDeck || !strings.HasPrefix(made.URL, "/slides/") {
		t.Fatalf("deck filed: %+v %v", got, err)
	}
	dk, err := slides.Parse(got.Body)
	if err != nil || len(dk.Slides) != 3 || dk.Slides[0].Els[0].Text != "Safety week" || dk.Slides[1].Notes != "Open with the story." || !strings.Contains(dk.Slides[1].Els[1].Text, "Fewer stops") {
		t.Fatalf("deck body: %+v %v", dk, err)
	}

	if w := f.postJSON(f.member, base, map[string]string{"kind": "sheet", "prompt": "   "}); w.Code != 400 {
		t.Fatalf("empty prompt: %d %s", w.Code, w.Body.String())
	}
	if w := f.postJSON(f.member, base, map[string]string{"kind": "video", "prompt": "x"}); w.Code != 400 {
		t.Fatalf("unknown kind: %d", w.Code)
	}
	if w := f.postJSON(f.out, base, map[string]string{"kind": "sheet", "prompt": "a budget"}); w.Code != 404 {
		t.Fatalf("a stranger: %d", w.Code)
	}
	// an encrypted document is closed to the route: the server must not be handed its text
	sd, err := f.srv.docs.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindDoc, Title: "Encrypted document", BodyFormat: docs.BodySealed})
	if err != nil {
		t.Fatal(err)
	}
	f.mux.HandleFunc("POST /documents/{id}/assist", f.srv.postDocAssist)
	if w := f.postJSON(f.member, "/documents/"+sd.ID+"/make", map[string]string{"kind": "sheet", "prompt": "x"}); w.Code != 404 {
		t.Fatalf("encrypted document make: %d", w.Code)
	}
	if w := f.postJSON(f.member, "/documents/"+sd.ID+"/assist", map[string]string{"action": "write", "prompt": "x"}); w.Code != 404 {
		t.Fatalf("encrypted document assist: %d", w.Code)
	}
}

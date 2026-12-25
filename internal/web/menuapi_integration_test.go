package web

// The Files and Tasks right-click menus against a real Postgres: what each person is offered follows what they may do, and an action
// they were not offered is refused by the server all the same.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

func TestFileMenuFollowsWhatAPersonMayDo(t *testing.T) {
	f := newDeskFx(t)
	f.srv.hub = realtime.NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.srv.registerMenuRoutes(f.mux)
	ctx := context.Background()
	d, err := f.srv.docs.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindDoc, Title: "Plan"})
	if err != nil {
		t.Fatal(err)
	}
	base := "/files/menu/" + d.ID
	menu := func(as string) (int, map[string]any) {
		t.Helper()
		w := f.do(as, "GET", base, nil)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	// The owner may rename, move and share, and is offered the PDF and the history.
	code, m := menu(f.member)
	if code != http.StatusOK || m["rename"] != true || m["share"] != true || m["pdf"] != "/documents/"+d.ID+"/export/pdf" || m["history"] != "/documents/"+d.ID+"/history" {
		t.Fatalf("owner's menu = %d %v", code, m)
	}
	// Somebody with no access cannot even learn it exists.
	if code, _ := menu(f.out); code != http.StatusNotFound {
		t.Fatalf("a stranger's menu = %d, want 404", code)
	}
	// Shared as a viewer, they see it but may not rename or share, and the server says no when they try anyway.
	if err := f.srv.docs.ShareWithUntil(ctx, f.org, f.subj(f.member), d.ID, f.other, "view", nil); err != nil {
		t.Fatal(err)
	}
	code, m = menu(f.other)
	if code != http.StatusOK || m["rename"] != false || m["share"] != false {
		t.Fatalf("a viewer's menu = %d %v, want no rename and no share", code, m)
	}
	if w := f.postJSON(f.other, base+"/rename", map[string]string{"title": "Mine now"}); w.Code != http.StatusForbidden {
		t.Fatalf("a viewer renamed it: %d %s", w.Code, w.Body.String())
	}
	if w := f.postJSON(f.other, base+"/share", map[string]string{"person": f.out, "level": "view"}); w.Code != http.StatusForbidden {
		t.Fatalf("a viewer shared it: %d %s", w.Code, w.Body.String())
	}
	// The owner renames it, and the new name is what the menu reads back.
	if w := f.postJSON(f.member, base+"/rename", map[string]string{"title": "Plan v2"}); w.Code != http.StatusOK {
		t.Fatalf("owner rename: %d %s", w.Code, w.Body.String())
	}
	if _, m = menu(f.member); m["title"] != "Plan v2" {
		t.Fatalf("title after rename = %v", m["title"])
	}
	if w := f.postJSON(f.member, base+"/rename", map[string]string{"title": "  "}); w.Code != http.StatusBadRequest {
		t.Fatalf("an empty name was accepted: %d", w.Code)
	}
}

func TestTaskMenuOffersPeopleOnlyToWhoMayAssign(t *testing.T) {
	f := newDeskFx(t)
	f.srv.hub = realtime.NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.srv.registerMenuRoutes(f.mux)
	ctx := context.Background()
	d, err := f.srv.docs.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindTask, Title: "Order belts"})
	if err != nil {
		t.Fatal(err)
	}
	w := f.do(f.member, "GET", "/app/tasks/"+d.ID+"/menu", nil)
	var m struct {
		Assign bool                `json:"assign"`
		Edit   bool                `json:"edit"`
		People []map[string]string `json:"people"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || w.Code != http.StatusOK {
		t.Fatalf("owner's task menu = %d %s", w.Code, w.Body.String())
	}
	if !m.Assign || !m.Edit || len(m.People) == 0 {
		t.Fatalf("owner's task menu = %+v, want assign, edit and a list of people", m)
	}
	if w := f.do(f.out, "GET", "/app/tasks/"+d.ID+"/menu", nil); w.Code != http.StatusNotFound {
		t.Fatalf("a stranger read the task menu: %d", w.Code)
	}
	// A document that is not a task has no task menu.
	plain, err := f.srv.docs.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindDoc, Title: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	if w := f.do(f.member, "GET", "/app/tasks/"+plain.ID+"/menu", nil); w.Code != http.StatusNotFound {
		t.Fatalf("a document got a task menu: %d", w.Code)
	}
}

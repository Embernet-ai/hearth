package api_test

// The task rule through the API the phone app and every integration use: a person who is not an admin lists, searches, counts and
// opens only the tasks assigned to them, and an admin sees them all.

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

func TestTheAPIShowsANonAdminOnlyTheirOwnTasks(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice := f.subj(t, f.alice)
	admin := uuid.NewString()
	for _, q := range []string{
		`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Sam')`,
		`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($2,$1,'super_admin',$1)`,
	} {
		if _, err := f.pools.Web.Exec(ctx, q, admin, f.org); err != nil {
			t.Fatal(err)
		}
	}

	bob := f.bob
	mine, err := f.docs.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindTask, Title: "Bob's",
		Task: &docs.TaskFields{Status: docs.StatusTodo, AssigneeID: &bob}})
	if err != nil {
		t.Fatal(err)
	}
	other := f.alice
	theirs, err := f.docs.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindTask, Title: "Alice's",
		Task: &docs.TaskFields{Status: docs.StatusTodo, AssigneeID: &other}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{mine.ID, theirs.ID} {
		if err := f.az.Grant(ctx, f.org, core.Ref{Type: core.EntityDocument, ID: d},
			core.Subject{Kind: core.SubjectOrg, ID: f.org}, core.AccessEdit, f.alice); err != nil {
			t.Fatal(err)
		}
	}

	titles := func(token, path string) []string {
		t.Helper()
		code, out, raw := f.call(t, token, http.MethodGet, path, nil)
		if code != http.StatusOK {
			t.Fatalf("%s = HTTP %d %s", path, code, raw)
		}
		var got []string
		list, _ := out["documents"].([]any)
		for _, d := range list {
			got = append(got, d.(map[string]any)["title"].(string))
		}
		return got
	}
	bobTok := f.token(t, f.bob, api.ScopeWrite)
	adminTok := f.token(t, admin, api.ScopeWrite)

	for _, path := range []string{"/v1/documents?kind=task", "/v1/documents?kind=task&assignee=me"} {
		if got := titles(bobTok, path); len(got) != 1 || got[0] != "Bob's" {
			t.Errorf("a non-admin listing %s sees %v, want only Bob's", path, got)
		}
	}
	// Asking for somebody else's tasks by name still shows a non-admin nothing of theirs.
	if got := titles(bobTok, "/v1/documents?kind=task&assignee="+f.alice); len(got) != 0 {
		t.Errorf("a non-admin asking for Alice's tasks sees %v", got)
	}
	if got := titles(adminTok, "/v1/documents?kind=task"); len(got) != 2 {
		t.Errorf("an admin sees %v, want both tasks", got)
	}

	if code, _, _ := f.call(t, bobTok, http.MethodGet, "/v1/documents/"+mine.ID, nil); code != http.StatusOK {
		t.Errorf("a non-admin opening their own task = HTTP %d", code)
	}
	if code, _, _ := f.call(t, bobTok, http.MethodGet, "/v1/documents/"+theirs.ID, nil); code != http.StatusNotFound {
		t.Errorf("a non-admin opening somebody else's task = HTTP %d, want 404", code)
	}
	if code, _, _ := f.call(t, adminTok, http.MethodGet, "/v1/documents/"+theirs.ID, nil); code != http.StatusOK {
		t.Errorf("an admin opening any task = HTTP %d", code)
	}
	if code, _, _ := f.call(t, bobTok, http.MethodPatch, "/v1/documents/"+theirs.ID, map[string]any{"title": "x"}); code == http.StatusOK {
		t.Error("a non-admin edited somebody else's task")
	}
}

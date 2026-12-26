package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/docs"
)

func pkce() (verifier, challenge string) {
	verifier = strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

// The app's sign-in: a code works once, only with the verifier it was made for, and what it returns is a device token that
// the person sees in their phones and can revoke.
func TestAppSignInCodeBecomesARevocableDeviceToken(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM app_sign_in_codes WHERE org_id=$1`, f.org)
	})
	verifier, challenge := pkce()

	code, err := f.svc.IssueAppCode(ctx, f.org, f.alice, challenge)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ExchangeAppCode(ctx, code, strings.Repeat("x", 43), "Pixel"); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a wrong verifier = %v, want no token", err)
	}
	// The wrong verifier spent the code: a thief who guessed once has nothing to retry with.
	if _, err := f.svc.ExchangeAppCode(ctx, code, verifier, "Pixel"); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a spent code = %v, want no token", err)
	}

	code, _ = f.svc.IssueAppCode(ctx, f.org, f.alice, challenge)
	tok, err := f.svc.ExchangeAppCode(ctx, code, verifier, "Pixel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ExchangeAppCode(ctx, code, verifier, "Pixel"); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a code used twice = %v, want no token", err)
	}
	c, err := f.svc.Authenticate(ctx, "Bearer "+tok.Secret)
	if err != nil || c.PrincipalID != f.alice || !c.Can(api.ScopeWrite) {
		t.Fatalf("device token authenticates as %+v, %v", c, err)
	}
	ds, err := f.svc.Devices(ctx, f.org, f.alice)
	if err != nil || len(ds) != 1 || ds[0].Name != "Phone: Pixel" {
		t.Fatalf("devices = %+v, %v", ds, err)
	}
	if err := f.svc.RevokeDevice(ctx, f.org, f.bob, ds[0].ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("bob revoking alice's phone = %v, want not found", err)
	}
	if err := f.svc.RevokeDevice(ctx, f.org, f.alice, ds[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, "Bearer "+tok.Secret); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a revoked phone still signs in: %v", err)
	}
}

// assignee=me is the caller's own work, and only theirs: the phone's first screen.
func TestDocumentListCanBeNarrowedToMyAssignedTasks(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mk := func(title string) string {
		d, err := f.docs.Create(ctx, f.org, f.subj(t, f.alice), docs.CreateParams{Kind: docs.KindTask, Title: title, Task: &docs.TaskFields{Status: docs.StatusTodo}})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	mine, other := mk("Replace the outboard bearing"), mk("Not bob's")
	if err := f.docs.Assign(ctx, f.org, f.subj(t, f.alice), mine, []string{f.bob}, f.bob); err != nil {
		t.Fatal(err)
	}
	_ = other
	code, out, _ := f.call(t, f.token(t, f.bob, api.ScopeRead), "GET", "/v1/documents?assignee=me", nil)
	list, _ := out["documents"].([]any)
	if code != 200 || len(list) != 1 || list[0].(map[string]any)["id"] != mine {
		t.Fatalf("assignee=me = %d %v, want just the assigned task", code, out)
	}
}

// A manager reads a report's work over the API: assignee by email and my_reports list it with who it is assigned to, people says who
// reports to whom, a stranger gets nothing, and a manager reading a task outside their view is told it exists and is not theirs.
func TestAManagerReadsTheirReportsTasksAndThePeopleOverTheAPI(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mgr, rep := uuid.NewString(), uuid.NewString()
	for id, n := range map[string]string{mgr: "Mgr Mills", rep: "Rep Rios"} {
		if _, err := f.pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, f.org, n); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pools.Web.Exec(ctx, `INSERT INTO user_identities (principal_id, issuer, subject, email) VALUES ($1,'https://vord.test',$2,$3)`, id, "s-"+id, strings.ToLower(n[:3])+"@api.test"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.pools.Web.Exec(ctx, `UPDATE principals SET approver_id = $2 WHERE id = $1`, rep, mgr); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(ctx, `UPDATE principals SET approver_id = NULL WHERE org_id=$1`, f.org)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM user_identities WHERE principal_id IN ($1,$2)`, mgr, rep)
	})
	mk := func(title string) string {
		d, err := f.docs.Create(ctx, f.org, f.subj(t, f.alice), docs.CreateParams{Kind: docs.KindTask, Title: title, Task: &docs.TaskFields{Status: docs.StatusTodo}})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	theirs, apart := mk("Quote the shim cell"), mk("Alice's own")
	if err := f.docs.Assign(ctx, f.org, f.subj(t, f.alice), theirs, []string{rep}, rep); err != nil {
		t.Fatal(err)
	}
	tok := f.token(t, mgr, api.ScopeRead)
	for _, path := range []string{"/v1/documents?kind=task&assignee=rep@api.test", "/v1/documents?kind=task&my_reports=true"} {
		code, out, _ := f.call(t, tok, "GET", path, nil)
		list, _ := out["documents"].([]any)
		if code != 200 || len(list) != 1 || list[0].(map[string]any)["id"] != theirs {
			t.Fatalf("%s = %d %v, want just the report's task", path, code, out)
		}
		as, _ := list[0].(map[string]any)["assignees"].([]any)
		if len(as) != 1 || as[0].(map[string]any)["name"] != "Rep Rios" || as[0].(map[string]any)["id"] != rep {
			t.Fatalf("%s assignees = %v", path, as)
		}
	}
	if code, _, _ := f.call(t, tok, "GET", "/v1/documents/"+theirs, nil); code != 200 {
		t.Fatalf("a manager could not open a report's task: %d", code)
	}
	if code, _, _ := f.call(t, tok, "GET", "/v1/documents/"+apart, nil); code != 403 {
		t.Fatalf("a manager reading a task outside their view = %d, want 403 (exists, not theirs)", code)
	}
	if code, _, _ := f.call(t, f.token(t, rep, api.ScopeRead), "GET", "/v1/documents/"+uuid.NewString(), nil); code != 404 {
		t.Fatalf("a bad id = %d, want 404", code)
	}
	code, out, _ := f.call(t, tok, "GET", "/v1/people?my_reports=true", nil)
	people, _ := out["people"].([]any)
	if code != 200 || len(people) != 1 || people[0].(map[string]any)["email"] != "rep@api.test" || people[0].(map[string]any)["manager_id"] != mgr {
		t.Fatalf("people my_reports = %d %v", code, out)
	}
}

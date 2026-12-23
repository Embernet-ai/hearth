package web

// The Team view is refused to somebody who is not a manager, on the server, and opens for an admin.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

func TestTheTeamViewRefusesANonManager(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_webteamview")
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	as := auth.New(pools.Web, az, false)
	boss, err := as.Setup(ctx, "Fireball", "Boss", "boss@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	var org string
	if err := pools.Web.QueryRow(ctx, `SELECT id::text FROM orgs LIMIT 1`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pools.Web.Exec(context.Background(), `SELECT audit_purge_org($1)`, org) })
	david, err := as.AddPerson(ctx, org, boss, "David", "david@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{docs: docs.New(pools.Web, az), log: log}

	as2 := func(who string, method, target string, form url.Values) *httptest.ResponseRecorder {
		subj, err := az.SubjectsFor(ctx, org, who)
		if err != nil {
			t.Fatal(err)
		}
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		r := httptest.NewRequest(method, target, body)
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.Header.Set("Accept", "application/json")
		r = r.WithContext(auth.WithIdentity(r.Context(), &auth.Identity{PrincipalID: who, OrgID: org, Subjects: subj}))
		w := httptest.NewRecorder()
		if method == "POST" {
			r.SetPathValue("id", "00000000-0000-0000-0000-000000000001")
			s.postTeamTaskAssign(w, r)
		} else {
			s.getTeamTasks(w, r)
		}
		return w
	}
	if w := as2(david, "GET", "/tasks/team", nil); w.Code != http.StatusForbidden {
		t.Errorf("a person who manages nobody opened the Team view: %d", w.Code)
	}
	if w := as2(david, "POST", "/tasks/team/x/assign", url.Values{"assignee": {david}}); w.Code != http.StatusForbidden {
		t.Errorf("a person who manages nobody reassigned through the Team view: %d", w.Code)
	}
	if w := as2(boss, "GET", "/tasks/team", nil); w.Code != http.StatusOK {
		t.Errorf("an admin was refused the Team view: %d %s", w.Code, w.Body.String())
	}
}

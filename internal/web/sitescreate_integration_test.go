package web

// Only an admin makes a site (Patrick 2026-12-21): the same check the rail's Admin entry uses. A person who is not one still opens and reads the
// sites they can see, and is refused on the server when they try to make one, whatever the browser shows.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/sites"
)

func TestOnlyAnAdminMakesASite(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_websitescreate")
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
	org, boss, ana := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Sites Web')`, org, "ss-"+org[:8])
	// The owner is the earliest user in the org (auth.OwnerID), and the owner counts as an admin. Ana has to be neither, so a founder is made
	// first, on purpose and in order: a map here made Ana the owner on some runs, and the test failed on those.
	owner := uuid.NewString()
	for _, p := range [][2]string{{owner, "Founder"}, {boss, "Yessid"}, {ana, "Ana Alvarez"}} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1,$2,'user',$3, now() + $4::interval)`, p[0], org, p[1], map[string]string{owner: "0s", boss: "1s", ana: "2s"}[p[0]])
	}
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, boss)
	t.Cleanup(func() { _, _ = pools.Web.Exec(context.Background(), `SELECT audit_purge_org($1)`, org) })

	srv, err := New(Deps{Log: log, Authz: az, Auth: auth.New(pools.Web, az, false), Sites: sites.New(pools.Web, az)})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sites/api", srv.getSitesAPI)
	mux.HandleFunc("POST /sites/api", srv.postSitesAPI)
	do := func(as, method, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/sites/api", strings.NewReader(body))
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Content-Type", "application/json")
		subj, err := az.SubjectsFor(ctx, org, as)
		if err != nil {
			t.Fatal(err)
		}
		r = r.WithContext(auth.WithIdentity(r.Context(), &auth.Identity{PrincipalID: as, OrgID: org, Subjects: subj}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	count := func() (n int) {
		t.Helper()
		if err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM sites WHERE org_id=$1 AND slug LIKE 'made-by-%'`, org).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// An address is unique across the database and the purge below leaves sites behind, so each run uses its own.
	tag := org[:8]
	w := do(ana, http.MethodPost, `{"title":"Ana's site","slug":"made-by-ana-`+tag+`","kind":"team"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("a non-admin made a site: %d %s", w.Code, w.Body.String())
	}
	if n := count(); n != 0 {
		t.Fatalf("the refused request left %d sites behind", n)
	}
	// A non-admin still reads the list of the sites they can see.
	if w := do(ana, http.MethodGet, ""); w.Code != http.StatusOK {
		t.Fatalf("a non-admin could not read the sites: %d %s", w.Code, w.Body.String())
	}
	w = do(boss, http.MethodPost, `{"title":"Boss site","slug":"made-by-boss-`+tag+`","kind":"team"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("an admin could not make a site: %d %s", w.Code, w.Body.String())
	}
	if n := count(); n != 1 {
		t.Fatalf("the admin's site is %d rows, want 1", n)
	}
}

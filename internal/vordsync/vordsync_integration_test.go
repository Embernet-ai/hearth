package vordsync_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/vordsync"
)

// fakeVord answers the few admin calls the sync makes and remembers who holds the role.
type fakeVord struct {
	mu      sync.Mutex
	members map[string]bool // email -> holds the role
	users   map[string]string
	others  int // calls that were not about the one role
}

func (f *fakeVord) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	switch {
	case strings.HasSuffix(p, "/protocol/openid-connect/token"):
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
	case strings.HasSuffix(p, "/roles/fireball-executive/users"):
		var out []map[string]string
		for e, in := range f.members {
			if in {
				out = append(out, map[string]string{"email": e})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case strings.HasSuffix(p, "/roles/fireball-executive"):
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "role-1", "name": "fireball-executive"})
	case strings.HasSuffix(p, "/admin/realms/fireball/users"):
		e := r.URL.Query().Get("email")
		if id, ok := f.users[e]; ok {
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": id, "email": e}})
			return
		}
		_, _ = io.WriteString(w, "[]")
	case strings.Contains(p, "/role-mappings/realm"):
		var body []map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body) != 1 || body[0]["name"] != "fireball-executive" {
			f.others++
		}
		id := strings.Split(strings.TrimPrefix(p, "/admin/realms/fireball/users/"), "/")[0]
		for e, uid := range f.users {
			if uid == id {
				f.members[e] = r.Method == http.MethodPost
			}
		}
		w.WriteHeader(204)
	default:
		f.others++
		w.WriteHeader(404)
	}
}

func TestExecutiveIsKeptInStepWithHearthAndOnlyThatRoleIsTouched(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_vordsync")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	org, boss, joiner, outsider := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Vord Sync Test')`, org, "vs-"+org[:8])
	for id, e := range map[string]string{boss: "boss@x.test", joiner: "joiner@x.test", outsider: "outsider@x.test"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user',$3,$4)`, id, org, e, "h-"+id[:8])
		exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,$3,'x')`, id, org, e)
	}
	ex, fin := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Executive','area',$3)`, ex, org, boss)
	exec(`INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by) VALUES ($1,$2,$3,'Finance','area',$4)`, fin, org, ex, boss)
	grant := func(space, who string) {
		exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'space',$2,$3,'edit',$4)`, org, space, "principal:"+who, boss)
	}
	grant(ex, boss)
	grant(fin, joiner) // a sub-area counts
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM grants WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1 AND parent_id IS NOT NULL`, `DELETE FROM spaces WHERE org_id=$1`,
			`DELETE FROM local_credentials WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(c, q, org)
		}
	})

	fv := &fakeVord{members: map[string]bool{"outsider@x.test": true, "patrick@x.test": true}, users: map[string]string{
		"boss@x.test": "u-boss", "joiner@x.test": "u-joiner", "outsider@x.test": "u-out", "patrick@x.test": "u-pat"}}
	srv := httptest.NewServer(http.HandlerFunc(fv.handler))
	defer srv.Close()
	s := vordsync.New(pools.Web, vordsync.Config{AdminURL: srv.URL, Realm: "fireball", Role: "fireball-executive", ClientID: "c", ClientSecret: "s", Keep: []string{"patrick@x.test"}}, log)

	plan, err := s.Run(ctx, org)
	if err != nil {
		t.Fatal(err)
	}
	if !fv.members["boss@x.test"] || !fv.members["joiner@x.test"] {
		t.Fatalf("Executive members did not gain the role: %v (plan %+v)", fv.members, plan)
	}
	if fv.members["outsider@x.test"] {
		t.Fatalf("somebody not in Executive kept the role: %v", fv.members)
	}
	if !fv.members["patrick@x.test"] {
		t.Fatal("a person on the keep list lost the role")
	}
	if fv.others != 0 {
		t.Fatalf("the sync touched something other than the one role (%d calls)", fv.others)
	}

	// The joiner is taken out of Executive in Hearth: the next pass takes the role off.
	exec(`DELETE FROM grants WHERE entity_id=$1`, fin)
	if _, err := s.Run(ctx, org); err != nil {
		t.Fatal(err)
	}
	if fv.members["joiner@x.test"] || !fv.members["boss@x.test"] {
		t.Fatalf("after removal: %v", fv.members)
	}

	// An Executive nobody is in is a failed read, never an instruction to empty the role.
	exec(`DELETE FROM grants WHERE org_id=$1`, org)
	if _, err := s.Run(ctx, org); err == nil || !fv.members["boss@x.test"] {
		t.Fatalf("an empty Executive must change nothing: err=%v members=%v", err, fv.members)
	}
}

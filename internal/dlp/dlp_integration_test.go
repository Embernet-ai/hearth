package dlp_test

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/dlp"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// A rule for the whole company and a rule for one department: a document filed in that department (or a folder under it) meets both, one filed elsewhere meets
// the first only, and a rule that is switched off or archived meets nothing.
func TestRulesCoverTheirDepartmentAndBelow(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	org, who := uuid.NewString(), uuid.NewString()
	dept, sub, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
	docIn, docSub, docOther := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Dlp Test')`, org, "dlp-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Ann')`, who, org)
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Finance','area',$3)`, dept, org, who)
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Elsewhere','area',$3)`, other, org, who)
	exec(`INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by) VALUES ($1,$2,$3,'Payroll','folder',$4)`, sub, org, dept, who)
	for _, d := range [][2]string{{docIn, dept}, {docSub, sub}, {docOther, other}} {
		exec(`INSERT INTO documents (id, org_id, space_id, kind, title, body, body_format, owner_id, version, created_by, updated_by) VALUES ($1,$2,$3,'doc','d','x','markdown',$4,1,$4,$4)`, d[0], org, d[1], who)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM dlp_rules WHERE org_id=$1`, `DELETE FROM documents WHERE org_id=$1`, `DELETE FROM spaces WHERE parent_id IS NOT NULL AND org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	s := dlp.New(pools.Web)
	all, err := s.Create(ctx, org, who, dlp.Params{Name: "Cards", Detector: "card", Action: "block"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, org, who, dlp.Params{Name: "Salaries", Detector: "custom", Pattern: `(?i)salary`, Action: "warn", SpaceID: dept}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, org, who, dlp.Params{Name: "Bad", Detector: "custom", Pattern: `(`, Action: "warn"}); err == nil {
		t.Fatal("a pattern that does not compile was saved")
	}
	text := "the salary is paid to card 4242 4242 4242 4242"
	for doc, want := range map[string]int{docIn: 2, docSub: 2, docOther: 1} {
		hits, err := s.Scan(ctx, org, doc, text)
		if err != nil || len(hits) != want {
			t.Fatalf("doc %s: %v %+v, want %d", doc[:4], err, hits, want)
		}
	}
	hits, _ := s.Scan(ctx, org, docOther, text)
	if !dlp.Blocks(hits) || hits[0].Rule != "Cards" {
		t.Fatalf("the company rule blocks: %+v", hits)
	}
	if _, err := s.SetEnabled(ctx, org, all.ID, false); err != nil {
		t.Fatal(err)
	}
	if hits, _ := s.Scan(ctx, org, docOther, text); len(hits) != 0 {
		t.Fatalf("a rule that is off still matched: %+v", hits)
	}
	if err := s.Archive(ctx, org, all.ID); err != nil {
		t.Fatal(err)
	}
	if rules, _ := s.List(ctx, org); len(rules) != 1 {
		t.Fatalf("an archived rule leaves the list: %d", len(rules))
	}
}

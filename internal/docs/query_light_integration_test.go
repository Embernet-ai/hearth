package docs_test

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/docs"
)

// Opening Documents as a super admin read the body of every one of up to 500 rows, and for wiki pages that is
// megabytes that the list never shows. On 2026-12-02 that, with the rest of the page, took the server past its memory
// limit three times. A list asks for Light rows, and this measures what that saves on a fixture the size of Fireball's:
// 600 wiki pages of 60 KB each.
func TestALightListDoesNotReadBodies(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	admin := uuid.NewString()
	for _, q := range []string{
		`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Ada Admin')`,
		`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($2,$1,'super_admin',$1)`,
	} {
		if _, err := f.pools.Web.Exec(ctx, q, admin, f.org); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM capability_grants WHERE org_id=$1`, f.org)
	})
	adm, alice := f.subj(t, admin), f.subj(t, f.alice)
	body := strings.Repeat("a page of the knowledge base, ", 2000) // 60 KB
	for i := 0; i < 600; i++ {
		if _, err := f.svc.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindWiki, Title: "Page", Body: body}); err != nil {
			t.Fatal(err)
		}
	}

	measure := func(light bool) (uint64, []*docs.Row) {
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		rows, err := f.svc.Search(ctx, f.org, adm, docs.Query{Light: light})
		if err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&b)
		return b.TotalAlloc - a.TotalAlloc, rows
	}
	full, fullRows := measure(false)
	light, lightRows := measure(true)

	if len(fullRows) != 500 || len(lightRows) != 500 {
		t.Fatalf("a list is bounded at 500 rows, got %d and %d", len(fullRows), len(lightRows))
	}
	if fullRows[0].Body == "" {
		t.Fatal("a read that is not Light must still carry the body")
	}
	for _, r := range lightRows {
		if r.Body != "" || r.Title != "Page" {
			t.Fatalf("a Light row kept its body or lost its title: %q %q", r.Body, r.Title)
		}
	}
	t.Logf("500 rows: %d KB read with bodies, %d KB Light", full/1024, light/1024)
	if full < 20<<20 {
		t.Fatalf("the fixture is too small to prove anything: %d bytes read with bodies", full)
	}
	if light > full/20 || light > 4<<20 {
		t.Fatalf("a Light list read %d bytes against %d with bodies; it should be a small fraction and under 4 MB", light, full)
	}
}

package main

// ops-move --verify counts distinct files by content hash: two records linking identical content are one file on EmberOps.

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func TestVerifyCountsDistinctFilesNotLinks(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	// Closed by a cleanup registered first, so it runs after the cleanup below that removes this test's rows; a defer closed the pool
	// first, that cleanup failed unseen, and the leftover rows made the next run count no new file.
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	org, who := uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'V')`, org, "v-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user','V',$3)`, who, org, "v-"+who[:8])
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM entity_links WHERE org_id=$1`, `DELETE FROM files WHERE org_id=$1`, `DELETE FROM documents WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	var before int
	_ = db.QueryRow(ctx, hearthFilesOnMovedWork).Scan(&before)
	f1, f2 := uuid.NewString(), uuid.NewString()
	sum := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "") // the same bytes under both files, and a hash no other run has used
	for _, f := range []string{f1, f2} {
		// the same bytes under two files
		exec(`INSERT INTO files (id, org_id, storage_key, filename, content_type, size_bytes, sha256, status, uploaded_by) VALUES ($1,$2,$3,'a.pdf','application/pdf',3,decode($5,'hex'),'ready',$4)`, f, org, "k-"+f, who, sum)
	}
	for i := 0; i < 2; i++ {
		d := uuid.NewString()
		exec(`INSERT INTO documents (id, org_id, kind, title, owner_id, created_by, updated_by) VALUES ($1,$2,'work_order','w',$3,$3,$3)`, d, org, who)
		for _, f := range []string{f1, f2} {
			exec(`INSERT INTO entity_links (id, org_id, from_type, from_id, to_type, to_id, kind, created_by) VALUES (gen_random_uuid(),$1,'document',$2,'file',$3,'attachment',$4)`, org, d, f, who)
		}
	}
	var after int
	if err := db.QueryRow(ctx, hearthFilesOnMovedWork).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after-before != 1 {
		t.Fatalf("4 links over identical content must count as 1 file, counted %d more", after-before)
	}
}

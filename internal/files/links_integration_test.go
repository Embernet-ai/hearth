package files_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// The write-back bookkeeping of a file edited in place needs only the database: a change marks the file behind, a sweep takes it a minute later,
// a change made while the write-back ran leaves it behind again, and a restart finds it still marked.
func TestAFileEditedInPlaceIsMarkedBehindUntilWrittenBack(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set, skipping")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	defer pools.Close()
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	org, user, fid, did := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Links Test')`, org, "links-"+org[:8])
	must(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Editor')`, user, org)
	must(`INSERT INTO files (id, org_id, storage_key, filename, size_bytes, sha256, status, uploaded_by) VALUES ($1,$2,$3,'plan.docx',3,decode(repeat('00',32),'hex'),'ready',$4)`, fid, org, "k-"+fid, user)
	must(`INSERT INTO documents (id, org_id, kind, title, owner_id, created_by, updated_by) VALUES ($1,$2,'doc','plan',$3,$3,$3)`, did, org, user)
	t.Cleanup(func() {
		_, _ = pools.Web.Exec(ctx, `SELECT audit_purge_org($1)`, org)
		_, _ = pools.Web.Exec(ctx, `DELETE FROM office_links WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(ctx, `DELETE FROM documents WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(ctx, `DELETE FROM files WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(ctx, `DELETE FROM principals WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(ctx, `DELETE FROM orgs WHERE id=$1`, org)
	})

	svc := files.New(pools.Web, nil)
	l, err := svc.CreateLink(ctx, org, fid, did, user)
	if err != nil || l.DocID != did || l.Dirty {
		t.Fatalf("link: %+v %v", l, err)
	}
	other := uuid.NewString()
	if l2, err := svc.CreateLink(ctx, org, fid, other, user); err == nil && l2.DocID != did {
		t.Fatalf("a file has one working copy, got %s", l2.DocID)
	}
	if got, _ := svc.LinkByDoc(ctx, org, did); got == nil || got.FileID != fid {
		t.Fatalf("link by doc: %+v", got)
	}

	// an edit marks it behind; a sweep that wants a minute's age does not take it yet
	if err := svc.MarkEdited(ctx, org, did, user); err != nil {
		t.Fatal(err)
	}
	if cs, _ := svc.Claim(ctx, time.Minute, 10); len(cs) != 0 {
		t.Fatalf("taken before a minute: %d", len(cs))
	}
	// a read-before-download takes it now
	c, err := svc.ClaimFile(ctx, org, fid)
	if err != nil || c == nil || c.Seq != 1 || c.ActorID != user {
		t.Fatalf("claim now: %+v %v", c, err)
	}
	if again, _ := svc.ClaimFile(ctx, org, fid); again != nil {
		t.Fatal("one write-back at a time")
	}
	// a failed write-back gives the claim back
	svc.Release(ctx, fid)
	if c, _ := svc.ClaimFile(ctx, org, fid); c == nil {
		t.Fatal("released claim not retaken")
	}
	// a change that arrives while the write-back runs leaves the file behind after it
	if err := svc.MarkEdited(ctx, org, did, user); err != nil {
		t.Fatal(err)
	}
	must(`UPDATE office_links SET dirty = (seq <> 1), dirty_since = CASE WHEN seq <> 1 THEN now() END, claimed_at = NULL WHERE file_id = $1`, fid) // what Replace does for seq 1
	l, _ = svc.LinkByFile(ctx, org, fid)
	if !l.Dirty {
		t.Fatal("an edit made during the write-back must stay marked")
	}
	// the mark is in the database, so a restarted server finds it; age it past a minute and the sweep takes it
	must(`UPDATE office_links SET dirty_since = now() - interval '2 minutes' WHERE file_id = $1`, fid)
	if cs, err := svc.Claim(ctx, time.Minute, 10); err != nil || len(cs) != 1 || cs[0].FileID != fid {
		t.Fatalf("sweep: %+v %v", cs, err)
	}
}

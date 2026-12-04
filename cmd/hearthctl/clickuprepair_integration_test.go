package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

type repairFakeSource struct{ served map[string]string }

func (r repairFakeSource) Download(_ context.Context, url string) (io.ReadCloser, int64, string, error) {
	b, ok := r.served[url]
	if !ok {
		return nil, 0, "", io.ErrUnexpectedEOF // ClickUp answered with its web page: the file is not served
	}
	return io.NopCloser(strings.NewReader(b)), -1, "", nil // no length and no type, like the real host
}

// recordingFiles stores into the files table so the swap can be read back.
type recordingFiles struct {
	t        *testing.T
	exec     func(q string, a ...any)
	made     map[string]string // new file id -> bytes
	contentT map[string]string
}

func (r *recordingFiles) AttachNew(_ context.Context, org, uploader, docID, name, ctype string, size int64, rd io.Reader) (string, error) {
	b, _ := io.ReadAll(rd)
	id := uuid.NewString()
	r.exec(`INSERT INTO files (id, org_id, storage_key, filename, content_type, size_bytes, sha256, status, uploaded_by)
	        VALUES ($1,$2,$3,$4,$5,$6,decode(repeat('00',32),'hex'),'ready',$7)`, id, org, "k/"+id, name, ctype, len(b), uploader)
	r.exec(`INSERT INTO entity_links (id, org_id, from_type, from_id, to_type, to_id, kind, created_by) VALUES (gen_random_uuid(),$1,'document',$2,'file',$3,'attachment',$4)`, org, docID, id, uploader)
	r.made[id] = string(b)
	r.contentT[id] = ctype
	return id, nil
}

// The repair against a real Postgres: a web page stored as an attachment is replaced by the real file on the same
// document, the ClickUp reference follows it, the web-page copy is removed (restorably), a file ClickUp does not serve
// is left alone, an html attachment is left alone, and a second run finds nothing to do.
func TestRepairFilesReplacesTheWebPagesWithTheRealFiles(t *testing.T) {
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
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	org, admin := uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Repair Test')`, org, "ci-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner')`, admin, org)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'owner@x.test','')`, admin, org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`, `DELETE FROM external_refs WHERE org_id=$1`, `DELETE FROM entity_links WHERE org_id=$1`,
			`DELETE FROM files WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	az := authz.New(db)
	actor, err := az.SubjectsFor(ctx, org, admin)
	if err != nil {
		t.Fatal(err)
	}
	svc := docs.New(db, az)
	doc, err := svc.Create(ctx, org, actor, docs.CreateParams{Kind: docs.KindTask, Title: "a task with attachments"})
	if err != nil {
		t.Fatal(err)
	}
	web := func(att, name, ctype string, stored int64) string {
		id := uuid.NewString()
		exec(`INSERT INTO files (id, org_id, storage_key, filename, content_type, size_bytes, sha256, status, uploaded_by)
		      VALUES ($1,$2,$3,$4,$5,$7,decode(repeat('00',32),'hex'),'ready',$6)`, id, org, "k/"+id, name, ctype, admin, stored)
		exec(`INSERT INTO entity_links (id, org_id, from_type, from_id, to_type, to_id, kind, created_by) VALUES (gen_random_uuid(),$1,'document',$2,'file',$3,'attachment',$4)`, org, doc.ID, id, admin)
		exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup',$2,'file',$3)`, org, "attachment:"+att, id)
		return id
	}
	good := web("A1", "diagram.png", "text/html; charset=utf-8", 434000)
	unserved := web("A2", "spec.pdf", "text/html; charset=utf-8", 434000)
	// A page named .html that is really ClickUp's sign-in page (the stored size is not the recorded one), and a page that
	// really is a page (stored at the recorded size, which is left alone).
	signin := web("A3", "original_email.html", "text/html", 434000)
	_ = web("A4", "notes.html", "text/html", 12345)
	snap := &clickup.Snapshot{Attachments: map[string][]clickup.Attachment{"T": {
		{ID: "A1", Title: "diagram", Extension: "png", URL: "https://t1.p.clickup-attachments.com/t1/a1/diagram.png"},
		{ID: "A2", Title: "spec", Extension: "pdf", URL: "https://t1.p.clickup-attachments.com/t1/a2/spec.pdf"},
		{ID: "A3", Title: "original_email", Extension: "html", URL: "https://t1.p.clickup-attachments.com/t1/a3/original_email.html", Size: 27},
		{ID: "A4", Title: "notes", Extension: "html", URL: "https://t1.p.clickup-attachments.com/t1/a4/notes.html", Size: 12345},
	}}}
	src := repairFakeSource{served: map[string]string{"https://t1.p.clickup-attachments.com/t1/a1/diagram.png": "\x89PNG\r\n\x1a\nREALBYTES",
		"https://t1.p.clickup-attachments.com/t1/a3/original_email.html": "<html>the real email</html>"}}
	st := &recordingFiles{t: t, exec: exec, made: map[string]string{}, contentT: map[string]string{}}
	logf := func(string, ...any) {}

	dry, err := repairFiles(ctx, db, org, admin, actor, snap, src, st, svc, true, logf)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.made) != 0 || dry.Repaired != 2 {
		t.Fatalf("a dry run wrote or miscounted: %+v made %d", dry, len(st.made))
	}
	rep, err := repairFiles(ctx, db, org, admin, actor, snap, src, st, svc, false, logf)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Candidates != 4 || rep.Repaired != 2 || rep.NotServed != 1 || rep.SkippedHTML != 1 || rep.Failed != 0 {
		t.Fatalf("report: %+v\n%s", rep, rep)
	}
	var newID string
	if err := db.QueryRow(ctx, `SELECT entity_id::text FROM external_refs WHERE org_id=$1 AND external_id='attachment:A1'`, org).Scan(&newID); err != nil {
		t.Fatal(err)
	}
	if newID == good || !strings.HasPrefix(st.made[newID], "\x89PNG") {
		t.Fatalf("the reference did not follow the real file: %s (old %s), bytes %q", newID, good, st.made[newID])
	}
	if ct := st.contentT[newID]; !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("the type was not read from the bytes: %q", ct)
	}
	var signinGone bool
	_ = db.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM files WHERE id=$1`, signin).Scan(&signinGone)
	if !signinGone {
		t.Fatal("a sign-in page named .html was not replaced")
	}
	var oldGone, unservedLive bool
	_ = db.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM files WHERE id=$1`, good).Scan(&oldGone)
	_ = db.QueryRow(ctx, `SELECT deleted_at IS NULL FROM files WHERE id=$1`, unserved).Scan(&unservedLive)
	if !oldGone || !unservedLive {
		t.Fatalf("old web-page copy removed %v, unserved file left alone %v", oldGone, unservedLive)
	}
	// A second run: the repaired file is no longer a web page, the other two are still left alone, nothing is written.
	made := len(st.made)
	rep2, err := repairFiles(ctx, db, org, admin, actor, snap, src, st, svc, false, logf)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Repaired != 0 || len(st.made) != made {
		t.Fatalf("a second run wrote again: %+v", rep2)
	}
}

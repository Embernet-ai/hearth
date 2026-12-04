package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// recordingStore keeps what the pass would store, and checks it: every file has bytes, a length that matches, and is
// the kind of file its name says it is.
type recordingStore struct {
	t       *testing.T
	files   []string
	bytes   int64
	problem []string
}

func (r *recordingStore) AttachNew(_ context.Context, _, _, docID, name, ctype string, size int64, rd io.Reader) (string, error) {
	b, err := io.ReadAll(rd)
	if err != nil {
		return "", err
	}
	if size >= 0 && int64(len(b)) != size {
		r.problem = append(r.problem, name+": the length it was given does not match the bytes")
	}
	if len(b) == 0 {
		r.problem = append(r.problem, name+": empty file")
	}
	sniff := http.DetectContentType(b)
	if strings.HasPrefix(sniff, "text/html") {
		r.problem = append(r.problem, name+": stored a web page as a file")
	}
	if strings.HasSuffix(strings.ToLower(name), ".png") && !strings.HasPrefix(sniff, "image/png") {
		r.problem = append(r.problem, name+": named .png but the bytes are "+sniff)
	}
	if ctype == "" {
		r.problem = append(r.problem, name+": no content type")
	}
	r.files = append(r.files, name+" ("+ctype+", "+sniff+")")
	r.bytes += int64(len(b))
	return uuid.NewString(), nil
}

// The pass against the real ClickUp, over every doc this key can still read, into a real Postgres, with each Hearth copy
// seeded as the partial copy the first import left. It is the sweep for every way a real doc can go wrong: more
// pages than one, images of any kind, files with no length or type, redirects, and pages that are not what they claim.
// It runs only when CLICKUP_TOKEN is set, on a machine with a throwaway database.
func TestLiveDocPagesSweep(t *testing.T) {
	token := os.Getenv("CLICKUP_TOKEN")
	dsn := os.Getenv("TEST_DATABASE_URL")
	if token == "" || dsn == "" {
		t.Skip("CLICKUP_TOKEN and TEST_DATABASE_URL are not both set")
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Live Sweep')`, org, "ci-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner')`, admin, org)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'owner@x.test','')`, admin, org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`, `DELETE FROM external_refs WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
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

	c := clickup.NewClient(token)
	c.MinInterval = 300 * time.Millisecond
	team, err := c.TeamID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	all, err := c.Docs(ctx, team)
	if err != nil {
		t.Fatal(err)
	}
	fileRe := fileRegexp(team)
	var readable, multi, pages, chars, withFiles, files int
	for _, d := range all {
		if d.PagesError != "" {
			continue
		}
		readable++
		partial := d.Content
		if len(partial) > 200 {
			partial = partial[:200]
		}
		doc, err := svc.Create(ctx, org, actor, docs.CreateParams{Kind: docs.KindWiki, Title: d.Name, Body: partial, BodyFormat: "markdown"})
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup-crm',$2,'document',$3)`, org, "doc:"+d.ID, doc.ID)
		pages += d.Pages
		chars += len(d.Content)
		if d.Pages > 1 {
			multi++
		}
		if n := len(uniq(fileRe.FindAllString(d.Content, -1))); n > 0 {
			withFiles++
			files += n
		}
	}
	// Every address of ours, however it is written, against what the pass will fetch.
	t.Logf("docs ClickUp still serves: %d, readable %d, unreadable %d; docs with more than one page: %d; pages %d; characters %d; docs with files of ours %d (%d files)",
		len(all), readable, len(all)-readable, multi, pages, chars, withFiles, files)

	store := &recordingStore{t: t}
	rep, err := docPagesPass(ctx, db, org, admin, actor, c, store, false, func(string, ...any) {})
	t.Log("\n" + rep.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("files stored: %d, bytes %d", len(store.files), store.bytes)
	for _, f := range store.files {
		t.Log("  file " + f)
	}
	for _, p := range store.problem {
		t.Error("stored file problem: " + p)
	}
	if rep.ImagesFailed != 0 {
		t.Errorf("%d files of ours could not be fetched", rep.ImagesFailed)
	}
	if rep.Mismatch != 0 {
		t.Errorf("%d docs are still short after the run", rep.Mismatch)
	}
	// No address of ours may remain in any Hearth copy.
	rows, err := db.Query(ctx, `SELECT title, body FROM documents WHERE org_id=$1`, org)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var title, body string
		if err := rows.Scan(&title, &body); err != nil {
			t.Fatal(err)
		}
		if left := fileRe.FindAllString(body, -1); len(left) > 0 {
			t.Errorf("%q still points at ClickUp: %v", title, left)
		}
	}
	// A second run changes nothing.
	madeBefore := len(store.files)
	rep2, err := docPagesPass(ctx, db, org, admin, actor, c, store, false, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Replaced != 0 || len(store.files) != madeBefore {
		t.Errorf("a second run wrote again: %+v, %d new files", rep2, len(store.files)-madeBefore)
	}
}

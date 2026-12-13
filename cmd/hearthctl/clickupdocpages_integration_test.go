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

type fakeDocSource struct {
	docs      []clickup.Doc
	downloads int
}

func (f *fakeDocSource) TeamID(context.Context) (string, error) { return "1", nil }
func (f *fakeDocSource) Docs(context.Context, string) ([]clickup.Doc, error) {
	return f.docs, nil
}
func (f *fakeDocSource) Download(_ context.Context, url string) (io.ReadCloser, int64, string, error) {
	f.downloads++
	if strings.Contains(url, "/gone/") {
		return nil, 0, "", io.ErrUnexpectedEOF
	}
	b := "PNGDATA:" + url
	if strings.Contains(url, "/webpage/") {
		b := "<html><body>sign in</body></html>"
		return io.NopCloser(strings.NewReader(b)), int64(len(b)), "text/html", nil
	}
	if strings.Contains(url, "/notype/") {
		b := "\x89PNG\r\n\x1a\n....."
		return io.NopCloser(strings.NewReader(b)), int64(len(b)), "", nil
	}
	if strings.Contains(url, "/unsized/") {
		// ClickUp's file host often sends no length.
		return io.NopCloser(strings.NewReader(b)), -1, "image/png", nil
	}
	return io.NopCloser(strings.NewReader(b)), int64(len(b)), "image/png", nil
}

type fakeDocFiles struct {
	db   func(string) // records the attach
	made int
}

func (f *fakeDocFiles) AttachNew(_ context.Context, _, _, docID, name, ctype string, size int64, r io.Reader) (string, error) {
	if ctype == "" || strings.HasPrefix(ctype, "text/html") {
		return "", io.ErrShortWrite // a missing type was not read from the bytes, or a web page was stored as a file
	}
	if size < 0 {
		return "", io.ErrShortWrite // the real file store refuses a file with no length
	}
	_, _ = io.ReadAll(r)
	f.made++
	return uuid.NewString(), nil
}

// The re-import pass against a real Postgres: a partial copy (the first page only) becomes the whole multi-page doc,
// its image is stored once, the old text stays in the doc's history, a copy somebody edited is left alone, a doc
// ClickUp will not show and a doc Hearth does not have are reported, and a second run changes nothing.
func TestDocPagesPassBringsInTheMissingPagesOnce(t *testing.T) {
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Doc Pages Test')`, org, "ci-"+org[:8])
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
	mk := func(title, body, ext string) string {
		d, err := svc.Create(ctx, org, actor, docs.CreateParams{Kind: docs.KindWiki, Title: title, Body: body, BodyFormat: "markdown"})
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup-crm',$2,'document',$3)`, org, "doc:"+ext, d.ID)
		return d.ID
	}
	// The first import recorded the plain ClickUp id under the source "clickup", with no "doc:" prefix.
	mkFirst := func(title, body, ext string) string {
		d, err := svc.Create(ctx, org, actor, docs.CreateParams{Kind: docs.KindWiki, Title: title, Body: body, BodyFormat: "markdown"})
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup',$2,'document',$3)`, org, ext, d.ID)
		return d.ID
	}
	img := "https://t1.p.clickup-attachments.com/t1/abc/diagram.png"
	full := "## Manual\n\nroot text\n\n## Chapter 1\n\nchapter one ![d](" + img + ")\n\n### Section 1.1\n\nsection text"
	partial := mk("Manual", "root text", "M1")
	edited := mk("Edited", "original clickup text", "E1")
	// Somebody saved it here: that is an edit, and it is left alone.
	rewrote := "somebody rewrote this in Hearth"
	if _, err := svc.Update(ctx, org, actor, edited, docs.UpdateParams{Body: &rewrote, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	// Nobody saved it here, but its first page was imported with other spacing: the pages after it are what is missing.
	reflowed := mk("Reflowed", "root   text,  imported with other spacing", "R1")
	exec(`UPDATE documents SET updated_at = '2026-08-27 14:33:00+00' WHERE id = $1`, reflowed)
	whole := mk("Whole", "just this", "W1")
	firstImport := mkFirst("First import", "first page", "F1")
	img2 := "https://t1.p.clickup-attachments.com/t1/xyz/photo.png"
	imgOnly := mk("Whole with a picture", "a page with a picture ![p]("+img2+") and ![u](https://t1.p.clickup-attachments.com/t1/unsized/image.png) and <img src=\"https://t1.p.clickup-attachments.com/t1/notype/image.png\"> and [w](https://t1.p.clickup-attachments.com/t1/webpage/file.pdf)", "I1")
	// ClickUp's own sample docs point at images in other workspaces: they are left as they are, and never fetched.
	foreign := "https://t99.p.clickup-attachments.com/t99/sample/image.png"
	sample := mk("Sample", "a sample ![s]("+foreign+")", "S1")
	// An image of ours that cannot be fetched is reported and does not stop the pass.
	gone := "https://t1.p.clickup-attachments.com/t1/gone/image.png"
	broken := mk("Broken picture", "text ![b]("+gone+")", "B1")
	src := &fakeDocSource{docs: []clickup.Doc{
		{ID: "M1", Name: "Manual", Content: full, Pages: 3, PageTitles: []string{"Manual", "Chapter 1", "Section 1.1"}},
		{ID: "E1", Name: "Edited", Content: "## Edited\n\noriginal clickup text\n\n## Part 2\n\nmore", Pages: 2, PageTitles: []string{"Edited", "Part 2"}},
		{ID: "R1", Name: "Reflowed", Content: "## Reflowed\n\nroot text, as ClickUp has it\n\n## Part 2\n\nthe page that was missing", Pages: 2, PageTitles: []string{"Reflowed", "Part 2"}},
		{ID: "W1", Name: "Whole", Content: "just this", Pages: 1, PageTitles: []string{"Whole"}},
		{ID: "F1", Name: "First import", Content: "## First import\n\nfirst page\n\n## Second\n\nsecond page", Pages: 2, PageTitles: []string{"First import", "Second"}},
		{ID: "S1", Name: "Sample", Content: "a sample ![s](" + foreign + ")", Pages: 1, PageTitles: []string{"Sample"}},
		{ID: "B1", Name: "Broken picture", Content: "text ![b](" + gone + ")", Pages: 1, PageTitles: []string{"Broken picture"}},
		{ID: "I1", Name: "Whole with a picture", Content: "a page with a picture ![p](" + img2 + ") and ![u](https://t1.p.clickup-attachments.com/t1/unsized/image.png) and <img src=\"https://t1.p.clickup-attachments.com/t1/notype/image.png\"> and [w](https://t1.p.clickup-attachments.com/t1/webpage/file.pdf)", Pages: 1, PageTitles: []string{"Whole with a picture"}},
		{ID: "N1", Name: "Not here", Content: "x", Pages: 1},
		{ID: "P1", Name: "Private", PagesError: "403 Forbidden"},
	}}
	files := &fakeDocFiles{}
	logf := func(string, ...any) {}

	dry, err := docPagesPass(ctx, db, org, admin, actor, src, files, true, logf)
	if err != nil {
		t.Fatal(err)
	}
	var body string
	_ = db.QueryRow(ctx, `SELECT body FROM documents WHERE id=$1`, partial).Scan(&body)
	if body != "root text" || files.made != 0 || src.downloads != 0 {
		t.Fatalf("a dry run changed something: %q files %d downloads %d\n%s", body, files.made, src.downloads, dry)
	}

	rep, err := docPagesPass(ctx, db, org, admin, actor, src, files, false, logf)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRow(ctx, `SELECT body FROM documents WHERE id=$1`, partial).Scan(&body)
	for _, want := range []string{"chapter one", "section text", "### Section 1.1", "/documents/" + partial + "/files/"} {
		if !strings.Contains(body, want) {
			t.Errorf("the replaced doc lacks %q: %q", want, body)
		}
	}
	if strings.Contains(body, "clickup-attachments.com") {
		t.Errorf("the image still points at ClickUp: %q", body)
	}
	var fi, io2 string
	_ = db.QueryRow(ctx, `SELECT body FROM documents WHERE id=$1`, firstImport).Scan(&fi)
	_ = db.QueryRow(ctx, `SELECT body FROM documents WHERE id=$1`, imgOnly).Scan(&io2)
	if !strings.Contains(fi, "second page") {
		t.Errorf("a doc the first import made (plain clickup ref) was not found and filled: %q", fi)
	}
	// Every file of ours was pointed at Hearth except the one the host answered with a web page, which stays as it was.
	if strings.Contains(io2, "xyz/photo.png") || strings.Contains(io2, "/unsized/") || strings.Contains(io2, "/notype/") ||
		!strings.Contains(io2, "/t1/webpage/file.pdf") || !strings.Contains(io2, "/documents/"+imgOnly+"/files/") {
		t.Errorf("a doc that was whole but had a ClickUp image was left pointing at ClickUp: %q", io2)
	}
	_ = sample
	_ = broken
	if rep.Replaced != 4 || rep.Complete != 3 || rep.ImagesFailed != 2 || rep.Skipped != 1 || rep.NotInHearth != 1 || rep.Unreadable != 1 || rep.Images != 4 || rep.Mismatch != 0 {
		t.Fatalf("report: %+v\n%s", rep, rep)
	}
	var rf string
	_ = db.QueryRow(ctx, `SELECT body FROM documents WHERE id=$1`, reflowed).Scan(&rf)
	if !strings.Contains(rf, "the page that was missing") {
		t.Fatalf("a never-edited first page with other spacing was not filled with its pages: %q", rf)
	}
	var ed string
	_ = db.QueryRow(ctx, `SELECT body FROM documents WHERE id=$1`, edited).Scan(&ed)
	if ed != "somebody rewrote this in Hearth" {
		t.Fatalf("an edited copy was overwritten: %q", ed)
	}
	var versions int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM document_versions WHERE document_id=$1`, partial).Scan(&versions)
	if versions < 2 {
		t.Fatalf("the old text is not kept in the history: %d versions", versions)
	}
	var wholeV int64
	_ = db.QueryRow(ctx, `SELECT version FROM documents WHERE id=$1`, whole).Scan(&wholeV)
	if wholeV != 1 {
		t.Fatalf("a doc that was already whole was written: version %d", wholeV)
	}

	// A second run: nothing replaced, no image stored again, no duplicate refs.
	madeBefore, dlBefore := files.made, src.downloads
	rep2, err := docPagesPass(ctx, db, org, admin, actor, src, files, false, logf)
	if err != nil {
		t.Fatal(err)
	}
	// The one image that cannot be fetched is tried again each run, and nothing else is downloaded.
	if rep2.Replaced != 0 || rep2.Images != 0 || rep2.ImagesFailed != 2 || files.made != madeBefore || src.downloads != dlBefore+2 {
		t.Fatalf("a second run wrote again: %+v made %d downloads %d", rep2, files.made, src.downloads)
	}
	var docs, refs int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM documents WHERE org_id=$1`, org).Scan(&docs)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM external_refs WHERE org_id=$1 AND entity_type='document'`, org).Scan(&refs)
	if docs != 8 || refs != 8 {
		t.Fatalf("duplicates: %d docs, %d refs", docs, refs)
	}
}

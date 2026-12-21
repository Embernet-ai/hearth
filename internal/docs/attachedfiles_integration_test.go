package docs_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/docs"
)

func (f *fx) storeFile(t *testing.T, name, ctype string, size int64, ageDays int) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := f.pools.Web.Exec(context.Background(), `
		INSERT INTO files (id, org_id, storage_key, filename, content_type, size_bytes, sha256, uploaded_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,decode(repeat('00',32),'hex'),$7, now() - make_interval(days => $8))`,
		id, f.org, "test/"+id, name, ctype, size, f.alice, ageDays); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM message_attachments WHERE file_id=$1`, id)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM entity_links WHERE to_id=$1`, id)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM files WHERE id=$1`, id)
	})
	return id
}

func ids(list []docs.AttachedFile) map[string]docs.AttachedFile {
	m := map[string]docs.AttachedFile{}
	for _, a := range list {
		m[a.FileID] = a
	}
	return m
}

// Every file shows through the thing it is attached to and only to people who can open that thing; a PDF document's own file is not
// listed twice; the sign-in page stored in place of a ClickUp attachment is marked so the default view can leave it out.
func TestAttachedFilesFollowTheirParentsAccess(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice, dave := f.subj(t, f.alice), f.subj(t, f.dave)

	task, err := f.svc.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindTask, Title: "Replace the belt"})
	if err != nil {
		t.Fatal(err)
	}
	pdfDoc, err := f.svc.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindPDF, Title: "Manual"})
	if err != nil {
		t.Fatal(err)
	}
	photo := f.storeFile(t, "belt.png", "image/png", 2048, 0)
	standin := f.storeFile(t, "belt-manual.pdf", "text/html; charset=utf-8", 434000, 0)
	realPage := f.storeFile(t, "notes.html", "text/html", 900, 0)
	manual := f.storeFile(t, "manual.pdf", "application/pdf", 5000, 0)
	for _, a := range []struct{ doc, file string }{{task.ID, photo}, {task.ID, standin}, {task.ID, realPage}, {pdfDoc.ID, manual}} {
		if err := f.svc.Attach(ctx, f.org, alice, a.doc, a.file); err != nil {
			t.Fatal(err)
		}
	}

	got, err := f.svc.AttachedFiles(ctx, f.org, alice)
	if err != nil {
		t.Fatal(err)
	}
	m := ids(got)
	if len(m) != 3 {
		t.Fatalf("alice sees %d files, want 3 (a PDF document's own file is its own row): %+v", len(m), got)
	}
	if a := m[photo]; a.ParentID != task.ID || a.ParentTitle != "Replace the belt" || a.StandIn {
		t.Fatalf("the photo should hang on its task: %+v", a)
	}
	if !m[standin].StandIn {
		t.Fatal("a 434 KB web page named like a PDF is the stand-in and should be marked")
	}
	if m[realPage].StandIn {
		t.Fatal("a real .html attachment is not a stand-in")
	}
	if _, ok := m[manual]; ok {
		t.Fatal("a PDF document's own file is listed through the document, not again here")
	}

	// Somebody who cannot open the task sees none of its files.
	none, err := f.svc.AttachedFiles(ctx, f.org, dave)
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Fatalf("dave cannot open the task but was shown %d of its files", len(none))
	}

	// Archiving the task, or taking a file off it, takes the file out of the list.
	if err := f.svc.RemoveAttachment(ctx, f.org, alice, task.ID, photo); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.AttachedFiles(ctx, f.org, alice)
	if _, ok := ids(got)[photo]; ok {
		t.Fatal("a removed attachment is still listed")
	}
}

// A file attached to nothing is the Unfiled folder's, and nothing that belongs to somebody else's chat, notes, calls or pictures is.
func TestUnfiledFilesAreOnlyTheOnesNobodyOwns(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice := f.subj(t, f.alice)

	loose := f.storeFile(t, "loose.png", "image/png", 10, 3)
	fresh := f.storeFile(t, "fresh.png", "image/png", 10, 0)
	avatar := f.storeFile(t, "avatar", "image/png", 10, 3)
	chat := f.storeFile(t, "chat.png", "image/png", 10, 3)
	attached := f.storeFile(t, "attached.png", "image/png", 10, 3)

	msgID := uuid.NewString()
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO messages (id, org_id, channel_id, author_id, body) VALUES ($1,$2,$3,$4,'hi')`,
		msgID, f.org, f.chID, f.alice); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM message_attachments WHERE message_id=$1`, msgID)
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM messages WHERE id=$1`, msgID)
	})
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO message_attachments (message_id, file_id) VALUES ($1,$2)`, msgID, chat); err != nil {
		t.Fatal(err)
	}
	d, err := f.svc.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindTask, Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Attach(ctx, f.org, alice, d.ID, attached); err != nil {
		t.Fatal(err)
	}

	got, err := f.svc.UnfiledFiles(ctx, f.org)
	if err != nil {
		t.Fatal(err)
	}
	m := ids(got)
	if _, ok := m[loose]; !ok {
		t.Fatal("a file with no parent should be unfiled")
	}
	for name, id := range map[string]string{"a day-old upload": fresh, "an avatar": avatar, "a chat file": chat, "an attached file": attached} {
		if _, ok := m[id]; ok {
			t.Fatalf("%s must not be offered in Unfiled", name)
		}
		if ok, _ := f.svc.IsUnfiled(ctx, f.org, id); ok {
			t.Fatalf("%s must not be served by the admin route", name)
		}
	}
	if ok, err := f.svc.IsUnfiled(ctx, f.org, loose); err != nil || !ok {
		t.Fatalf("the loose file should be servable to an admin: %v %v", ok, err)
	}
}

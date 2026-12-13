package workspace_test

// Matters against a real Postgres: one search that speaks for the whole matter, and a retention period of its own.

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/workspace"
)

type matterFx struct {
	*fx
	acme, acmeSub, other                    string
	docIn, docByRule, docSam, docOther      string
	fileIn, fileOther, msgLee, msgSam, mail string
}

func (f *fx) seedMatter(t *testing.T) *matterFx {
	t.Helper()
	m := &matterFx{fx: f, acme: uuid.NewString(), acmeSub: uuid.NewString(), other: uuid.NewString(),
		docIn: uuid.NewString(), docByRule: uuid.NewString(), docSam: uuid.NewString(), docOther: uuid.NewString(),
		fileIn: uuid.NewString(), fileOther: uuid.NewString(), msgLee: uuid.NewString(), msgSam: uuid.NewString(), mail: uuid.NewString()}
	old := time.Now().AddDate(0, 0, -400)
	f.exec(t, `INSERT INTO spaces (id, org_id, name, created_by) VALUES ($1,$2,'Acme',$3), ($4,$2,'Elsewhere',$3)`, m.acme, f.org, f.eric, m.other)
	f.exec(t, `INSERT INTO spaces (id, org_id, parent_id, name, created_by) VALUES ($1,$2,$3,'Filings',$4)`, m.acmeSub, f.org, m.acme, f.eric)
	doc := func(id, space, title, body, owner string) {
		var sp any
		if space != "" {
			sp = space
		}
		f.exec(t, `INSERT INTO documents (id, org_id, space_id, kind, title, body, owner_id, created_by, updated_by, created_at, updated_at) VALUES ($1,$2,$3,'doc',$4,$5,$6,$6,$6,$7,$7)`,
			id, f.org, sp, title, body, owner, old)
	}
	doc(m.docIn, m.acmeSub, "Engagement letter", "terms of the engagement", f.sam) // in the matter's folder, below its root
	doc(m.docByRule, m.other, "Call notes", "spoke about Doe v Acme today", f.lee) // matches the words, and is Lee's
	doc(m.docSam, m.other, "Sam's notes", "also about Doe v Acme", f.sam)          // matches the words, but is not a custodian's
	doc(m.docOther, m.other, "Lunch", "sandwiches", f.lee)                         // nothing to do with it
	file := func(id, name string) {
		f.exec(t, `INSERT INTO files (id, org_id, storage_key, filename, content_type, size_bytes, sha256, status, uploaded_by, created_at)
			VALUES ($1,$2,$3,$4,'application/pdf',10,decode(repeat('ab',32),'hex'),'ready',$5,$6)`, id, f.org, "k-"+id, name, f.sam, old)
	}
	file(m.fileIn, "exhibit-a.pdf")
	file(m.fileOther, "menu.pdf")
	f.exec(t, `INSERT INTO entity_links (id, org_id, from_type, from_id, to_type, to_id, kind, created_by) VALUES ($1,$2,'document',$3,'file',$4,'attachment',$5)`,
		uuid.NewString(), f.org, m.docIn, m.fileIn, f.sam)
	ch := uuid.NewString()
	f.exec(t, `INSERT INTO channels (id, org_id, slug, name, visibility, created_by) VALUES ($1,$2,$4,'cases','public',$3)`, ch, f.org, f.eric, "c-"+ch[:8])
	f.exec(t, `INSERT INTO messages (id, org_id, channel_id, author_id, body, created_at) VALUES ($1,$2,$3,$4,'draft reply for Doe v Acme',$5), ($6,$2,$3,$7,'Doe v Acme chatter',$5)`,
		m.msgLee, f.org, ch, f.lee, old, m.msgSam, f.sam)
	f.exec(t, `INSERT INTO email_messages (id, org_id, message_id, direction, from_addr, to_addr, subject, received_at) VALUES
		($1,$2,'<a@x>','inbound','client@acme.example','lee@firm.example','Doe v Acme: filing deadline',$3),
		($4,$2,'<b@x>','inbound','spam@x.example','lee@firm.example','cheap watches',$3)`, m.mail, f.org, old, uuid.NewString())
	return m
}

func kinds(hits []workspace.Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Kind+":"+h.ID)
	}
	sort.Strings(out)
	return out
}

func TestAMatterSearchReturnsEverythingTheMatterTakesIn(t *testing.T) {
	f := setup(t)
	m := f.seedMatter(t)
	ctx := context.Background()

	if _, err := f.svc.CreateMatter(ctx, f.org, f.sam, workspace.MatterInput{Name: "x", Terms: []string{"a"}}); !errors.Is(err, workspace.ErrNotAdmin) {
		t.Fatalf("a non-admin opened a matter: %v", err)
	}
	if _, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "Empty"}); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("a matter that gathers nothing was accepted: %v", err)
	}
	mt, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "Doe v Acme", Client: "Acme", Reference: "2026-114",
		Spaces: []string{m.acme}, Terms: []string{"Doe v Acme"}, Custodians: []string{f.lee}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "doe v acme", Terms: []string{"z"}}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("a second matter with the same name: %v", err)
	}
	if len(mt.SpaceNames) != 1 || mt.SpaceNames[0] != "Acme" || len(mt.CustodianNames) != 1 {
		t.Fatalf("matter = %+v", mt)
	}

	hits, err := f.svc.MatterSearch(ctx, f.org, f.eric, mt.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"document:" + m.docIn, "document:" + m.docByRule, "file:" + m.fileIn, "message:" + m.msgLee, "email:" + m.mail}
	sort.Strings(want)
	if got := kinds(hits); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("the matter took in\n %v\nwant\n %v", got, want)
	}
	// A term narrows it further.
	hits, _ = f.svc.MatterSearch(ctx, f.org, f.eric, mt.ID, "engagement", 0)
	if len(hits) != 1 || hits[0].ID != m.docIn {
		t.Fatalf("narrowed = %v", kinds(hits))
	}
	if _, err := f.svc.MatterSearch(ctx, f.org, f.sam, mt.ID, "", 0); !errors.Is(err, workspace.ErrNotAdmin) {
		t.Fatalf("a non-admin searched a matter: %v", err)
	}
	if f.audits(t, "ediscovery.matter_search") != 2 {
		t.Fatalf("matter searches in the audit log = %d, want 2", f.audits(t, "ediscovery.matter_search"))
	}
}

func TestARetentionPeriodOnAMatterGovernsOnlyWhatTheMatterHolds(t *testing.T) {
	f := setup(t)
	m := f.seedMatter(t)
	ctx := context.Background()
	// The organisation keeps documents and files a year and a half: nothing seeded is that old.
	for _, sc := range []string{"documents", "files", "messages"} {
		if _, err := f.svc.SetPolicy(ctx, f.org, f.eric, sc, 600, true); err != nil {
			t.Fatal(err)
		}
	}
	days := 100
	mt, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "Doe v Acme", Spaces: []string{m.acme}, Terms: []string{"Doe v Acme"},
		Custodians: []string{f.lee}, RetentionDays: &days})
	if err != nil {
		t.Fatal(err)
	}
	// A hold on Lee keeps Lee's matter content out of the sweep.
	h, err := f.svc.PlaceHold(ctx, f.org, f.eric, workspace.HoldInput{Name: "Lee", Custodians: []string{f.lee}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Sweep(ctx, f.org); err != nil {
		t.Fatal(err)
	}
	archived := func(table, id string) bool {
		return f.count(t, `SELECT count(*) FROM `+table+` WHERE id=$1 AND deleted_at IS NOT NULL`, id) == 1
	}
	if !archived("documents", m.docIn) || !archived("files", m.fileIn) {
		t.Fatalf("what the matter holds and is older than 100 days was not archived: doc %v file %v", archived("documents", m.docIn), archived("files", m.fileIn))
	}
	if archived("documents", m.docByRule) || archived("messages", m.msgLee) {
		t.Fatal("a legal hold on Lee did not keep Lee's matter content")
	}
	if archived("documents", m.docOther) || archived("documents", m.docSam) || archived("files", m.fileOther) || archived("messages", m.msgSam) {
		t.Fatal("the matter's retention reached content that is not the matter's")
	}
	// Release the hold: Lee's matter content goes on the next sweep, and still nothing outside the matter.
	if err := f.svc.ReleaseHold(ctx, f.org, f.eric, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Sweep(ctx, f.org); err != nil {
		t.Fatal(err)
	}
	if !archived("documents", m.docByRule) || !archived("messages", m.msgLee) {
		t.Fatal("after the hold was released the matter's retention did not archive Lee's content")
	}
	if archived("documents", m.docOther) || archived("documents", m.docSam) {
		t.Fatal("retention reached content outside the matter")
	}
	// The archived content is still in the matter's search, and the matter says why it was archived.
	hits, _ := f.svc.MatterSearch(ctx, f.org, f.eric, mt.ID, "", 0)
	live := 0
	for _, h := range hits {
		if !h.Archived {
			live++
		}
	}
	if len(hits) < 4 || live > 1 {
		t.Fatalf("hits=%d live=%d: archived content must stay searchable", len(hits), live)
	}
	if f.count(t, `SELECT count(*) FROM retention_archived WHERE org_id=$1 AND matter_id=$2`, f.org, mt.ID) < 4 {
		t.Fatal("the archive does not record which matter's rule archived the items")
	}
	// Restore brings them back.
	if n, err := f.svc.RestoreSwept(ctx, f.org, f.eric, "documents"); err != nil || n < 2 {
		t.Fatalf("restore: %d %v", n, err)
	}
}

func TestAMatterCanBeChangedClosedAndReopened(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mt, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "Case", Terms: []string{"case"}})
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	if _, err := f.svc.UpdateMatter(ctx, f.org, f.eric, mt.ID, workspace.MatterInput{Name: "Case", Terms: []string{"case"}, RetentionDays: &bad}); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("0 days was accepted: %v", err)
	}
	d := 30
	up, err := f.svc.UpdateMatter(ctx, f.org, f.eric, mt.ID, workspace.MatterInput{Name: "Case 2", Terms: []string{"case", "Case"}, RetentionDays: &d})
	if err != nil || up.Name != "Case 2" || len(up.Terms) != 1 || up.RetentionDays == nil || *up.RetentionDays != 30 {
		t.Fatalf("update: %+v %v", up, err)
	}
	if err := f.svc.CloseMatter(ctx, f.org, f.eric, mt.ID, true); err != nil {
		t.Fatal(err)
	}
	if ms, _ := f.svc.Matters(ctx, f.org, false); len(ms) != 0 {
		t.Fatalf("a closed matter is in the open list: %v", ms)
	}
	if ms, _ := f.svc.Matters(ctx, f.org, true); len(ms) != 1 || ms[0].Open() {
		t.Fatalf("all matters = %+v", ms)
	}
	if err := f.svc.CloseMatter(ctx, f.org, f.eric, mt.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.CloseMatter(ctx, f.org, f.eric, mt.ID, false); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("reopening an open matter: %v", err)
	}
	for _, a := range []string{"matter.create", "matter.update", "matter.close", "matter.reopen"} {
		if f.audits(t, a) == 0 {
			t.Fatalf("no audit row for %s", a)
		}
	}
}

// A file's words are searched on its stored full-text index: reading every file's whole extracted text for a pattern took a
// minute on a real installation. The index is what finds a file whose text, not its name, has the matter's words.
func TestAMatterFindsAFileByTheWordsInsideIt(t *testing.T) {
	f := setup(t)
	m := f.seedMatter(t)
	ctx := context.Background()
	f.exec(t, `UPDATE files SET extracted_text = 'The retainer for Doe v Acme was signed in March.' WHERE id=$1`, m.fileOther)
	mt, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "Doe v Acme", Terms: []string{"Doe v Acme"}})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := f.svc.MatterSearch(ctx, f.org, f.eric, mt.ID, "retainer", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != m.fileOther || hits[0].Kind != "file" {
		t.Fatalf("narrowed by a word inside the file = %v", kinds(hits))
	}
	all, _ := f.svc.MatterSearch(ctx, f.org, f.eric, mt.ID, "", 0)
	found := false
	for _, h := range all {
		if h.ID == m.fileOther {
			found = true
		}
	}
	if !found {
		t.Fatalf("the file whose text has the matter's words was not the matter's: %v", kinds(all))
	}
	if n := len(all); n < 3 {
		t.Fatalf("matter took in %d items", n)
	}
}

// fakeMail answers a mailbox search the way the company's mail server would: by person and word, inside the dates.
type fakeMail struct {
	box    map[string][]workspace.MailHit
	called []string
	from   time.Time
}

func (f *fakeMail) SearchMail(_ context.Context, _, person, text string, from, _ time.Time, _ int) ([]workspace.MailHit, error) {
	f.called = append(f.called, person+"|"+text)
	f.from = from
	var out []workspace.MailHit
	for _, h := range f.box[person] {
		if text == "" || strings.Contains(strings.ToLower(h.Subject), strings.ToLower(text)) {
			out = append(out, h)
		}
	}
	return out, nil
}

func TestAMatterSearchReachesTheMailOnTheCompanysMailServer(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	fm := &fakeMail{box: map[string][]workspace.MailHit{
		f.lee: {{ID: "m1", From: "client@acme.example", Subject: "Doe v Acme: filing deadline", When: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)},
			{ID: "m2", From: "spam@x.example", Subject: "cheap watches", When: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)}},
		f.sam: {{ID: "m9", From: "other@x.example", Subject: "Doe v Acme in Sam's box", When: time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)}},
	}}
	f.svc.WithMail(fm)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mt, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "Doe v Acme", Terms: []string{"Doe v Acme"}, Custodians: []string{f.lee}, From: &start})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := f.svc.MatterSearch(ctx, f.org, f.eric, mt.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var mail []string
	for _, h := range hits {
		if h.Kind == "email" {
			mail = append(mail, h.Title)
		}
	}
	if len(mail) != 1 || mail[0] != "Doe v Acme: filing deadline" {
		t.Fatalf("the matter's mail = %v", mail)
	}
	if len(fm.called) != 1 || fm.called[0] != f.lee+"|Doe v Acme" || !fm.from.Equal(start) {
		t.Fatalf("mailboxes searched = %v, from %v: only the person on the matter, with the matter's word and dates", fm.called, fm.from)
	}
	// A matter that names nobody searches every mailbox.
	all, err := f.svc.CreateMatter(ctx, f.org, f.eric, workspace.MatterInput{Name: "Everyone's mail", Terms: []string{"Doe v Acme"}})
	if err != nil {
		t.Fatal(err)
	}
	fm.called = nil
	hits, _ = f.svc.MatterSearch(ctx, f.org, f.eric, all.ID, "", 0)
	n := 0
	for _, h := range hits {
		if h.Kind == "email" {
			n++
		}
	}
	if n != 2 || len(fm.called) < 3 {
		t.Fatalf("a matter with no people found %d messages from %d mailbox searches, want 2 across every mailbox", n, len(fm.called))
	}
	// A narrowing word must be in the message.
	hits, _ = f.svc.MatterSearch(ctx, f.org, f.eric, all.ID, "Sam's box", 0)
	n = 0
	for _, h := range hits {
		if h.Kind == "email" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("narrowed to one message, got %d", n)
	}
}

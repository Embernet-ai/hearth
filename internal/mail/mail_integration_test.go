package mail_test

// Mail against a real Postgres and a real Mox mail server. HEARTH_TEST_MOX names the server's host; the lab uses IMAP on
// 1143 and submission on 1587 with no encryption on the loopback link, and two mailboxes, me@ and you@test.example.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

type admins map[string]bool

func (a admins) IsAdmin(_ context.Context, _, who string) (bool, error) { return a[who], nil }

func TestMailAgainstARealServer(t *testing.T) {
	dsn, host := os.Getenv("TEST_DATABASE_URL"), os.Getenv("HEARTH_TEST_MOX")
	if dsn == "" || host == "" {
		t.Skip("TEST_DATABASE_URL and HEARTH_TEST_MOX not set")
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
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	org, eric, sam := uuid.NewString(), uuid.NewString(), uuid.NewString()
	ex := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatal(err)
		}
	}
	ex(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Mail Test')`, org, "ml-"+org[:8])
	ex(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Eric'),($3,$2,'user','Sam')`, eric, org, sam)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM mail_accounts WHERE org_id=$1`, `DELETE FROM mail_settings WHERE org_id=$1`, `SELECT audit_purge_org($1)`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	svc := mail.New(pools.Web, admins{eric: true}, box)
	srv := mail.Server{IMAPHost: host, IMAPPort: 1143, IMAPSecurity: "none", SMTPHost: host, SMTPPort: 1587, SMTPSecurity: "none"}

	if _, _, err := svc.List(ctx, org, eric, "Inbox", 0, 10); !errors.Is(err, mail.ErrNotConfigured) {
		t.Fatalf("before the server is set: %v", err)
	}
	if err := svc.SetServer(ctx, org, sam, srv); !errors.Is(err, mail.ErrNotAdmin) {
		t.Fatalf("a member set the server: %v", err)
	}
	if err := svc.SetServer(ctx, org, eric, srv); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Folders(ctx, org, eric); !errors.Is(err, mail.ErrNoMailbox) {
		t.Fatalf("before connecting: %v", err)
	}
	if err := svc.Connect(ctx, org, eric, "me@test.example", "wrong-password"); !errors.Is(err, mail.ErrLogin) {
		t.Fatalf("a wrong password connected: %v", err)
	}
	if err := svc.Connect(ctx, org, eric, "me@test.example", "proofpass-123"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Connect(ctx, org, sam, "you@test.example", "proofpass-456"); err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	if err := pools.Web.QueryRow(ctx, `SELECT secret FROM mail_accounts WHERE principal_id=$1`, eric).Scan(&sealed); err != nil || strings.Contains(string(sealed), "proofpass-123") {
		t.Fatalf("the password is stored in the clear or missing: %v", err)
	}

	// Sending: the server accepts the submission as the person and queues it. The lab has no DNS, so it cannot carry
	// the message on to another host; what it accepted is read back from its own queue by the proof in the PR.
	if err := svc.Send(ctx, org, eric, mail.Outgoing{To: []string{"you@test.example"}, Cc: []string{"me@test.example"}, Subject: "sent-from-hearth", Body: "Hello from Hearth."}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := svc.Send(ctx, org, eric, mail.Outgoing{Subject: "nobody"}); err == nil {
		t.Fatal("a message to nobody was sent")
	}
	// Receiving: a message lands in the second mailbox the way the server files one, by an IMAP append, and Hearth reads it.
	tag := "hearth-" + uuid.NewString()[:8]
	c, err := imapclient.DialInsecure(host+":1143", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login("you@test.example", "proofpass-456").Wait(); err != nil {
		t.Fatal(err)
	}
	raw := "From: Me <me@test.example>\r\nTo: you@test.example\r\nSubject: " + tag + "\r\nDate: Sun, 13 Dec 2026 10:00:00 +0000\r\nMessage-ID: <" + tag + "@test.example>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello from Hearth.\r\nSecond line.\r\n"
	ap := c.Append("Inbox", int64(len(raw)), &imap.AppendOptions{})
	if _, err := ap.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := ap.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ap.Wait(); err != nil {
		t.Fatal(err)
	}
	_ = c.Logout().Wait()
	_ = c.Close()
	var got mail.Summary
	for i := 0; i < 20 && got.UID == 0; i++ {
		list, total, err := svc.List(ctx, org, sam, "Inbox", 0, 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range list {
			if m.Subject == tag {
				got = m
			}
		}
		if got.UID == 0 {
			_ = total
			time.Sleep(500 * time.Millisecond)
		}
	}
	if got.UID == 0 {
		t.Fatal("the message is not in the mailbox")
	}
	if got.Seen || !strings.Contains(got.From, "me@test.example") {
		t.Fatalf("summary wrong: %+v", got)
	}
	msg, err := svc.Read(ctx, org, sam, "Inbox", got.UID)
	if err != nil || !strings.Contains(msg.Text, "Second line.") || !msg.Seen {
		t.Fatalf("read: %+v %v", msg, err)
	}
	// Import and search: a message filed through the service is found by its text.
	needle := "zebra-" + uuid.NewString()[:8]
	imp := "From: Old Boss <boss@old.example>\r\nTo: you@test.example\r\nSubject: imported\r\nDate: Mon, 01 Jan 2024 09:00:00 +0000\r\nMessage-ID: <" + needle + "@old.example>\r\n\r\nThe " + needle + " contract.\r\n"
	if err := svc.Append(ctx, org, sam, "Imported", []byte(imp), time.Date(2024, 1, 1, 9, 0, 0, 0, time.UTC), true); err != nil {
		t.Fatalf("append: %v", err)
	}
	hits, err := svc.Search(ctx, org, sam, "Imported", needle, time.Time{}, time.Time{}, 10)
	if err != nil || len(hits) != 1 || hits[0].Subject != "imported" || !hits[0].Seen {
		t.Fatalf("search: %+v %v", hits, err)
	}
	if none, err := svc.Search(ctx, org, sam, "Imported", "no-such-word-"+needle, time.Time{}, time.Time{}, 10); err != nil || len(none) != 0 {
		t.Fatalf("search for nothing: %+v %v", none, err)
	}
	if none, err := svc.Search(ctx, org, sam, "Imported", needle, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Time{}, 10); err != nil || len(none) != 0 {
		t.Fatalf("a date range that excludes it still found it: %+v %v", none, err)
	}
	// A search for everything on a subject looks in every folder: the folders the server made, the one an import made, and the
	// ones nobody opened.
	more := func(folder, tag string) {
		raw := "From: x@old.example\r\nTo: you@test.example\r\nSubject: " + tag + "\r\nDate: Mon, 01 Jan 2024 09:00:00 +0000\r\nMessage-ID: <" + tag + "-" + needle + "@old.example>\r\n\r\nabout " + needle + "\r\n"
		if err := svc.Append(ctx, org, sam, folder, []byte(raw), time.Date(2024, 1, 2, 9, 0, 0, 0, time.UTC), false); err != nil {
			t.Fatalf("append %s: %v", folder, err)
		}
	}
	more("Archive", "in-archive")
	more("Drafts", "in-drafts")
	more("Sent", "in-sent")
	all, err := svc.SearchAll(ctx, org, sam, needle, time.Time{}, time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, h := range all {
		seen[h.Folder] = h.Subject
	}
	for folder, subject := range map[string]string{"Imported": "imported", "Archive": "in-archive", "Drafts": "in-drafts", "Sent": "in-sent"} {
		if seen[folder] != subject {
			t.Fatalf("SearchAll missed %s in %s: %v", subject, folder, seen)
		}
	}
	if none, err := svc.SearchAll(ctx, org, sam, "no-such-word-"+needle, time.Time{}, time.Time{}, 10); err != nil || len(none) != 0 {
		t.Fatalf("SearchAll for nothing: %+v %v", none, err)
	}
	if err := svc.Archive(ctx, org, sam, "Inbox", got.UID); err != nil {
		t.Fatal(err)
	}
	arch, _, err := svc.List(ctx, org, sam, "Archive", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range arch {
		found = found || m.Subject == tag
	}
	if !found {
		t.Fatal("the archived message is not in Archive")
	}
	if _, err := svc.Read(ctx, org, sam, "Inbox", got.UID); !errors.Is(err, mail.ErrNoMessage) {
		t.Fatalf("the message is still in the Inbox: %v", err)
	}
	if fs, err := svc.Folders(ctx, org, sam); err != nil || len(fs) < 2 {
		t.Fatalf("folders: %v %v", fs, err)
	}
	var n int
	if err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action IN ('mail.send','mail.connect','mail.server.set')`, org).Scan(&n); err != nil || n != 4 {
		t.Fatalf("audit rows %d, %v", n, err)
	}
	if err := svc.Disconnect(ctx, org, sam); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Folders(ctx, org, sam); !errors.Is(err, mail.ErrNoMailbox) {
		t.Fatalf("after disconnect: %v", err)
	}
}

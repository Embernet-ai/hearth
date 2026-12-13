package api_test

// The mail tools against a real Postgres and a real Mox mail server (HEARTH_TEST_MOX). A person's tools read and send as that person;
// a person with no mailbox connected is told to connect one; nothing is deleted.

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

func TestTheMailToolsReadSearchSendAndArchiveAsThePerson(t *testing.T) {
	host := os.Getenv("HEARTH_TEST_MOX")
	if host == "" {
		t.Skip("HEARTH_TEST_MOX not set")
	}
	f := toolSetup(t)
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	svc := mail.New(f.pools.Web, onlyAlice{f.alice}, box)
	f.svc.WithMailbox(svc)
	f.tools = f.svc.AppTools()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM mail_accounts WHERE org_id=$1`, `DELETE FROM mail_settings WHERE org_id=$1`} {
			_, _ = f.pools.Web.Exec(context.Background(), q, f.org)
		}
	})
	if err := svc.SetServer(context.Background(), f.org, f.alice, mail.Server{IMAPHost: host, IMAPPort: 1143, IMAPSecurity: "none", SMTPHost: host, SMTPPort: 1587, SMTPSecurity: "none"}); err != nil {
		t.Fatal(err)
	}

	if out := f.refused(alice, "mail_folders", map[string]any{}); !strings.Contains(out, "connect your mailbox first") {
		t.Errorf("before connecting: %s", out)
	}
	if err := svc.Connect(context.Background(), f.org, f.alice, "me@test.example", "proofpass-123"); err != nil {
		t.Fatal(err)
	}
	tag := "tool-" + uuid.NewString()[:8]
	c, err := imapclient.DialInsecure(host+":1143", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login("me@test.example", "proofpass-123").Wait(); err != nil {
		t.Fatal(err)
	}
	raw := "From: Ada <ada@example.com>\r\nTo: me@test.example\r\nSubject: " + tag + "\r\nDate: Sun, 13 Dec 2026 10:00:00 +0000\r\nMessage-ID: <" + tag + "@example.com>\r\n\r\nThe pour is booked for seven.\r\n"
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

	if out := f.ok(alice, "mail_folders", map[string]any{}); !strings.Contains(out, "Inbox") {
		t.Errorf("folders: %s", out)
	}
	list := f.ok(alice, "mail_list", map[string]any{"limit": 50})
	if !strings.Contains(list, tag) {
		t.Fatalf("list: %s", list)
	}
	var uid int
	for _, ln := range strings.Split(list, "\n") {
		if strings.Contains(ln, tag) {
			uid, _ = strconv.Atoi(strings.Fields(strings.SplitN(ln, "uid=", 2)[1])[0])
		}
	}
	if out := f.ok(alice, "mail_search", map[string]any{"text": tag}); !strings.Contains(out, tag) {
		t.Errorf("search: %s", out)
	}
	if out := f.ok(alice, "mail_read", map[string]any{"uid": uid}); !strings.Contains(out, "booked for seven") || !strings.Contains(out, "Ada") {
		t.Errorf("read: %s", out)
	}
	if out := f.ok(alice, "mail_send", map[string]any{"to": []any{"me@test.example"}, "subject": "from a tool", "body": "hello"}); out != "Sent." {
		t.Errorf("send: %s", out)
	}
	if out := f.refused(alice, "mail_send", map[string]any{"to": []any{}, "body": "x"}); !strings.Contains(out, "who it is to") {
		t.Errorf("send to nobody: %s", out)
	}
	if out := f.ok(alice, "mail_archive", map[string]any{"uid": uid}); out != "Archived." {
		t.Errorf("archive: %s", out)
	}
	if out := f.ok(alice, "mail_list", map[string]any{"folder": "Archive", "limit": 50}); !strings.Contains(out, tag) {
		t.Errorf("the archived message is not in Archive: %s", out)
	}
	// Bob has not connected a mailbox, so he cannot read Alice's mail.
	if out := f.refused(bob, "mail_list", map[string]any{}); !strings.Contains(out, "connect your mailbox first") {
		t.Errorf("another person's tools: %s", out)
	}
	_ = svc.Disconnect(context.Background(), f.org, f.alice)
}

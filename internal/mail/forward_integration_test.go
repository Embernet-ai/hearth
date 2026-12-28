package mail_test

// A forward against a real Mox mail server (HEARTH_TEST_MOX, the lab's IMAP 1143 and submission 1587): a message in me@'s inbox is resent through the
// server's submission port and moves to Archive, and a message this address already marked is refused. The lab's quickstart domain queues mail for a
// local recipient as a remote delivery, so what the receiver gets is proved by the unit tests on the composed bytes, not here.

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/mail"
)

func TestForwardAgainstARealServer(t *testing.T) {
	host := os.Getenv("HEARTH_TEST_MOX")
	if host == "" {
		t.Skip("HEARTH_TEST_MOX not set")
	}
	srv := mail.Server{IMAPHost: host, IMAPPort: 1143, IMAPSecurity: "none", SMTPHost: host, SMTPPort: 1587, SMTPSecurity: "none"}
	const me, mePass, you = "me@test.example", "proofpass-123", "you@test.example"
	subject := fmt.Sprintf("forward proof %d", time.Now().UnixNano())
	put := func(subj, extra string) uint32 {
		t.Helper()
		raw := []byte(extra + "From: Ana <ana@example.org>\r\nTo: me@test.example\r\nSubject: " + subj + "\r\nMessage-ID: <" + subj + "@example.org>\r\nDate: Mon, 28 Dec 2026 09:00:00 +0000\r\n\r\nPlease quote six plants.\r\n")
		if err := srv.Append(me, mePass, "INBOX", raw, time.Now(), false); err != nil {
			t.Fatal(err)
		}
		list, _, err := srv.List(me, mePass, "INBOX", 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range list {
			if m.Subject == subj {
				return m.UID
			}
		}
		t.Fatalf("%q is not in the inbox", subj)
		return 0
	}
	has := func(folder, subj string) bool {
		list, _, err := srv.List(me, mePass, folder, 0, 100)
		if err != nil {
			return false
		}
		for _, m := range list {
			if m.Subject == subj {
				return true
			}
		}
		return false
	}
	uid := put(subject, "")
	if err := srv.Forward(me, mePass, "INBOX", uid, []string{you}); err != nil {
		t.Fatalf("the server did not take the forward: %v", err)
	}
	if has("INBOX", subject) {
		t.Fatal("the original is still in the inbox")
	}
	if !has("Archive", subject) {
		t.Fatal("the original is not in Archive")
	}
	loop := "loop " + subject
	luid := put(loop, mail.ForwardedHeader+": "+me+"\r\n")
	if err := srv.Forward(me, mePass, "INBOX", luid, []string{you}); !errors.Is(err, mail.ErrLoop) {
		t.Fatalf("a message already marked by this address was forwarded again: %v", err)
	}
	if !has("INBOX", loop) {
		t.Fatal("the loop message left the inbox without being archived by the caller")
	}
}

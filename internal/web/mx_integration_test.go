package web

// The mail pages against a real Postgres and a real Mox mail server (HEARTH_TEST_MOX names its host; the lab has IMAP on 1143 and
// submission on 1587 with no encryption on the loopback link, and the mailbox me@test.example): the server is the admin's to set, a
// person connects their own mailbox, reads and archives a message that arrived, writes one, and the password is never on a page.

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

func TestMailPagesConnectReadArchiveAndSendOnARealServer(t *testing.T) {
	host := os.Getenv("HEARTH_TEST_MOX")
	if host == "" {
		t.Skip("HEARTH_TEST_MOX not set")
	}
	f := newWorkspaceFx(t)
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	f.srv.mbx = mail.New(f.pool, f.srv.auth, box)
	for _, r := range []struct {
		pat string
		h   http.HandlerFunc
	}{
		{"GET /mail", f.srv.getMail}, {"GET /mail/message", f.srv.getMailMessage}, {"GET /mail/write", f.srv.getMailCompose},
		{"POST /mail/send", f.srv.postMailSendMX}, {"POST /mail/archive", f.srv.postMailArchiveMX},
		{"POST /mail/connect", f.srv.postMailConnect}, {"POST /mail/disconnect", f.srv.postMailDisconnect},
		{"GET /settings/mailserver", f.srv.getMailServer}, {"POST /settings/mailserver", f.srv.postMailServer},
	} {
		f.mux.HandleFunc(r.pat, r.h)
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = f.pool.Exec(c, `DELETE FROM mail_accounts WHERE org_id=$1`, f.org)
		_, _ = f.pool.Exec(c, `DELETE FROM mail_settings WHERE org_id=$1`, f.org)
		_, _ = f.pool.Exec(c, `SELECT audit_purge_org($1)`, f.org)
	})

	if w := f.do(f.member, "GET", "/mail/box", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"Configured":false`) {
		t.Fatalf("not set up: %d", w.Code)
	}
	server := url.Values{"imap_host": {host}, "imap_port": {"1143"}, "imap_security": {"none"}, "smtp_host": {host}, "smtp_port": {"1587"}, "smtp_security": {"none"}}
	if w := f.do(f.member, "POST", "/settings/mailserver", server); w.Code != http.StatusForbidden {
		t.Fatalf("a member set the mail server: %d", w.Code)
	}
	if w := f.do(f.member, "GET", "/settings/mailserver", nil); w.Code != http.StatusForbidden {
		t.Fatalf("a member opened the mail server page: %d", w.Code)
	}
	if w := f.do(f.admin, "POST", "/settings/mailserver", server); w.Code != 200 || !strings.Contains(w.Body.String(), `"Notice":"Saved."`) {
		t.Fatalf("admin saves the server: %d %s", w.Code, w.Body.String()[:200])
	}

	w := f.do(f.member, "POST", "/mail/connect", url.Values{"address": {"me@test.example"}, "password": {"wrong"}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "refused that address and password") {
		t.Fatalf("a wrong password: %d", w.Code)
	}
	w = f.do(f.member, "POST", "/mail/connect", url.Values{"address": {"me@test.example"}, "password": {"proofpass-123"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("connect: %d %s", w.Code, w.Body.String())
	}

	tag := "web-" + uuid.NewString()[:8]
	c, err := imapclient.DialInsecure(host+":1143", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login("me@test.example", "proofpass-123").Wait(); err != nil {
		t.Fatal(err)
	}
	raw := "From: Ada <ada@example.com>\r\nTo: me@test.example\r\nSubject: " + tag + "\r\nDate: Sun, 13 Dec 2026 10:00:00 +0000\r\nMessage-ID: <" + tag + "@example.com>\r\n\r\nThe pour is booked.\r\n"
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

	w = f.do(f.member, "GET", "/mail/box", nil)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, tag) || !strings.Contains(body, `"Connected":true`) || strings.Contains(body, "proofpass") {
		t.Fatalf("the list: %d connected? %v", w.Code, strings.Contains(body, `"Connected":true`))
	}
	uid := regexpUID(t, body, tag)
	w = f.do(f.member, "GET", "/mail/message?folder=Inbox&uid="+uid, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "The pour is booked.") {
		t.Fatalf("read: %d", w.Code)
	}
	if w := f.do(f.member, "POST", "/mail/archive", url.Values{"folder": {"Inbox"}, "uid": {uid}}); w.Code != http.StatusSeeOther {
		t.Fatalf("archive: %d", w.Code)
	}
	if w := f.do(f.member, "GET", "/mail?folder=Archive", nil); !strings.Contains(w.Body.String(), tag) {
		t.Fatal("the archived message is not in Archive")
	}
	if w := f.do(f.member, "POST", "/mail/send", url.Values{"to": {"me@test.example"}, "subject": {"hello"}, "body": {"hi"}}); w.Code != 200 || !strings.Contains(w.Body.String(), `"Notice":"Sent."`) {
		t.Fatalf("send: %d %s", w.Code, w.Body.String()[:200])
	}
	if w := f.do(f.member, "POST", "/mail/send", url.Values{"to": {""}, "subject": {"x"}}); !strings.Contains(w.Body.String(), "say who it is to") {
		t.Fatalf("a message to nobody: %s", w.Body.String()[:200])
	}
	if w := f.do(f.member, "POST", "/mail/disconnect", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("disconnect: %d", w.Code)
	}
	if w := f.do(f.member, "GET", "/mail/box", nil); !strings.Contains(w.Body.String(), `"Connected":false`) {
		t.Fatal("still connected after disconnecting")
	}
}

// regexpUID finds the UID of the message with this subject in the page's JSON.
func regexpUID(t *testing.T, body, subject string) string {
	t.Helper()
	i := strings.Index(body, `"Subject":"`+subject+`"`)
	if i < 0 {
		t.Fatalf("no message %s", subject)
	}
	rest := body[i:]
	j := strings.Index(rest, `"UID":`)
	if j < 0 {
		t.Fatal("no UID after the subject")
	}
	rest = rest[j+len(`"UID":`):]
	return strings.TrimSpace(rest[:strings.IndexAny(rest, ",}")])
}

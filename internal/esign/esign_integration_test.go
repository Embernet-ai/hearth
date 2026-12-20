package esign_test

// The whole eSignature life against a real Postgres: a request in order, an outside signer and an inside one, the order enforced, the signed PDF and its
// seal, a tampered record failing verification, and cancel, remind and decline.

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/esign"
	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

type sink struct {
	mu   sync.Mutex
	sent []struct{ To, Subject, Body string }
}

func (s *sink) Configured(context.Context, string) bool { return true }
func (s *sink) Send(_ context.Context, _, to, subject, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, struct{ To, Subject, Body string }{to, subject, body})
	return nil
}
func (s *sink) to(addr string) []struct{ To, Subject, Body string } {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []struct{ To, Subject, Body string }
	for _, m := range s.sent {
		if m.To == addr {
			out = append(out, m)
		}
	}
	return out
}

var linkRe = regexp.MustCompile(`/sign/([A-Za-z0-9_-]{40,})`)

func tokenFrom(t *testing.T, s *sink, addr string, n int) string {
	t.Helper()
	m := s.to(addr)
	if len(m) <= n {
		t.Fatalf("%s has %d mails, wanted one at %d", addr, len(m), n)
	}
	g := linkRe.FindStringSubmatch(m[n].Body)
	if g == nil {
		t.Fatalf("no link in the mail to %s", addr)
	}
	return g[1]
}

const body = `{"type":"doc","content":[
 {"type":"paragraph","content":[{"type":"text","text":"Agreement between the parties."}]},
 {"type":"paragraph","content":[{"type":"signField","attrs":{"id":"f1","kind":"signature","signer":"1"}},{"type":"text","text":" "},{"type":"signField","attrs":{"id":"f2","kind":"date","signer":"1"}}]},
 {"type":"paragraph","content":[{"type":"signField","attrs":{"id":"f3","kind":"signature","signer":"2"}},{"type":"signField","attrs":{"id":"f4","kind":"name","signer":"2"}},{"type":"signField","attrs":{"id":"f5","kind":"text","signer":"2","hint":"Job title"}}]}]}`

func drawn() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 20)))
	return b.Bytes()
}

func TestRequestSignOrderSealAndAudit(t *testing.T) {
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
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	org, alice, bob := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Esign Test')`, org, "es-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Alice'), ($3,$2,'user','Bob')`, alice, org, bob)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'account+bob@fireballz.ai','x')`, bob, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM notifications WHERE org_id=$1`, `DELETE FROM esign_requests WHERE org_id=$1`, `DELETE FROM esign_seal_keys WHERE org_id=$1`,
			`DELETE FROM grants WHERE org_id=$1`, `DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	as, err := az.SubjectsFor(ctx, org, alice)
	if err != nil {
		t.Fatal(err)
	}
	ds := docs.New(pools.Web, az)
	d, err := ds.Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Agreement"})
	if err != nil {
		t.Fatal(err)
	}
	box, _ := secret.New(bytes.Repeat([]byte{7}, 32))
	m := &sink{}
	svc := esign.New(pools.Web, box, m, notify.New(pools.Web), "https://hearth.test", log)

	// a request that is wrong is refused with a reason
	for name, in := range map[string]esign.CreateIn{
		"no signers":        {},
		"bad email":         {Signers: []esign.SignerIn{{Name: "A", Email: "nope"}, {Name: "B", Email: "b@fireballz.ai"}}},
		"field without who": {Signers: []esign.SignerIn{{Name: "A", Email: "account+a@fireballz.ai"}}},
	} {
		if _, err := svc.Create(ctx, org, alice, d.ID, "Agreement", body, in); !errors.Is(err, esign.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	req, err := svc.Create(ctx, org, alice, d.ID, "Agreement", body, esign.CreateIn{Message: "Please sign.", Ordered: true, AutoRemind: true,
		Signers: []esign.SignerIn{{Name: "Outside Olive", Email: "account+olive@fireballz.ai"}, {Name: "Bob", Email: "Account+Bob@fireballz.ai"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Signers[1].Inside || req.Signers[0].Inside {
		t.Fatalf("inside/outside wrong: %+v", req.Signers)
	}
	if len(m.to("account+olive@fireballz.ai")) != 1 || len(m.to("account+bob@fireballz.ai")) != 0 {
		t.Fatal("with an order only the first signer is mailed")
	}
	if locked, _ := svc.Locked(ctx, d.ID); !locked {
		t.Fatal("a pending request does not lock the document")
	}
	if _, err := svc.Create(ctx, org, alice, d.ID, "Agreement", body, esign.CreateIn{Signers: []esign.SignerIn{{Email: "account+x@fireballz.ai"}}}); err == nil {
		t.Fatal("a second request on a locked document was accepted")
	}
	tok1 := tokenFrom(t, m, "account+olive@fireballz.ai", 0)
	// second signer's link exists from the start but is not their turn
	v, err := svc.Open(ctx, tok1, "203.0.113.5", "Test Browser")
	if err != nil || v.State != esign.StateSign || len(v.Fields) != 2 {
		t.Fatalf("first signer view: %+v %v", v, err)
	}
	// the first signer must fill their fields
	if err := svc.Sign(ctx, tok1, "203.0.113.5", "Test Browser", esign.SignIn{}); !errors.Is(err, esign.ErrInvalid) {
		t.Fatalf("an empty signature was accepted: %v", err)
	}
	if err := svc.Sign(ctx, tok1, "203.0.113.5", "Test Browser", esign.SignIn{"f1": {Text: "Olive Outside"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sign(ctx, tok1, "203.0.113.5", "Test Browser", esign.SignIn{"f1": {Text: "Again"}}); !errors.Is(err, esign.ErrClosed) {
		t.Fatalf("a link signed twice: %v", err)
	}
	if len(m.to("account+bob@fireballz.ai")) != 1 {
		t.Fatal("the second signer was not mailed when the first signed")
	}
	tok2 := tokenFrom(t, m, "account+bob@fireballz.ai", 0)
	// remind: only the signer whose turn it is
	if n, err := svc.Remind(ctx, org, req.ID, alice); err != nil || n != 1 {
		t.Fatalf("remind: %d %v", n, err)
	}
	if n, _ := svc.Remind(ctx, org, req.ID, alice); n != 0 {
		t.Fatal("reminded twice inside ten minutes")
	}
	if got := tokenFrom(t, m, "account+bob@fireballz.ai", 1); got != tok2 {
		t.Fatal("a reminder must carry the same link")
	}
	mine, err := svc.MineOn(ctx, org, bob, d.ID)
	if err != nil || mine == nil || !strings.HasSuffix(mine.Link, tok2) {
		t.Fatalf("an inside signer does not find their own link: %+v %v", mine, err)
	}
	if err := svc.Sign(ctx, tok2, "198.51.100.7", "Other Browser", esign.SignIn{"f3": {PNG: drawn()}, "f4": {Text: "Bob B."}, "f5": {Text: "Controller"}}); err != nil {
		t.Fatal(err)
	}
	done, err := svc.Get(ctx, org, req.ID)
	if err != nil || done.Status != "completed" || done.SealAlg != "ML-DSA-87" || done.SignedSHA == "" {
		t.Fatalf("not completed: %+v %v", done, err)
	}
	pdf, _, err := svc.SignedPDF(ctx, req.ID)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || !bytes.Contains(pdf, []byte("EmbeddedFile")) {
		t.Fatalf("signed pdf: %d bytes %v", len(pdf), err)
	}
	ver, err := svc.Verify(ctx, req.ID)
	if err != nil || !ver.Valid || !ver.PDFMatches {
		t.Fatalf("the seal did not verify: %+v %v", ver, err)
	}
	if locked, _ := svc.Locked(ctx, d.ID); !locked {
		t.Fatal("a signed document is not locked")
	}
	if len(m.to("account+olive@fireballz.ai")) != 2 {
		t.Fatal("the outside signer was not sent the completed copy")
	}
	if g, _, err := svc.SignedPDFFor(ctx, tok1); err != nil || !bytes.Equal(g, pdf) {
		t.Fatal("a signer cannot download the signed copy with their link")
	}
	// the audit trail has who, when and where
	evs, _ := svc.Events(ctx, req.ID)
	kinds := []string{}
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "created,sent,viewed,signed,sent,reminded,signed,completed" {
		t.Fatalf("audit trail: %v", kinds)
	}
	// change one word of the stored record and the seal no longer verifies
	exec(`UPDATE esign_requests SET body = replace(body, 'Agreement between', 'Agreement amongst') WHERE id = $1`, req.ID)
	if ver, _ := svc.Verify(ctx, req.ID); ver == nil || ver.Valid {
		t.Fatal("a changed document still verifies")
	}

	// cancel, and decline, on a second document
	d2, _ := ds.Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Second"})
	one := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"signField","attrs":{"id":"a","kind":"signature","signer":"1"}}]}]}`
	r2, err := svc.Create(ctx, org, alice, d2.ID, "Second", one, esign.CreateIn{Signers: []esign.SignerIn{{Name: "Pat", Email: "account+pat@fireballz.ai"}}})
	if err != nil {
		t.Fatal(err)
	}
	t2 := tokenFrom(t, m, "account+pat@fireballz.ai", 0)
	if err := svc.Cancel(ctx, org, r2.ID, alice); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.Open(ctx, t2, "", ""); v == nil || v.State != esign.StateCancelled {
		t.Fatal("a cancelled link still signs")
	}
	if err := svc.Sign(ctx, t2, "", "", esign.SignIn{"a": {Text: "Pat"}}); !errors.Is(err, esign.ErrClosed) {
		t.Fatalf("signed after cancel: %v", err)
	}
	if locked, _ := svc.Locked(ctx, d2.ID); locked {
		t.Fatal("a cancelled request still locks the document")
	}
	r3, err := svc.Create(ctx, org, alice, d2.ID, "Second", one, esign.CreateIn{Signers: []esign.SignerIn{{Name: "Pat", Email: "account+pat@fireballz.ai"}}})
	if err != nil {
		t.Fatal(err)
	}
	t3 := tokenFrom(t, m, "account+pat@fireballz.ai", 2)
	if err := svc.Decline(ctx, t3, "", "", "not mine"); err != nil {
		t.Fatal(err)
	}
	if g, _ := svc.Get(ctx, org, r3.ID); g.Status != "declined" {
		t.Fatalf("status after decline: %s", g.Status)
	}

	// automatic reminders: 72 hours after the request, then every 3 days, three in all (up to nine days)
	d3, _ := ds.Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Third"})
	r4, err := svc.Create(ctx, org, alice, d3.ID, "Third", one, esign.CreateIn{AutoRemind: true, Signers: []esign.SignerIn{{Name: "Quinn", Email: "account+quinn@fireballz.ai"}}})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.RemindDue(ctx); n != 0 {
		t.Fatalf("reminded a signer asked a moment ago: %d", n)
	}
	exec(`UPDATE esign_signers SET sent_at = now() - interval '73 hours' WHERE request_id = $1`, r4.ID)
	if n, _ := svc.RemindDue(ctx); n != 1 {
		t.Fatalf("no reminder after 72 hours: %d", n)
	}
	if n, _ := svc.RemindDue(ctx); n != 0 {
		t.Fatal("reminded twice")
	}
	for i := 2; i <= 3; i++ {
		exec(`UPDATE esign_signers SET reminded_at = now() - interval '73 hours' WHERE request_id = $1`, r4.ID)
		if n, _ := svc.RemindDue(ctx); n != 1 {
			t.Fatalf("no reminder number %d", i)
		}
	}
	exec(`UPDATE esign_signers SET reminded_at = now() - interval '73 hours' WHERE request_id = $1`, r4.ID)
	if n, _ := svc.RemindDue(ctx); n != 0 {
		t.Fatal("a fourth reminder went out; they stop at nine days")
	}
	if len(m.to("account+quinn@fireballz.ai")) != 4 {
		t.Fatalf("quinn has %d mails, want the request and three reminders", len(m.to("account+quinn@fireballz.ai")))
	}
}

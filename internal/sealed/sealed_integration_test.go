package sealed_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/sealed"
)

func env(rev int, author string, holders ...string) string {
	type w struct {
		Pid string `json:"pid"`
	}
	ws := []w{}
	for _, h := range holders {
		ws = append(ws, w{h})
	}
	b, _ := json.Marshal(map[string]any{"v": 1, "alg": sealed.Alg, "rev": rev, "author": author, "nonce": "bm9uY2U=", "ct": "Y2lwaGVy", "sig": "c2ln", "wraps": ws})
	return string(b)
}

// Keys are stored once, the server holds only public keys and sealed blobs, a stale save is refused, and a revision is kept.
func TestSealedKeysAndRevisions(t *testing.T) {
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
	org, ann, bob, doc := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := pools.Web.Exec(ctx, `INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Test Org')`, org, "org-"+org[:8]); err != nil {
		t.Fatal(err)
	}
	for n, id := range map[string]string{"ann": ann, "bob": bob} {
		if _, err := pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pools.Web.Exec(ctx, `INSERT INTO documents (id, org_id, kind, title, body, body_format, owner_id, version, created_by, updated_by) VALUES ($1,$2,'doc','Encrypted document','','sealed',$3,1,$3,$3)`, doc, org, ann); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM documents WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM person_keys WHERE org_id=$1`, org)
	})
	s := sealed.New(pools.Web)

	if _, err := s.MyKeys(ctx, org, ann); !errors.Is(err, sealed.ErrNoKeys) {
		t.Fatalf("no keys yet: %v", err)
	}
	k := sealed.Keys{KemPublic: "a", SigPublic: "b", Fingerprint: "f1", Alg: sealed.Alg, PassWrap: json.RawMessage(`{"ct":"x"}`), RecoveryWrap: json.RawMessage(`{"ct":"y"}`)}
	if err := s.SetKeys(ctx, org, ann, k); err != nil {
		t.Fatal(err)
	}
	if err := s.SetKeys(ctx, org, ann, k); err == nil {
		t.Fatal("keys must be set only once; replacing them is Reset")
	}
	bad := k
	bad.Alg = "RSA-2048"
	if err := s.SetKeys(ctx, org, bob, bad); err == nil {
		t.Fatal("a classical suite must be refused")
	}
	k.Fingerprint = "f2"
	if err := s.Reset(ctx, org, ann, k); err != nil {
		t.Fatal(err)
	}
	got, _ := s.MyKeys(ctx, org, ann)
	if got.Generation != 2 || got.Fingerprint != "f2" {
		t.Fatalf("reset: %+v", got)
	}
	pub, _ := s.PublicKeys(ctx, org, []string{ann, bob})
	if _, has := pub[bob]; has || len(pub) != 1 {
		t.Fatalf("only ann has keys: %v", pub)
	}
	if b, _ := json.Marshal(pub[ann]); strings.Contains(string(b), "ct") {
		t.Fatalf("public keys must not carry the sealed private blobs: %s", b)
	}

	// first save is base 0 and revision 1; a second saver from base 0 conflicts; a bad envelope is refused
	if _, err := s.Save(ctx, org, doc, ann, 0, env(1, ann, ann, bob)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, org, doc, bob, 0, env(1, bob, bob)); !errors.Is(err, sealed.ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}
	if _, err := s.Save(ctx, org, doc, ann, 1, env(3, ann, ann)); !errors.Is(err, sealed.ErrBad) {
		t.Fatalf("a revision must be base+1: %v", err)
	}
	if _, err := s.Save(ctx, org, doc, ann, 1, env(2, bob, ann, bob)); !errors.Is(err, sealed.ErrBad) {
		t.Fatalf("the author must be the saver: %v", err)
	}
	if _, err := s.Save(ctx, org, doc, ann, 1, `{"v":1}`); !errors.Is(err, sealed.ErrBad) {
		t.Fatalf("a bare envelope: %v", err)
	}
	if _, err := s.Save(ctx, org, doc, ann, 1, env(2, ann, ann)); err != nil {
		t.Fatal(err)
	}
	cur, err := s.Get(ctx, org, doc)
	if err != nil || cur.Rev != 2 {
		t.Fatalf("current: %+v %v", cur, err)
	}
	// a save two seconds later by the same person is one history row, not two
	revs, _ := s.Revisions(ctx, org, doc)
	if len(revs) != 1 || revs[0].Rev != 1 {
		t.Fatalf("history keeps one revision per ten minutes of one person's work: %+v", revs)
	}
	if r, err := s.Revision(ctx, org, doc, 1); err != nil || r.Envelope == "" {
		t.Fatalf("revision 1: %v", err)
	}
	// another org never reads it
	if _, err := s.Get(ctx, uuid.NewString(), doc); !errors.Is(err, sealed.ErrNotFound) {
		t.Fatalf("other org: %v", err)
	}
}

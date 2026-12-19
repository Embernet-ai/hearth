package mailtools_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/mailtools"
	"github.com/Embernet-ai/hearth/internal/moxadmin"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

type sendLog struct {
	mu   sync.Mutex
	sent []mail.Outgoing
}

func (l *sendLog) Send(_ context.Context, _, _ string, o mail.Outgoing) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sent = append(l.sent, o)
	return nil
}
func (l *sendLog) Address(context.Context, string, string) (string, bool, error) {
	return "pat@x.example", true, nil
}

type admins map[string]bool

func (a admins) IsAdmin(_ context.Context, _, who string) (bool, error) { return a[who], nil }

type dir struct{}

func (dir) TeamAddresses(context.Context, string, string) ([]string, error) {
	return []string{"a@x.example", "b@x.example"}, nil
}
func (dir) AudienceRecipients(context.Context, string, string) ([]mailtools.Person, error) {
	return nil, nil
}

func TestTemplatesMergeAndGroupAddresses(t *testing.T) {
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
	org, boss, staff := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Mail Tools Test')`, []any{org, "mt-" + org[:8]}},
		{`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Boss'), ($3,$2,'user','Staff')`, []any{boss, org, staff}},
	} {
		if _, err := pools.Web.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM mail_lists WHERE org_id=$1`, `DELETE FROM mail_templates WHERE org_id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})

	// A stand-in for Mox's admin API: it records the function names called.
	var mu sync.Mutex
	var calls []string
	mox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fn := strings.TrimPrefix(r.URL.Path, "/admin/api/")
		mu.Lock()
		calls = append(calls, fn)
		mu.Unlock()
		res := any(nil)
		switch fn {
		case "LoginPrep":
			res = "tok"
		case "Login":
			res = "csrf"
		case "DomainLocalparts":
			res = []any{map[string]any{}, map[string]any{}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": res})
	}))
	defer mox.Close()

	sends := &sendLog{}
	s := mailtools.New(pools.Web, sends, moxadmin.New(mox.URL, "admin-password-123"), dir{}, admins{boss: true}, "x.example")

	// templates: a member keeps their own, only an admin shares one, a made-up field is refused
	if _, err := s.SaveTemplate(ctx, org, staff, "", mailtools.Template{Name: "Mine", Subject: "Hi {{first_name}}", Body: "x"}); err != nil {
		t.Fatalf("own template: %v", err)
	}
	if _, err := s.SaveTemplate(ctx, org, staff, "", mailtools.Template{Name: "All", Shared: true}); !errors.Is(err, mailtools.ErrNotAdmin) {
		t.Fatalf("a member cannot share a template: %v", err)
	}
	if _, err := s.SaveTemplate(ctx, org, boss, "", mailtools.Template{Name: "Bad", Body: "{{company}}"}); !errors.Is(err, mailtools.ErrInvalid) {
		t.Fatalf("unknown field: %v", err)
	}
	sharedID, err := s.SaveTemplate(ctx, org, boss, "", mailtools.Template{Name: "Intro", Subject: "Hello {{first_name}}", Body: "Dear {{name}}", Shared: true})
	if err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.Templates(ctx, org, staff); len(ts) != 2 {
		t.Fatalf("staff sees their own and the shared one: %+v", ts)
	}
	if ts, _ := s.Templates(ctx, org, boss); len(ts) != 1 {
		t.Fatalf("boss does not see staff's own: %+v", ts)
	}

	// merge: one message each, with their own name in it
	res, err := s.Merge(ctx, org, staff, sharedID, "", "", []mailtools.Person{{Name: "Ada Lovelace", Email: "ada@y.example"}, {Name: "Bo", Email: "bo@y.example"}})
	if err != nil || res.Sent != 2 || len(sends.sent) != 2 || sends.sent[0].Subject != "Hello Ada" || sends.sent[1].Body != "Dear Bo" || len(sends.sent[0].To) != 1 {
		t.Fatalf("merge = %+v %v sent=%+v", res, err, sends.sent)
	}

	// group addresses: admin only, Hearth keeps the record, archive removes it from Mox and restore puts it back
	if _, err := s.CreateList(ctx, org, staff, "sales", "Sales", "team:t1", "", false); !errors.Is(err, mailtools.ErrNotAdmin) {
		t.Fatalf("a member cannot make a list: %v", err)
	}
	l, err := s.CreateList(ctx, org, boss, "Sales", "Sales", "team:t1", "", false)
	if err != nil || l.Address != "sales@x.example" || len(l.Members) != 2 {
		t.Fatalf("create = %+v %v", l, err)
	}
	if err := s.ArchiveList(ctx, org, boss, l.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreList(ctx, org, boss, l.ID); err != nil {
		t.Fatal(err)
	}
	ls, _ := s.Lists(ctx, org)
	if len(ls) != 1 || ls[0].Archived || len(ls[0].Members) != 2 {
		t.Fatalf("lists = %+v", ls)
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(calls, ",")
	if !strings.Contains(joined, "AliasAdd") || !strings.Contains(joined, "AliasRemove") {
		t.Fatalf("mox calls = %s", joined)
	}
}

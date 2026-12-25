package sheetnotify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

type mail struct{ to, subject, body string }

type fakeMailer struct {
	mu     sync.Mutex
	on     bool
	refuse map[string]bool
	sent   []mail
}

func (f *fakeMailer) Configured(context.Context, string) bool { return f.on }
func (f *fakeMailer) Send(_ context.Context, _, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse[to] {
		return errors.New("refused")
	}
	f.sent = append(f.sent, mail{to, subject, body})
	return nil
}

// fixture is a database with a sheet whose two rules watch its status and task columns, and the commit of an edit to it.
func fixture(t *testing.T) (*Service, *fakeMailer, string, string, *sheets.Grid) {
	t.Helper()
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
	org, who, doc := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := pools.Web.Exec(ctx, `INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Sheet notify test')`, org, "sn-"+org[:8]); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Alice')`, who, org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM sheet_notify_runs WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM principals WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM orgs WHERE id=$1`, org)
	})
	m := &fakeMailer{on: true, refuse: map[string]bool{}}
	g := sheets.New()
	set := func(a, v string) {
		if err := g.Apply(sheets.Op{T: "set", Cells: []sheets.SetCell{{C: a, V: &v}}}); err != nil {
			t.Fatal(err)
		}
	}
	for a, v := range map[string]string{"A1": "Task", "B1": "Status", "A2": "Ship", "B2": "Open", "A3": "Test", "B3": "Done", "A4": "Doc", "B4": "Open"} {
		set(a, v)
	}
	for _, r := range []sheets.NotifyRule{
		{ID: "r1", Name: "Status moves", Range: "B2:B4", To: []string{"lead@example.com"}},
		{ID: "r2", Name: "Task moves", Range: "A2:A4", To: []string{"lead@example.com", "ops@example.com"}},
	} {
		r := r
		if err := g.Apply(sheets.Op{T: "notify", ID: r.ID, Notify: &r}); err != nil {
			t.Fatal(err)
		}
	}
	return New(pools.Web, m, log), m, org + "|" + who, doc, g
}

func commit(t *testing.T, org, who, doc string, old *sheets.Grid, op sheets.Op, apply func(*sheets.Grid)) collab.Commit {
	t.Helper()
	o, _ := json.Marshal(op)
	oldBody := old.String()
	g, err := sheets.Parse(oldBody)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Apply(op); err != nil {
		t.Fatal(err)
	}
	if apply != nil {
		apply(g)
	}
	return collab.Commit{OrgID: org, DocID: doc, Kind: docs.KindSheet, By: who, Title: "Plan", Old: oldBody, New: g.String(), Op: o}
}

func TestSortSendsOneMailPerPersonAndWritesHistory(t *testing.T) {
	s, m, ow, doc, g := fixture(t)
	org, who, _ := strings.Cut(ow, "|")
	op := sheets.Op{T: "sort", Merge: &sheets.Merge{R1: 0, C1: 0, R2: 3, C2: 1}, Header: true, Keys: []sheets.SortKey{{Col: 0}}}
	s.Committed(commit(t, org, who, doc, g, op, nil))
	if len(m.sent) != 2 {
		t.Fatalf("mails %+v", m.sent)
	}
	lead := m.sent[0]
	if lead.to != "lead@example.com" || lead.subject != "Plan: 2 notification rules fired" || !strings.Contains(lead.body, "Alice changed") {
		t.Errorf("lead's mail %+v", lead)
	}
	if m.sent[1].to != "ops@example.com" || m.sent[1].subject != "Plan: Task moves" {
		t.Errorf("ops' mail %+v", m.sent[1])
	}
	runs, err := s.History(context.Background(), org, doc, "", "")
	if err != nil || len(runs) != 2 {
		t.Fatalf("history %v %+v", err, runs)
	}
	for _, r := range runs {
		if r.Status != "successful" || len(r.Recipients) == 0 || r.Cells == "" {
			t.Errorf("run %+v", r)
		}
	}
	if only, _ := s.History(context.Background(), org, doc, "task", ""); len(only) != 1 || only[0].Rule != "Task moves" {
		t.Errorf("filtered history %+v", only)
	}
}

func TestPartialAndFailedStatus(t *testing.T) {
	s, m, ow, doc, g := fixture(t)
	org, who, _ := strings.Cut(ow, "|")
	m.refuse["ops@example.com"] = true
	op := sheets.Op{T: "set", Cells: []sheets.SetCell{{C: "A2", V: ptr("Ship it")}}}
	s.Committed(commit(t, org, who, doc, g, op, nil))
	runs, _ := s.History(context.Background(), org, doc, "Task", "")
	if len(runs) != 1 || runs[0].Status != "partial" || !strings.Contains(runs[0].Detail, "ops@example.com") {
		t.Fatalf("partial run %+v", runs)
	}
	m.on = false
	op = sheets.Op{T: "set", Cells: []sheets.SetCell{{C: "B2", V: ptr("Done")}}}
	s.Committed(commit(t, org, who, doc, g, op, nil))
	failed, _ := s.History(context.Background(), org, doc, "", "failed")
	if len(failed) != 1 || failed[0].Rule != "Status moves" || !strings.Contains(failed[0].Detail, "no email relay") {
		t.Fatalf("failed run %+v", failed)
	}
}

func TestNothingChangedSendsNothing(t *testing.T) {
	s, m, ow, doc, g := fixture(t)
	org, who, _ := strings.Cut(ow, "|")
	op := sheets.Op{T: "set", Cells: []sheets.SetCell{{C: "B2", V: ptr("Open")}, {C: "C9", V: ptr("x")}}}
	s.Committed(commit(t, org, who, doc, g, op, nil))
	if len(m.sent) != 0 {
		t.Errorf("sent %+v", m.sent)
	}
	runs, _ := s.History(context.Background(), org, doc, "", "")
	if len(runs) != 0 {
		t.Errorf("history %+v", runs)
	}
}

func ptr(s string) *string { return &s }

package outofoffice_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/outofoffice"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/reportroll"
)

var ny, _ = time.LoadLocation("America/New_York")

// The Google client reads a Calendar out-of-office event and a Gmail vacation responder, and tells a cancelled event from a live one.
func TestGoogleReadsCalendarAndGmail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "t"})
		case strings.HasSuffix(r.URL.Path, "/events"):
			if r.URL.Query().Get("eventTypes") != "outOfOffice" {
				t.Errorf("events query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"items":[
			 {"status":"confirmed","start":{"dateTime":"2026-12-28T00:00:00-05:00"},"end":{"dateTime":"2026-12-29T00:00:00-05:00"}},
			 {"status":"cancelled","start":{"date":"2026-12-30"},"end":{"date":"2026-12-31"}},
			 {"status":"confirmed","start":{"date":"2027-01-05"},"end":{"date":"2027-01-06"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/vacation"):
			_, _ = w.Write([]byte(`{"enableAutoReply":true,"startTime":"1797915600000","endTime":"1798866000000"}`))
		}
	}))
	defer srv.Close()
	g := &outofoffice.Google{Account: "sa", Sign: func(context.Context, []byte) (string, error) { return "jwt", nil },
		TokenURL: srv.URL + "/token", CalendarBase: srv.URL + "/cal", GmailBase: srv.URL + "/gm"}
	got, err := g.Stretches(context.Background(), "jeff@example.com", time.Now(), time.Now().AddDate(0, 0, 60), ny)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("stretches = %+v, want 2 calendar and 1 gmail", got)
	}
	var gm outofoffice.Stretch
	for _, s := range got {
		if s.Source == "gmail" {
			gm = s
		}
	}
	if gm.Start.UTC().Format("2006-01-02") != "2026-12-22" || gm.End.UTC().Format("2006-01-02") != "2027-01-02" {
		t.Errorf("responder = %v to %v", gm.Start, gm.End)
	}
	// An all-day event is read in the office zone.
	for _, s := range got {
		if s.Source == "calendar" && s.Start.Format("2006-01-02") == "2027-01-05" && s.Start.UTC().Hour() != 5 {
			t.Errorf("all-day event start = %v", s.Start)
		}
	}
}

type fake map[string][]outofoffice.Stretch

func (f fake) Stretches(_ context.Context, email string, _, _ time.Time, _ *time.Location) ([]outofoffice.Stretch, error) {
	return f[email], nil
}

// Somebody marked out of office is excused on the roll call, with the date it ends, and owes again the day after.
func TestOutOfOfficeExcusesTheRollCallAndEnds(t *testing.T) {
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
	org, owner, jeff, sam := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'OOO Test')`, org, "ooo-"+org[:8])
	for i, p := range [][2]string{{owner, "Pat"}, {jeff, "Jeff"}, {sam, "Sam"}} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1, $2, 'user', $3, '2026-01-01'::timestamptz + $4 * interval '1 minute')`, p[0], org, p[1], i)
	}
	// A domain of its own: the database is shared with other tests, whose people must not be read.
	domain := "ooo-" + org[:8] + ".test"
	for id, em := range map[string]string{jeff: "jeff@" + domain, sam: "sam@" + domain} {
		exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash, must_change_password) VALUES ($1, $2, $3, 'x', false)`, id, org, em)
	}
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM out_of_office WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	// A responder from midnight 22 December to midnight 2 January: the last day out is 1 January.
	svc := outofoffice.New(pools.Web, fake{"jeff@" + domain: {{Source: "gmail",
		Start: time.Date(2026, 12, 22, 0, 0, 0, 0, ny), End: time.Date(2027, 1, 2, 0, 0, 0, 0, ny)}}}, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	res, err := svc.Sync(ctx, domain, time.Date(2026, 12, 22, 9, 0, 0, 0, ny), ny)
	if err != nil || res.People != 2 || res.Stretches != 1 || res.Failed != 0 {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	until, out, err := svc.Out(ctx, jeff, "2026-12-23", ny)
	if err != nil || !out || until != "2027-01-01" {
		t.Fatalf("out = %q %v %v, want out until 2027-01-01", until, out, err)
	}
	if _, out, _ := svc.Out(ctx, jeff, "2027-01-02", ny); out {
		t.Error("out on the day after the responder ends")
	}
	if _, out, _ := svc.Out(ctx, sam, "2026-12-23", ny); out {
		t.Error("somebody with no mark is out")
	}

	roll := reportroll.New(pools.Web, auth.New(pools.Web, authz.New(pools.Web), false))
	r, err := roll.ForDay(ctx, org, owner, "2026-12-23", "", ny)
	if err != nil {
		t.Fatal(err)
	}
	var away, missing []reportroll.Person
	for _, d := range r.Departments {
		away, missing = append(away, d.Away...), append(missing, d.Missing...)
	}
	if len(away) != 1 || away[0].Name != "Jeff" || away[0].OutUntil != "2027-01-01" {
		t.Errorf("away = %+v", away)
	}
	for _, m := range missing {
		if m.Name == "Jeff" {
			t.Errorf("Jeff is out of office and still owes a report")
		}
	}
	back, _ := roll.ForDay(ctx, org, owner, "2027-01-04", "", ny)
	var owes bool
	for _, d := range back.Departments {
		for _, m := range d.Missing {
			owes = owes || m.Name == "Jeff"
		}
	}
	if !owes {
		t.Errorf("Jeff owes again on 2027-01-04")
	}
	// A failed read keeps what the person had.
	svc2 := outofoffice.New(pools.Web, failing{}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	if res, _ := svc2.Sync(ctx, domain, time.Date(2026, 12, 22, 9, 0, 0, 0, ny), ny); res.Failed != 2 {
		t.Errorf("failed = %d", res.Failed)
	}
	if _, out, _ := svc.Out(ctx, jeff, "2026-12-23", ny); !out {
		t.Error("a failed read wiped Jeff's mark")
	}
}

type failing struct{}

func (failing) Stretches(context.Context, string, time.Time, time.Time, *time.Location) ([]outofoffice.Stretch, error) {
	return nil, context.DeadlineExceeded
}

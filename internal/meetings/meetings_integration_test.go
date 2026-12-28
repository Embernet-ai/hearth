package meetings_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/meetings"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func TestAMeetingIsStartedOnceJoinedByTokenRecordedAndEnded(t *testing.T) {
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
	org, host, guest, ev := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Meetings Test')`, org, "mt-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Host'), ($3,$2,'user','Guest')`, host, org, guest)
	exec(`INSERT INTO calendar_events (id, org_id, principal_id, title, starts_at, ends_at, created_by) VALUES ($1,$2,$3,'Weekly',now(),now()+interval '1 hour',$3)`, ev, org, host)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM meetings WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})

	var paths []string
	lk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, _ = w.Write([]byte(`{"egressId":"EG_9"}`))
	}))
	defer lk.Close()
	cfg := meetings.Config{URL: "wss://meet.example.com", APIURL: lk.URL, APIKey: "APIkey", APISecret: strings.Repeat("k", 40), DialIn: "+1 555 0100"}
	s := meetings.New(pools.Web, cfg, nil)

	m, err := s.Start(ctx, org, host, meetings.StartParams{EventID: ev})
	if err != nil || m.Title != "Weekly" || m.Pin == "" {
		t.Fatalf("start = %+v, %v", m, err)
	}
	again, err := s.Start(ctx, org, host, meetings.StartParams{EventID: ev})
	if err != nil || again.ID != m.ID {
		t.Fatalf("a second start on the same event joins the first: %+v, %v", again, err)
	}
	if _, err := s.Start(ctx, org, guest, meetings.StartParams{EventID: uuid.NewString()}); !errors.Is(err, meetings.ErrNotFound) {
		t.Fatalf("an event that is not there: %v", err)
	}

	j, err := s.Join(ctx, org, guest, "Guest", m.ID)
	if err != nil || j.Host || j.URL != cfg.URL {
		t.Fatalf("guest join = %+v, %v", j, err)
	}
	c, err := cfg.Verify(j.Token, time.Now())
	if err != nil || c["sub"] != guest || c["video"].(map[string]any)["room"] != m.Room {
		t.Fatalf("guest token = %v, %v", c, err)
	}
	if jh, _ := s.Join(ctx, org, host, "Host", m.ID); !jh.Host {
		t.Fatal("the starter is the host")
	}
	if err := s.StartRecording(ctx, org, guest, m.ID); !errors.Is(err, meetings.ErrInvalid) {
		t.Fatalf("only the starter records: %v", err)
	}
	if err := s.StartRecording(ctx, org, host, m.ID); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := s.End(ctx, org, guest, m.ID); !errors.Is(err, meetings.ErrInvalid) {
		t.Fatalf("only the starter ends it: %v", err)
	}
	if err := s.End(ctx, org, host, m.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if _, err := s.Join(ctx, org, guest, "Guest", m.ID); !errors.Is(err, meetings.ErrNotFound) {
		t.Fatalf("an ended meeting cannot be joined: %v", err)
	}
	recent, _ := s.Recent(ctx, org, host)
	if len(recent) != 1 || recent[0].RecordingFile == "" {
		t.Fatalf("recent = %+v", recent)
	}
	if len(paths) == 0 {
		t.Fatal("the meetings server was never called")
	}
}

func TestAnEmptyRoomEndsItsMeetingAndAnAdminEndsAnyMeeting(t *testing.T) {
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
	org, host, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Sweep Test')`, org, "sw-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Host'), ($3,$2,'user','Other')`, host, org, other)
	t.Cleanup(func() { _, _ = pools.Web.Exec(context.Background(), `DELETE FROM meetings WHERE org_id=$1`, org) })

	people := 1 // what the fake server reports in every room
	lk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ListParticipants") {
			if people == 0 {
				http.Error(w, `{"code":"not_found","msg":"room does not exist"}`, http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{"participants":[{"identity":"a"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer lk.Close()
	cfg := meetings.Config{URL: "wss://meet.example.com", APIURL: lk.URL, APIKey: "APIkey", APISecret: strings.Repeat("k", 40)}
	s := meetings.New(pools.Web, cfg, nil)
	m1, err := s.Start(ctx, org, host, meetings.StartParams{Title: "stays"})
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE meetings SET started_at = now() - interval '1 hour' WHERE id=$1`, m1.ID)
	if n, err := s.Sweep(ctx, time.Minute); err != nil || n != 0 {
		t.Fatalf("a room with somebody in it stays: %d, %v", n, err)
	}
	people = 0
	if n, _ := s.Sweep(ctx, 0); n != 1 {
		t.Fatalf("an empty room ends its meeting: %d", n)
	}
	if open, _ := s.Open(ctx, org, host); len(open) != 0 {
		t.Fatalf("still open: %+v", open)
	}
	people = 1
	m2, _ := s.Start(ctx, org, host, meetings.StartParams{Title: "admin ends"})
	if err := s.End(ctx, org, other, m2.ID); !errors.Is(err, meetings.ErrInvalid) {
		t.Fatalf("another person cannot end it: %v", err)
	}
	if err := s.EndAsAdmin(ctx, org, other, m2.ID); err != nil {
		t.Fatalf("an admin ends any meeting: %v", err)
	}
	if open, _ := s.Open(ctx, org, host); len(open) != 0 {
		t.Fatalf("still open after the admin ended it: %+v", open)
	}
}

// A store reviewer account is outside the company: the open meetings it lists are the ones it started, never the company's huddles and
// calls. An ordinary account lists them all.
func TestAReviewerListsOnlyItsOwnMeetings(t *testing.T) {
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
	org, staff, outside := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Meetings Reach Test')`, org, "mr-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Staff')`, staff, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name, reviewer) VALUES ($1,$2,'user','Outside',true)`, outside, org)
	exec(`INSERT INTO meetings (id, org_id, title, room, started_by) VALUES ($1,$2,'Company huddle',$3,$4), ($5,$2,'Review demo',$6,$7)`,
		uuid.NewString(), org, "room-"+uuid.NewString(), staff, uuid.NewString(), "room-"+uuid.NewString(), outside)
	t.Cleanup(func() { _, _ = pools.Web.Exec(context.Background(), `DELETE FROM meetings WHERE org_id=$1`, org) })
	cfg := meetings.Config{URL: "wss://meet.example.com", APIURL: "http://127.0.0.1:1", APIKey: "APIkey", APISecret: strings.Repeat("k", 40)}
	s := meetings.New(pools.Web, cfg, nil)

	titles := func(who string) []string {
		t.Helper()
		ms, err := s.Open(ctx, org, who)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range ms {
			out = append(out, m.Title)
		}
		return out
	}
	if got := titles(outside); len(got) != 1 || got[0] != "Review demo" {
		t.Errorf("the reviewer lists %v, want only its own meeting", got)
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name, contractor) VALUES ($1,$2,'user','Contractor',true)`, uuid.NewString(), org)
	var cid string
	if err := pools.Web.QueryRow(ctx, `SELECT id::text FROM principals WHERE org_id=$1 AND contractor`, org).Scan(&cid); err != nil {
		t.Fatal(err)
	}
	if got := titles(cid); len(got) != 2 {
		t.Errorf("a contractor lists %v, want both as before", got)
	}
	if got := titles(staff); len(got) != 2 {
		t.Errorf("an ordinary account lists %v, want both", got)
	}
}

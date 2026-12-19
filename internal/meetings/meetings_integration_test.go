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

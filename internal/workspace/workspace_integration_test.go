package workspace_test

// The workspace suite against a real Postgres: retention that a legal hold stops, the eDiscovery search, the usage report, the
// device list, booking that never gives one slot to two people, and the wiki's revisions.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/workspace"
)

type admins map[string]bool

func (a admins) IsAdmin(_ context.Context, _, who string) (bool, error) { return a[who], nil }

type blocker struct{ bad string }

func (b blocker) CheckEmails(_ context.Context, _ string, addrs ...string) error {
	for _, a := range addrs {
		if a == b.bad {
			return errors.New("Blocked: " + a + " is on the block list")
		}
	}
	return nil
}

type fx struct {
	svc            *workspace.Service
	pools          *pg.Pools
	org            string
	eric, sam, lee string
}

func setup(t *testing.T) *fx {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	f := &fx{pools: pools, org: uuid.NewString(), eric: uuid.NewString(), sam: uuid.NewString(), lee: uuid.NewString()}
	f.svc = workspace.New(pools.Web, admins{f.eric: true}, blocker{bad: "bad@evil.example"})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Workspace Test')`, f.org, "ws-"+f.org[:8])
	for id, n := range map[string]string{f.eric: "Eric", f.sam: "Sam", f.lee: "Lee"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, f.org, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM bookings WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`, `DELETE FROM booking_pages WHERE org_id=$1`,
			`DELETE FROM booking_resources WHERE org_id=$1`, `DELETE FROM wiki_pages WHERE org_id=$1`,
			`DELETE FROM retention_archived WHERE org_id=$1`, `DELETE FROM matters WHERE org_id=$1`, `DELETE FROM email_messages WHERE org_id=$1`, `DELETE FROM entity_links WHERE org_id=$1`, `DELETE FROM retention_policies WHERE org_id=$1`, `DELETE FROM legal_holds WHERE org_id=$1`,
			`DELETE FROM messages WHERE org_id=$1`, `DELETE FROM channels WHERE org_id=$1`, `DELETE FROM files WHERE org_id=$1`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`, `DELETE FROM sessions WHERE org_id=$1`, `DELETE FROM push_subscriptions WHERE org_id=$1`,
			`SELECT audit_purge_org($1)`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = pools.Web.Exec(context.Background(), q, f.org)
		}
	})
	return f
}

func (f *fx) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pools.Web.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fx) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pools.Web.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fx) audits(t *testing.T, action string) int {
	return f.count(t, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action=$2`, f.org, action)
}

// channel and old messages: two by Sam and one by Lee, all 400 days old, plus a new one.
func (f *fx) seedMessages(t *testing.T) string {
	ch := uuid.NewString()
	f.exec(t, `INSERT INTO channels (id, org_id, slug, name, visibility, created_by) VALUES ($1,$2,$4,'general','public',$3)`, ch, f.org, f.eric, "g-"+ch[:8])
	old := time.Now().AddDate(0, 0, -400)
	for _, a := range []string{f.sam, f.sam, f.lee} {
		f.exec(t, `INSERT INTO messages (id, org_id, channel_id, author_id, body, created_at) VALUES ($1,$2,$3,$4,'quarterly forecast notes',$5)`, uuid.NewString(), f.org, ch, a, old)
	}
	f.exec(t, `INSERT INTO messages (id, org_id, channel_id, author_id, body) VALUES ($1,$2,$3,$4,'fresh forecast')`, uuid.NewString(), f.org, ch, f.sam)
	return ch
}

func TestRetentionSweepHoldAndRestore(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.seedMessages(t)

	if _, err := f.svc.SetPolicy(ctx, f.org, f.sam, "messages", 365, true); !errors.Is(err, workspace.ErrNotAdmin) {
		t.Fatalf("a non-admin set a policy: %v", err)
	}
	if _, err := f.svc.SetPolicy(ctx, f.org, f.eric, "messages", 0, true); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("0 days was accepted: %v", err)
	}
	if _, err := f.svc.SetPolicy(ctx, f.org, f.eric, "messages", 365, true); err != nil {
		t.Fatal(err)
	}
	// Changing it keeps one policy per scope.
	if _, err := f.svc.SetPolicy(ctx, f.org, f.eric, "messages", 300, true); err != nil {
		t.Fatal(err)
	}
	if ps, _ := f.svc.Policies(ctx, f.org); len(ps) != 1 || ps[0].Days != 300 {
		t.Fatalf("policies = %+v", ps)
	}

	// A hold on Sam keeps Sam's old messages; Lee's is archived.
	h, err := f.svc.PlaceHold(ctx, f.org, f.eric, workspace.HoldInput{Name: "Forecast matter", Custodians: []string{f.sam}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PlaceHold(ctx, f.org, f.sam, workspace.HoldInput{Name: "x"}); !errors.Is(err, workspace.ErrNotAdmin) {
		t.Fatalf("a non-admin placed a hold: %v", err)
	}
	got, err := f.svc.Sweep(ctx, f.org)
	if err != nil {
		t.Fatal(err)
	}
	if got["messages"] != 1 {
		t.Fatalf("swept %v, want 1 (only Lee's, Sam is on hold)", got)
	}
	if n := f.count(t, `SELECT count(*) FROM messages WHERE org_id=$1 AND deleted_at IS NOT NULL AND author_id=$2`, f.org, f.sam); n != 0 {
		t.Fatalf("a held message was archived: %d", n)
	}

	// Release the hold and Sam's two old messages go; the fresh one stays.
	if err := f.svc.ReleaseHold(ctx, f.org, f.eric, h.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.Sweep(ctx, f.org)
	if got["messages"] != 2 {
		t.Fatalf("after release swept %v, want 2", got)
	}
	if n := f.count(t, `SELECT count(*) FROM messages WHERE org_id=$1 AND deleted_at IS NULL`, f.org); n != 1 {
		t.Fatalf("live messages = %d, want the fresh one", n)
	}

	// eDiscovery still finds the swept ones, marked archived, and the search is audited.
	hits, err := f.svc.Discover(ctx, f.org, f.eric, workspace.DiscoveryQuery{Term: "forecast"})
	if err != nil || len(hits) != 4 {
		t.Fatalf("hits = %d err %v, want 4 (three swept and the fresh one)", len(hits), err)
	}
	archived := 0
	for _, h := range hits {
		if h.Archived {
			archived++
		}
	}
	if archived != 3 {
		t.Fatalf("archived hits = %d", archived)
	}
	if _, err := f.svc.Discover(ctx, f.org, f.sam, workspace.DiscoveryQuery{Term: "forecast"}); !errors.Is(err, workspace.ErrNotAdmin) {
		t.Fatalf("a non-admin searched: %v", err)
	}
	if f.audits(t, "ediscovery.search") != 1 || f.audits(t, "retention.sweep") != 2 || f.audits(t, "legalhold.place") != 1 || f.audits(t, "legalhold.release") != 1 {
		t.Fatalf("audit rows missing")
	}
	var csv strings.Builder
	if err := workspace.WriteDiscoveryCSV(&csv, hits); err != nil || !strings.Contains(csv.String(), "quarterly forecast notes") {
		t.Fatalf("csv: %v %q", err, csv.String())
	}

	// Restore puts back exactly what retention archived.
	n, err := f.svc.RestoreSwept(ctx, f.org, f.eric, "messages")
	if err != nil || n != 3 {
		t.Fatalf("restored %d err %v, want 3", n, err)
	}
	if n := f.count(t, `SELECT count(*) FROM messages WHERE org_id=$1 AND deleted_at IS NULL`, f.org); n != 4 {
		t.Fatalf("live after restore = %d", n)
	}
	if c, _ := f.svc.SweptCount(ctx, f.org); c["messages"] != 0 {
		t.Fatalf("swept count = %v", c)
	}
}

func TestRetentionSkipsADisabledPolicyAndAnOrgWideHold(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.seedMessages(t)
	if _, err := f.svc.SetPolicy(ctx, f.org, f.eric, "messages", 30, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Sweep(ctx, f.org); got["messages"] != 0 {
		t.Fatalf("a disabled policy swept %v", got)
	}
	if _, err := f.svc.SetPolicy(ctx, f.org, f.eric, "messages", 30, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PlaceHold(ctx, f.org, f.eric, workspace.HoldInput{Name: "Everything"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Sweep(ctx, f.org); got["messages"] != 0 {
		t.Fatalf("an org-wide hold still let %v go", got)
	}
}

func TestUsageAndDevices(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.seedMessages(t)
	f.exec(t, `INSERT INTO sessions (id, principal_id, org_id, expires_at, user_agent, ip) VALUES ($1,$2,$3,now()+interval '1 day','Firefox on Linux','10.0.0.5')`,
		make32(1), f.sam, f.org)
	f.exec(t, `INSERT INTO sessions (id, principal_id, org_id, expires_at, user_agent) VALUES ($1,$2,$3,now()+interval '1 day','Safari on iPhone')`, make32(2), f.lee, f.org)

	rows, tot, err := f.svc.Usage(ctx, f.org, f.eric, time.Now().AddDate(-2, 0, 0), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]workspace.UsageRow{}
	for _, r := range rows {
		by[r.Name] = r
	}
	if by["Sam"].Messages != 3 || by["Lee"].Messages != 1 || by["Eric"].Messages != 0 || by["Sam"].Devices != 1 {
		t.Fatalf("usage = %+v", by)
	}
	if tot.People != 3 || tot.ActivePeople != 2 || tot.Messages != 4 {
		t.Fatalf("totals = %+v", tot)
	}
	if _, _, err := f.svc.Usage(ctx, f.org, f.sam, time.Now().AddDate(0, -1, 0), time.Now()); !errors.Is(err, workspace.ErrNotAdmin) {
		t.Fatalf("a non-admin read usage: %v", err)
	}

	all, err := f.svc.Devices(ctx, f.org, f.eric)
	if err != nil || len(all) != 2 {
		t.Fatalf("admin devices = %d %v", len(all), err)
	}
	mine, _ := f.svc.Devices(ctx, f.org, f.sam)
	if len(mine) != 1 || mine[0].Person != "Sam" {
		t.Fatalf("Sam sees %+v", mine)
	}
	var leeDev string
	for _, d := range all {
		if d.Person == "Lee" {
			leeDev = d.ID
		}
	}
	if err := f.svc.RevokeDevice(ctx, f.org, f.sam, leeDev); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("Sam revoked Lee's device: %v", err)
	}
	if err := f.svc.RevokeDevice(ctx, f.org, f.eric, leeDev); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM sessions WHERE org_id=$1`, f.org); n != 1 {
		t.Fatalf("sessions left = %d", n)
	}
	if f.audits(t, "device.revoke") != 1 {
		t.Fatal("revoke not audited")
	}
}

func make32(b byte) []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = b
	}
	return out
}

func TestRoomsNeverDoubleBook(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.AddResource(ctx, f.org, f.sam, workspace.Resource{Name: "Board room"}); !errors.Is(err, workspace.ErrNotAdmin) {
		t.Fatalf("a non-admin added a room: %v", err)
	}
	r, err := f.svc.AddResource(ctx, f.org, f.eric, workspace.Resource{Name: "Board room", Capacity: 12})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AddResource(ctx, f.org, f.eric, workspace.Resource{Name: "board room"}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("a duplicate room name: %v", err)
	}
	st := time.Now().Add(48 * time.Hour).Truncate(time.Hour)
	b, err := f.svc.BookResource(ctx, f.org, f.sam, r.ID, "Planning", st, st.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.BookResource(ctx, f.org, f.lee, r.ID, "Overlap", st.Add(30*time.Minute), st.Add(90*time.Minute)); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("an overlap was booked: %v", err)
	}
	if _, err := f.svc.BookResource(ctx, f.org, f.lee, r.ID, "Next", st.Add(time.Hour), st.Add(2*time.Hour)); err != nil {
		t.Fatalf("back to back refused: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM calendar_events WHERE org_id=$1 AND principal_id=$2`, f.org, f.sam); n != 1 {
		t.Fatalf("booker's calendar events = %d", n)
	}
	// Only the booker or an admin cancels.
	if err := f.svc.CancelBooking(ctx, f.org, f.lee, b.ID); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("Lee cancelled Sam's booking: %v", err)
	}
	if err := f.svc.CancelBooking(ctx, f.org, f.sam, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.BookResource(ctx, f.org, f.lee, r.ID, "Now free", st, st.Add(time.Hour)); err != nil {
		t.Fatalf("a cancelled slot was not free: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM calendar_events WHERE org_id=$1 AND principal_id=$2`, f.org, f.sam); n != 0 {
		t.Fatal("the cancelled booking's calendar event stayed")
	}
	// Archive then restore a room.
	if err := f.svc.SetResourceArchived(ctx, f.org, f.eric, r.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.BookResource(ctx, f.org, f.sam, r.ID, "x", st.Add(5*time.Hour), st.Add(6*time.Hour)); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("an archived room was booked: %v", err)
	}
	if err := f.svc.SetResourceArchived(ctx, f.org, f.eric, r.ID, false); err != nil {
		t.Fatal(err)
	}
}

func TestPublicBookingPage(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	slug := "lee-" + f.org[:6]
	p, err := f.svc.CreatePage(ctx, f.org, f.lee, workspace.BookingPage{Slug: slug, Title: "Talk to Lee", Minutes: 30, TZ: "America/New_York", Weekdays: []int32{0, 1, 2, 3, 4, 5, 6}, StartMin: 540, EndMin: 720})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreatePage(ctx, f.org, f.sam, workspace.BookingPage{Slug: slug, Title: "dup"}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("a duplicate address: %v", err)
	}
	if _, err := f.svc.CreatePage(ctx, f.org, f.sam, workspace.BookingPage{Slug: "A!", Title: "bad"}); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("a bad address: %v", err)
	}
	pub, org, err := f.svc.PublicPage(ctx, slug)
	if err != nil || org != f.org || pub.ID != p.ID {
		t.Fatalf("public page: %v", err)
	}
	now := time.Now()
	slots, err := f.svc.Slots(ctx, pub, org, now)
	if err != nil || len(slots) < 6 {
		t.Fatalf("slots = %d %v", len(slots), err)
	}
	loc, _ := time.LoadLocation("America/New_York")
	for _, s := range slots {
		l := s.Starts.In(loc)
		if m := l.Hour()*60 + l.Minute(); m < 540 || m+30 > 720 {
			t.Fatalf("slot outside hours: %v", l)
		}
		if s.Starts.Before(now.Add(time.Hour)) {
			t.Fatalf("slot without notice: %v", s.Starts)
		}
	}
	first := slots[0]
	b, err := f.svc.BookSlot(ctx, slug, first.Starts, "Pat Guest", "pat@guest.example", now)
	if err != nil {
		t.Fatal(err)
	}
	// The same slot is gone, for the next guest and for the host's own calendar.
	if _, err := f.svc.BookSlot(ctx, slug, first.Starts, "Second", "two@guest.example", now); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("a slot was booked twice: %v", err)
	}
	after, _ := f.svc.Slots(ctx, pub, org, now)
	for _, s := range after {
		if s.Starts.Equal(first.Starts) {
			t.Fatal("the booked slot is still offered")
		}
	}
	if n := f.count(t, `SELECT count(*) FROM calendar_events WHERE org_id=$1 AND principal_id=$2`, f.org, f.lee); n != 1 {
		t.Fatalf("host calendar events = %d", n)
	}
	// A time the page never offered is refused, and so is a blocked guest.
	if _, err := f.svc.BookSlot(ctx, slug, first.Starts.Add(7*time.Minute), "Odd", "odd@guest.example", now); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("an unoffered time was booked: %v", err)
	}
	if _, err := f.svc.BookSlot(ctx, slug, after[0].Starts, "Bad", "bad@evil.example", now); err == nil || !strings.Contains(err.Error(), "Blocked") {
		t.Fatalf("a blocked guest booked: %v", err)
	}
	if _, err := f.svc.BookSlot(ctx, slug, after[0].Starts, "", "x", now); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("no name: %v", err)
	}
	// The guest cancels with their link, and the slot comes back.
	if err := f.svc.CancelByToken(ctx, b.CancelToken); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.CancelByToken(ctx, b.CancelToken); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("cancelled twice: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM calendar_events WHERE org_id=$1 AND principal_id=$2`, f.org, f.lee); n != 0 {
		t.Fatal("the host's calendar kept the cancelled booking")
	}
	// An archived page stops answering and comes back on restore.
	if err := f.svc.SetPageArchived(ctx, f.org, f.sam, p.ID, true); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("Sam archived Lee's page: %v", err)
	}
	if err := f.svc.SetPageArchived(ctx, f.org, f.lee, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.PublicPage(ctx, slug); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("an archived page answered: %v", err)
	}
	if err := f.svc.SetPageArchived(ctx, f.org, f.lee, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.PublicPage(ctx, slug); err != nil {
		t.Fatal(err)
	}
}

func TestBookingRespectsTheHostsCalendar(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	slug := "sam-" + f.org[:6]
	p, err := f.svc.CreatePage(ctx, f.org, f.sam, workspace.BookingPage{Slug: slug, Title: "Sam", TZ: "UTC", Weekdays: []int32{0, 1, 2, 3, 4, 5, 6}, StartMin: 0, EndMin: 1440})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	slots, _ := f.svc.Slots(ctx, p, f.org, now)
	if len(slots) == 0 {
		t.Fatal("no slots")
	}
	s := slots[0]
	f.exec(t, `INSERT INTO calendar_events (id, org_id, principal_id, title, starts_at, ends_at, created_by) VALUES ($1,$2,$3,'Dentist',$4,$5,$3)`,
		uuid.NewString(), f.org, f.sam, s.Starts, s.Ends)
	after, _ := f.svc.Slots(ctx, p, f.org, now)
	for _, x := range after {
		if x.Starts.Equal(s.Starts) {
			t.Fatal("a slot over the host's own event was offered")
		}
	}
	if _, err := f.svc.BookSlot(ctx, slug, s.Starts, "Late", "late@guest.example", now); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("booked over an event: %v", err)
	}
}

func TestWikiRevisionsAndTree(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	home, err := f.svc.CreateWikiPage(ctx, f.org, f.sam, workspace.WikiInput{Title: "Handbook", Body: "# Welcome"})
	if err != nil || home.Slug != "handbook" || home.Version != 1 {
		t.Fatalf("create: %+v %v", home, err)
	}
	if _, err := f.svc.CreateWikiPage(ctx, f.org, f.lee, workspace.WikiInput{Title: "Handbook"}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("duplicate slug: %v", err)
	}
	kid, err := f.svc.CreateWikiPage(ctx, f.org, f.lee, workspace.WikiInput{Title: "Leave policy", ParentID: home.ID, Body: "20 days"})
	if err != nil {
		t.Fatal(err)
	}
	// No cycles: the handbook cannot go under its own child.
	if _, err := f.svc.UpdateWikiPage(ctx, f.org, f.sam, home.ID, 1, workspace.WikiInput{Title: "Handbook", ParentID: kid.ID}); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("a cycle was allowed: %v", err)
	}
	up, err := f.svc.UpdateWikiPage(ctx, f.org, f.sam, home.ID, 1, workspace.WikiInput{Title: "Handbook", Body: "# Welcome\nNew", Published: true})
	if err != nil || up.Version != 2 || !up.Published {
		t.Fatalf("update: %+v %v", up, err)
	}
	// A stale save is refused rather than overwriting.
	if _, err := f.svc.UpdateWikiPage(ctx, f.org, f.lee, home.ID, 1, workspace.WikiInput{Title: "Handbook", Body: "lost"}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("a stale save went through: %v", err)
	}
	h, _ := f.svc.WikiHistory(ctx, f.org, home.ID)
	if len(h) != 2 || h[0].Version != 2 || h[1].Body != "# Welcome" {
		t.Fatalf("history = %+v", h)
	}
	// The public site serves a published page and nothing else.
	if _, err := f.svc.PublishedWikiPage(ctx, home.ID); err != nil {
		t.Fatalf("published page: %v", err)
	}
	if _, err := f.svc.PublishedWikiPage(ctx, kid.ID); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("an unpublished page was public: %v", err)
	}
	if err := f.svc.SetWikiArchived(ctx, f.org, f.sam, home.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PublishedWikiPage(ctx, home.ID); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("an archived page was public: %v", err)
	}
	if tree, _ := f.svc.WikiTree(ctx, f.org, false); len(tree) != 1 {
		t.Fatalf("tree = %d", len(tree))
	}
	if err := f.svc.SetWikiArchived(ctx, f.org, f.sam, home.ID, false); err != nil {
		t.Fatal(err)
	}
	if tree, _ := f.svc.WikiTree(ctx, f.org, false); len(tree) != 2 {
		t.Fatalf("tree after restore = %d", len(tree))
	}
	if workspace.Slugify("  Q3: Plan & Budget!  ") != "q3-plan-budget" {
		t.Fatal("slugify")
	}
}

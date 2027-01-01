package dav_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"
	"github.com/emersion/go-webdav/carddav"
	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/dav"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

type fx struct {
	srv         *httptest.Server
	pw          *dav.Passwords
	org         string
	alice, bob  string
	user, token string
	cal         *calendar.Service
	pools       *pg.Pools
	store       calendar.Store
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
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	f := &fx{org: uuid.NewString(), alice: uuid.NewString(), bob: uuid.NewString(), pools: pools}
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Dav Test')`, f.org, "dav-"+f.org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Alice')`, f.alice, f.org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Bob')`, f.bob, f.org)

	az := authz.New(pools.Web)
	f.cal = calendar.New(pools.Web)
	f.store = calendar.WithSeries(f.cal, calendar.NewSeries(pools.Web, nil))
	f.pw = dav.NewPasswords(pools.Web)
	s := dav.New(pools.Web, f.pw, f.store, f.cal, crm.New(pools.Web, az), az, log)
	mux := http.NewServeMux()
	s.Register(mux)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	if f.user, f.token, err = f.pw.Issue(ctx, f.org, f.alice, "test phone"); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fx) client(user, secret string) webdav.HTTPClient {
	return webdav.HTTPClientWithBasicAuth(nil, user, secret)
}

func eventFile(uid, title string, start time.Time) *ical.Calendar {
	c := ical.NewCalendar()
	c.Props.SetText(ical.PropVersion, "2.0")
	c.Props.SetText(ical.PropProductID, "-//test//EN")
	e := ical.NewEvent()
	e.Props.SetText(ical.PropUID, uid)
	e.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	e.Props.SetDateTime(ical.PropDateTimeStart, start.UTC())
	e.Props.SetDateTime(ical.PropDateTimeEnd, start.Add(time.Hour).UTC())
	e.Props.SetText(ical.PropSummary, title)
	e.Props.SetText(ical.PropLocation, "Bay 4")
	c.Children = append(c.Children, e.Component)
	return c
}

// A real CalDAV client finds the calendar, adds an event, reads it back, moves it, and removes it, as a phone does.
func TestACalDAVClientReadsAndWritesTheCalendar(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c, err := caldav.NewClient(f.client(f.user, f.token), f.srv.URL+dav.CalPrefix+"/")
	if err != nil {
		t.Fatal(err)
	}
	principal, err := c.FindCurrentUserPrincipal(ctx)
	if err != nil {
		t.Fatalf("principal: %v", err)
	}
	home, err := c.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		t.Fatalf("home set: %v", err)
	}
	cals, err := c.FindCalendars(ctx, home)
	if err != nil || len(cals) == 0 {
		t.Fatalf("calendars: %v %v", cals, err)
	}
	mine := cals[0].Path

	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	obj, err := c.PutCalendarObject(ctx, mine+"phone-made.ics", eventFile("phone-uid-1", "Line walk", start), nil)
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	if !strings.HasSuffix(obj.Path, "phone-made.ics") {
		t.Fatalf("the app's own name was not kept: %s", obj.Path)
	}

	// The event is on the calendar the web pages read.
	es, err := f.cal.Between(ctx, f.org, f.alice, start.Add(-time.Hour), start.Add(2*time.Hour))
	if err != nil || len(es) != 1 || es[0].Title != "Line walk" || es[0].Place != "Bay 4" {
		t.Fatalf("the event did not reach Hearth: %+v %v", es, err)
	}

	// Read back under the name the app chose, with the id it chose.
	got, err := c.GetCalendarObject(ctx, mine+"phone-made.ics")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	ev := got.Data.Events()
	if len(ev) != 1 {
		t.Fatalf("events in file: %d", len(ev))
	}
	if uid, _ := ev[0].Props.Text(ical.PropUID); uid != "phone-uid-1" {
		t.Fatalf("uid changed: %s", uid)
	}

	// A query for the window finds it. The client writes the time as it holds it, so it is given in UTC.
	hits, err := c.QueryCalendar(ctx, mine, &caldav.CalendarQuery{CompRequest: caldav.CalendarCompRequest{Name: "VCALENDAR", AllProps: true, AllComps: true}, CompFilter: caldav.CompFilter{Name: "VCALENDAR",
		Comps: []caldav.CompFilter{{Name: "VEVENT", Start: start.Add(-time.Hour).UTC(), End: start.Add(2 * time.Hour).UTC()}}}})
	if err != nil || len(hits) != 1 {
		t.Fatalf("query: %d %v", len(hits), err)
	}

	// Moving it keeps the app's name and changes the event.
	if _, err := c.PutCalendarObject(ctx, mine+"phone-made.ics", eventFile("phone-uid-1", "Line walk, moved", start.Add(3*time.Hour)), nil); err != nil {
		t.Fatalf("update: %v", err)
	}
	es, _ = f.cal.Between(ctx, f.org, f.alice, start.Add(-time.Hour), start.Add(5*time.Hour))
	if len(es) != 1 || es[0].Title != "Line walk, moved" {
		t.Fatalf("the move left %+v", es)
	}

	// Remove it.
	if err := c.RemoveAll(ctx, mine+"phone-made.ics", nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if es, _ = f.cal.Between(ctx, f.org, f.alice, start.Add(-time.Hour), start.Add(5*time.Hour)); len(es) != 0 {
		t.Fatalf("still on the calendar: %+v", es)
	}
}

// Only the right app password gets in, and one person's app never sees another's calendar.
func TestWrongPasswordIsRefusedAndPeopleStayApart(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	req, _ := http.NewRequest("PROPFIND", f.srv.URL+dav.CalPrefix+"/", nil)
	if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no login: %v %v", r, err)
	}
	req.SetBasicAuth(f.user, "not-the-secret")
	if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong secret: %v %v", r, err)
	}

	start := time.Now().Add(24 * time.Hour)
	if _, err := f.cal.Create(ctx, f.org, f.bob, calendar.Params{Title: "Bob private", StartsAt: start, EndsAt: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	c, _ := caldav.NewClient(f.client(f.user, f.token), f.srv.URL+dav.CalPrefix+"/")
	hits, err := c.QueryCalendar(ctx, dav.CalPrefix+"/me/calendars/mine/", &caldav.CalendarQuery{CompRequest: caldav.CalendarCompRequest{Name: "VCALENDAR", AllProps: true, AllComps: true}, CompFilter: caldav.CompFilter{Name: "VCALENDAR", Comps: []caldav.CompFilter{{Name: "VEVENT"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		for _, e := range h.Data.Events() {
			if s, _ := e.Props.Text(ical.PropSummary); s == "Bob private" {
				t.Fatal("Alice's app saw Bob's event")
			}
		}
	}

	// Revoking ends the login at once.
	list, _ := f.pw.List(ctx, f.alice)
	if len(list) != 1 {
		t.Fatalf("passwords: %+v", list)
	}
	if err := f.pw.Revoke(ctx, f.bob, list[0].ID); err != nil { // not hers to end
		t.Fatal(err)
	}
	if _, _, err := f.pw.Authenticate(ctx, f.user, f.token); err != nil {
		t.Fatalf("another person ended Alice's login: %v", err)
	}
	if err := f.pw.Revoke(ctx, f.alice, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.pw.Authenticate(ctx, f.user, f.token); err == nil {
		t.Fatal("a revoked app password still signs in")
	}
}

// A real CardDAV client adds, reads, changes and removes a contact.
func TestACardDAVClientReadsAndWritesContacts(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c, err := carddav.NewClient(f.client(f.user, f.token), f.srv.URL+dav.CardPrefix+"/")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.HasSupport(ctx); err != nil {
		t.Fatalf("support: %v", err)
	}
	principal, err := c.FindCurrentUserPrincipal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	home, err := c.FindAddressBookHomeSet(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}
	books, err := c.FindAddressBooks(ctx, home)
	if err != nil || len(books) != 1 {
		t.Fatalf("books: %v %v", books, err)
	}
	book := books[0].Path

	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "3.0")
	card.SetValue(vcard.FieldUID, "card-uid-1")
	card.SetValue(vcard.FieldFormattedName, "Dana Reyes")
	card.SetName(&vcard.Name{GivenName: "Dana", FamilyName: "Reyes"})
	card.SetValue(vcard.FieldEmail, "dana.reyes@example.test")
	card.SetValue(vcard.FieldTelephone, "+1 555 0100")
	card.SetValue(vcard.FieldTitle, "Plant manager")
	if _, err := c.PutAddressObject(ctx, book+"dana.vcf", card, nil); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, err := c.GetAddressObject(ctx, book+"dana.vcf")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Card.PreferredValue(vcard.FieldEmail) != "dana.reyes@example.test" || got.Card.PreferredValue(vcard.FieldUID) != "card-uid-1" {
		t.Fatalf("read back: %+v", got.Card)
	}
	// It is in the CRM for the person who added it.
	card.SetValue(vcard.FieldTitle, "Site director")
	if _, err := c.PutAddressObject(ctx, book+"dana.vcf", card, nil); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ = c.GetAddressObject(ctx, book+"dana.vcf")
	if got.Card.PreferredValue(vcard.FieldTitle) != "Site director" {
		t.Fatalf("the change was lost: %+v", got.Card)
	}
	hits, err := c.QueryAddressBook(ctx, book, &carddav.AddressBookQuery{DataRequest: carddav.AddressDataRequest{AllProp: true}})
	if err != nil || len(hits) != 1 {
		t.Fatalf("query: %d %v", len(hits), err)
	}
	if err := c.RemoveAll(ctx, book+"dana.vcf", nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if hits, _ = c.QueryAddressBook(ctx, book, &carddav.AddressBookQuery{DataRequest: carddav.AddressDataRequest{AllProp: true}}); len(hits) != 0 {
		t.Fatalf("still there: %d", len(hits))
	}
}

// A repeating event goes both ways: the rule, an excluded date and a changed occurrence arrive from the app and are what Hearth shows,
// and what Hearth holds goes back with the same rule, EXDATE and RECURRENCE-ID.
func TestARepeatingEventRoundTripsThroughCalDAV(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c, _ := caldav.NewClient(f.client(f.user, f.token), f.srv.URL+dav.CalPrefix+"/")
	mine := dav.CalPrefix + "/me/calendars/mine/"
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	first := time.Date(2027, 3, 1, 9, 0, 0, 0, ny) // a Monday; the US clocks change on Mar 14
	file := ical.NewCalendar()
	file.Props.SetText(ical.PropVersion, "2.0")
	file.Props.SetText(ical.PropProductID, "-//test//EN")
	mk := func(title string, st time.Time) *ical.Event {
		e := ical.NewEvent()
		e.Props.SetText(ical.PropUID, "weekly-uid")
		e.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
		tz := func(name string, tm time.Time) {
			p := ical.NewProp(name)
			p.Value = tm.In(ny).Format("20060102T150405")
			p.Params.Set(ical.ParamTimezoneID, "America/New_York")
			e.Props.Set(p)
		}
		tz(ical.PropDateTimeStart, st)
		tz(ical.PropDateTimeEnd, st.Add(30*time.Minute))
		e.Props.SetText(ical.PropSummary, title)
		return e
	}
	m := mk("Standup", first)
	rr := ical.NewProp(ical.PropRecurrenceRule)
	rr.Value = "FREQ=WEEKLY;BYDAY=MO;COUNT=6"
	m.Props.Set(rr)
	ex := ical.NewProp(ical.PropExceptionDates)
	ex.Value = first.AddDate(0, 0, 7).In(ny).Format("20060102T150405")
	ex.Params.Set(ical.ParamTimezoneID, "America/New_York")
	m.Props.Add(ex)
	file.Children = append(file.Children, m.Component)
	moved := first.AddDate(0, 0, 14)
	o := mk("Standup (moved)", moved.Add(2*time.Hour))
	rid := ical.NewProp(ical.PropRecurrenceID)
	rid.Value = moved.In(ny).Format("20060102T150405")
	rid.Params.Set(ical.ParamTimezoneID, "America/New_York")
	o.Props.Set(rid)
	file.Children = append(file.Children, o.Component)

	if _, err := c.PutCalendarObject(ctx, mine+"standup.ics", file, nil); err != nil {
		t.Fatalf("put a repeating event: %v", err)
	}
	// Hearth shows the occurrences: six, less the excluded one, with the moved one at its new time and still at 9:00 local after the clocks change.
	es, err := f.store.Between(ctx, f.org, f.alice, first.Add(-time.Hour), first.AddDate(0, 0, 60))
	if err != nil || len(es) != 5 {
		t.Fatalf("occurrences: %d %v", len(es), err)
	}
	var sawMoved bool
	for _, e := range es {
		if e.Title == "Standup (moved)" {
			sawMoved = e.StartsAt.In(ny).Hour() == 11
			continue
		}
		if e.StartsAt.In(ny).Hour() != 9 {
			t.Errorf("%s is not at 9:00 local", e.StartsAt.In(ny))
		}
		if e.StartsAt.Equal(first.AddDate(0, 0, 7)) {
			t.Error("the excluded Monday is still there")
		}
	}
	if !sawMoved {
		t.Error("the moved occurrence is not at 11:00")
	}
	// One file back, with the rule, the exclusion and the change.
	got, err := c.GetCalendarObject(ctx, mine+"standup.ics")
	if err != nil {
		t.Fatal(err)
	}
	evs := got.Data.Events()
	if len(evs) != 2 {
		t.Fatalf("events in the file: %d", len(evs))
	}
	var master *ical.Event
	var overrides int
	for i := range evs {
		if evs[i].Props.Get(ical.PropRecurrenceID) != nil {
			overrides++
		} else {
			master = &evs[i]
		}
	}
	if master == nil || overrides != 1 || master.Props.Get(ical.PropRecurrenceRule).Value != "FREQ=WEEKLY;BYDAY=MO;COUNT=6" || master.Props.Get(ical.PropExceptionDates) == nil {
		t.Fatalf("the file does not carry the rule, the exclusion and the change: %+v", got.Data)
	}
	// Listed once as a file, not once per occurrence.
	hits, err := c.QueryCalendar(ctx, mine, &caldav.CalendarQuery{CompRequest: caldav.CalendarCompRequest{Name: "VCALENDAR", AllProps: true, AllComps: true}, CompFilter: caldav.CompFilter{Name: "VCALENDAR", Comps: []caldav.CompFilter{{Name: "VEVENT"}}}})
	if err != nil || len(hits) != 1 {
		t.Fatalf("query: %d %v", len(hits), err)
	}
	// Changing the series from the app rewrites it under the same name.
	m.Props.Set(func() *ical.Prop { p := ical.NewProp(ical.PropSummary); p.Value = "Daily standup"; return p }())
	m.Props.Set(func() *ical.Prop {
		p := ical.NewProp(ical.PropRecurrenceRule)
		p.Value = "FREQ=DAILY;COUNT=3"
		return p
	}())
	file.Children = file.Children[:1]
	if _, err := c.PutCalendarObject(ctx, mine+"standup.ics", file, nil); err != nil {
		t.Fatalf("update: %v", err)
	}
	if es, _ = f.store.Between(ctx, f.org, f.alice, first.Add(-time.Hour), first.AddDate(0, 0, 60)); len(es) != 3 || es[0].Title != "Daily standup" {
		t.Fatalf("after the rewrite: %d occurrences %+v", len(es), es)
	}
	// Removing it takes the whole series.
	if err := c.RemoveAll(ctx, mine+"standup.ics", nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if es, _ = f.store.Between(ctx, f.org, f.alice, first.Add(-time.Hour), first.AddDate(0, 0, 60)); len(es) != 0 {
		t.Fatalf("the series is still on the calendar: %d", len(es))
	}
}

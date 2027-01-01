package web

// Team calendars, the list of calendars, holidays, colours and guests against a real Postgres (Patrick 2026-12-20, "people on the same team,
// like Red Team, should see the other Red Team peoples calendars").

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

type calPageEnv struct {
	Page struct {
		Entries []cal.Entry
		Cal     *CalPage
		Days    [][]calendarDay
	}
}

func (f *deskFx) calPage(as, query string) (int, calPageEnv) {
	f.t.Helper()
	w := f.do(as, "GET", "/calendar"+query, nil)
	var env calPageEnv
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			f.t.Fatalf("%s: %v: %s", query, err, w.Body.String())
		}
	}
	return w.Code, env
}

func TestTeammatesSeeEachOthersCalendarsAndAStrangerIsRefused(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	f.srv.calendar = cal.WithSeries(cal.New(f.pool), cal.NewSeries(f.pool, nil))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("POST /calendar", f.srv.postCalendarEvent)
	f.mux.HandleFunc("POST /calendar/color", f.srv.postCalendarColor)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_prefs WHERE org_id=$1`, `DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = f.pool.Exec(context.Background(), q, f.org)
		}
	})
	// Mia (member) and Omar (other) are on the same team in the fixture; Outside (out) is on none.
	// Mid-morning today, so the later private event is still the same day whatever hour the suite runs (an hour from now crossed midnight after 21:00 UTC).
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.UTC)
	if _, err := f.srv.calendar.Create(ctx, f.org, f.member, cal.Params{Title: "Dentist", StartsAt: start, EndsAt: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.calendar.Create(ctx, f.org, f.member, cal.Params{Title: "Job hunt", Notes: "quiet", StartsAt: start.Add(2 * time.Hour), EndsAt: start.Add(3 * time.Hour), Private: true}); err != nil {
		t.Fatal(err)
	}
	day := "?v=day&date=" + start.Format("2006-01-02")

	// a teammate opens the calendar: allowed, the private event is Busy
	code, env := f.calPage(f.other, day+"&person="+f.member)
	if code != http.StatusOK {
		t.Fatalf("a teammate asked for Mia's calendar and got %d", code)
	}
	seen := map[string]cal.Entry{}
	for _, e := range env.Page.Entries {
		seen[e.Title] = e
	}
	if seen["Dentist"].OwnerName != "Mia" {
		t.Errorf("a teammate does not see the event: %+v", env.Page.Entries)
	}
	if seen["Busy"].Notes != "" || !seen["Busy"].Masked || seen["Job hunt"].Title != "" {
		t.Errorf("a teammate reads a private event: %+v", env.Page.Entries)
	}
	// a person outside the team is refused by the server, whatever the page showed them
	if code, _ := f.calPage(f.out, day+"&person="+f.member); code != http.StatusForbidden {
		t.Errorf("a non-teammate asked for Mia's calendar and got %d, want 403", code)
	}
	// the owner and a super admin read it in full
	if _, env = f.calPage(f.member, day); func() bool {
		for _, e := range env.Page.Entries {
			if e.Title == "Job hunt" && e.Notes == "quiet" {
				return false
			}
		}
		return true
	}() {
		t.Errorf("the owner does not read their own private event: %+v", env.Page.Entries)
	}
	// the team's list on the left names the teammate and the team; the stranger has no such list
	_, env = f.calPage(f.other, day)
	var team *CalList
	for i := range env.Page.Cal.Lists {
		if env.Page.Cal.Lists[i].Title == "My team" {
			team = &env.Page.Cal.Lists[i]
		}
	}
	if team == nil || len(team.Items) != 1 || team.Items[0].Name != "Mia" || team.Items[0].Group == "" {
		t.Fatalf("Omar's team list: %+v", env.Page.Cal.Lists)
	}
	if team.Items[0].On {
		t.Error("a teammate is not ticked until the person ticks them")
	}
	_, env = f.calPage(f.out, day)
	for _, l := range env.Page.Cal.Lists {
		if l.Title == "My team" {
			t.Errorf("an outsider has a team list: %+v", l)
		}
	}
	// ticking Mia draws her events on Omar's own page, and the choice is kept for next time
	if _, env = f.calPage(f.other, day+"&set=1&cal=me&cal="+f.member); len(env.Page.Entries) < 2 {
		t.Fatalf("ticked teammate not drawn: %+v", env.Page.Entries)
	}
	if _, env = f.calPage(f.other, day); len(env.Page.Entries) < 2 {
		t.Fatalf("the ticked list was not kept: %+v", env.Page.Entries)
	}
	// unticked, she goes
	if _, env = f.calPage(f.other, day+"&set=1&cal=me"); len(env.Page.Entries) != 0 {
		t.Fatalf("unticked teammate still drawn: %+v", env.Page.Entries)
	}
}

func TestHolidayCalendarsShowFromTheStartAndColoursAreKept(t *testing.T) {
	f := newDeskFx(t)
	f.srv.calendar = cal.WithSeries(cal.New(f.pool), cal.NewSeries(f.pool, nil))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("POST /calendar/color", f.srv.postCalendarColor)
	t.Cleanup(func() { _, _ = f.pool.Exec(context.Background(), `DELETE FROM calendar_prefs WHERE org_id=$1`, f.org) })
	jul := "?v=month&date=2026-07-01"
	_, env := f.calPage(f.member, jul)
	seen := map[string]bool{}
	for _, e := range env.Page.Entries {
		seen[e.Title] = e.Kind == cal.KindHoliday
	}
	if !seen["Independence Day"] {
		t.Fatalf("the holiday calendars show from the start: %+v", env.Page.Entries)
	}
	if _, un := f.calPage(f.member, jul+"&set=1&cal=me"); len(un.Page.Entries) != 0 {
		t.Fatalf("holidays unticked still drawn: %+v", un.Page.Entries)
	}
	if env.Page.Cal.Lists[1].Title != "Holidays" {
		t.Fatalf("Holidays sit right under My calendars: %+v", env.Page.Cal.Lists)
	}
	var keys []string
	for _, l := range env.Page.Cal.Lists {
		if l.Title == "Holidays" {
			for _, it := range l.Items {
				keys = append(keys, it.Key)
			}
		}
	}
	if strings.Join(keys, ",") != "hol:us,hol:mx,hol:ar,hol:cl,hol:bo" {
		t.Fatalf("the holiday calendars on offer: %v", keys)
	}
	_, env = f.calPage(f.member, jul+"&set=1&cal=me&cal=hol:us")
	titles := map[string]bool{}
	for _, e := range env.Page.Entries {
		titles[e.Title] = e.AllDay && e.Kind == cal.KindHoliday && e.Key == cal.HolidaysUS
	}
	if !titles["Independence Day"] || !titles["Independence Day (observed)"] {
		t.Errorf("July 2026 US holidays: %+v", env.Page.Entries)
	}
	if env.Page.Cal.Colors["hol:us"] == "" || env.Page.Cal.Colors["me"] == "" {
		t.Errorf("colours: %+v", env.Page.Cal.Colors)
	}
	// a colour chosen is kept, for that person only
	w := f.do(f.member, "POST", "/calendar/color", url.Values{"target": {"hol:us"}, "color": {"#112233"}, "back": {"/calendar?v=month&date=2026-07-01"}})
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/calendar?v=month") {
		t.Fatalf("colour change: %d %q", w.Code, w.Header().Get("Location"))
	}
	if _, env = f.calPage(f.member, jul); env.Page.Cal.Colors["hol:us"] != "#112233" {
		t.Errorf("the colour was not kept: %+v", env.Page.Cal.Colors)
	}
	if _, env = f.calPage(f.other, jul); env.Page.Cal.Colors["hol:us"] == "#112233" {
		t.Error("one person's colour reached another")
	}
	if w = f.do(f.member, "POST", "/calendar/color", url.Values{"target": {"hol:us"}, "color": {"red"}}); w.Code != http.StatusBadRequest {
		t.Errorf("a colour that is not #rrggbb: %d", w.Code)
	}
	// a return address that is not the calendar goes to the calendar
	if w = f.do(f.member, "POST", "/calendar/color", url.Values{"target": {"me"}, "color": {""}, "back": {"https://evil.example/"}}); w.Header().Get("Location") != "/calendar" {
		t.Errorf("open redirect: %q", w.Header().Get("Location"))
	}
}

func TestViewsReadTheirOwnWindow(t *testing.T) {
	f := newDeskFx(t)
	f.srv.calendar = cal.WithSeries(cal.New(f.pool), cal.NewSeries(f.pool, nil))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	for q, want := range map[string]int{"?v=week&date=2026-12-23": 7, "?v=day&date=2026-12-23": 1, "?v=month&date=2026-12-23": 0} {
		code, env := f.calPage(f.member, q)
		if code != http.StatusOK || len(env.Page.Cal.Cols) != want {
			t.Errorf("%s: %d, %d columns, want %d", q, code, len(env.Page.Cal.Cols), want)
		}
	}
	_, env := f.calPage(f.member, "?v=week&date=2026-12-23")
	if env.Page.Cal.Cols[0].Date.Weekday() != time.Sunday || env.Page.Cal.Cols[0].Date.Day() != 20 {
		t.Errorf("a week starts on the Sunday: %v", env.Page.Cal.Cols[0].Date)
	}
	if env.Page.Cal.Prev != "/calendar?v=week&date=2026-12-16" || env.Page.Cal.Next != "/calendar?v=week&date=2026-12-30" {
		t.Errorf("week steps: %q %q", env.Page.Cal.Prev, env.Page.Cal.Next)
	}
	// the month and year picker
	if _, env = f.calPage(f.member, "?v=month&y=2027&m=3"); env.Page.Cal.Date != "2027-03-01" || env.Page.Cal.Heading != "March 2027" {
		t.Errorf("picker: %+v", env.Page.Cal)
	}
	// an older address with only a month still opens that month
	if _, env = f.calPage(f.member, "?month=2027-03"); env.Page.Cal.Date != "2027-03-01" {
		t.Errorf("month=: %+v", env.Page.Cal.Date)
	}
}

func TestGuestsReadTheOrganizersEvent(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	ser := cal.NewSeries(f.pool, nil)
	f.srv.calendar = cal.WithGuests(cal.WithSeries(cal.New(f.pool), ser), cal.NewAttendees(f.pool, ser))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("POST /calendar", f.srv.postCalendarEvent)
	f.mux.HandleFunc("POST /calendar/{id}/edit", f.srv.postCalendarEdit)
	f.mux.HandleFunc("POST /calendar/{id}/respond", f.srv.postCalendarRespond)
	f.mux.HandleFunc("POST /calendar/{id}/delete", f.srv.deleteCalendarEvent)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_attendees WHERE org_id=$1`, `DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = f.pool.Exec(context.Background(), q, f.org)
		}
	})
	start := time.Now().Add(24 * time.Hour)
	nobody := uuid.NewString()
	form := url.Values{"title": {"Kickoff"}, "starts": {start.Format("2006-01-02T15:04")}, "guests": {f.other, nobody, f.member}}
	if w := f.do(f.member, "POST", "/calendar", form); w.Code != http.StatusSeeOther {
		t.Fatalf("add with guests: %d %s", w.Code, w.Body.String())
	}
	win := func(who string) []cal.Entry {
		es, err := f.srv.calendar.Between(ctx, f.org, who, start.Add(-time.Hour), start.Add(8*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return es
	}
	mine, theirs := win(f.member), win(f.other)
	if len(mine) != 1 || len(mine[0].Attendees) != 1 || mine[0].Attendees[0].Name != "Omar" || strings.Contains(mine[0].Notes, "Guests") {
		t.Fatalf("the organizer's event: %+v", mine)
	}
	if len(theirs) != 1 || theirs[0].Title != "Kickoff" || !theirs[0].GuestOf || theirs[0].Organizer != "Mia" {
		t.Fatalf("the guest's calendar: %+v", theirs)
	}
	if len(win(f.out)) != 0 {
		t.Error("an event reached somebody who was not invited")
	}
	id := mine[0].ID
	// the organizer changes the time and place through the page: the guest sees it, with nothing to do
	later := start.Add(2 * time.Hour)
	edit := url.Values{"title": {"Kickoff v2"}, "location": {"Room 4"}, "starts": {later.Format("2006-01-02T15:04")}, "guests_set": {"1"}, "guests": {f.other}}
	if w := f.do(f.member, "POST", "/calendar/"+id+"/edit", edit); w.Code != http.StatusSeeOther {
		t.Fatalf("change: %d %s", w.Code, w.Body.String())
	}
	if theirs = win(f.other); len(theirs) != 1 || theirs[0].Title != "Kickoff v2" || theirs[0].Place != "Room 4" || theirs[0].StartsAt.Format("15:04") != later.Format("15:04") {
		t.Fatalf("the guest after the organizer's change: %+v", theirs)
	}
	// a guest cannot change it, and a stranger cannot answer it
	if w := f.do(f.other, "POST", "/calendar/"+id+"/edit", edit); w.Code != http.StatusForbidden {
		t.Errorf("a guest changed the event: %d", w.Code)
	}
	if w := f.do(f.out, "POST", "/calendar/"+id+"/respond", url.Values{"answer": {"yes"}}); w.Code != http.StatusForbidden {
		t.Errorf("a stranger answered: %d", w.Code)
	}
	// the guest answers; the organizer reads it
	if w := f.do(f.other, "POST", "/calendar/"+id+"/respond", url.Values{"answer": {"maybe"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("answer: %d %s", w.Code, w.Body.String())
	}
	if mine = win(f.member); mine[0].Attendees[0].Response != "maybe" {
		t.Errorf("the organizer reads %+v", mine[0].Attendees)
	}
	// the organizer cancels: it is gone from the guest
	if w := f.do(f.member, "POST", "/calendar/"+id+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("cancel: %d", w.Code)
	}
	if len(win(f.other)) != 0 {
		t.Error("a cancelled event is still on the guest's calendar")
	}

	// a repeating event is one series for its guests
	form = url.Values{"title": {"Standup"}, "starts": {start.Format("2006-01-02T15:04")}, "guests": {f.other}, "repeat": {"daily"}, "interval": {"1"}, "end": {"after"}, "count": {"3"}}
	if w := f.do(f.member, "POST", "/calendar", form); w.Code != http.StatusSeeOther {
		t.Fatalf("repeat with guests: %d %s", w.Code, w.Body.String())
	}
	es, _ := f.srv.calendar.Between(ctx, f.org, f.other, start.Add(-time.Hour), start.AddDate(0, 0, 4))
	n := 0
	for _, e := range es {
		if e.Title == "Standup" && e.GuestOf {
			n++
		}
	}
	if n != 3 {
		t.Errorf("the guest sees %d of 3 standups", n)
	}
}

// Free or busy for the people being invited: a private event and an invitation count as busy and say nothing more, whatever the team and
// company visibility rules say about reading the calendar.
func TestFreeBusyShowsBusyOrFreeAndNothingElse(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	ser := cal.NewSeries(f.pool, nil)
	f.srv.calendar = cal.WithGuests(cal.WithSeries(cal.New(f.pool), ser), cal.NewAttendees(f.pool, ser))
	f.mux.HandleFunc("GET /calendar/freebusy", f.srv.getFreeBusy)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_attendees WHERE org_id=$1`, `DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = f.pool.Exec(context.Background(), q, f.org)
		}
	})
	day := startOfDay(time.Now().AddDate(0, 0, 3))
	for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		day = day.AddDate(0, 0, 1)
	}
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }
	// Mia has a private event 10:00 to 11:00; Omar was invited by Ada to 13:00 to 14:00 and has not answered
	if _, err := f.srv.calendar.Create(ctx, f.org, f.member, cal.Params{Title: "Job hunt", Notes: "quiet", StartsAt: at(10), EndsAt: at(11), Private: true}); err != nil {
		t.Fatal(err)
	}
	made, err := f.srv.calendar.Create(ctx, f.org, f.admin, cal.Params{Title: "Board prep", StartsAt: at(13), EndsAt: at(14)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.calendar.(cal.GuestStore).Guests().Invite(ctx, f.org, f.admin, f.admin, made.ID, cal.Entry{Title: "Board prep", StartsAt: at(13)}, []string{f.other}); err != nil {
		t.Fatal(err)
	}
	ask := func(starts, ends string) FreeBusy {
		w := f.do(f.admin, "GET", "/calendar/freebusy?people="+f.member+","+f.other+"&starts="+starts+"&ends="+ends, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("freebusy: %d %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "Job hunt") || strings.Contains(w.Body.String(), "quiet") || strings.Contains(w.Body.String(), "Board prep") {
			t.Fatalf("free/busy leaked what the events are: %s", w.Body.String())
		}
		var fb FreeBusy
		if err := json.Unmarshal(w.Body.Bytes(), &fb); err != nil {
			t.Fatal(err)
		}
		return fb
	}
	state := func(fb FreeBusy) map[string]bool {
		m := map[string]bool{}
		for _, p := range fb.People {
			m[p.Name] = p.Free
		}
		return m
	}
	d := day.Format("2006-01-02")
	got := state(ask(d+"T10:30", d+"T11:30"))
	if got["Mia"] || !got["Omar"] || !got["You"] {
		t.Errorf("at 10:30 Mia has a private event, so: %v", got)
	}
	if got = state(ask(d+"T13:00", d+"T13:30")); got["Omar"] || !got["Mia"] {
		t.Errorf("at 13:00 Omar has an invitation, so: %v", got)
	}
	fb := ask(d+"T09:00", d+"T10:00")
	if got = state(fb); !got["Mia"] || !got["Omar"] || !got["You"] {
		t.Errorf("at 09:00 everybody is free: %v", got)
	}
	if len(fb.Slots) == 0 {
		t.Fatal("no suggested time")
	}
	for _, sl := range fb.Slots {
		st, _ := parseWhen(sl.Starts, false, time.Local)
		if (st.Hour() >= 10 && st.Hour() < 11 && st.Format("2006-01-02") == d) || (st.Hour() == 13 && st.Format("2006-01-02") == d) {
			t.Errorf("a suggested time lands on a busy block: %+v", sl)
		}
	}
	// somebody who says no to an invitation is free for it
	if err := f.srv.calendar.(cal.GuestStore).Guests().Respond(ctx, f.org, f.other, made.ID, "no"); err != nil {
		t.Fatal(err)
	}
	if got = state(ask(d+"T13:00", d+"T13:30")); !got["Omar"] {
		t.Errorf("Omar declined, so he is free: %v", got)
	}
	// a stranger to the people list is not read at all
	w := f.do(f.admin, "GET", "/calendar/freebusy?people="+uuid.NewString()+"&starts="+d+"T10:00", nil)
	var fb2 FreeBusy
	_ = json.Unmarshal(w.Body.Bytes(), &fb2)
	if len(fb2.People) != 1 {
		t.Errorf("an unknown person was read: %+v", fb2.People)
	}
}

// A tap on an invitation lands on the event's own day with its box named after the hash; only the organizer, a guest or a super admin is told
// the day, anybody else gets the plain calendar (Patrick 2026-12-20, a push tap opens the event).
func TestAnEventLinkLandsOnTheEventsOwnDay(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	ser := cal.NewSeries(f.pool, nil)
	f.srv.calendar = cal.WithGuests(cal.WithSeries(cal.New(f.pool), ser), cal.NewAttendees(f.pool, ser))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("POST /calendar", f.srv.postCalendarEvent)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_attendees WHERE org_id=$1`, `DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = f.pool.Exec(context.Background(), q, f.org)
		}
	})
	start := time.Now().AddDate(0, 0, 9).Truncate(time.Hour)
	form := url.Values{"title": {"Site visit"}, "starts": {start.Format("2006-01-02T15:04")}, "guests": {f.other}}
	if w := f.do(f.member, "POST", "/calendar", form); w.Code != http.StatusSeeOther {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	es, err := f.srv.calendar.Between(ctx, f.org, f.member, start.Add(-time.Hour), start.Add(2*time.Hour))
	if err != nil || len(es) != 1 {
		t.Fatalf("the event: %v %+v", err, es)
	}
	id := es[0].ID
	want := "/calendar?v=day&date=" + start.In(time.Local).Format("2006-01-02") + "#ev-" + id
	for _, who := range []string{f.member, f.other} {
		w := f.do(who, "GET", "/calendar?event="+id, nil)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != want {
			t.Errorf("%s: %d to %q, want %q", who, w.Code, w.Header().Get("Location"), want)
		}
	}
	if w := f.do(f.out, "GET", "/calendar?event="+id, nil); w.Code != http.StatusOK {
		t.Errorf("a stranger was sent to %q (%d): the day of an event is for the people on it", w.Header().Get("Location"), w.Code)
	}
	if w := f.do(f.member, "GET", "/calendar?event="+id+"&date=2026-01-05", nil); w.Code != http.StatusOK {
		t.Errorf("a request that names a day is drawn as asked: %d", w.Code)
	}
}

// Argentina, Chile and Bolivia sit in the same Holidays list as the United States and Mexico, are there to pick rather than ticked from the
// start, and reach the phone through the same calendar.json.
func TestArgentinaChileBoliviaHolidayCalendarsArePicked(t *testing.T) {
	f := newDeskFx(t)
	f.srv.calendar = cal.WithSeries(cal.New(f.pool), cal.NewSeries(f.pool, nil))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("GET /calendar.json", f.srv.getCalendarJSON)
	t.Cleanup(func() { _, _ = f.pool.Exec(context.Background(), `DELETE FROM calendar_prefs WHERE org_id=$1`, f.org) })
	jul := "?v=month&date=2026-07-01"
	_, env := f.calPage(f.member, jul)
	for _, e := range env.Page.Entries {
		if e.Key == cal.HolidaysAR || e.Key == cal.HolidaysCL || e.Key == cal.HolidaysBO {
			t.Fatalf("a country nobody picked is drawn: %+v", e)
		}
	}
	_, env = f.calPage(f.member, jul+"&set=1&cal=me&cal=hol:ar&cal=hol:cl&cal=hol:bo")
	got := map[string]string{}
	for _, e := range env.Page.Entries {
		if e.Kind == cal.KindHoliday {
			got[e.Key+" "+e.StartsAt.Format("01-02")] = e.Title
		}
	}
	for k, title := range map[string]string{"hol:ar 07-09": "Día de la Independencia", "hol:ar 07-10": "Día no laborable con fines turísticos",
		"hol:cl 07-16": "Día de la Virgen del Carmen"} {
		if got[k] != title {
			t.Errorf("%s: %q, want %q (all: %v)", k, got[k], title, got)
		}
	}
	w := f.do(f.member, "GET", "/calendar.json?from=2026-07-01T00:00:00Z&to=2026-07-31T00:00:00Z&holidays=hol:ar&holidays=hol:cl", nil)
	var body struct {
		Events []struct{ Title string } `json:"events"`
		Hols   []struct{ Key string }   `json:"holiday_calendars"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("calendar.json: %d %v %s", w.Code, err, w.Body.String())
	}
	var titles []string
	for _, e := range body.Events {
		titles = append(titles, e.Title)
	}
	if !strings.Contains(strings.Join(titles, "|"), "Día de la Independencia") || len(body.Hols) != 5 || body.Hols[2].Key != "hol:ar" {
		t.Errorf("phone calendar: %v %+v", titles, body.Hols)
	}
}

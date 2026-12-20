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
	start := time.Now().Add(time.Hour)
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

func TestHolidayCalendarsAreOffTillTickedAndColoursAreKept(t *testing.T) {
	f := newDeskFx(t)
	f.srv.calendar = cal.WithSeries(cal.New(f.pool), cal.NewSeries(f.pool, nil))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("POST /calendar/color", f.srv.postCalendarColor)
	t.Cleanup(func() { _, _ = f.pool.Exec(context.Background(), `DELETE FROM calendar_prefs WHERE org_id=$1`, f.org) })
	jul := "?v=month&date=2026-07-01"
	_, env := f.calPage(f.member, jul)
	if len(env.Page.Entries) != 0 {
		t.Fatalf("holidays are not drawn until ticked: %+v", env.Page.Entries)
	}
	var keys []string
	for _, l := range env.Page.Cal.Lists {
		if l.Title == "Holidays" {
			for _, it := range l.Items {
				keys = append(keys, it.Key)
			}
		}
	}
	if strings.Join(keys, ",") != "hol:us,hol:mx" {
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

func TestGuestsGetTheEventOnTheirOwnCalendar(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	f.srv.calendar = cal.WithSeries(cal.New(f.pool), cal.NewSeries(f.pool, nil))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("POST /calendar", f.srv.postCalendarEvent)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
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
		es, err := f.srv.calendar.Between(ctx, f.org, who, start.Add(-time.Hour), start.Add(3*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return es
	}
	mine, theirs := win(f.member), win(f.other)
	if len(mine) != 1 || !strings.Contains(mine[0].Notes, "Guests: Omar") {
		t.Fatalf("the organizer's event: %+v", mine)
	}
	if len(theirs) != 1 || theirs[0].Title != "Kickoff" || !strings.Contains(theirs[0].Notes, "Invited by") {
		t.Fatalf("the guest's calendar: %+v", theirs)
	}
	if len(win(f.out)) != 0 {
		t.Error("an event reached somebody who was not invited")
	}
	// a repeating event repeats on the guest's calendar too
	form = url.Values{"title": {"Standup"}, "starts": {start.Format("2006-01-02T15:04")}, "guests": {f.other}, "repeat": {"daily"}, "interval": {"1"}, "end": {"after"}, "count": {"3"}}
	if w := f.do(f.member, "POST", "/calendar", form); w.Code != http.StatusSeeOther {
		t.Fatalf("repeat with guests: %d %s", w.Code, w.Body.String())
	}
	es, _ := f.srv.calendar.Between(ctx, f.org, f.other, start.Add(-time.Hour), start.AddDate(0, 0, 4))
	n := 0
	for _, e := range es {
		if e.Title == "Standup" {
			n++
		}
	}
	if n != 3 {
		t.Errorf("the guest sees %d of 3 standups", n)
	}
}

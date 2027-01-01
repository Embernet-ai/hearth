package web

// Free or busy for the people being invited, and a find-a-time view, as Google Calendar has them
// (https://support.google.com/calendar/answer/37085 "Find a time to meet", https://support.google.com/calendar/answer/37082).
//
// Only free or busy leaves here, never a title, a place or a note: a private event, an event on a department's calendar and an event the
// person was invited to all count as busy and say nothing more. The teammate and company visibility rules decide who may READ a calendar;
// they do not limit this, because anyone being invited has to be seen as free or busy for the meeting to be set.

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

// FreeBusyPerson is one person's day: whether they are free in the interval asked about, and their busy blocks that day as minutes from midnight.
type FreeBusyPerson struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Free bool     `json:"free"`
	Busy [][2]int `json:"busy"`
}

// FreeBusySlot is a time everybody is free, as the local date and time strings the add form takes.
type FreeBusySlot struct {
	Starts string `json:"starts"`
	Ends   string `json:"ends"`
	Label  string `json:"label"`
}

// FreeBusy is the answer.
type FreeBusy struct {
	Date   string           `json:"date"`
	People []FreeBusyPerson `json:"people"`
	Slots  []FreeBusySlot   `json:"slots"`
}

type busyBlock struct{ s, e time.Time }

// busySpans is what blocks a person's time in a window: their events and the ones they were invited to and did not decline, and leave.
// An all-day entry is a note on the day, as in Google Calendar, unless it is time off.
func (s *Server) busySpans(r *http.Request, person string, from, to time.Time) []busyBlock {
	id := auth.From(r.Context())
	es, err := s.calendar.Between(r.Context(), id.OrgID, person, from, to)
	if err != nil {
		return nil
	}
	var out []busyBlock
	for _, e := range es {
		if e.Kind != cal.KindEvent || e.MyResponse == cal.AnswerNo {
			continue
		}
		if e.AllDay && !strings.HasPrefix(e.Title, "Out: ") {
			continue
		}
		out = append(out, busyBlock{e.StartsAt, e.EndsAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].s.Before(out[j].s) })
	return out
}

func overlaps(spans []busyBlock, a, b time.Time) bool {
	for _, x := range spans {
		if x.s.Before(b) && x.e.After(a) {
			return true
		}
	}
	return false
}

// getFreeBusy answers GET /calendar/freebusy?people=a,b&starts=2026-12-21T09:00&ends=2026-12-21T10:00: for each person (and the person
// asking), whether they are free then, their busy blocks that day, and up to five times in the next week, in working hours, when all are free.
func (s *Server) getFreeBusy(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	q := r.URL.Query()
	start, err := parseWhen(q.Get("starts"), false, s.loc(r))
	if err != nil {
		start = startOfDay(time.Now()).Add(9 * time.Hour)
	}
	end := start.Add(time.Hour)
	if v := q.Get("ends"); v != "" {
		if e, err := parseWhen(v, false, s.loc(r)); err == nil && e.After(start) {
			end = e
		}
	}
	names := map[string]string{id.PrincipalID: "You"}
	if people, err := s.assignable(r); err == nil {
		for _, p := range people {
			names[p.ID] = p.Name
		}
	}
	names[id.PrincipalID] = "You"
	who := []string{id.PrincipalID}
	seen := map[string]bool{id.PrincipalID: true}
	for _, p := range strings.Split(q.Get("people"), ",") {
		p = strings.TrimSpace(p)
		if _, ok := names[p]; ok && !seen[p] {
			seen[p] = true
			who = append(who, p)
		}
	}
	day := startOfDay(start)
	next := day.AddDate(0, 0, 7)
	all := map[string][]busyBlock{}
	for _, p := range who {
		all[p] = s.busySpans(r, p, day, next)
	}
	out := FreeBusy{Date: day.Format("2006-01-02")}
	for _, p := range who {
		fp := FreeBusyPerson{ID: p, Name: names[p], Free: !overlaps(all[p], start, end), Busy: [][2]int{}}
		for _, x := range all[p] {
			if !x.s.Before(day.AddDate(0, 0, 1)) || !x.e.After(day) {
				continue
			}
			sm, em := int(x.s.Sub(day).Minutes()), int(x.e.Sub(day).Minutes())
			if sm < 0 {
				sm = 0
			}
			if em > 24*60 {
				em = 24 * 60
			}
			fp.Busy = append(fp.Busy, [2]int{sm, em})
		}
		out.People = append(out.People, fp)
	}
	mins, _ := strconv.Atoi(q.Get("mins"))
	dur := end.Sub(start)
	if mins > 0 && mins <= 12*60 {
		dur = time.Duration(mins) * time.Minute
	}
	now := time.Now()
	for d := 0; d < 7 && len(out.Slots) < 5; d++ {
		base := day.AddDate(0, 0, d)
		if wd := base.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		for t := base.Add(9 * time.Hour); !t.Add(dur).After(base.Add(17*time.Hour)) && len(out.Slots) < 5; t = t.Add(30 * time.Minute) {
			if t.Before(now) {
				continue
			}
			free := true
			for _, p := range who {
				if overlaps(all[p], t, t.Add(dur)) {
					free = false
					break
				}
			}
			if free {
				out.Slots = append(out.Slots, FreeBusySlot{Starts: t.Format("2006-01-02T15:04"), Ends: t.Add(dur).Format("2006-01-02T15:04"), Label: t.Format("Mon Jan 2, 15:04") + " to " + t.Add(dur).Format("15:04")})
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

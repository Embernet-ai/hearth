package web

// The Executive Calendar, the company view and the employee picker (internal/calendar/exec.go says who may use them).
//
// All three are read on the server with the viewer's own access: a request from anybody else is refused with a 403 before any event is
// read (calendarPage), and the store would hand them nothing either, because the calendars are only shared with the Executive team.

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/userzone"
)

// ExecPage is what the calendar page draws for the Executive team: the tabs, the picker, and the legend of whose events are on it.
type ExecPage struct {
	// On is true for the Executive team and super admins, who get the tabs.
	On bool
	// View is "", "exec" (the Executive Calendar) or "all" (everybody). Person is the employee whose calendar is open.
	View, Person string
	// SpaceID and SpaceName are the Executive Calendar's own area.
	SpaceID, SpaceName string
	// People are the employees to pick from; Legend is who has events on this month's page, in the order that sets their colours.
	People []docsPerson
	Legend []docsPerson
	// PrivateOn says the store keeps the private flag, so the add form offers it.
	PrivateOn bool
	// Q is the part of an address that keeps the view when moving between months.
	Q string
}

// execAccess is what the signed-in person may do with the Executive side, and the store that answers, or nil when this deployment's
// calendar has none.
func (s *Server) execAccess(r *http.Request) (cal.Access, cal.Executive) {
	ex, ok := s.calendar.(cal.Executive)
	if !ok {
		return cal.Access{}, nil
	}
	id := auth.From(r.Context())
	acc, err := ex.ExecutiveAccess(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.WarnContext(r.Context(), "calendar executive access", "error", err)
		return cal.Access{}, ex
	}
	return acc, ex
}

// personal is the events that are somebody's own, not a department's and not work due.
func personal(es []cal.Entry) []cal.Entry {
	var out []cal.Entry
	for _, e := range es {
		if e.Kind == cal.KindEvent && e.SpaceID == "" && e.OwnerName == "" {
			out = append(out, e)
		}
	}
	return out
}

// execEntries swaps the page's entries for the Executive Calendar, the company view or one employee's calendar, when one is asked for.
// For the ordinary view it changes nothing.
func (s *Server) execEntries(r *http.Request, ex cal.Executive, acc cal.Access, pg *ExecPage, own []cal.Entry, from, to time.Time) ([]cal.Entry, error) {
	id := auth.From(r.Context())
	people, err := ex.Employees(r.Context(), id.OrgID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, p := range people {
		pg.People = append(pg.People, docsPerson{ID: p.ID, Name: p.Name})
		names[p.ID] = p.Name
	}
	switch {
	case pg.View != "":
		pg.Q = "&view=" + pg.View
	case pg.Person != "":
		pg.Q = "&person=" + pg.Person
	}
	sh, _ := s.calendar.(cal.Sharing)
	mine := func() []cal.Entry {
		es := personal(own)
		for i := range es {
			es[i].OwnerName, es[i].OwnerID = names[id.PrincipalID], id.PrincipalID
		}
		return es
	}
	var out []cal.Entry
	switch {
	case pg.View == "exec":
		for _, e := range own {
			if e.Kind == cal.KindEvent && ((e.SpaceID != "" && e.SpaceID == acc.SpaceID) || (e.SpaceID == "" && strings.EqualFold(e.OwnerName, acc.SpaceName))) {
				out = append(out, e)
			}
		}
		// The three of them plan together: the people in the Executive area put their own events on it too, in their own colour.
		if team, ok := s.calendar.(cal.ExecutiveTeam); ok {
			members, err := team.ExecutiveTeam(r.Context(), id.OrgID)
			if err != nil {
				return nil, err
			}
			var others []string
			for _, m := range members {
				if m.ID != id.PrincipalID {
					others = append(others, m.ID)
				}
			}
			out = append(out, mine()...)
			if sh != nil && len(others) > 0 {
				more, err := sh.SharedBetween(r.Context(), id.OrgID, id.PrincipalID, others, from, to)
				if err != nil {
					return nil, err
				}
				// Private means busy, for a super admin too: the Executive Calendar is a planning view, not a reading of anybody's notes.
				for _, e := range more {
					out = append(out, cal.Mask(e, id.PrincipalID, false))
				}
			}
		}
		pg.Legend = legendOf(out, pg.Legend)
		sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
		return out, nil
	case pg.View == "all":
		out = mine()
		if sh != nil {
			var others []string
			for _, p := range people {
				if p.ID != id.PrincipalID {
					others = append(others, p.ID)
				}
			}
			more, err := sh.SharedBetween(r.Context(), id.OrgID, id.PrincipalID, others, from, to)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
		}
	case pg.Person != "":
		if _, ok := names[pg.Person]; !ok {
			return own, nil
		}
		if pg.Person == id.PrincipalID {
			out = mine()
			break
		}
		if sh != nil {
			if out, err = sh.SharedBetween(r.Context(), id.OrgID, id.PrincipalID, []string{pg.Person}, from, to); err != nil {
				return nil, err
			}
		}
	default:
		return own, nil
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	pg.Legend = legendOf(out, pg.Legend)
	return out, nil
}

// legendOf adds to the legend each person who has an event in es, once, sorted by name. Events of the Executive area carry the area's
// name as their owner, so those are left out: they have no person to colour.
func legendOf(es []cal.Entry, legend []docsPerson) []docsPerson {
	seen := map[string]bool{}
	for _, l := range legend {
		seen[l.Name] = true
	}
	for _, e := range es {
		if e.OwnerName != "" && e.OwnerID != "" && e.SpaceID == "" && !seen[e.OwnerName] {
			seen[e.OwnerName] = true
			legend = append(legend, docsPerson{ID: e.OwnerID, Name: e.OwnerName})
		}
	}
	sort.SliceStable(legend, func(i, j int) bool { return legend[i].Name < legend[j].Name })
	return legend
}

// inZone puts every entry's times in the zone of the person who reads the page. EmberOPS hands times back as UTC instants, and the page
// sends them as RFC 3339 text that the browser reads the clock from, so an event at 10:00 Eastern was drawn as 15:00Z; now it is drawn
// at the reader's own 09:00 in Mexico City or 12:00 in Buenos Aires.
//
// An all-day entry is a date, not an instant: its wall date is kept (read in the zone it was written in) and made a midnight of the
// reader's zone, so an all-day event on 5 January is on 5 January for everybody and not the evening of the 4th for the people west of it.
func inZone(es []cal.Entry, loc *time.Location) {
	for i := range es {
		if es[i].AllDay {
			if !es[i].StartsAt.IsZero() {
				es[i].StartsAt = userzone.Float(es[i].StartsAt, loc)
			}
			if !es[i].EndsAt.IsZero() {
				es[i].EndsAt = userzone.Float(es[i].EndsAt, loc)
			}
			continue
		}
		if !es[i].StartsAt.IsZero() {
			es[i].StartsAt = es[i].StartsAt.In(loc)
		}
		if !es[i].EndsAt.IsZero() {
			es[i].EndsAt = es[i].EndsAt.In(loc)
		}
	}
}

package web

import (
	"context"
	"sync"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

// calendarCached is the calendar read with the person's own window kept between visits. stale says the entries shown are
// older than this visit and a newer read is on its way.
func (s *Server) calendarCached(ctx context.Context, orgID, me string, from, to time.Time) ([]cal.Entry, bool, error) {
	return s.caches().cal.get(ctx, calKey{org: orgID, me: me, from: from.Unix(), to: to.Unix()}, func(c context.Context) ([]cal.Entry, error) {
		return s.calendar.Between(c, orgID, me, from, to)
	})
}

// The dashboard's slow parts, kept between visits (see swr.go for why).
//
// What is kept is only ever what the signed-in person's own request produced: the numbers are keyed by organisation
// and person, so nobody is shown another person's. A colleague's numbers (?person=) are never kept, because the
// permission to read them is checked on every read.

type statsKey struct {
	org, me, day string
	mine         bool
}

type dashCaches struct {
	once  sync.Once
	stats *swr[statsKey, *statsPanel]
	team  *swr[string, *teamPanel]
	gh    *swr[string, *teamSection]
	cal   *swr[calKey, []cal.Entry]
}

// calKey is one person's calendar window. The dashboard's window moves with the picked month, so it is part of the key.
type calKey struct {
	org, me  string
	from, to int64
}

func (s *Server) caches() *dashCaches {
	c := &s.dash
	c.once.Do(func() {
		c.stats = newSWR[statsKey, *statsPanel](0, 15*time.Minute, 400*time.Millisecond, 90*time.Second)
		c.team = newSWR[string, *teamPanel](panelTTL, time.Hour, 400*time.Millisecond, 30*time.Second)
		// 2026-12-19 live: d-calendar was the slow read, 1 to 5 s, because the EmberOps back end makes several
		// round trips in a row. Always refreshed, never waited on past the grace.
		c.cal = newSWR[calKey, []cal.Entry](0, 30*time.Minute, 400*time.Millisecond, 60*time.Second)
		c.gh = newSWR[string, *teamSection](2*time.Minute, time.Hour, 400*time.Millisecond, 40*time.Second)
	})
	return c
}

// The numbers are read on every visit (a task made a moment ago must count), and the last read is what a visit gets when the new
// one takes longer than the grace; it is marked stale and the page asks again. Nothing is shown from before a visit that could be current.
//
// statsCached is statsFor with the person's own numbers kept. stale says the numbers shown are older than the fresh
// window and a newer read is on its way.
func (s *Server) statsCached(ctx context.Context, id *auth.Identity, asked string, mine bool) (p *statsPanel, stale bool, status int, why string) {
	if asked != "" && asked != id.PrincipalID {
		p, status, why = s.statsFor(ctx, id, asked, mine)
		return p, false, status, why
	}
	key := statsKey{org: id.OrgID, me: id.PrincipalID, day: dayStr(officeNow()), mine: mine}
	var failed struct {
		status int
		why    string
	}
	p, stale, err := s.caches().stats.get(ctx, key, func(c context.Context) (*statsPanel, error) {
		sp, st, w := s.statsFor(c, id, "", mine)
		if sp == nil {
			failed.status, failed.why = st, w
			return nil, errSWRLoad
		}
		return sp, nil
	})
	if err != nil {
		if failed.status != 0 {
			return nil, false, failed.status, failed.why
		}
		// The read could not be kept (cancelled or bounded out): read it once for this request alone.
		p, status, why = s.statsFor(ctx, id, asked, mine)
		return p, false, status, why
	}
	return p, stale, 0, ""
}

// teamCached is teamParts with the shared panel read once for everybody and never held behind a lock.
func (s *Server) teamCached(ctx context.Context, id *auth.Identity) (*teamPanel, bool) {
	if s.marketing == nil && s.social == nil && s.forms == nil {
		return nil, false
	}
	if !s.worksMarketing(ctx, id) {
		return nil, false
	}
	p, stale, err := s.caches().team.get(ctx, id.OrgID, func(c context.Context) (*teamPanel, error) {
		return s.teamBuild(c), nil
	})
	if err != nil {
		return nil, false
	}
	return p, stale
}

// githubCached is githubSection with the person's own section kept.
func (s *Server) githubCached(ctx context.Context, id *auth.Identity) (*teamSection, bool) {
	if s.github == nil {
		return nil, false
	}
	sec, stale, err := s.caches().gh.get(ctx, id.OrgID+"\x00"+id.PrincipalID, func(c context.Context) (*teamSection, error) {
		return s.githubSection(c, id), nil
	})
	if err != nil {
		return nil, false
	}
	return sec, stale
}

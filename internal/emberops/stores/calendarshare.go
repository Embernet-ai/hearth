package stores

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/emberops"
)

// Calendar sharing with the events in EmberOPS. The grants (who may see whose calendar, and who may edit it) are Hearth's own rows
// in Postgres, so Share, Unshare, MyShares and SharedWithMe go to the Postgres service held in Store. The events are EmberOPS Events,
// so reading a colleague's calendar, adding to it and removing from it go through the addon's person calls, which answer for the one
// person named, after Hearth has checked the grant. Before 2026-12-19 the page asked for the Postgres service itself and answered 404
// to every share with EmberOPS connected.

var _ calendar.Sharing = (*Calendar)(nil)

// shares is the Postgres side, or nil when this store has none.
func (s *Calendar) shares() calendar.Sharing {
	sh, _ := s.Store.(calendar.Sharing)
	return sh
}

func (s *Calendar) Share(ctx context.Context, orgID, ownerID, kind, granteeID string, canEdit bool) error {
	if sh := s.shares(); sh != nil {
		return sh.Share(ctx, orgID, ownerID, kind, granteeID, canEdit)
	}
	return calendar.ErrShare
}

func (s *Calendar) Unshare(ctx context.Context, orgID, ownerID, shareID string) error {
	if sh := s.shares(); sh != nil {
		return sh.Unshare(ctx, orgID, ownerID, shareID)
	}
	return calendar.ErrNotFound
}

func (s *Calendar) MyShares(ctx context.Context, orgID, ownerID string) ([]calendar.Share, error) {
	if sh := s.shares(); sh != nil {
		return sh.MyShares(ctx, orgID, ownerID)
	}
	return nil, nil
}

func (s *Calendar) SharedWithMe(ctx context.Context, orgID, viewerID string) ([]calendar.Shared, error) {
	if sh := s.shares(); sh != nil {
		return sh.SharedWithMe(ctx, orgID, viewerID)
	}
	return nil, nil
}

// canSee is whether the viewer has been given the owner's calendar, and whether they may edit it.
func (s *Calendar) canSee(ctx context.Context, orgID, viewerID, ownerID string) (seen, edit bool, err error) {
	all, err := s.SharedWithMe(ctx, orgID, viewerID)
	if err != nil {
		return false, false, err
	}
	for _, sh := range all {
		if sh.OwnerID == ownerID {
			return true, sh.CanEdit, nil
		}
	}
	return false, false, nil
}

// SharedBetween is the personal events of each owner named who has shared with the viewer, read from EmberOPS. An owner who has
// not shared is skipped. Department events are not a person's calendar and are left out, as they are in Postgres.
func (s *Calendar) SharedBetween(ctx context.Context, orgID, viewerID string, owners []string, from, to time.Time) ([]calendar.Entry, error) {
	if to.Before(from) {
		from, to = to, from
	}
	if len(owners) == 0 {
		return nil, nil
	}
	granted, err := s.SharedWithMe(ctx, orgID, viewerID)
	if err != nil {
		return nil, err
	}
	emails, err := s.Dir.Emails(ctx)
	if err != nil {
		return nil, err
	}
	var out []calendar.Entry
	for _, owner := range owners {
		var g *calendar.Shared
		for i := range granted {
			if granted[i].OwnerID == owner {
				g = &granted[i]
			}
		}
		email := emails[owner]
		if g == nil || email == "" {
			continue
		}
		rows, err := s.C.PersonEvents(ctx, email, fmt.Sprint(s.tsv(to)), fmt.Sprint(s.tsv(from)), false)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.S("hearth_space") != "" || r.S("owner") != email || r.S("hearth_deleted_at") != "" {
				continue
			}
			out = append(out, calendar.Entry{ID: idOf(r), Kind: calendar.KindEvent, Title: r.S("subject"), Notes: r.S("description"),
				Place: r.S("hearth_location"), StartsAt: r.T("starts_on", s.loc()), EndsAt: r.T("ends_on", s.loc()), AllDay: r.B("all_day"),
				OwnerName: g.OwnerName, OwnerID: owner, Shared: true, Editable: g.CanEdit})
		}
	}
	return out, nil
}

// CreateOn adds an event to a colleague's calendar, for a person who gave the actor edit rights. The event is the owner's.
func (s *Calendar) CreateOn(ctx context.Context, orgID, actorID, ownerID string, p calendar.Params) (*calendar.Entry, error) {
	_, edit, err := s.canSee(ctx, orgID, actorID, ownerID)
	if err != nil {
		return nil, err
	}
	if !edit {
		return nil, calendar.ErrNotFound
	}
	p.SpaceID = ""
	// Written as Hearth's service account, not as the colleague: EmberOPS makes the signed-in person the owner of what they write, and
	// this event is the calendar owner's. Live 2.56.0 filed it under the colleague, so it never showed on the owner's calendar.
	return s.Create(emberops.WithUser(ctx, nil), orgID, ownerID, p)
}

// DeleteShared archives an event on a calendar whose owner gave the actor edit rights. An event that is not an EmberOPS one may be
// one in Hearth's own table, which the Postgres service answers for.
func (s *Calendar) DeleteShared(ctx context.Context, orgID, actorID, id string) error {
	ownerEmail, err := s.C.EventOwner(ctx, id)
	if err != nil {
		return err
	}
	if ownerEmail == "" {
		if sh := s.shares(); sh != nil {
			return sh.DeleteShared(ctx, orgID, actorID, id)
		}
		return calendar.ErrNotFound
	}
	emails, err := s.Dir.Emails(ctx)
	if err != nil {
		return err
	}
	var owner string
	for pid, e := range emails {
		if strings.EqualFold(e, ownerEmail) {
			owner = pid
		}
	}
	if owner == "" {
		return calendar.ErrNotFound
	}
	_, edit, err := s.canSee(ctx, orgID, actorID, owner)
	if err != nil {
		return err
	}
	if !edit {
		return calendar.ErrNotFound
	}
	found, was, err := s.C.PersonEventArchive(ctx, ownerEmail, id, true)
	if err != nil {
		return err
	}
	if !found || was {
		return calendar.ErrNotFound
	}
	return s.recordArchive(ctx, orgID, actorID, id, true)
}

// The Executive Calendar and the company view are Hearth's own rules about people and departments, so the Postgres service answers
// them for this store too. Events kept in EmberOPS carry no private flag, so private events are not offered here.
var _ calendar.Executive = (*Calendar)(nil)

func (s *Calendar) exec() calendar.Executive { e, _ := s.Store.(calendar.Executive); return e }

func (s *Calendar) ExecutiveAccess(ctx context.Context, orgID, principalID string) (calendar.Access, error) {
	if e := s.exec(); e != nil {
		return e.ExecutiveAccess(ctx, orgID, principalID)
	}
	return calendar.Access{}, nil
}

func (s *Calendar) Employees(ctx context.Context, orgID string) ([]calendar.Person, error) {
	if e := s.exec(); e != nil {
		return e.Employees(ctx, orgID)
	}
	return nil, nil
}

func (s *Calendar) ExecutiveSpace(ctx context.Context, orgID string) (string, error) {
	if e := s.exec(); e != nil {
		return e.ExecutiveSpace(ctx, orgID)
	}
	return "", nil
}

func (s *Calendar) PrivateEvents() bool { return false }

// ExecutiveTeam is the people in the Executive area, whom the Executive Calendar gathers. The area and its people are Hearth's own rows,
// so the Postgres service answers; without it the page found nobody but the viewer, and Eric's and Yessid's events never showed.
var _ calendar.ExecutiveTeam = (*Calendar)(nil)

func (s *Calendar) ExecutiveTeam(ctx context.Context, orgID string) ([]calendar.Person, error) {
	if t, ok := s.Store.(calendar.ExecutiveTeam); ok {
		return t.ExecutiveTeam(ctx, orgID)
	}
	return nil, nil
}

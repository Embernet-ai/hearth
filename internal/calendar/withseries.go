package calendar

import (
	"context"
	"errors"
	"sort"
	"time"
)

// Repeater is what the page calls to change or remove a repeating event with a scope: this occurrence, the following ones, or all.
type Repeater interface {
	RemoveScoped(ctx context.Context, orgID, actorID, id string, scope Scope) error
	ChangeScoped(ctx context.Context, orgID, actorID, id string, scope Scope, p Params) error
	// Series is the series behind an occurrence id, for a calendar app that wants the whole of it.
	Series() *SeriesService
}

// Recurring wraps a calendar store with repeating events. Single events stay in the store, Postgres or EmberOPS; a series lives in
// Postgres and is expanded into the window being read, so the page, the feed, the assistant and the apps all see the same occurrences.
type Recurring struct {
	Store
	S *SeriesService
}

var _ Store = (*Recurring)(nil)
var _ Repeater = (*Recurring)(nil)

type recurringShared struct{ *Recurring }

var _ Sharing = recurringShared{}

// WithSeries gives a store repeating events. When the store keeps shared calendars, so does the result.
func WithSeries(inner Store, s *SeriesService) Store {
	if sh, ok := inner.(Sharing); ok && s.share == nil {
		s.share = sh
	}
	r := &Recurring{Store: inner, S: s}
	if _, ok := inner.(Sharing); ok {
		return recurringShared{r}
	}
	return r
}

func (r *Recurring) Series() *SeriesService { return r.S }

func (r *Recurring) Between(ctx context.Context, orgID, principalID string, from, to time.Time) ([]Entry, error) {
	es, err := r.Store.Between(ctx, orgID, principalID, from, to)
	if err != nil {
		return nil, err
	}
	rep, err := r.S.Between(ctx, orgID, principalID, from, to)
	if err != nil {
		return nil, err
	}
	if len(rep) == 0 {
		return es, nil
	}
	out := append(es, rep...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	return out, nil
}

func (r *Recurring) Create(ctx context.Context, orgID, actorID string, p Params) (*Entry, error) {
	if p.Rule != "" {
		return r.S.Create(ctx, orgID, actorID, p)
	}
	return r.Store.Create(ctx, orgID, actorID, p)
}

// Delete removes the one occurrence an id names, or a single event.
func (r *Recurring) Delete(ctx context.Context, orgID, actorID, id string) error {
	return r.RemoveScoped(ctx, orgID, actorID, id, ScopeThis)
}

func (r *Recurring) RemoveScoped(ctx context.Context, orgID, actorID, id string, scope Scope) error {
	if IsOccurrence(id) {
		return r.S.Remove(ctx, orgID, actorID, id, scope)
	}
	return r.Store.Delete(ctx, orgID, actorID, id)
}

// ChangeScoped edits a repeating event. A single event is changed by removing it and adding the new one, which is what the page does.
func (r *Recurring) ChangeScoped(ctx context.Context, orgID, actorID, id string, scope Scope, p Params) error {
	if !IsOccurrence(id) {
		return ErrNotARepeat
	}
	return r.S.Change(ctx, orgID, actorID, id, scope, p)
}

func (r *Recurring) Restore(ctx context.Context, orgID, actorID, id string) error {
	if IsOccurrence(id) {
		return r.S.Restore(ctx, orgID, actorID, id)
	}
	return r.Store.Restore(ctx, orgID, actorID, id)
}

func (r *Recurring) Archived(ctx context.Context, orgID, actorID string, limit int) ([]Entry, error) {
	es, err := r.Store.Archived(ctx, orgID, actorID, limit)
	if err != nil {
		return nil, err
	}
	rep, err := r.S.Archived(ctx, orgID, actorID, limit)
	if err != nil {
		return nil, err
	}
	return append(es, rep...), nil
}

// Archives is true: a removed series is kept and can be brought back.
func (r *Recurring) Archives() bool { return true }

// Feed adds the repeating events to the subscribable feed, over the same window the store reads.
func (r *Recurring) Feed(ctx context.Context, token string, now time.Time) (string, []Entry, error) {
	name, es, err := r.Store.Feed(ctx, token, now)
	if err != nil {
		return "", nil, err
	}
	org, principal, err := r.S.feedOwner(ctx, token)
	if err != nil {
		if errors.Is(err, ErrNoFeed) {
			return name, es, nil
		}
		return "", nil, err
	}
	rep, err := r.S.Between(ctx, org, principal, now.AddDate(0, -1, 0), now.AddDate(1, 0, 0))
	if err != nil {
		return "", nil, err
	}
	out := append(es, rep...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	return name, out, nil
}

func (r recurringShared) sharing() Sharing { return r.Store.(Sharing) }

func (r recurringShared) Share(ctx context.Context, orgID, ownerID, kind, granteeID string, canEdit bool) error {
	return r.sharing().Share(ctx, orgID, ownerID, kind, granteeID, canEdit)
}
func (r recurringShared) Unshare(ctx context.Context, orgID, ownerID, shareID string) error {
	return r.sharing().Unshare(ctx, orgID, ownerID, shareID)
}
func (r recurringShared) MyShares(ctx context.Context, orgID, ownerID string) ([]Share, error) {
	return r.sharing().MyShares(ctx, orgID, ownerID)
}
func (r recurringShared) SharedWithMe(ctx context.Context, orgID, viewerID string) ([]Shared, error) {
	return r.sharing().SharedWithMe(ctx, orgID, viewerID)
}

func (r recurringShared) SharedBetween(ctx context.Context, orgID, viewerID string, owners []string, from, to time.Time) ([]Entry, error) {
	es, err := r.sharing().SharedBetween(ctx, orgID, viewerID, owners, from, to)
	if err != nil {
		return nil, err
	}
	rep, err := r.S.SharedBetween(ctx, orgID, viewerID, owners, from, to)
	if err != nil {
		return nil, err
	}
	out := append(es, rep...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	return out, nil
}

func (r recurringShared) CreateOn(ctx context.Context, orgID, actorID, ownerID string, p Params) (*Entry, error) {
	if p.Rule == "" {
		return r.sharing().CreateOn(ctx, orgID, actorID, ownerID, p)
	}
	shared, err := r.sharing().SharedWithMe(ctx, orgID, actorID)
	if err != nil {
		return nil, err
	}
	for _, sh := range shared {
		if sh.OwnerID == ownerID && sh.CanEdit {
			p.SpaceID = ""
			return r.S.createFor(ctx, orgID, actorID, ownerID, p)
		}
	}
	return nil, ErrNotFound
}

func (r recurringShared) DeleteShared(ctx context.Context, orgID, actorID, id string) error {
	if IsOccurrence(id) {
		return r.S.Remove(ctx, orgID, actorID, id, ScopeThis)
	}
	return r.sharing().DeleteShared(ctx, orgID, actorID, id)
}

// DeleteSharedScoped is DeleteShared with a scope, for the page.
func (r recurringShared) RemoveScoped(ctx context.Context, orgID, actorID, id string, scope Scope) error {
	return r.Recurring.RemoveScoped(ctx, orgID, actorID, id, scope)
}

// The Executive side belongs to the store that keeps the people and the departments, which is Postgres. A store without it answers
// that nobody has it, so the page draws no Executive views rather than failing.
func (r *Recurring) exec() Executive { e, _ := r.Store.(Executive); return e }

func (r *Recurring) ExecutiveAccess(ctx context.Context, orgID, principalID string) (Access, error) {
	if e := r.exec(); e != nil {
		return e.ExecutiveAccess(ctx, orgID, principalID)
	}
	return Access{}, nil
}

func (r *Recurring) Employees(ctx context.Context, orgID string) ([]Person, error) {
	if e := r.exec(); e != nil {
		return e.Employees(ctx, orgID)
	}
	return nil, nil
}

func (r *Recurring) ExecutiveSpace(ctx context.Context, orgID string) (string, error) {
	if e := r.exec(); e != nil {
		return e.ExecutiveSpace(ctx, orgID)
	}
	return "", nil
}

func (r *Recurring) PrivateEvents() bool {
	e := r.exec()
	return e != nil && e.PrivateEvents()
}

var _ Executive = (*Recurring)(nil)

// The list of calendars a person ticked and their colours (prefs.go) belong to Postgres too. A store without them answers that nothing was
// chosen, so the page draws its default list.
func (r *Recurring) prefs() (Prefs, bool) { p, ok := r.Store.(Prefs); return p, ok }

func (r *Recurring) CalendarPrefs(ctx context.Context, principalID string) (map[string]Pref, error) {
	if p, ok := r.prefs(); ok {
		return p.CalendarPrefs(ctx, principalID)
	}
	return map[string]Pref{}, nil
}

func (r *Recurring) SetShown(ctx context.Context, orgID, principalID string, targets []string) error {
	if p, ok := r.prefs(); ok {
		return p.SetShown(ctx, orgID, principalID, targets)
	}
	return nil
}

func (r *Recurring) SetColor(ctx context.Context, orgID, principalID, target, color string) error {
	if p, ok := r.prefs(); ok {
		return p.SetColor(ctx, orgID, principalID, target, color)
	}
	return errors.New("calendar: colours are not kept by this calendar")
}

// SpacesOf is the departments whose events the person sees, when the store knows.
func (r *Recurring) SpacesOf(ctx context.Context, principalID string) ([]string, error) {
	if s, ok := r.Store.(interface {
		SpacesOf(context.Context, string) ([]string, error)
	}); ok {
		return s.SpacesOf(ctx, principalID)
	}
	return nil, nil
}

var _ Prefs = (*Recurring)(nil)

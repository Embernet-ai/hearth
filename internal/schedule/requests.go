package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

const requestColumns = `r.id::text, r.kind, r.requester_id::text, rp.display_name, r.shift_id::text, COALESCE(r.other_shift_id::text, ''),
	COALESCE(r.target_id::text, ''), COALESCE(tp.display_name, ''), r.comment, r.status, COALESCE(dp.display_name, ''),
	r.decided_at, r.decision_note, r.created_at
	FROM shift_requests r
	JOIN principals rp ON rp.id = r.requester_id
	LEFT JOIN principals tp ON tp.id = r.target_id
	LEFT JOIN principals dp ON dp.id = r.decided_by`

func scanRequest(row pgx.Row) (*Request, error) {
	x := &Request{}
	if err := row.Scan(&x.ID, &x.Kind, &x.RequesterID, &x.Requester, &x.ShiftID, &x.OtherShiftID, &x.TargetID, &x.Target,
		&x.Comment, &x.Status, &x.DeciderName, &x.DecidedAt, &x.DecisionNote, &x.CreatedAt); err != nil {
		return nil, err
	}
	return x, nil
}

func (s *Service) request(ctx context.Context, q queryRower, orgID, id string, lock bool) (*Request, error) {
	sql := `SELECT ` + requestColumns + ` WHERE r.org_id = $1 AND r.id = $2`
	if lock {
		sql += ` FOR UPDATE OF r`
	}
	x, err := scanRequest(q.QueryRow(ctx, sql, orgID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if x.Shift, err = s.shift(ctx, q, orgID, x.ShiftID); err != nil {
		return nil, err
	}
	if x.OtherShiftID != "" {
		if x.OtherShift, err = s.shift(ctx, q, orgID, x.OtherShiftID); err != nil {
			return nil, err
		}
	}
	return x, nil
}

// Ask files a swap, a drop or an open-shift claim. Nothing approves itself: the manager decides every one.
func (s *Service) Ask(ctx context.Context, orgID, actorID string, p RequestParams) (*Request, error) {
	st, err := s.Settings(ctx, orgID)
	if err != nil {
		return nil, err
	}
	sh, err := s.shift(ctx, s.db, orgID, p.ShiftID)
	if err != nil {
		return nil, fmt.Errorf("%w: no such shift", ErrInvalid)
	}
	if sh.Archived || sh.PublishedAt == nil || !sh.StartsAt.After(s.now()) || sh.Template != "" {
		return nil, fmt.Errorf("%w: that shift is not on the published schedule, or it has started", ErrInvalid)
	}
	req := &Request{ID: uuid.NewString(), Kind: p.Kind, RequesterID: actorID, ShiftID: sh.ID, Comment: strings.TrimSpace(p.Comment), Status: "pending"}
	switch p.Kind {
	case "drop":
		if !st.AllowDrops {
			return nil, fmt.Errorf("%w: giving shifts away is turned off", ErrInvalid)
		}
		if sh.PersonID != actorID {
			return nil, fmt.Errorf("%w: you can only give away your own shift", ErrInvalid)
		}
	case "swap":
		if !st.AllowSwaps {
			return nil, fmt.Errorf("%w: swapping shifts is turned off", ErrInvalid)
		}
		if sh.PersonID != actorID {
			return nil, fmt.Errorf("%w: you can only swap your own shift", ErrInvalid)
		}
		other, err := s.shift(ctx, s.db, orgID, p.OtherShiftID)
		if err != nil || other.PersonID == "" || other.PersonID == actorID || other.Archived || other.PublishedAt == nil || !other.StartsAt.After(s.now()) {
			return nil, fmt.Errorf("%w: pick a published, upcoming shift of somebody else's to swap with", ErrInvalid)
		}
		if st.RestrictToMatch && (other.SiteID != sh.SiteID || other.PositionID != sh.PositionID) {
			return nil, fmt.Errorf("%w: swaps are limited to the same location and position", ErrInvalid)
		}
		req.OtherShiftID, req.TargetID = other.ID, other.PersonID
	case "claim":
		if sh.PersonID != "" {
			return nil, fmt.Errorf("%w: only an open shift can be claimed", ErrInvalid)
		}
		if st.RestrictToMatch {
			var okPos, okSite bool
			if err := s.db.QueryRow(ctx, `SELECT ($2 = '' OR EXISTS (SELECT 1 FROM principal_positions WHERE principal_id = $1 AND position_id::text = $2)),
				(NOT EXISTS (SELECT 1 FROM principal_sites WHERE principal_id = $1) OR EXISTS (SELECT 1 FROM principal_sites WHERE principal_id = $1 AND site_id::text = $3))`,
				actorID, sh.PositionID, sh.SiteID).Scan(&okPos, &okSite); err != nil {
				return nil, err
			}
			if !okPos || !okSite {
				return nil, fmt.Errorf("%w: you are not set up for that position and location", ErrInvalid)
			}
		}
	default:
		return nil, fmt.Errorf("%w: a request is a swap, a drop or a claim", ErrInvalid)
	}
	var dup bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM shift_requests WHERE org_id = $1 AND requester_id = $2 AND shift_id = $3 AND status = 'pending')`,
		orgID, actorID, sh.ID).Scan(&dup); err != nil {
		return nil, err
	}
	if dup {
		return nil, fmt.Errorf("%w: you already have a request waiting on that shift", ErrInvalid)
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO shift_requests (id, org_id, kind, requester_id, shift_id, other_shift_id, target_id, comment)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,NULLIF($7,'')::uuid,$8)`,
		req.ID, orgID, req.Kind, actorID, req.ShiftID, req.OtherShiftID, req.TargetID, req.Comment); err != nil {
		return nil, fmt.Errorf("schedule: ask: %w", err)
	}
	out, err := s.request(ctx, s.db, orgID, req.ID, false)
	if err != nil {
		return nil, err
	}
	s.mirrorTo(ctx, DocShiftRequest, out.ID, RequestDoc(*out))
	if s.notify != nil {
		if ids, err := s.Deciders(ctx, orgID, actorID); err == nil {
			s.notify.RequestMade(ctx, orgID, out, ids)
		}
	}
	return out, nil
}

// Requests lists requests: scope "mine" is the caller's own, "decide" (the default) is the ones they may decide,
// pending first. Each carries its automatic checks.
func (s *Service) Requests(ctx context.Context, orgID, actorID, scope string) ([]Request, error) {
	var rows pgx.Rows
	var err error
	switch scope {
	case "mine":
		rows, err = s.db.Query(ctx, `SELECT `+requestColumns+` WHERE r.org_id = $1 AND (r.requester_id = $2 OR r.target_id = $2)
			ORDER BY r.created_at DESC LIMIT 100`, orgID, actorID)
	case "", "decide":
		rows, err = s.db.Query(ctx, `SELECT `+requestColumns+`
			WHERE r.org_id = $1 AND r.requester_id <> $2 AND (
			      EXISTS (SELECT 1 FROM capability_grants g WHERE g.org_id = $1 AND g.principal_id = $2 AND g.capability IN ('super_admin', 'people'))
			   OR rp.approver_id = $2
			   OR EXISTS (SELECT 1 FROM principal_departments pd JOIN space_managers m ON m.space_id = pd.space_id
			               WHERE pd.principal_id = rp.id AND m.principal_id = $2))
			  AND (r.status = 'pending' OR r.created_at > now() - interval '30 days')
			ORDER BY (r.status = 'pending') DESC, r.created_at DESC LIMIT 200`, orgID, actorID)
	default:
		return nil, fmt.Errorf("%w: scope is decide or mine", ErrInvalid)
	}
	if err != nil {
		return nil, fmt.Errorf("schedule: requests: %w", err)
	}
	var out []Request
	for rows.Next() {
		x, err := scanRequest(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *x)
	}
	rows.Close()
	for i := range out {
		r := &out[i]
		if r.Shift, err = s.shift(ctx, s.db, orgID, r.ShiftID); err != nil {
			return nil, err
		}
		if r.OtherShiftID != "" {
			if r.OtherShift, err = s.shift(ctx, s.db, orgID, r.OtherShiftID); err != nil {
				return nil, err
			}
		}
		if r.Status == "pending" {
			r.Warnings, err = s.requestChecks(ctx, s.db, orgID, r)
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// requestChecks is the automatic check a manager sees beside a request: what the swap, drop or claim would do to
// the people it moves (overtime, eligibility, conflicts, rest).
func (s *Service) requestChecks(ctx context.Context, q queryRower, orgID string, r *Request) ([]Warning, error) {
	var w []Warning
	add := func(person string, sh *Shift) error {
		moved := *sh
		ws, err := s.check(ctx, q, orgID, person, moved)
		w = append(w, ws...)
		return err
	}
	switch r.Kind {
	case "claim":
		if err := add(r.RequesterID, r.Shift); err != nil {
			return nil, err
		}
	case "swap":
		if r.OtherShift == nil {
			return nil, nil
		}
		// Each person takes the other's shift and gives up their own.
		a, b := *r.OtherShift, *r.Shift
		a.ID, b.ID = r.ShiftID, r.OtherShiftID
		if err := add(r.RequesterID, &a); err != nil {
			return nil, err
		}
		if err := add(r.TargetID, &b); err != nil {
			return nil, err
		}
	}
	return dedupe(w), nil
}

// Decide approves or denies a request. Only the people who may decide the requester's time off may, never the requester.
// Approving carries it out: a drop makes the shift open, a claim gives it to the claimant, a swap trades the two. The
// returned warnings are the checks as they stand at approval, such as weekly overtime for a swap.
func (s *Service) Decide(ctx context.Context, orgID, actorID, id string, approve bool, note string) (*Request, []Warning, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	r, err := s.request(ctx, tx, orgID, id, true)
	if err != nil {
		return nil, nil, err
	}
	ok, err := s.mayDecide(ctx, tx, orgID, actorID, r.RequesterID)
	if err != nil {
		return nil, nil, err
	}
	if !ok || r.Status != "pending" {
		return nil, nil, ErrDenied
	}
	var warns []Warning
	status := "denied"
	var moved []string
	if approve {
		status = "approved"
		if warns, err = s.requestChecks(ctx, tx, orgID, r); err != nil {
			return nil, nil, err
		}
		cur, err := s.shift(ctx, tx, orgID, r.ShiftID)
		if err != nil || cur.Archived || !cur.StartsAt.After(s.now()) {
			return nil, nil, fmt.Errorf("%w: that shift has changed or started", ErrInvalid)
		}
		switch r.Kind {
		case "drop":
			if cur.PersonID != r.RequesterID {
				return nil, nil, fmt.Errorf("%w: the shift is no longer theirs", ErrInvalid)
			}
			if err := s.assign(ctx, tx, orgID, cur.ID, ""); err != nil {
				return nil, nil, err
			}
			moved = append(moved, cur.ID)
		case "claim":
			if cur.PersonID != "" {
				return nil, nil, fmt.Errorf("%w: the shift is no longer open", ErrInvalid)
			}
			if err := s.assign(ctx, tx, orgID, cur.ID, r.RequesterID); err != nil {
				return nil, nil, err
			}
			moved = append(moved, cur.ID)
		case "swap":
			other, err := s.shift(ctx, tx, orgID, r.OtherShiftID)
			if err != nil || other.PersonID != r.TargetID || cur.PersonID != r.RequesterID {
				return nil, nil, fmt.Errorf("%w: one of the shifts has changed hands", ErrInvalid)
			}
			if err := s.assign(ctx, tx, orgID, cur.ID, r.TargetID); err != nil {
				return nil, nil, err
			}
			if err := s.assign(ctx, tx, orgID, other.ID, r.RequesterID); err != nil {
				return nil, nil, err
			}
			moved = append(moved, cur.ID, other.ID)
		}
	}
	note = strings.TrimSpace(note)
	if _, err := tx.Exec(ctx, `UPDATE shift_requests SET status=$3, decided_by=$4, decided_at=now(), decision_note=$5 WHERE id=$2 AND org_id=$1`,
		orgID, id, status, actorID, note); err != nil {
		return nil, nil, fmt.Errorf("schedule: decide: %w", err)
	}
	if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionRequestDecide, EntityType: "shift_request", EntityID: id,
		Before: map[string]any{"status": "pending", "kind": r.Kind}, After: map[string]any{"status": status, "note": note, "warnings": warns}}); err != nil {
		return nil, nil, err
	}
	var shifts []Shift
	for _, sid := range moved {
		sh, err := s.shift(ctx, tx, orgID, sid)
		if err != nil {
			return nil, nil, err
		}
		if err := s.syncEvent(ctx, tx, orgID, sh); err != nil {
			return nil, nil, err
		}
		shifts = append(shifts, *sh)
	}
	out, err := s.request(ctx, tx, orgID, id, false)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	for _, sh := range shifts {
		s.mirrorTo(ctx, DocShift, sh.ID, ShiftDoc(sh))
	}
	s.mirrorTo(ctx, DocShiftRequest, out.ID, RequestDoc(*out))
	if s.notify != nil {
		s.notify.RequestDecided(ctx, orgID, actorID, out)
	}
	return out, warns, nil
}

// assign gives a shift to a person (or opens it), and puts it back to scheduled for them to accept.
func (s *Service) assign(ctx context.Context, tx pgx.Tx, orgID, shiftID, personID string) error {
	_, err := tx.Exec(ctx, `UPDATE shifts SET principal_id = NULLIF($3,'')::uuid, status = 'scheduled', alarmed_at = NULL, updated_at = now() WHERE id = $2 AND org_id = $1`,
		orgID, shiftID, personID)
	return err
}

// CancelRequest withdraws the caller's own pending request.
func (s *Service) CancelRequest(ctx context.Context, orgID, actorID, id string) error {
	ct, err := s.db.Exec(ctx, `UPDATE shift_requests SET status = 'cancelled' WHERE id = $2 AND org_id = $1 AND requester_id = $3 AND status = 'pending'`,
		orgID, id, actorID)
	if err != nil {
		return fmt.Errorf("schedule: cancel request: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrDenied
	}
	if r, err := s.request(ctx, s.db, orgID, id, false); err == nil {
		s.mirrorTo(ctx, DocShiftRequest, r.ID, RequestDoc(*r))
	}
	return nil
}

var _ = time.Now

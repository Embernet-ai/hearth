package schedule

import (
	"context"
	"time"
)

// With HEARTH_BACKEND=emberops each record is also kept in EmberOPS, as a Hearth doctype of the
// emberops_hearth addon, the way spaces and teams are copied. Postgres holds the working rows
// (the ids, the indexes and the rules read on every page) and the copy is written after every
// change; stores.Schedule resyncs every five minutes, so a call that failed is made good.

// Doctypes the copy is written to.
const (
	DocPosition     = "Hearth Position"
	DocShift        = "Hearth Shift"
	DocShiftRequest = "Hearth Shift Request"
	DocAvailability = "Hearth Availability"
	DocWage         = "Hearth Wage"
	DocPersonDoc    = "Hearth Person Document"
	DocPunch        = "Hearth Punch"
	DocSiteRules    = "Hearth Site Rules"
)

// Mirror writes one record's copy. Nil in the Postgres back end.
type Mirror func(ctx context.Context, doctype, hearthID string, values map[string]any)

// Events puts a published shift on the person's calendar. Nil in the Postgres back end, which writes
// calendar_events in the same transaction; the EmberOPS back end sets it to write the Event there.
type Events interface {
	// Put makes or changes a shift's event for its person and returns the event's id. existingID and existingPerson are the event
	// the shift had and whose calendar it was on, empty when it had none.
	Put(ctx context.Context, orgID string, sh Shift, existingID, existingPerson string) (string, error)
	// Remove takes an event off its person's calendar.
	Remove(ctx context.Context, orgID, personID, eventID string) error
}

// WithMirror and WithEvents switch the EmberOPS copy on.
func (s *Service) WithMirror(m Mirror) *Service { s.mirror = m; return s }
func (s *Service) WithEvents(e Events) *Service { s.events = e; return s }

// WithoutBackgroundStop is for a back end whose timers only their own person can stop.
func (s *Service) WithoutBackgroundStop() *Service { s.noBackgroundStop = true; return s }

func ts(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}

func tsv(t time.Time) any { return ts(&t) }

func day(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format("2006-01-02")
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func ref(id string) any {
	if id == "" {
		return nil
	}
	return "hearth:" + id
}

func PositionDoc(p Position) map[string]any {
	return map[string]any{"position_name": p.Name, "color": p.Color, "requires_document": p.RequiresDocument, "archived": b2i(p.Archived)}
}

func ShiftDoc(sh Shift) map[string]any {
	return map[string]any{"site": sh.SiteID, "site_name": sh.SiteName, "position": sh.PositionID, "position_name": sh.PositionName,
		"employee": ref(sh.PersonID), "starts_at": tsv(sh.StartsAt), "ends_at": tsv(sh.EndsAt), "break_minutes": sh.BreakMinutes,
		"repeat_rule": sh.RepeatRule, "series": sh.SeriesID, "notes": sh.Notes, "template": sh.Template, "published_at": ts(sh.PublishedAt),
		"status": sh.Status, "archived": b2i(sh.Archived)}
}

func RequestDoc(r Request) map[string]any {
	return map[string]any{"kind": r.Kind, "employee": ref(r.RequesterID), "shift": r.ShiftID, "other_shift": r.OtherShiftID,
		"target": ref(r.TargetID), "comment": r.Comment, "status": r.Status, "decided_at": ts(r.DecidedAt), "decision_note": r.DecisionNote}
}

func AvailabilityDoc(a Availability) map[string]any {
	var wd, sm, em any
	if a.Weekday != nil {
		wd = *a.Weekday
	}
	if a.StartsMin != nil {
		sm = *a.StartsMin
	}
	if a.EndsMin != nil {
		em = *a.EndsMin
	}
	return map[string]any{"employee": ref(a.PersonID), "weekday": wd, "starts_on": day(a.StartsOn), "ends_on": day(a.EndsOn),
		"starts_min": sm, "ends_min": em, "available": b2i(a.Available), "status": a.Status}
}

func WageDoc(w Wage) map[string]any {
	return map[string]any{"employee": ref(w.PersonID), "position": w.PositionID, "rate_cents": w.RateCents, "effective_from": w.EffectiveFrom.Format("2006-01-02")}
}

func DocumentDoc(d Document) map[string]any {
	return map[string]any{"employee": ref(d.PersonID), "doc_name": d.Name, "description": d.Description, "file_key": d.FileKey, "expires_on": day(d.ExpiresOn)}
}

func PunchDoc(p Punch) map[string]any {
	m := map[string]any{"employee": ref(p.PersonID), "shift": p.ShiftID, "site": p.SiteID, "source": p.Source, "punched_in": tsv(p.In),
		"punched_out": ts(p.Out), "flagged": b2i(p.Flagged), "flag_reason": p.FlagReason, "reviewed": b2i(p.Reviewed)}
	if p.DistanceM != nil {
		m["distance_m"] = *p.DistanceM
	}
	if p.Pass != nil {
		m["geofence_pass"] = b2i(*p.Pass)
	}
	return m
}

func SiteRulesDoc(x Site) map[string]any {
	r := x.Rules
	m := map[string]any{"site_name": x.Name, "timezone": x.Timezone, "schedulable": b2i(x.Schedulable), "geofence_on": b2i(r.GeofenceOn),
		"radius_m": r.RadiusM, "pass_rule": r.PassRule, "applies_to": r.AppliesTo, "outside_action": r.OutsideAction,
		"early_minutes": r.EarlyMinutes, "auto_out_minutes": r.AutoOutMins, "allowed_ips": joinLines(r.AllowedIPs)}
	if r.Lat != nil {
		m["lat"] = *r.Lat
	}
	if r.Lng != nil {
		m["lng"] = *r.Lng
	}
	return m
}

func joinLines(l []string) string {
	out := ""
	for i, s := range l {
		if i > 0 {
			out += "\n"
		}
		out += s
	}
	return out
}

func (s *Service) mirrorTo(ctx context.Context, doctype, id string, vals map[string]any) {
	if s.mirror != nil {
		s.mirror(ctx, doctype, id, vals)
	}
}

// Resync writes the copy of every record that may have changed: positions, locations' rules, availability, wages, documents,
// and the shifts, requests and punches of the recent past and near future. It is the safety net behind the inline copies,
// run at start and every five minutes in the EmberOPS back end. Nil mirror does nothing.
func (s *Service) Resync(ctx context.Context) error {
	if s.mirror == nil {
		return nil
	}
	var firstErr error
	note := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, name, color, requires_document, archived_at IS NOT NULL FROM positions`)
	note(err)
	if err == nil {
		for rows.Next() {
			var p Position
			if rows.Scan(&p.ID, &p.Name, &p.Color, &p.RequiresDocument, &p.Archived) == nil {
				s.mirror(ctx, DocPosition, p.ID, PositionDoc(p))
			}
		}
		rows.Close()
	}
	srows, err := s.db.Query(ctx, `SELECT `+siteColumns+` WHERE cs.deleted_at IS NULL AND (cs.schedulable OR cs.lat IS NOT NULL OR cardinality(cs.allowed_ips) > 0)`)
	note(err)
	if err == nil {
		for srows.Next() {
			if x, err := scanSite(srows); err == nil {
				s.mirror(ctx, DocSiteRules, x.ID, SiteRulesDoc(*x))
			}
		}
		srows.Close()
	}
	shrows, err := s.db.Query(ctx, `SELECT `+shiftColumns+` WHERE sh.starts_at > now() - interval '14 days' AND sh.starts_at < now() + interval '120 days'`)
	note(err)
	if err == nil {
		for shrows.Next() {
			if x, err := scanShift(shrows); err == nil {
				s.mirror(ctx, DocShift, x.ID, ShiftDoc(*x))
			}
		}
		shrows.Close()
	}
	rqrows, err := s.db.Query(ctx, `SELECT `+requestColumns+` WHERE r.created_at > now() - interval '90 days'`)
	note(err)
	if err == nil {
		for rqrows.Next() {
			if x, err := scanRequest(rqrows); err == nil {
				s.mirror(ctx, DocShiftRequest, x.ID, RequestDoc(*x))
			}
		}
		rqrows.Close()
	}
	arows, err := s.db.Query(ctx, `SELECT `+availColumns)
	note(err)
	if err == nil {
		if l, err := scanAvail(arows); err == nil {
			for _, a := range l {
				s.mirror(ctx, DocAvailability, a.ID, AvailabilityDoc(a))
			}
		}
	}
	wrows, err := s.db.Query(ctx, `SELECT id::text, principal_id::text, COALESCE(position_id::text, ''), rate_cents, effective_from, archived_at IS NOT NULL FROM wages`)
	note(err)
	if err == nil {
		for wrows.Next() {
			var w Wage
			var arch bool
			if wrows.Scan(&w.ID, &w.PersonID, &w.PositionID, &w.RateCents, &w.EffectiveFrom, &arch) == nil {
				m := WageDoc(w)
				m["archived"] = b2i(arch)
				s.mirror(ctx, DocWage, w.ID, m)
			}
		}
		wrows.Close()
	}
	drows, err := s.db.Query(ctx, `SELECT id::text, principal_id::text, name, description, file_key, expires_on, archived_at IS NOT NULL FROM principal_documents`)
	note(err)
	if err == nil {
		for drows.Next() {
			var d Document
			var arch bool
			if drows.Scan(&d.ID, &d.PersonID, &d.Name, &d.Description, &d.FileKey, &d.ExpiresOn, &arch) == nil {
				m := DocumentDoc(d)
				m["archived"] = b2i(arch)
				s.mirror(ctx, DocPersonDoc, d.ID, m)
			}
		}
		drows.Close()
	}
	prows, err := s.db.Query(ctx, `SELECT `+punchColumns+` WHERE tp.punched_in_at > now() - interval '30 days'`)
	note(err)
	if err == nil {
		if l, err := scanPunches(prows); err == nil {
			for _, p := range l {
				s.mirror(ctx, DocPunch, p.EntryID, PunchDoc(p))
			}
		}
	}
	return firstErr
}

// Off is one stretch of approved time off, whole days, both ends included.
type Off struct {
	PersonID string
	Name     string
	StartsOn time.Time
	EndsOn   time.Time
}

// OffLookup reads approved time off overlapping [from, to] (dates) for everybody. The EmberOPS back end sets it, because time
// off is kept there and Postgres holds none of it; nil reads Postgres.
type OffLookup func(ctx context.Context, orgID string, from, to time.Time) ([]Off, error)

// WithOff switches schedule onto a back end that keeps time off elsewhere.
func (s *Service) WithOff(o OffLookup) *Service { s.off = o; return s }

// ApprovedOff is who is out, and when, over a window. The schedule grid and the shift checks both read it, so what a manager
// sees on the grid and what warns them on a shift are the same answer, wherever time off is kept.
func (s *Service) ApprovedOff(ctx context.Context, orgID string, from, to time.Time) ([]Off, error) {
	if s.off != nil {
		return s.off(ctx, orgID, from, to)
	}
	rows, err := s.db.Query(ctx, `SELECT r.requester_id::text, COALESCE(p.display_name, ''), r.starts_on, r.ends_on FROM time_off_requests r
		LEFT JOIN principals p ON p.id = r.requester_id
		WHERE r.org_id = $1 AND r.status = 'approved' AND r.starts_on <= $3::date AND r.ends_on >= $2::date`,
		orgID, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Off
	for rows.Next() {
		var o Off
		if err := rows.Scan(&o.PersonID, &o.Name, &o.StartsOn, &o.EndsOn); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

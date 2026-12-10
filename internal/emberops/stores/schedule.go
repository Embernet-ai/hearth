package stores

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/emberops/mapping"
	"github.com/Embernet-ai/hearth/internal/schedule"
)

// ScheduleSync is scheduling in the EmberOPS back end. Postgres keeps the working rows (the ids, the indexes and the rules
// read on every page, the same as spaces and teams), and every change is also written to EmberOPS as a Hearth doctype of the
// emberops_hearth addon, since Frappe's HRMS doctypes (Shift Type, Shift Assignment, Shift Request, Employee Checkin,
// Shift Location) are not on the image we ship. Published shifts are Events on the person's calendar there. The time entry
// a punch starts is the time store's own, so it is the Timesheet Detail Hearth already writes.
type ScheduleSync struct {
	Base
	Dir Directory
	Log *slog.Logger
}

var _ schedule.Events = (*ScheduleSync)(nil)

// Write is the schedule.Mirror: one record's copy, written as the service identity. A failure is logged and made good
// by the next resync, so a change in Postgres is never refused because EmberOPS was down for a moment.
func (s *ScheduleSync) Write(ctx context.Context, doctype, hearthID string, vals map[string]any) {
	ctx = emberops.WithUser(ctx, nil)
	if _, err := s.C.Upsert(ctx, doctype, hearthID, vals); err != nil && s.Log != nil {
		s.Log.WarnContext(ctx, "schedule copy to EmberOPS failed; the next resync retries", "doctype", doctype, "id", hearthID, "error", err)
	}
}

// Put writes a shift's calendar Event: Private and owned by the person, as every personal event is. Frappe hides a Private Event
// from everybody but its owner, the service account too, so a change to one that exists goes through the addon's own person
// calls; when the shift is now somebody else's, the old person's event is archived and a new one is made for the new person.
func (s *ScheduleSync) Put(ctx context.Context, orgID string, sh schedule.Shift, existingID, existingPerson string) (string, error) {
	title := "Shift"
	if sh.PositionName != "" {
		title = sh.PositionName
	}
	title += " at " + sh.SiteName
	if existingID != "" && existingPerson == sh.PersonID {
		doc := mapping.TZ{Loc: s.loc()}.EventDoc(mapping.Rec{"id": existingID, "title": title, "notes": sh.Notes, "location": sh.SiteName, "principal_id": sh.PersonID,
			"starts_at": sh.StartsAt.UTC().Format(time.RFC3339), "ends_at": sh.EndsAt.UTC().Format(time.RFC3339), "all_day": false})
		vals := map[string]any{}
		for _, k := range []string{"subject", "description", "hearth_location", "starts_on", "ends_on", "all_day"} {
			if v, ok := doc[k]; ok {
				vals[k] = v
			}
		}
		if email, err := s.email(ctx, existingPerson); err != nil {
			return "", err
		} else if email != "" {
			if found, err := s.C.PersonEventUpdate(ctx, email, existingID, vals); err != nil {
				return "", fmt.Errorf("event: %w", err)
			} else if found {
				return existingID, nil
			}
		}
	}
	if existingID != "" {
		if err := s.Remove(ctx, orgID, existingPerson, existingID); err != nil {
			return "", err
		}
	}
	id := uuid.NewString()
	rec := mapping.Rec{"id": id, "title": title, "notes": sh.Notes, "location": sh.SiteName, "principal_id": sh.PersonID,
		"starts_at": sh.StartsAt.UTC().Format(time.RFC3339), "ends_at": sh.EndsAt.UTC().Format(time.RFC3339), "all_day": false}
	doc := mapping.TZ{Loc: s.loc()}.EventDoc(rec)
	delete(doc, "doctype")
	delete(doc, "hearth_id")
	delete(doc, "owner")
	doc["hearth_deleted_at"] = nil
	emails, err := s.Dir.Emails(ctx)
	if err != nil {
		return "", err
	}
	if e := emails[sh.PersonID]; e != "" {
		doc["owner"] = e
	}
	if _, err := s.C.Upsert(emberops.WithUser(ctx, nil), "Event", id, doc); err != nil {
		return "", fmt.Errorf("event: %w", err)
	}
	return id, nil
}

// Remove takes a shift's Event off the person's calendar the way every calendar removal does: it is archived, not deleted, through
// the addon's call for that person.
func (s *ScheduleSync) Remove(ctx context.Context, orgID, personID, eventID string) error {
	email, err := s.email(ctx, personID)
	if err != nil || email == "" {
		return err
	}
	_, _, err = s.C.PersonEventArchive(ctx, email, eventID, true)
	return err
}

// email is the EmberOPS user a person's calendar belongs to: the addon's person calls name a calendar by its owner's address.
func (s *ScheduleSync) email(ctx context.Context, personID string) (string, error) {
	if personID == "" {
		return "", nil
	}
	emails, err := s.Dir.Emails(ctx)
	if err != nil {
		return "", err
	}
	return emails[personID], nil
}

// ResyncLoop copies everything at start and every five minutes until ctx ends.
func (s *ScheduleSync) ResyncLoop(ctx context.Context, svc *schedule.Service) {
	run := func() {
		c, cancel := context.WithTimeout(ctx, 4*time.Minute)
		defer cancel()
		if err := svc.Resync(c); err != nil && s.Log != nil {
			s.Log.WarnContext(ctx, "schedule resync to EmberOPS", "error", err)
		}
	}
	run()
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

package stores_test

import (
	"context"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/emberops/stores"
	"github.com/Embernet-ai/hearth/internal/schedule"
)

// The schedule is copied to EmberOPS as Hearth doctypes (the image has no HRMS), and a published shift is a Private Event owned
// by the person, taken off the calendar by archiving it like every calendar removal.
func TestScheduleCopiesToEmberOPSAndPutsShiftsOnTheCalendar(t *testing.T) {
	e := newEnv(t)
	s := &stores.ScheduleSync{Base: e.base, Dir: e.dir}

	sh := schedule.Shift{ID: "33333333-3333-3333-3333-333333333333", SiteID: "site-1", SiteName: "Plant One", PositionID: "pos-1", PositionName: "Operator",
		PersonID: ann, StartsAt: time.Date(2030, 3, 5, 13, 0, 0, 0, time.UTC), EndsAt: time.Date(2030, 3, 5, 21, 0, 0, 0, time.UTC), BreakMinutes: 30, Status: "scheduled"}
	s.Write(context.Background(), schedule.DocShift, sh.ID, schedule.ShiftDoc(sh))
	rows := e.f.All(schedule.DocShift)
	if len(rows) != 1 || rows[0]["hearth_id"] != sh.ID || rows[0]["site_name"] != "Plant One" || rows[0]["break_minutes"].(float64) != 30 {
		t.Fatalf("shift copy = %v", rows)
	}
	// Writing again is an update, not a second record.
	sh.BreakMinutes = 45
	s.Write(context.Background(), schedule.DocShift, sh.ID, schedule.ShiftDoc(sh))
	if rows = e.f.All(schedule.DocShift); len(rows) != 1 || rows[0]["break_minutes"].(float64) != 45 {
		t.Fatalf("shift after update = %v", rows)
	}

	// Every other kind of record lands in its own doctype.
	s.Write(context.Background(), schedule.DocPosition, "pos-1", schedule.PositionDoc(schedule.Position{Name: "Operator", Color: "#2563eb"}))
	s.Write(context.Background(), schedule.DocWage, "w1", schedule.WageDoc(schedule.Wage{PersonID: ann, RateCents: 2250, EffectiveFrom: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}))
	s.Write(context.Background(), schedule.DocPunch, "e1", schedule.PunchDoc(schedule.Punch{PersonID: ann, Source: "phone", In: time.Date(2030, 3, 5, 13, 1, 0, 0, time.UTC), Flagged: true, FlagReason: "outside the location's geofence"}))
	for _, dt := range []string{schedule.DocPosition, schedule.DocWage, schedule.DocPunch} {
		if got := len(e.f.All(dt)); got != 1 {
			t.Errorf("%s has %d records, want 1", dt, got)
		}
	}
	if w := e.f.All(schedule.DocWage)[0]; w["employee"] != "EMP-ann" || w["rate_cents"].(float64) != 2250 {
		t.Errorf("wage = %v", w)
	}

	// The calendar: a Private Event owned by the person; removing it archives it.
	id, err := s.Put(context.Background(), org, sh, "", "")
	if err != nil || id == "" {
		t.Fatalf("put: %q %v", id, err)
	}
	ev := e.f.All("Event")
	if len(ev) != 1 || ev[0]["hearth_id"] != id || ev[0]["owner"] != "ann@example.com" || ev[0]["subject"] != "Operator at Plant One" {
		t.Fatalf("event = %v", ev)
	}
	if id2, err := s.Put(context.Background(), org, sh, id, ann); err != nil || id2 != id || len(e.f.All("Event")) != 1 {
		t.Fatalf("moving the shift made a second event: %q %v", id2, err)
	}
	// When the shift changes hands, Ann's event is archived through her own calendar and Bob gets a new one.
	bobs := sh
	bobs.PersonID = bob
	if id3, err := s.Put(context.Background(), org, bobs, id, ann); err != nil || id3 == id {
		t.Fatalf("a hand-off kept the old event: %q %v", id3, err)
	}
	var mine, theirs int
	for _, ev := range e.f.All("Event") {
		archived := ev["hearth_deleted_at"] != nil && ev["hearth_deleted_at"] != ""
		switch {
		case ev["owner"] == "ann@example.com" && archived:
			mine++
		case ev["owner"] == "bob@example.com" && !archived:
			theirs++
		}
	}
	if mine != 1 || theirs != 1 {
		t.Fatalf("after the hand-off Ann has %d archived events and Bob %d live ones, want 1 and 1: %v", mine, theirs, e.f.All("Event"))
	}
	// Removing an event that is already archived is not an error, and Bob's live event comes off the same way.
	if err := s.Remove(context.Background(), org, ann, id); err != nil {
		t.Fatal(err)
	}
	var bobEvent string
	for _, ev := range e.f.All("Event") {
		if ev["owner"] == "bob@example.com" {
			bobEvent, _ = ev["hearth_id"].(string)
		}
	}
	if err := s.Remove(context.Background(), org, bob, bobEvent); err != nil {
		t.Fatal(err)
	}
	for _, ev := range e.f.All("Event") {
		if ev["hearth_deleted_at"] == nil || ev["hearth_deleted_at"] == "" {
			t.Fatalf("a removed shift's event was not archived: %v", ev)
		}
	}
}

package schedule

import (
	"context"
	"time"
)

// Store is what the rest of Hearth calls on scheduling. *Service, backed by Postgres, is the
// standalone implementation; with HEARTH_BACKEND=emberops the same calls are served by
// internal/emberops/stores.Schedule, which keeps each record in EmberOPS. Callers hold a Store.
type Store interface {
	Caps(ctx context.Context, orgID, actorID string) (Capabilities, error)
	Settings(ctx context.Context, orgID string) (Settings, error)
	// ApprovedOff is who is out, and when, over a window of dates, wherever time off is kept.
	ApprovedOff(ctx context.Context, orgID string, from, to time.Time) ([]Off, error)
	SetSettings(ctx context.Context, orgID, actorID string, s Settings) error

	// Locations.
	Sites(ctx context.Context, orgID, actorID string) ([]Site, error)
	SetSite(ctx context.Context, orgID, actorID, siteID string, u SiteUpdate) (*Site, error)
	CreateSite(ctx context.Context, orgID, actorID string, in NewSite) (*Site, error)
	Companies(ctx context.Context, orgID, actorID string) ([]CompanyRef, error)

	// People are who can be put on the schedule: active people not hidden from it.
	People(ctx context.Context, orgID, actorID string) ([]PersonRef, error)

	// Positions.
	Positions(ctx context.Context, orgID string, archived bool) ([]Position, error)
	SavePosition(ctx context.Context, orgID, actorID string, p Position) (*Position, error)
	ArchivePosition(ctx context.Context, orgID, actorID, id string, archive bool) error

	// Shifts.
	Shifts(ctx context.Context, orgID, actorID string, f ShiftFilter) ([]Shift, error)
	CreateShifts(ctx context.Context, orgID, actorID string, p ShiftParams) ([]Shift, []Warning, error)
	ChangeShift(ctx context.Context, orgID, actorID, id string, c ShiftChange) (*Shift, []Warning, error)
	ArchiveShift(ctx context.Context, orgID, actorID, id string, archive bool) error
	// ArchiveShifts removes or restores a long-term shift by scope: this day, this and following, the whole shift or a range.
	ArchiveShifts(ctx context.Context, orgID, actorID, id string, archive bool, r Removal) (int, error)
	Publish(ctx context.Context, orgID, actorID string, from, to time.Time, siteID string) (int, error)
	Respond(ctx context.Context, orgID, actorID, shiftID string, confirm bool) error
	Templates(ctx context.Context, orgID, actorID string) ([]string, error)
	SaveWeekTemplate(ctx context.Context, orgID, actorID, name string, weekStart time.Time, siteID string) (int, error)
	ApplyTemplate(ctx context.Context, orgID, actorID, name string, weekStart time.Time) (int, error)
	CopyWeek(ctx context.Context, orgID, actorID string, from, to time.Time, siteID string) (int, error)
	CheckShift(ctx context.Context, orgID, personID string, sh Shift) ([]Warning, error)

	// Swaps, drops and open-shift claims.
	Ask(ctx context.Context, orgID, actorID string, p RequestParams) (*Request, error)
	Requests(ctx context.Context, orgID, actorID, scope string) ([]Request, error)
	Decide(ctx context.Context, orgID, actorID, id string, approve bool, note string) (*Request, []Warning, error)
	CancelRequest(ctx context.Context, orgID, actorID, id string) error

	// Availability.
	Availabilities(ctx context.Context, orgID, actorID, personID string, pendingOnly bool) ([]Availability, error)
	SetAvailability(ctx context.Context, orgID, actorID, personID string, p AvailabilityParams) (*Availability, error)
	DecideAvailability(ctx context.Context, orgID, actorID, id string, approve bool) error
	ArchiveAvailability(ctx context.Context, orgID, actorID, id string) error

	// Profile: positions, locations, pay, wages, documents, the kiosk PIN.
	Profile(ctx context.Context, orgID, actorID, personID string) (*Profile, error)
	SetProfile(ctx context.Context, orgID, actorID, personID string, u ProfileUpdate) error
	SetNotify(ctx context.Context, orgID, actorID, personID string, notifyIDs []string) error
	SetNotes(ctx context.Context, orgID, actorID, personID, body string) error
	AddWage(ctx context.Context, orgID, actorID, personID string, w Wage) (*Wage, error)
	ArchiveWage(ctx context.Context, orgID, actorID, id string) error
	AddDocument(ctx context.Context, orgID, actorID, personID string, d Document) (*Document, error)
	ArchiveDocument(ctx context.Context, orgID, actorID, id string) error
	SetKioskPIN(ctx context.Context, orgID, actorID, personID, pin string) error

	// The time clock.
	ClockIn(ctx context.Context, orgID, actorID string, p PunchParams) (*Punch, error)
	ClockOut(ctx context.Context, orgID, actorID string, p PunchParams) (*Punch, error)
	KioskPunch(ctx context.Context, orgID, actorID, personID, pin string, p PunchParams) (*Punch, error)
	ClockNow(ctx context.Context, orgID, actorID string) (*Now, error)
	FlaggedPunches(ctx context.Context, orgID, actorID string) ([]Punch, error)
	ReviewPunch(ctx context.Context, orgID, actorID, entryID string) error
	AutoClockOut(ctx context.Context, now time.Time) (int, error)
	// SendAlarms tells people about shifts starting within their shift alarm lead time, once each.
	SendAlarms(ctx context.Context, now time.Time) (int, error)
	// Coverage is a day's schedule against its punches, for the daily report.
	Coverage(ctx context.Context, orgID, actorID string, day time.Time) ([]CoverageRow, error)

	// Reports.
	Summary(ctx context.Context, orgID, actorID string, from, to time.Time) (*Summary, error)
	// GustoCSV writes the approved time in the window as Gusto's hours import file.
	GustoCSV(ctx context.Context, orgID, actorID string, from, to time.Time, w func(row []string) error) error
}

// Notifier tells people about shifts and requests. Optional; nil sends nothing.
type Notifier interface {
	ShiftsPublished(ctx context.Context, orgID, actorID string, personIDs []string, count int)
	RequestMade(ctx context.Context, orgID string, r *Request, deciders []string)
	RequestDecided(ctx context.Context, orgID, deciderID string, r *Request)
	// ShiftAlarm tells one person their shift is coming up, on the channel they chose (email, push or both).
	ShiftAlarm(ctx context.Context, orgID, personID string, sh Shift, channel string)
}

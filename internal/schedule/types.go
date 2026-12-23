package schedule

import (
	"errors"
	"sort"
	"time"
)

var (
	ErrNotFound = errors.New("schedule: not found")
	ErrDenied   = errors.New("schedule: you cannot do that")
	ErrInvalid  = errors.New("schedule: invalid request")
	// ErrNeedsOverride is a shift for somebody whose certification for the position has
	// expired. A manager schedules it anyway by saying so, and the override is audit logged.
	ErrNeedsOverride = errors.New("schedule: certification expired, a manager can override")
	// ErrBlocked is a punch the location refuses (outside action block).
	ErrBlocked = errors.New("schedule: that punch is outside the location's geofence")
	// ErrTooEarly is a clock-in before the location's earliest clock-in for the shift.
	ErrTooEarly = errors.New("schedule: too early to clock in for that shift")
	ErrBadPIN   = errors.New("schedule: wrong PIN")
)

// Warning is something scheduling says about a shift without refusing it.
type Warning struct {
	// Code is overtime, conflict, unavailable, time_off, certification, position or site.
	Code    string `json:"code"`
	Message string `json:"message"`
	// PersonID is who it is about.
	PersonID string `json:"person_id,omitempty"`
}

type Position struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Color            string `json:"color"`
	RequiresDocument string `json:"requires_document"`
	Archived         bool   `json:"archived"`
}

// Site is a location as scheduling sees it: a company site with its coordinates and clock-in rules.
type Site struct {
	ID          string `json:"id"`
	CompanyID   string `json:"company_id"`
	Company     string `json:"company"`
	Name        string `json:"name"`
	Location    string `json:"location"`
	Timezone    string `json:"timezone"`
	Schedulable bool   `json:"schedulable"`
	Rules       Rules  `json:"rules"`
}

// SiteUpdate is what an admin sets on a location. Nil leaves a field alone.
type SiteUpdate struct {
	Name          *string   `json:"name"`
	Location      *string   `json:"location"`
	Lat           *float64  `json:"lat"`
	Lng           *float64  `json:"lng"`
	ClearPin      bool      `json:"clear_pin"`
	Timezone      *string   `json:"timezone"`
	Schedulable   *bool     `json:"schedulable"`
	GeofenceOn    *bool     `json:"geofence_on"`
	RadiusM       *int      `json:"radius_m"`
	PassRule      *string   `json:"pass_rule"`
	AppliesTo     *string   `json:"applies_to"`
	OutsideAction *string   `json:"outside_action"`
	EarlyMinutes  *int      `json:"early_minutes"`
	AutoOutMins   *int      `json:"auto_out_minutes"`
	AllowedIPs    *[]string `json:"allowed_ips"`
}

type Shift struct {
	ID            string     `json:"id"`
	SiteID        string     `json:"site_id"`
	SiteName      string     `json:"site_name"`
	PositionID    string     `json:"position_id"`
	PositionName  string     `json:"position_name"`
	PositionColor string     `json:"position_color"`
	PersonID      string     `json:"person_id"`
	PersonName    string     `json:"person_name"`
	StartsAt      time.Time  `json:"starts_at"`
	EndsAt        time.Time  `json:"ends_at"`
	BreakMinutes  int        `json:"break_minutes"`
	RepeatRule    string     `json:"repeat_rule"`
	SeriesID      string     `json:"series_id"`
	Notes         string     `json:"notes"`
	Template      string     `json:"template"`
	PublishedAt   *time.Time `json:"published_at"`
	Status        string     `json:"status"`
	Archived      bool       `json:"archived"`
}

// Open is a shift nobody holds yet.
func (s *Shift) Open() bool { return s.PersonID == "" }

// Hours is the shift's length less its break.
func (s *Shift) Hours() float64 { return Hours(s.StartsAt, s.EndsAt, s.BreakMinutes) }

// ShiftParams is the shift form: date and times (as instants), break, repeat, location, position, people, notes.
type ShiftParams struct {
	SiteID       string    `json:"site_id"`
	PositionID   string    `json:"position_id"`
	PersonIDs    []string  `json:"person_i_ds"` // none is an open shift
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	BreakMinutes int       `json:"break_minutes"`
	Notes        string    `json:"notes"`
	// Repeat: "" none, "weeks" every EveryWeeks weeks, "weekdays" Monday to Friday; both until RepeatUntil.
	Repeat      string    `json:"repeat"`
	EveryWeeks  int       `json:"every_weeks"`
	RepeatUntil time.Time `json:"repeat_until"`
	Publish     bool      `json:"publish"`
	// Override says a manager schedules a person despite an expired certification.
	Override     bool   `json:"override"`
	OverrideNote string `json:"override_note"`
	// Template saves the shift as a named template instead of putting it on the schedule.
	Template string `json:"template"`
}

// ShiftChange changes one shift. Nil leaves a field alone.
type ShiftChange struct {
	SiteID       *string    `json:"site_id"`
	PositionID   *string    `json:"position_id"`
	PersonID     *string    `json:"person_id"` // "" makes it open
	StartsAt     *time.Time `json:"starts_at"`
	EndsAt       *time.Time `json:"ends_at"`
	BreakMinutes *int       `json:"break_minutes"`
	Notes        *string    `json:"notes"`
	Override     bool       `json:"override"`
	OverrideNote string     `json:"override_note"`
}

// ShiftFilter narrows the schedule.
type ShiftFilter struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	SiteID   string    `json:"site_id"`
	PersonID string    `json:"person_id"`
	// Unpublished includes shifts not yet published; only managers get them.
	Unpublished bool `json:"unpublished"`
}

type Request struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"` // swap, drop, claim
	RequesterID  string     `json:"requester_id"`
	Requester    string     `json:"requester"`
	ShiftID      string     `json:"shift_id"`
	Shift        *Shift     `json:"shift"`
	OtherShiftID string     `json:"other_shift_id"`
	OtherShift   *Shift     `json:"other_shift"`
	TargetID     string     `json:"target_id"`
	Target       string     `json:"target"`
	Comment      string     `json:"comment"`
	Status       string     `json:"status"`
	DeciderName  string     `json:"decider_name"`
	DecidedAt    *time.Time `json:"decided_at"`
	DecisionNote string     `json:"decision_note"`
	CreatedAt    time.Time  `json:"created_at"`
	// Warnings are the automatic checks (overtime, eligibility, conflicts), worked out when listed.
	Warnings []Warning `json:"warnings"`
}

type RequestParams struct {
	Kind         string `json:"kind"`
	ShiftID      string `json:"shift_id"`
	OtherShiftID string `json:"other_shift_id"`
	TargetID     string `json:"target_id"`
	Comment      string `json:"comment"`
}

type Availability struct {
	ID          string     `json:"id"`
	PersonID    string     `json:"person_id"`
	Person      string     `json:"person"`
	Weekday     *int       `json:"weekday"`
	StartsOn    *time.Time `json:"starts_on"`
	EndsOn      *time.Time `json:"ends_on"`
	StartsMin   *int       `json:"starts_min"`
	EndsMin     *int       `json:"ends_min"`
	Available   bool       `json:"available"`
	Status      string     `json:"status"`
	DeciderName string     `json:"decider_name"`
	DecidedAt   *time.Time `json:"decided_at"`
}

type AvailabilityParams struct {
	Weekday   *int       `json:"weekday"`
	StartsOn  *time.Time `json:"starts_on"`
	EndsOn    *time.Time `json:"ends_on"`
	StartsMin *int       `json:"starts_min"`
	EndsMin   *int       `json:"ends_min"`
	Available bool       `json:"available"`
}

type Wage struct {
	ID            string    `json:"id"`
	PersonID      string    `json:"person_id"`
	PositionID    string    `json:"position_id"`
	PositionName  string    `json:"position_name"`
	RateCents     int       `json:"rate_cents"`
	EffectiveFrom time.Time `json:"effective_from"`
}

type Document struct {
	ID          string     `json:"id"`
	PersonID    string     `json:"person_id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	FileKey     string     `json:"file_key"`
	ExpiresOn   *time.Time `json:"expires_on"`
}

// Expired is whether the document has run out at the given moment.
func (d Document) Expired(at time.Time) bool {
	return d.ExpiresOn != nil && d.ExpiresOn.Before(time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, d.ExpiresOn.Location()))
}

// Profile is the "Scheduling & time" tab of a person.
type Profile struct {
	PersonID           string         `json:"person_id"`
	PersonName         string         `json:"person_name"`
	PositionIDs        []string       `json:"position_ids"`
	SiteIDs            []string       `json:"site_ids"`
	NotifyIDs          []string       `json:"notify_ids"`
	PayType            string         `json:"pay_type"`
	MinutesPerWeek     int            `json:"minutes_per_week"`
	RateCents          *int           `json:"rate_cents"`
	HireDate           *time.Time     `json:"hire_date"`
	EmployeeNumber     string         `json:"employee_number"`
	HiddenFromSchedule bool           `json:"hidden_from_schedule"`
	GeofenceExempt     bool           `json:"geofence_exempt"`
	HasKioskPIN        bool           `json:"has_kiosk_pin"`
	ShiftAlarmMinutes  int            `json:"shift_alarm_minutes"`
	ShiftAlarmChannel  string         `json:"shift_alarm_channel"`
	Wages              []Wage         `json:"wages"`
	Documents          []Document     `json:"documents"`
	Availability       []Availability `json:"availability"`
	Attendance         Attendance     `json:"attendance"`
	// Notes is private: empty for the person themselves.
	Notes string `json:"notes"`
}

// Attendance is the counts the profile keeps: late punches, shifts nobody punched for, and flagged punches.
type Attendance struct {
	Late         int `json:"late"`
	NoShow       int `json:"no_show"`
	SickCallouts int `json:"sick_callouts"`
	Flagged      int `json:"flagged"`
}

// ProfileUpdate changes the fields an admin or manager (and, for a few, the person) may. Nil leaves a field alone.
type ProfileUpdate struct {
	PositionIDs        *[]string  `json:"position_ids"`
	SiteIDs            *[]string  `json:"site_ids"`
	PayType            *string    `json:"pay_type"`
	MinutesPerWeek     *int       `json:"minutes_per_week"`
	RateCents          *int       `json:"rate_cents"`
	HireDate           *time.Time `json:"hire_date"`
	EmployeeNumber     *string    `json:"employee_number"`
	HiddenFromSchedule *bool      `json:"hidden_from_schedule"`
	GeofenceExempt     *bool      `json:"geofence_exempt"`
	ShiftAlarmMinutes  *int       `json:"shift_alarm_minutes"`
	ShiftAlarmChannel  *string    `json:"shift_alarm_channel"`
}

type Settings struct {
	WeekStarts         int  `json:"week_starts"`
	OvertimeHours      int  `json:"overtime_hours"`
	ClopeningRestHours int  `json:"clopening_rest_hours"`
	EmployeesSeeAll    bool `json:"employees_see_all"`
	ShiftAcceptance    bool `json:"shift_acceptance"`
	AllowDrops         bool `json:"allow_drops"`
	AllowSwaps         bool `json:"allow_swaps"`
	RestrictToMatch    bool `json:"restrict_to_match"`
}

type Punch struct {
	EntryID    string     `json:"entry_id"`
	PersonID   string     `json:"person_id"`
	Person     string     `json:"person"`
	ShiftID    string     `json:"shift_id"`
	SiteID     string     `json:"site_id"`
	Site       string     `json:"site"`
	Source     string     `json:"source"`
	In         time.Time  `json:"in"`
	Out        *time.Time `json:"out"`
	DistanceM  *float64   `json:"distance_m"`
	Pass       *bool      `json:"pass"`
	Flagged    bool       `json:"flagged"`
	FlagReason string     `json:"flag_reason"`
	Reviewed   bool       `json:"reviewed"`
}

type PunchParams struct {
	SiteID  string `json:"site_id"`
	ShiftID string `json:"shift_id"`
	Source  string `json:"source"` // phone, kiosk, web
	Fix     Fix    `json:"fix"`
	Note    string `json:"note"`
}

// Now is the time clock for the moment: who is in, who is late, and what is flagged.
type Now struct {
	ClockedIn []Punch `json:"clocked_in"`
	Late      []Shift `json:"late"`
	Flagged   []Punch `json:"flagged"`
}

// Summary is the KPI strip for a window.
type Summary struct {
	ScheduledHours float64 `json:"scheduled_hours"`
	Shifts         int     `json:"shifts"`
	LaborCents     int64   `json:"labor_cents"`
	LaborUnknown   bool    `json:"labor_unknown"` // some assigned shift had no rate, so LaborCents is a floor
	OvertimeHours  float64 `json:"overtime_hours"`
	OpenShifts     int     `json:"open_shifts"`
	PendingReqs    int     `json:"pending_reqs"`
	ClockedIn      int     `json:"clocked_in"`
	Unpublished    int     `json:"unpublished"`
}

// Capabilities is what the caller may do on the panel.
type Capabilities struct {
	Manage bool `json:"manage"` // build the schedule, publish, decide requests, edit locations and profiles
	Admin  bool `json:"admin"`  // wages, settings, system roles
}

// PersonRef is somebody who can be put on the schedule.
type PersonRef struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	PositionIDs []string `json:"position_ids"`
	SiteIDs     []string `json:"site_ids"`
}

// CoverageRow is one location's day: who is scheduled, what is open, who has punched in and who is late.
type CoverageRow struct {
	Site      string  `json:"site"`
	Scheduled int     `json:"scheduled"`
	Open      int     `json:"open"`
	ClockedIn int     `json:"clocked_in"`
	Late      int     `json:"late"`
	Flagged   int     `json:"flagged"`
	Hours     float64 `json:"hours"`
}

// NewSite is a location added from Schedule. It always names the company that owns it, because a location is a
// company site.
type NewSite struct {
	CompanyID   string   `json:"company_id"`
	Name        string   `json:"name"`
	Location    string   `json:"location"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
	Timezone    string   `json:"timezone"`
	RadiusM     *int     `json:"radius_m"`
	Schedulable *bool    `json:"schedulable"`
	GeofenceOn  *bool    `json:"geofence_on"`
}

// CompanyRef is a company a location can belong to, for the picker.
type CompanyRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FieldErrors say what is wrong with a location form, one message per field, each one saying how to fix it.
// It is an ErrInvalid, so a caller that only knows ErrInvalid still reports the first message.
type FieldErrors map[string]string

func (f FieldErrors) Error() string {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return ErrInvalid.Error()
	}
	return ErrInvalid.Error() + ": " + f[keys[0]]
}

// Is makes a FieldErrors match ErrInvalid.
func (f FieldErrors) Is(target error) bool { return target == ErrInvalid }

// Package schedule is Hearth's scheduling and time clock: positions, shifts,
// swaps and drops, availability, wages, the geofenced punch and the payroll
// export. It is built on what Hearth already has. A punch starts or stops a
// time entry (internal/timelog), a location is a company site, time off stays
// internal/timeoff, a published shift is a calendar event, and who may decide
// is the same rule that decides time off.
package schedule

import (
	"math"
	"net"
	"strings"
	"time"
)

// Rules is one location's clock-in rules, from company_sites.
type Rules struct {
	Lat           *float64 `json:"lat"`
	Lng           *float64 `json:"lng"`
	GeofenceOn    bool     `json:"geofence_on"`
	RadiusM       int      `json:"radius_m"`
	PassRule      string   `json:"pass_rule"`      // "or": inside the radius or on an allowed IP; "and": both
	AppliesTo     string   `json:"applies_to"`     // "in": clock in only; "both": clock in and out
	OutsideAction string   `json:"outside_action"` // "flag" (the default) or "block"
	EarlyMinutes  int      `json:"early_minutes"`
	AutoOutMins   int      `json:"auto_out_minutes"`
	AllowedIPs    []string `json:"allowed_ips"`
}

// Fix is what a device reported with a punch.
type Fix struct {
	Lat       *float64 `json:"lat"`
	Lng       *float64 `json:"lng"`
	AccuracyM *float64 `json:"accuracy_m"`
	IP        string   `json:"ip"`
}

// Verdict is the evidence a punch keeps: how far from the center, and whether
// it passed. Pass is nil when the location has no geofence to check.
type Verdict struct {
	DistanceM *float64 `json:"distance_m"`
	Pass      *bool    `json:"pass"`
	Flagged   bool     `json:"flagged"`
	Reason    string   `json:"reason"`
}

// Distance is the great-circle distance in meters between two points (haversine).
func Distance(lat1, lng1, lat2, lng2 float64) float64 {
	const earth = 6371008.8
	rad := math.Pi / 180
	dLat, dLng := (lat2-lat1)*rad, (lng2-lng1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return earth * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

// IPAllowed is whether ip is in the list. An entry is an address or a CIDR range.
func IPAllowed(ip string, list []string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	for _, e := range list {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if strings.Contains(e, "/") {
			if _, n, err := net.ParseCIDR(e); err == nil && n.Contains(parsed) {
				return true
			}
			continue
		}
		if x := net.ParseIP(e); x != nil && x.Equal(parsed) {
			return true
		}
	}
	return false
}

// Evaluate judges a punch against a location's rules. exempt is the person's
// geofence exemption. A punch that fails is allowed and flagged unless the
// location's outside action is block, which the caller refuses on Blocked.
// out is true for a clock-out: with applies_to "in" a clock-out is never judged.
func Evaluate(r Rules, f Fix, exempt, out bool) Verdict {
	var v Verdict
	if f.Lat != nil && f.Lng != nil && r.Lat != nil && r.Lng != nil {
		d := Distance(*f.Lat, *f.Lng, *r.Lat, *r.Lng)
		v.DistanceM = &d
	}
	if exempt || !r.GeofenceOn || (out && r.AppliesTo != "both") {
		return v
	}
	inside := v.DistanceM != nil && *v.DistanceM <= float64(r.RadiusM)
	onIP := IPAllowed(f.IP, r.AllowedIPs)
	var pass bool
	switch {
	case r.PassRule == "and":
		pass = inside && onIP
	case len(r.AllowedIPs) == 0:
		pass = inside
	default:
		pass = inside || onIP
	}
	v.Pass = &pass
	if !pass {
		v.Flagged = true
		switch {
		case v.DistanceM == nil && !onIP:
			v.Reason = "no location was sent"
		case v.DistanceM != nil && !inside:
			v.Reason = "outside the location's geofence"
		default:
			v.Reason = "not on an allowed network"
		}
	}
	return v
}

// Blocked is whether the location refuses a punch that did not pass.
func (r Rules) Blocked(v Verdict) bool {
	return v.Pass != nil && !*v.Pass && r.OutsideAction == "block"
}

// Hours is the length of a shift less its break, in hours.
func Hours(start, end time.Time, breakMinutes int) float64 {
	m := end.Sub(start).Minutes() - float64(breakMinutes)
	if m < 0 {
		return 0
	}
	return m / 60
}

// Span is one assigned shift, enough to total a week.
type Span struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Break int       `json:"break"`
}

// WeekStart is the start of the week (in the location's clock, loc) that holds t,
// for a week that starts on weekStarts (0 Sunday to 6).
func WeekStart(t time.Time, weekStarts int, loc *time.Location) time.Time {
	l := t.In(loc)
	d := (int(l.Weekday()) - weekStarts + 7) % 7
	return time.Date(l.Year(), l.Month(), l.Day()-d, 0, 0, 0, 0, loc)
}

// Overtime is the hours over the limit in the week holding the spans, counted
// per calendar week. Weekly, over 40 by default.
func Overtime(spans []Span, limit float64, weekStarts int, loc *time.Location) (total, over float64) {
	byWeek := map[time.Time]float64{}
	for _, s := range spans {
		byWeek[WeekStart(s.Start, weekStarts, loc)] += Hours(s.Start, s.End, s.Break)
	}
	for _, h := range byWeek {
		total += h
		if h > limit {
			over += h - limit
		}
	}
	return total, over
}

package schedule

import (
	"sort"
	"strings"
	"testing"
	"time"
)

// The copy written to EmberOPS must name the addon doctypes' own fields. A key the doctype does not have is dropped there, and
// one it requires and does not get is refused: the first live release sent "requester" where Hearth Shift Request needs "employee"
// and every swap, drop and claim failed to copy.
func TestEachCopyNamesTheFieldsOfItsEmberOPSDoctype(t *testing.T) {
	now := time.Date(2030, 3, 5, 13, 0, 0, 0, time.UTC)
	pass, wd := true, 2
	dist := 12.5
	cases := map[string]struct {
		got  map[string]any
		want string // the doctype's fields, from emberops_hearth spec.py
		must string // fields the doctype requires
	}{
		DocPosition:     {PositionDoc(Position{Name: "Operator", Color: "#112233"}), "archived color position_name requires_document", "position_name"},
		DocShift:        {ShiftDoc(Shift{SiteID: "s", PersonID: "p", StartsAt: now, EndsAt: now}), "archived break_minutes employee ends_at notes position position_name published_at repeat_rule series site site_name starts_at status template", "starts_at ends_at"},
		DocShiftRequest: {RequestDoc(Request{Kind: "drop", RequesterID: "r", ShiftID: "s"}), "comment decision_note decided_at employee kind other_shift shift status target", "kind employee shift"},
		DocAvailability: {AvailabilityDoc(Availability{PersonID: "p", Weekday: &wd, Available: true}), "available employee ends_min ends_on starts_min starts_on status weekday", "employee"},
		DocWage:         {WageDoc(Wage{PersonID: "p", RateCents: 100, EffectiveFrom: now}), "archived effective_from employee position rate_cents", "employee rate_cents effective_from"},
		DocPersonDoc:    {DocumentDoc(Document{PersonID: "p", Name: "CPR"}), "archived description doc_name employee expires_on file_key", "employee doc_name"},
		DocPunch:        {PunchDoc(Punch{PersonID: "p", Source: "phone", In: now, DistanceM: &dist, Pass: &pass}), "distance_m employee flag_reason flagged geofence_pass punched_in punched_out reviewed shift site source", "employee source punched_in"},
		DocSiteRules:    {SiteRulesDoc(Site{Name: "Plant", Rules: Rules{RadiusM: 150}}), "allowed_ips applies_to auto_out_minutes early_minutes geofence_on lat lng outside_action pass_rule radius_m schedulable site_name timezone", "site_name"},
	}
	for doctype, c := range cases {
		fields := map[string]bool{}
		for _, f := range strings.Fields(c.want) {
			fields[f] = true
		}
		var extra []string
		for k := range c.got {
			if !fields[k] {
				extra = append(extra, k)
			}
		}
		sort.Strings(extra)
		if len(extra) > 0 {
			t.Errorf("%s copy sends %v, which the doctype does not have", doctype, extra)
		}
		for _, k := range strings.Fields(c.must) {
			if v, ok := c.got[k]; !ok || v == nil || v == "" {
				t.Errorf("%s copy leaves out %s, which the doctype requires", doctype, k)
			}
		}
	}
}

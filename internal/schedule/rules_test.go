package schedule

import (
	"testing"
	"time"
)

func f64(v float64) *float64 { return &v }

func TestDistance(t *testing.T) {
	// One degree of latitude is about 111.2 km.
	d := Distance(40, -83, 41, -83)
	if d < 111000 || d > 111400 {
		t.Fatalf("distance %v", d)
	}
	if Distance(40, -83, 40, -83) != 0 {
		t.Fatal("same point is not zero")
	}
}

func TestEvaluate(t *testing.T) {
	r := Rules{Lat: f64(41.0), Lng: f64(-81.0), GeofenceOn: true, RadiusM: 150, PassRule: "or", AppliesTo: "in", OutsideAction: "flag",
		AllowedIPs: []string{"203.0.113.0/24", "198.51.100.7"}}
	in := Fix{Lat: f64(41.0005), Lng: f64(-81.0)}
	out := Fix{Lat: f64(41.01), Lng: f64(-81.0)}

	if v := Evaluate(r, in, false, false); v.Pass == nil || !*v.Pass || v.Flagged {
		t.Fatalf("inside should pass: %+v", v)
	}
	v := Evaluate(r, out, false, false)
	if v.Pass == nil || *v.Pass || !v.Flagged || v.DistanceM == nil || *v.DistanceM < 1000 {
		t.Fatalf("outside should flag with a distance: %+v", v)
	}
	// An allowed IP rescues a punch under the or rule.
	out.IP = "203.0.113.9"
	if v := Evaluate(r, out, false, false); v.Flagged {
		t.Fatalf("allowed ip should pass under or: %+v", v)
	}
	// Under and, both are needed.
	r.PassRule = "and"
	if v := Evaluate(r, out, false, false); !v.Flagged {
		t.Fatalf("and needs both: %+v", v)
	}
	in.IP = "198.51.100.7"
	if v := Evaluate(r, in, false, false); v.Flagged {
		t.Fatalf("and with both should pass: %+v", v)
	}
	// Exempt people and clock-outs under "clock in only" are not judged.
	if v := Evaluate(r, out, true, false); v.Pass != nil {
		t.Fatalf("exempt: %+v", v)
	}
	if v := Evaluate(r, out, false, true); v.Pass != nil {
		t.Fatalf("clock out is not judged under in only: %+v", v)
	}
	// A geofence that is off judges nothing but still keeps the distance.
	r.GeofenceOn = false
	if v := Evaluate(r, out, false, false); v.Pass != nil || v.DistanceM == nil {
		t.Fatalf("off: %+v", v)
	}
	// No location sent and no network is flagged with its reason.
	r.GeofenceOn, r.PassRule = true, "or"
	if v := Evaluate(r, Fix{}, false, false); !v.Flagged || v.Reason != "no location was sent" {
		t.Fatalf("no fix: %+v", v)
	}
}

func TestBlocked(t *testing.T) {
	r := Rules{OutsideAction: "block"}
	no := false
	if !r.Blocked(Verdict{Pass: &no}) {
		t.Fatal("block location should refuse")
	}
	r.OutsideAction = "flag"
	if r.Blocked(Verdict{Pass: &no}) {
		t.Fatal("flag location must allow")
	}
}

func TestOvertimeWeekly(t *testing.T) {
	loc := time.UTC
	mon := time.Date(2026, 12, 7, 8, 0, 0, 0, loc) // a Monday
	var spans []Span
	for i := 0; i < 5; i++ {
		s := mon.AddDate(0, 0, i)
		spans = append(spans, Span{Start: s, End: s.Add(9 * time.Hour), Break: 60}) // 8 h each
	}
	total, over := Overtime(spans, 40, 1, loc)
	if total != 40 || over != 0 {
		t.Fatalf("40 h is not overtime: %v %v", total, over)
	}
	s := mon.AddDate(0, 0, 5)
	spans = append(spans, Span{Start: s, End: s.Add(4 * time.Hour)})
	total, over = Overtime(spans, 40, 1, loc)
	if total != 44 || over != 4 {
		t.Fatalf("44 h should be 4 over: %v %v", total, over)
	}
	// The next Monday starts a new week.
	n := mon.AddDate(0, 0, 7)
	spans = append(spans, Span{Start: n, End: n.Add(8 * time.Hour)})
	if _, over = Overtime(spans, 40, 1, loc); over != 4 {
		t.Fatalf("a new week resets: %v", over)
	}
}

func TestWeekStartSunday(t *testing.T) {
	sat := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	if w := WeekStart(sat, 0, time.UTC); w.Weekday() != time.Sunday || w.Day() != 6 {
		t.Fatalf("%v", w)
	}
}

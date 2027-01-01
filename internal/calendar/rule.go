package calendar

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

// ErrRule is a repeat rule that cannot be used.
var ErrRule = errors.New("calendar: that repeat is not one we can keep")

// RuleForm is what the page's repeat controls say, before it becomes a rule.
type RuleForm struct {
	// Freq is none, daily, weekdays, weekly, monthly, yearly.
	Freq     string
	Interval int
	// Days are the weekdays for a weekly repeat: MO, TU, WE, TH, FR, SA, SU.
	Days []string
	// MonthMode is "day" (the same date each month) or "weekday" (the first Monday, the last Friday).
	MonthMode string
	// End is never, on (Until) or after (Count).
	End   string
	Until time.Time
	Count int
	// Start is the first occurrence, which the monthly and yearly forms are read against.
	Start time.Time
}

var weekdayCodes = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

// BuildRule turns the page's controls into an RRULE value. An empty string means the event does not repeat.
func BuildRule(f RuleForm) (string, error) {
	f.Freq = strings.ToLower(strings.TrimSpace(f.Freq))
	if f.Freq == "" || f.Freq == "none" {
		return "", nil
	}
	if f.Interval < 1 {
		f.Interval = 1
	}
	if f.Interval > 999 {
		return "", fmt.Errorf("%w: every %d is too far apart", ErrRule, f.Interval)
	}
	var parts []string
	switch f.Freq {
	case "daily":
		parts = append(parts, "FREQ=DAILY")
	case "weekdays":
		parts = append(parts, "FREQ=WEEKLY", "BYDAY=MO,TU,WE,TH,FR")
		f.Interval = 1
	case "weekly":
		parts = append(parts, "FREQ=WEEKLY")
		days := f.Days
		if len(days) == 0 {
			days = []string{weekdayCodes[f.Start.Weekday()]}
		}
		var ok []string
		for _, d := range days {
			d = strings.ToUpper(strings.TrimSpace(d))
			valid := false
			for _, c := range weekdayCodes {
				valid = valid || c == d
			}
			if !valid {
				return "", fmt.Errorf("%w: %q is not a weekday", ErrRule, d)
			}
			ok = append(ok, d)
		}
		parts = append(parts, "BYDAY="+strings.Join(ok, ","))
	case "monthly":
		parts = append(parts, "FREQ=MONTHLY")
		if f.MonthMode == "weekday" {
			n := (f.Start.Day()-1)/7 + 1
			// The last of its weekday when it falls in the final seven days of the month.
			if f.Start.AddDate(0, 0, 7).Month() != f.Start.Month() {
				n = -1
			}
			parts = append(parts, "BYDAY="+strconv.Itoa(n)+weekdayCodes[f.Start.Weekday()])
		} else {
			parts = append(parts, "BYMONTHDAY="+strconv.Itoa(f.Start.Day()))
		}
	case "yearly":
		parts = append(parts, "FREQ=YEARLY")
	default:
		return "", fmt.Errorf("%w: %q", ErrRule, f.Freq)
	}
	if f.Interval > 1 {
		parts = append(parts, "INTERVAL="+strconv.Itoa(f.Interval))
	}
	switch strings.ToLower(f.End) {
	case "on":
		if f.Until.IsZero() {
			return "", fmt.Errorf("%w: the last day is missing", ErrRule)
		}
		parts = append(parts, "UNTIL="+f.Until.UTC().Format("20060102T150405Z"))
	case "after":
		if f.Count < 1 || f.Count > 1000 {
			return "", fmt.Errorf("%w: a count has to be 1 to 1000", ErrRule)
		}
		parts = append(parts, "COUNT="+strconv.Itoa(f.Count))
	}
	return strings.Join(parts, ";"), nil
}

// ParseRule reads a rule against a first occurrence in a zone and checks it can be expanded.
func ParseRule(rule string, start time.Time, loc *time.Location) (*rrule.RRule, error) {
	rule = strings.TrimPrefix(strings.TrimSpace(rule), "RRULE:")
	if rule == "" {
		return nil, fmt.Errorf("%w: empty", ErrRule)
	}
	opt, err := rrule.StrToROptionInLocation(rule, loc)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRule, err)
	}
	if opt.Freq > rrule.DAILY {
		return nil, fmt.Errorf("%w: repeating by the hour, minute or second is not supported", ErrRule)
	}
	opt.Dtstart = start.In(loc)
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRule, err)
	}
	return r, nil
}

// Describe says a rule in words, for the page.
func Describe(rule string, loc *time.Location) string {
	opt, err := rrule.StrToROptionInLocation(strings.TrimPrefix(rule, "RRULE:"), loc)
	if err != nil {
		return "Repeats"
	}
	n := opt.Interval
	if n < 1 {
		n = 1
	}
	unit := map[rrule.Frequency][2]string{rrule.DAILY: {"day", "days"}, rrule.WEEKLY: {"week", "weeks"}, rrule.MONTHLY: {"month", "months"}, rrule.YEARLY: {"year", "years"}}[opt.Freq]
	var b strings.Builder
	if n == 1 {
		b.WriteString("Every " + unit[0])
	} else {
		fmt.Fprintf(&b, "Every %d %s", n, unit[1])
	}
	if len(opt.Byweekday) > 0 {
		if opt.Freq == rrule.WEEKLY && n == 1 && len(opt.Byweekday) == 5 && isWeekdays(opt.Byweekday) {
			b.Reset()
			b.WriteString("Every weekday")
		} else {
			var names []string
			for _, d := range opt.Byweekday {
				nm := time.Weekday((d.Day() + 1) % 7).String()[:3]
				if d.N() != 0 {
					nm = ordinal(d.N()) + " " + nm
				}
				names = append(names, nm)
			}
			b.WriteString(" on " + strings.Join(names, ", "))
		}
	} else if len(opt.Bymonthday) == 1 {
		fmt.Fprintf(&b, " on day %d", opt.Bymonthday[0])
	}
	switch {
	case opt.Count > 0:
		fmt.Fprintf(&b, ", %d times", opt.Count)
	case !opt.Until.IsZero():
		b.WriteString(", until " + opt.Until.In(loc).Format("Jan 2, 2006"))
	}
	return b.String()
}

func isWeekdays(ds []rrule.Weekday) bool {
	seen := map[int]bool{}
	for _, d := range ds {
		seen[d.Day()] = true
	}
	return seen[0] && seen[1] && seen[2] && seen[3] && seen[4]
}

func ordinal(n int) string {
	switch n {
	case -1:
		return "last"
	case 1:
		return "first"
	case 2:
		return "second"
	case 3:
		return "third"
	case 4:
		return "fourth"
	}
	return strconv.Itoa(n) + "th"
}

// withUntil returns the rule ending just before cut, replacing any COUNT or UNTIL, for splitting a series at "this and following".
func withUntil(rule string, cut time.Time) string {
	var kept []string
	for _, p := range strings.Split(strings.TrimPrefix(rule, "RRULE:"), ";") {
		if strings.HasPrefix(p, "UNTIL=") || strings.HasPrefix(p, "COUNT=") || p == "" {
			continue
		}
		kept = append(kept, p)
	}
	kept = append(kept, "UNTIL="+cut.Add(-time.Second).UTC().Format("20060102T150405Z"))
	return strings.Join(kept, ";")
}

var dayCodes = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

// ShiftRule keeps a repeat on the days its event was moved to: a weekly event moved from Tuesday to Wednesday repeats on Wednesdays, a monthly
// one moved to the 12th repeats on the 12th, and one kept on "the second Tuesday" is kept on the new day's place in its month. A rule with none
// of these (daily, yearly, an interval only) already follows the start.
func ShiftRule(rule string, to, from time.Time, loc *time.Location) string {
	toL, fromL := to.In(loc), from.In(loc)
	days := int(time.Date(toL.Year(), toL.Month(), toL.Day(), 0, 0, 0, 0, time.UTC).Sub(time.Date(fromL.Year(), fromL.Month(), fromL.Day(), 0, 0, 0, 0, time.UTC)) / (24 * time.Hour))
	if days == 0 {
		return rule
	}
	parts := strings.Split(strings.TrimPrefix(rule, "RRULE:"), ";")
	monthly := false
	for _, p := range parts {
		if p == "FREQ=MONTHLY" {
			monthly = true
		}
	}
	for i, p := range parts {
		switch {
		case strings.HasPrefix(p, "BYMONTHDAY=") && monthly:
			parts[i] = "BYMONTHDAY=" + strconv.Itoa(toL.Day())
		case strings.HasPrefix(p, "BYDAY="):
			var out []string
			for _, d := range strings.Split(p[6:], ",") {
				if len(d) > 2 && monthly {
					n := (toL.Day()-1)/7 + 1
					if toL.AddDate(0, 0, 7).Month() != toL.Month() {
						n = -1
					}
					out = append(out, strconv.Itoa(n)+dayCodes[toL.Weekday()])
					continue
				}
				code := d[len(d)-2:]
				at := 0
				for j, c := range dayCodes {
					if c == code {
						at = j
					}
				}
				out = append(out, dayCodes[((at+days)%7+7)%7])
			}
			parts[i] = "BYDAY=" + strings.Join(out, ",")
		}
	}
	return strings.Join(parts, ";")
}

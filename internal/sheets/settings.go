package sheets

import (
	"strings"
	"time"
)

// Settings are the sheet's File > Settings: the locale (how numbers and dates are written), the time zone (what NOW and
// TODAY read), the calculation mode, whether function names show in English, and the sheet's theme and direction.
// The first tab holds them for every tab.
type Settings struct {
	Locale string `json:"locale,omitempty"` // en-US, de-DE, fr-FR and so on; empty is en-US
	Zone   string `json:"zone,omitempty"`   // an IANA name such as America/New_York; empty is UTC
	Calc   string `json:"calc,omitempty"`   // auto or manual; empty is auto
	Theme  *Theme `json:"theme,omitempty"`
	// RTLControls shows the right-to-left buttons all the time (Google's "Always show right-to-left controls").
	RTLControls bool `json:"rtlc,omitempty"`
	// EnglishNames keeps function names in English whatever the locale (Google's "Always use English function names").
	EnglishNames bool `json:"enfn,omitempty"`
}

// Theme is Format > Theme: the font and the palette the sheet's charts, headers and new formatting start from.
type Theme struct {
	Name   string   `json:"name,omitempty"`
	Font   string   `json:"font,omitempty"`
	Colors []string `json:"colors,omitempty"` // up to 8, #rrggbb: text, background, then accents
}

func knownLocale(tag string) bool {
	_, ok := localeTable[tag]
	return ok
}

func (s *Settings) valid() bool {
	if s == nil {
		return true
	}
	if s.Locale != "" && !knownLocale(s.Locale) {
		return false
	}
	if s.Zone != "" {
		if len(s.Zone) > 60 {
			return false
		}
		if _, err := time.LoadLocation(s.Zone); err != nil {
			return false
		}
	}
	if s.Calc != "" && s.Calc != "auto" && s.Calc != "manual" {
		return false
	}
	if t := s.Theme; t != nil {
		if len(t.Name) > 60 || len(t.Font) > 80 || len(t.Colors) > 8 || strings.ContainsAny(t.Font, "{};<>\"'") {
			return false
		}
		for _, c := range t.Colors {
			if !hexColor.MatchString(c) {
				return false
			}
		}
	}
	return true
}

// now is the current wall clock time in the sheet's time zone, written as if it were UTC, which is how serials count.
func (e *Eval) now() time.Time {
	t := time.Now().UTC()
	if e != nil && e.tabs != nil && e.tabs.root.Settings != nil && e.tabs.root.Settings.Zone != "" {
		if loc, err := time.LoadLocation(e.tabs.root.Settings.Zone); err == nil {
			l := t.In(loc)
			return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), l.Nanosecond(), time.UTC)
		}
	}
	return t
}

// Locale is the sheet's locale tag, en-US when none is set.
func (e *Eval) locale() string {
	if e != nil && e.tabs != nil && e.tabs.root.Settings != nil {
		return e.tabs.root.Settings.Locale
	}
	return ""
}

// LocalizeNumber rewrites a formatted number's separators for the locale: 1,234.50 becomes 1.234,50 in de-DE.
func LocalizeNumber(s, locale string) string {
	if ld := localeOf(locale); ld != nil && ld.Dec != "." {
		s = ld.swapMarks(s)
		if ld.Minus != "" && len(s) > 1 && s[0] == '-' && s[1] >= '0' && s[1] <= '9' { // the true minus where Google writes it
			s = ld.Minus + s[1:]
		}
	}
	return s
}

func (g *Grid) setSettings(op Op) error {
	if !op.Settings.valid() {
		return ErrBad
	}
	if op.Settings == nil {
		g.Settings = nil
		return nil
	}
	s := *op.Settings
	g.Settings = &s
	return nil
}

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
}

// Theme is Format > Theme: the font and the palette the sheet's charts, headers and new formatting start from.
type Theme struct {
	Name   string   `json:"name,omitempty"`
	Font   string   `json:"font,omitempty"`
	Colors []string `json:"colors,omitempty"` // up to 8, #rrggbb: text, background, then accents
}

var knownLocales = map[string]bool{"en-US": true, "en-GB": true, "en-CA": true, "en-AU": true, "de-DE": true, "fr-FR": true, "es-ES": true, "es-MX": true, "it-IT": true, "pt-BR": true, "pt-PT": true, "nl-NL": true, "sv-SE": true, "ja-JP": true, "zh-CN": true, "ko-KR": true, "ru-RU": true, "pl-PL": true, "tr-TR": true, "he-IL": true, "ar-SA": true}

func (s *Settings) valid() bool {
	if s == nil {
		return true
	}
	if s.Locale != "" && !knownLocales[s.Locale] {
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

// localeSeps are the decimal and thousands separators a locale writes numbers with.
func localeSeps(locale string) (dec, thou string) {
	switch strings.SplitN(locale, "-", 2)[0] {
	case "de", "es", "it", "pt", "nl", "tr", "pl", "ru", "sv", "fr":
		switch locale {
		case "es-MX":
			return ".", ","
		case "fr-FR", "sv-SE", "ru-RU", "pl-PL":
			return ",", "\u202f"
		case "pt-PT":
			return ",", "\u00a0"
		}
		return ",", "."
	}
	return ".", ","
}

// LocalizeNumber rewrites a formatted number's separators for the locale: 1,234.50 becomes 1.234,50 in de-DE.
func LocalizeNumber(s, locale string) string {
	dec, thou := localeSeps(locale)
	if dec == "." {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '.':
			b.WriteString(dec)
		case ',':
			b.WriteString(thou)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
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

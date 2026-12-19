package sheets

import (
	"strconv"
	"strings"
)

// PrintSetup is how the sheet prints and how its PDF is laid out: the same one for every tab, kept on the first tab.
type PrintSetup struct {
	Orient  string `json:"o,omitempty"`   // l landscape (the default of a sheet that never set one), p portrait
	Paper   string `json:"p,omitempty"`   // a4 (default), letter, legal, a3
	Fit     string `json:"fit,omitempty"` // width fits every column of a tab on one page wide; empty uses Pct
	Pct     int    `json:"pct,omitempty"` // 25 to 200, 100 when absent
	Margins string `json:"m,omitempty"`   // narrow, normal (default), wide
	NoGrid  bool   `json:"ng,omitempty"`  // leave the gridlines out
	Repeat  bool   `json:"rf,omitempty"`  // frozen rows start every page
	Numbers bool   `json:"pn,omitempty"`  // page numbers in the footer
	Header  string `json:"h,omitempty"`   // text over every page; {title}, {tab}, {page}, {pages}
	Footer  string `json:"f,omitempty"`
}

func (p *PrintSetup) valid() bool {
	if p == nil {
		return true
	}
	ok := func(v string, set ...string) bool {
		if v == "" {
			return true
		}
		for _, s := range set {
			if v == s {
				return true
			}
		}
		return false
	}
	return ok(p.Orient, "l", "p") && ok(p.Paper, "a4", "letter", "legal", "a3") && ok(p.Fit, "width") && ok(p.Margins, "narrow", "normal", "wide") &&
		(p.Pct == 0 || (p.Pct >= 25 && p.Pct <= 200)) && len(p.Header) <= 120 && len(p.Footer) <= 120
}

// norm fills in the defaults, so an old sheet prints as it always did: A4 landscape, unscaled, normal margins.
func (p *PrintSetup) norm() PrintSetup {
	var o PrintSetup
	if p != nil {
		o = *p
	}
	if o.Orient == "" {
		o.Orient = "l"
	}
	if o.Paper == "" {
		o.Paper = "a4"
	}
	if o.Pct == 0 {
		o.Pct = 100
	}
	return o
}

func (p PrintSetup) paperSize() (float64, float64) {
	switch p.Paper {
	case "letter":
		return 612, 792
	case "legal":
		return 612, 1008
	case "a3":
		return 842, 1191
	}
	return 595, 842
}

func (p PrintSetup) margin() float64 {
	switch p.Margins {
	case "narrow":
		return 18
	case "wide":
		return 54
	}
	return 30
}

// headGap is the room a header line takes over the table.
func (p PrintSetup) headGap() float64 {
	if p.Header != "" {
		return 12
	}
	return 0
}

// scale is the factor widths and type are drawn at: the fit that puts every column on one page wide, never above 100
// percent, or the chosen percentage.
func (p PrintSetup) scale(total, pageW float64) float64 {
	if p.Fit == "width" && total > pageW {
		return pageW / total
	}
	return float64(p.Pct) / 100
}

func (p PrintSetup) expand(s, title, tab string, page int) string {
	return strings.NewReplacer("{title}", title, "{tab}", tab, "{page}", strconv.Itoa(page), "{pages}", "{nb}").Replace(s)
}

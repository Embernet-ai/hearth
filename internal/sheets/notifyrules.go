package sheets

import (
	"fmt"
	"regexp"
	"strings"
)

// Conditional notifications (Tools > Conditional notifications; Google's help 14099459). A rule watches a range of a tab:
// when a value in it changes, and every extra condition holds on the same row, an email goes to the people the rule
// names. The server works the rules out after each committed edit (NoticesFor), sends the mail as the person who set the
// rule up or last edited it, and keeps what happened for 30 days. A change of format alone, or of a value to what it
// already showed, sends nothing.

// NotifyCond is an extra condition of a rule: the cell of Range that sits where the changed cell sits in the trigger
// range must pass Kind, a condition of the kind conditional formatting has.
type NotifyCond struct {
	Range string `json:"range"`
	Kind  string `json:"kind"`
	V1    string `json:"v1,omitempty"`
	V2    string `json:"v2,omitempty"`
}

// NotifyRule is one rule on a tab.
type NotifyRule struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Range   string       `json:"range"` // the trigger: a column or a custom range
	Conds   []NotifyCond `json:"conds,omitempty"`
	To      []string     `json:"to,omitempty"`      // addresses written into the rule
	ToRange string       `json:"torange,omitempty"` // or a range of cells holding addresses, as big as the trigger range (or one column)
	By      string       `json:"by,omitempty"`      // who set it up or last edited it; the server writes this
}

// MaxNotify bounds the rules on one tab, and the addresses one rule holds.
const (
	MaxNotify     = 50
	MaxNotifyTo   = 50
	MaxNotifyCond = 10
)

var emailRE = regexp.MustCompile(`^[A-Za-z0-9._%+\-']+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

func (r NotifyRule) trigger() (rect, bool) {
	rs := parseRanges(r.Range)
	if len(rs) != 1 || strings.Contains(r.Range, ",") {
		return rect{}, false
	}
	return rs[0], true
}

func (r NotifyRule) valid() bool {
	t, ok := r.trigger()
	if !ok || strings.TrimSpace(r.Name) == "" || len(r.Name) > 100 || len(r.To) > MaxNotifyTo || len(r.Conds) > MaxNotifyCond || t.r2 >= MaxRows || t.c2 >= MaxCols {
		return false
	}
	if len(r.To) == 0 && strings.TrimSpace(r.ToRange) == "" {
		return false
	}
	for _, a := range r.To {
		if !emailRE.MatchString(a) || len(a) > 200 {
			return false
		}
	}
	if r.ToRange != "" {
		rs := parseRanges(r.ToRange)
		if len(rs) != 1 || strings.Contains(r.ToRange, ",") {
			return false
		}
		w, h := rs[0].c2-rs[0].c1, rs[0].r2-rs[0].r1
		if h != t.r2-t.r1 || (w != 0 && w != t.c2-t.c1) {
			return false
		}
	}
	for _, c := range r.Conds {
		rs := parseRanges(c.Range)
		if len(rs) != 1 || strings.Contains(c.Range, ",") || !validCondKind(c.Kind) || len(c.V1) > 500 || len(c.V2) > 500 {
			return false
		}
		if rs[0].r2-rs[0].r1 != t.r2-t.r1 || (rs[0].c2-rs[0].c1 != 0 && rs[0].c2-rs[0].c1 != t.c2-t.c1) {
			return false
		}
	}
	return true
}

func (g *Grid) setNotify(op Op) error {
	id := op.ID
	if op.Notify != nil && id == "" {
		id = op.Notify.ID
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if op.Notify != nil {
		n := *op.Notify
		n.ID = id
		if !n.valid() {
			return ErrBad
		}
		*op.Notify = n
	}
	var out []NotifyRule
	replaced := false
	for _, x := range g.Notify {
		if x.ID != id {
			out = append(out, x)
			continue
		}
		replaced = true
		if op.Notify != nil {
			out = append(out, *op.Notify)
		}
	}
	if !replaced && op.Notify != nil {
		if len(out) >= MaxNotify {
			return ErrBad
		}
		out = append(out, *op.Notify)
	}
	g.Notify = out
	return nil
}

// moveNotify carries each rule's ranges along with the rows and columns; a rule whose trigger goes goes too.
func (g *Grid) moveNotify(row bool, op Op) {
	var out []NotifyRule
	for _, r := range g.Notify {
		if r.Range = shiftRanges(r.Range, row, op.T == "del", op.At, op.N); r.Range == "" {
			continue
		}
		if r.ToRange != "" {
			r.ToRange = shiftRanges(r.ToRange, row, op.T == "del", op.At, op.N)
		}
		var cs []NotifyCond
		for _, c := range r.Conds {
			if c.Range = shiftRanges(c.Range, row, op.T == "del", op.At, op.N); c.Range != "" {
				cs = append(cs, c)
			}
		}
		r.Conds = cs
		if !r.valid() {
			continue
		}
		out = append(out, r)
	}
	g.Notify = out
}

// Notice is one email a committed edit calls for.
type Notice struct {
	Rule    string // the rule's name
	RuleID  string
	By      string // whose rule it is
	To      []string
	Tab     string
	Changes []NoticeChange
}

// NoticeChange is one changed cell of a notice: where, what it showed before and what it shows now, with the row beside it.
type NoticeChange struct {
	Cell, Old, New string
	Row            []string // the cells of the same row, as shown
}

// NoticesFor works out what an edit that took the sheet from old to new calls for. Only value edits count: a cell whose
// shown value did not change, or that only changed format, sends nothing.
func NoticesFor(old, new *Grid, op Op) []Notice {
	if op.T != "set" {
		return nil
	}
	tab := new.Tab(op.Tab)
	otab := old.Tab(op.Tab)
	if tab == nil || otab == nil || len(tab.Notify) == 0 {
		return nil
	}
	ne, oe := NewTabEval(new, op.Tab), NewTabEval(old, op.Tab)
	show := func(e *Eval, g *Grid, a string) string {
		c := g.Cells[a]
		var f *Format
		if c != nil {
			f = c.F
		}
		v := e.Cell(a)
		if v.K == 0 {
			return ""
		}
		return Display(v, f)
	}
	var out []Notice
	for _, rule := range tab.Notify {
		t, ok := rule.trigger()
		if !ok {
			continue
		}
		n := Notice{Rule: rule.Name, RuleID: rule.ID, By: rule.By, Tab: tab.TabName()}
		seen := map[string]bool{}
		for _, s := range op.Cells {
			r, c, ok := ParseAddr(s.C)
			if !ok || r < t.r1 || r > t.r2 || c < t.c1 || c > t.c2 || seen[s.C] {
				continue
			}
			seen[s.C] = true
			was, now := show(oe, otab, s.C), show(ne, tab, s.C)
			if was == now {
				continue
			}
			pass := true
			for _, cd := range rule.Conds {
				cr := parseRanges(cd.Range)[0]
				cc := cr.c1
				if cr.c2 > cr.c1 {
					cc = cr.c1 + (c - t.c1)
				}
				rr := cr.r1 + (r - t.r1)
				v := ne.Cell(Addr(rr, cc))
				if !ne.cond(CondRule{Kind: cd.Kind, V1: cd.V1, V2: cd.V2}, rr, cc, v, rect{cr.r1, cc, cr.r2, cc}) {
					pass = false
					break
				}
			}
			if !pass {
				continue
			}
			ch := NoticeChange{Cell: s.C, Old: was, New: now}
			for cc := 0; cc < min(tab.Cols, 12); cc++ {
				ch.Row = append(ch.Row, show(ne, tab, Addr(r, cc)))
			}
			n.Changes = append(n.Changes, ch)
			if rule.ToRange != "" {
				rr := parseRanges(rule.ToRange)[0]
				cc := rr.c1
				if rr.c2 > rr.c1 {
					cc = rr.c1 + (c - t.c1)
				}
				for _, a := range strings.FieldsFunc(show(ne, tab, Addr(rr.r1+(r-t.r1), cc)), func(x rune) bool { return x == ',' || x == ';' || x == ' ' }) {
					if emailRE.MatchString(a) && !contains(n.To, a) {
						n.To = append(n.To, a)
					}
				}
			}
		}
		if len(n.Changes) == 0 {
			continue
		}
		for _, a := range rule.To {
			if !contains(n.To, a) {
				n.To = append(n.To, a)
			}
		}
		if len(n.To) > 0 {
			out = append(out, n)
		}
	}
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// Text is the body of the email for a notice: what changed, the editor's name, and the row beside each change.
func (n Notice) Text(editor, sheet string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s changed %s in %s (tab %s).\n\nRule: %s\n", editor, plural(len(n.Changes), "cell"), sheet, n.Tab, n.Rule)
	for _, c := range n.Changes {
		fmt.Fprintf(&b, "\n%s: %s -> %s\n  Row: %s\n", c.Cell, orBlank(c.Old), orBlank(c.New), strings.Join(c.Row, " | "))
	}
	return b.String()
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func orBlank(s string) string {
	if s == "" {
		return "(blank)"
	}
	return s
}

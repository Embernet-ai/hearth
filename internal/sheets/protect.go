package sheets

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Protected ranges and sheets. A rule on a tab names a range (empty means the whole tab) and the people who may edit
// it. The server refuses an edit by anyone else before it touches the body (Kind.ApplyAs), so a refused edit never
// reaches the log and the browser, which holds the same rule, only has to show why. A rule with Warn set refuses nobody:
// the page asks first, as Sheets does for "show a warning when editing this range".

// ErrProtected is the answer for an edit that touches a protected range its author may not edit.
var ErrProtected = errors.New("that range is protected, and you are not on its list of editors")

// Protect is one protection rule.
type Protect struct {
	ID      string   `json:"id"`
	Range   string   `json:"range,omitempty"` // empty protects the whole tab
	Desc    string   `json:"desc,omitempty"`
	Warn    bool     `json:"warn,omitempty"`    // only warn, refuse nobody
	Editors []string `json:"editors,omitempty"` // principals who may edit; the first made the rule
}

// MaxProtect bounds the rules on one tab.
const MaxProtect = 100

func (p Protect) rects() []rect {
	if strings.TrimSpace(p.Range) == "" {
		return []rect{{0, 0, MaxRows - 1, MaxCols - 1}}
	}
	return parseRanges(p.Range)
}

func (p Protect) allows(who string) bool { return p.Warn || slices.Contains(p.Editors, who) }

// setProtect sets, replaces or removes a rule. who is the actor ("" when the edit is applied by code that has no actor,
// as the browser's copy does, where the server's refusal is what counts).
func (g *Grid) setProtect(op Op, who string) error {
	id := op.ID
	if op.Prot != nil {
		id = op.Prot.ID
		if op.ID != "" {
			id = op.ID
		}
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if op.Prot != nil {
		if len(op.Prot.Desc) > 200 || len(op.Prot.Editors) > 200 || (strings.TrimSpace(op.Prot.Range) != "" && len(parseRanges(op.Prot.Range)) == 0) {
			return ErrBad
		}
	}
	var out []Protect
	replaced := false
	for _, x := range g.Prot {
		if x.ID != id {
			out = append(out, x)
			continue
		}
		if who != "" && !x.allows(who) {
			return ErrProtected // only an editor changes or lifts the rule
		}
		replaced = true
		if op.Prot != nil {
			n := *op.Prot
			n.ID = id
			out = append(out, n)
		}
	}
	if !replaced && op.Prot != nil {
		if len(out) >= MaxProtect {
			return ErrBad
		}
		n := *op.Prot
		n.ID = id
		if who != "" && !slices.Contains(n.Editors, who) {
			n.Editors = append([]string{who}, n.Editors...)
		}
		out = append(out, n)
	}
	g.Prot = out
	return nil
}

func rectsHit(a, b rect) bool { return a.r1 <= b.r2 && a.r2 >= b.r1 && a.c1 <= b.c2 && a.c2 >= b.c1 }

// Refuses says whether who may not apply op to the sheet as it now stands.
func (g *Grid) Refuses(op Op, who string) bool {
	if who == "" {
		return false
	}
	t := g.Tab(op.Tab)
	if t == nil || len(t.Prot) == 0 {
		return false
	}
	var touched []rect
	switch op.T {
	case "note":
		if r, c, ok := ParseAddr(op.ID); ok {
			touched = append(touched, rect{r, c, r, c})
		}
	case "set":
		for _, s := range op.Cells {
			if r, c, ok := ParseAddr(s.C); ok {
				touched = append(touched, rect{r, c, r, c})
			}
		}
	case "merge", "sort":
		if m := op.Merge; m != nil {
			touched = append(touched, rect{min(m.R1, m.R2), min(m.C1, m.C2), max(m.R1, m.R2), max(m.C1, m.C2)})
		}
	case "ins":
		// a row or column put inside a protected block grows it; one before or after changes nothing in it
		if op.Axis == "r" {
			touched = append(touched, rect{op.At - 1, 0, op.At, MaxCols - 1})
		} else {
			touched = append(touched, rect{0, op.At - 1, MaxRows - 1, op.At})
		}
		for _, p := range t.Prot {
			if p.allows(who) {
				continue
			}
			for _, r := range p.rects() {
				if op.Axis == "r" && r.r1 < op.At && r.r2 >= op.At && r.c1 <= MaxCols {
					return true
				}
				if op.Axis == "c" && r.c1 < op.At && r.c2 >= op.At {
					return true
				}
			}
		}
		return false
	case "del":
		if op.Axis == "r" {
			touched = append(touched, rect{op.At, 0, op.At + op.N - 1, MaxCols - 1})
		} else {
			touched = append(touched, rect{0, op.At, MaxRows - 1, op.At + op.N - 1})
		}
	default:
		return false
	}
	for _, p := range t.Prot {
		if p.allows(who) {
			continue
		}
		for _, pr := range p.rects() {
			for _, x := range touched {
				if rectsHit(pr, x) {
					return true
				}
			}
		}
	}
	return false
}

// ApplyAs is Apply for an edit made by a known person: it refuses what their protection rules forbid.
func (Kind) ApplyAs(body string, raw json.RawMessage, who string) (string, error) {
	g, err := Parse(body)
	if err != nil {
		return "", err
	}
	var op Op
	if err := json.Unmarshal(raw, &op); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBad, err)
	}
	if g.Refuses(op, who) {
		return "", ErrProtected
	}
	if op.T == "notify" && op.Notify != nil {
		n := *op.Notify
		n.By = who // the mail goes out as the person who set the rule up or last edited it
		op.Notify = &n
	}
	if op.T == "protect" {
		t := g.Tab(op.Tab)
		if t == nil {
			return g.String(), nil
		}
		if err := t.setProtect(op, who); err != nil {
			return "", err
		}
		return g.String(), nil
	}
	if err := g.Apply(op); err != nil {
		return "", err
	}
	return g.String(), nil
}

// moveProt carries each rule's range along with its rows and columns; a rule whose block is gone goes too.
func (g *Grid) moveProt(row bool, op Op) {
	var out []Protect
	for _, p := range g.Prot {
		if strings.TrimSpace(p.Range) != "" {
			if p.Range = shiftRanges(p.Range, row, op.T == "del", op.At, op.N); p.Range == "" {
				continue
			}
		}
		out = append(out, p)
	}
	g.Prot = out
}

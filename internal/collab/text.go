package collab

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"unicode/utf16"
)

// Splice replaces D units at P with I. Positions count UTF-16 code units, the way a browser counts them, so the
// page and the server never disagree about where a character is.
type Splice struct {
	P int    `json:"p"`
	D int    `json:"d"`
	I string `json:"i"`
}

// TextOp is one edit of a text: a list of splices written against the text as it was before the edit, in
// descending position and not overlapping, so they apply right to left and none moves another.
type TextOp struct {
	S []Splice `json:"s"`
}

var ErrBadOp = errors.New("that edit does not fit the document")

func ilen(s string) int { return len(utf16.Encode([]rune(s))) }

// text is the Kind for a Markdown document body.
type text struct{}

func (text) Name() string { return "text" }

func (text) Apply(body string, raw json.RawMessage) (string, error) {
	var op TextOp
	if err := json.Unmarshal(raw, &op); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadOp, err)
	}
	return ApplyText(body, op)
}

func (text) Transform(raw, done json.RawMessage) (json.RawMessage, error) {
	var a, b TextOp
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadOp, err)
	}
	if err := json.Unmarshal(done, &b); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadOp, err)
	}
	return json.Marshal(TransformText(a, b, true))
}

// ApplyText applies an op to a text.
func ApplyText(body string, op TextOp) (string, error) {
	u := utf16.Encode([]rune(body))
	ss := append([]Splice(nil), op.S...)
	sort.SliceStable(ss, func(i, j int) bool { return ss[i].P > ss[j].P })
	prev := len(u) + 1
	for _, s := range ss {
		if s.P < 0 || s.D < 0 || s.P+s.D > len(u) || s.P+s.D > prev {
			return "", ErrBadOp
		}
		ins := utf16.Encode([]rune(s.I))
		out := make([]uint16, 0, len(u)-s.D+len(ins))
		out = append(out, u[:s.P]...)
		out = append(out, ins...)
		out = append(out, u[s.P+s.D:]...)
		u = out
		prev = s.P
	}
	return string(utf16.Decode(u)), nil
}

// TransformText rebases a over b, where b is already applied. When both put text at the same place, bFirst says
// b's text comes first. The server always rebases the newcomer over what is committed with bFirst true; a browser
// does the same for its own unconfirmed edit, and the opposite for the incoming edit it must apply.
func TransformText(a, b TextOp, bFirst bool) TextOp {
	cur := a.S
	bs := append([]Splice(nil), b.S...)
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].P > bs[j].P })
	for _, one := range bs {
		var next []Splice
		for _, s := range cur {
			next = append(next, transformOne(s, one, bFirst)...)
		}
		cur = next
	}
	sort.SliceStable(cur, func(i, j int) bool { return cur[i].P > cur[j].P })
	return TextOp{S: cur}
}

func transformOne(a, b Splice, bFirst bool) []Splice {
	bi := ilen(b.I)
	bEnd := b.P + b.D
	delta := bi - b.D
	// where a position in the text before b lands in the text after it, for a point that is only an insertion.
	mapIns := func(x int) int {
		switch {
		case x < b.P:
			return x
		case x == b.P:
			if bFirst {
				return b.P + bi
			}
			return b.P
		case x <= bEnd:
			return b.P + bi
		default:
			return x + delta
		}
	}
	if a.D == 0 {
		return []Splice{{P: mapIns(a.P), D: 0, I: a.I}}
	}
	s, e := a.P, a.P+a.D
	var parts []Splice
	if s < b.P { // the part of a left of b
		l := min(e, b.P) - s
		parts = append(parts, Splice{P: s, D: l})
	}
	if e > bEnd { // the part of a right of b
		st := max(s, bEnd)
		parts = append(parts, Splice{P: st + delta, D: e - st})
	}
	ip := mapIns(s)
	if a.I == "" {
		// nothing to insert; a deletion wholly inside b's deletion vanishes
		sort.SliceStable(parts, func(i, j int) bool { return parts[i].P > parts[j].P })
		return parts
	}
	for i := range parts { // put the insertion on the piece that starts where it lands
		if parts[i].P == ip {
			parts[i].I = a.I
			sort.SliceStable(parts, func(x, y int) bool { return parts[x].P > parts[y].P })
			return parts
		}
	}
	parts = append(parts, Splice{P: ip, I: a.I})
	sort.SliceStable(parts, func(i, j int) bool {
		if parts[i].P != parts[j].P {
			return parts[i].P > parts[j].P
		}
		return parts[i].D > parts[j].D
	})
	return parts
}

// DiffText is the one splice that turns old into new, found by trimming what both share at each end. It is what a
// browser sends for a burst of typing.
func DiffText(old, nw string) TextOp {
	a, b := utf16.Encode([]rune(old)), utf16.Encode([]rune(nw))
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	ea, eb := len(a), len(b)
	for ea > p && eb > p && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	if ea == p && eb == p {
		return TextOp{}
	}
	return TextOp{S: []Splice{{P: p, D: ea - p, I: string(utf16.Decode(b[p:eb]))}}}
}

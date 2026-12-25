package sheets

import (
	"encoding/json"
	"strconv"
	"strings"
)

// A Session is one sheet kept alive between answers, which is what lets the page ask for the cells it is drawing
// instead of sending the whole sheet in and taking every answer back on each edit. The text going in is a list of
// cells, each an address and its content, written with the separators below; the page and this file are the only two
// readers of that format. An edit is a patch of the cells that changed; the cells are worked out when asked for.
type Session struct {
	root   *Grid
	ts     *tabSet
	asts   map[string]*node
	makers map[*Grid]map[string]bool // per tab, the cells whose formulas fill others
	spills int
	slab   []Cell
	feeds  *Feeds
	reader *Eval // only reads formulas, to tell which make arrays
}

// Separators of the compact text. A value holding one of them is written with escOne in front.
const (
	sepField  = '\x1f'
	sepRecord = '\x1e'
	escOne    = '\x1d'
)

func unescapeCompact(s string) string {
	if strings.IndexByte(s, escOne) < 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == escOne && i+1 < len(s) {
			i++
			switch s[i] {
			case '0':
				b.WriteByte(escOne)
			case '1':
				b.WriteByte(sepRecord)
			case '2':
				b.WriteByte(sepField)
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Open starts a session on a sheet. The shape is the sheet as JSON with no cells: its size and its tabs, each with an
// ID, a name and a size. The cells are the compact text, each record a tab ID (empty for the first), an address and
// the content.
func Open(shape string, cells string) (*Session, error) {
	root, err := Parse(shape)
	if err != nil {
		return nil, err
	}
	for _, t := range root.All() {
		t.Cells = make(map[string]*Cell)
	}
	s := &Session{root: root, asts: map[string]*node{}, makers: map[*Grid]map[string]bool{}, feeds: NewFeeds()}
	root.feeds = s.feeds
	var extra struct {
		Customs []string `json:"customs"`
	}
	if json.Unmarshal([]byte(shape), &extra) == nil {
		s.feeds.SetCustoms(extra.Customs) // the page tells the engine which functions the sheet's script defines
	}
	// the cells are allocated together, one slab for the lot, which is much of what opening a big sheet costs
	s.slab = make([]Cell, 0, strings.Count(cells, string(sepRecord)))
	for _, t := range root.All() {
		t.Cells = make(map[string]*Cell, len(s.slab)/len(root.All())+1)
	}
	s.reader = &Eval{asts: s.asts}
	s.apply(cells)
	s.restart()
	return s, nil
}

// apply writes the records into the grid; an empty value clears the cell.
func (s *Session) apply(cells string) {
	for len(cells) > 0 {
		rec := cells
		if i := strings.IndexByte(cells, sepRecord); i >= 0 {
			rec, cells = cells[:i], cells[i+1:]
		} else {
			cells = ""
		}
		i := strings.IndexByte(rec, sepField)
		if i < 0 {
			continue
		}
		j := strings.IndexByte(rec[i+1:], sepField)
		if j < 0 {
			continue
		}
		j += i + 1
		g := s.root.Tab(rec[:i])
		if g == nil {
			continue
		}
		a, v := rec[i+1:j], unescapeCompact(rec[j+1:])
		mk := s.makers[g]
		if mk == nil {
			mk = map[string]bool{}
			s.makers[g] = mk
		}
		if v == "" {
			delete(g.Cells, a)
			delete(mk, a)
			continue
		}
		if s.reader.formulaMakesArray(v) {
			mk[a] = true
		} else {
			delete(mk, a)
		}
		if c := g.Cells[a]; c != nil {
			c.V = v
		} else {
			if len(s.slab) < cap(s.slab) {
				s.slab = append(s.slab, Cell{V: v})
				g.Cells[a] = &s.slab[len(s.slab)-1]
			} else {
				g.Cells[a] = &Cell{V: v}
			}
		}
	}
}

// restart forgets every worked out answer, keeps the formulas already read, and works out the cells that fill others.
func (s *Session) restart() {
	s.ts = &tabSet{root: s.root, ev: map[*Grid]*Eval{}}
	s.feeds.want = map[string]Request{} // asked again by the formulas that still need them
	s.spills = 0
	for _, t := range s.root.All() {
		e := s.ts.eval(t)
		e.asts = s.asts
		e.makers = s.makers[t]
		if e.makers == nil {
			e.makers = map[string]bool{}
		}
		e.Cell("A1") // starts the pass over the cells that make arrays, so every spilled cell is known before any is asked for
	}
	for _, e := range s.ts.ev {
		s.spills += len(e.spill)
	}
}

// Patch changes cells and forgets the answers they may have changed. Which answers those are is every one, worked out
// again only when asked for, so an edit costs what the drawn cells and what they read cost.
func (s *Session) Patch(cells string) {
	s.apply(cells)
	s.restart()
}

// Spills is how many cells an array formula filled beside its own; zero lets the page skip asking an empty cell.
func (s *Session) Spills() int { return s.spills }

// Get is the answer at one address as short text: its kind letter then the value. An empty cell answers nothing.
func (s *Session) Get(tab, a string) string {
	g := s.root.Tab(tab)
	if g == nil {
		return ""
	}
	v := s.ts.eval(g).Cell(a)
	switch v.K {
	case 'n':
		if v.Fmt != "" {
			return "n" + strconv.FormatFloat(v.N, 'g', -1, 64) + string(sepField) + v.Fmt
		}
		return "n" + strconv.FormatFloat(v.N, 'g', -1, 64)
	case 's':
		return "s" + v.S
	case 'b':
		if v.N != 0 {
			return "b1"
		}
		return "b0"
	case 'e':
		return "e" + v.S
	}
	return ""
}

// GetMany answers a list of addresses, separated by single spaces, in one go: the answers of Get, each ended by the
// record separator.
func (s *Session) GetMany(tab, addrs string) string {
	var b strings.Builder
	for len(addrs) > 0 {
		a := addrs
		if i := strings.IndexByte(addrs, ' '); i >= 0 {
			a, addrs = addrs[:i], addrs[i+1:]
		} else {
			addrs = ""
		}
		b.WriteString(s.Get(tab, a))
		b.WriteByte(sepRecord)
	}
	return b.String()
}

// Look is the conditional formatting look of one cell as JSON, "" when no rule touches it.
func (s *Session) Look(tab, a string) string {
	g := s.root.Tab(tab)
	if g == nil || len(g.Cond) == 0 {
		return ""
	}
	l := s.ts.eval(g).Look(a)
	if l == nil {
		return ""
	}
	b, _ := json.Marshal(l)
	return string(b)
}

// Check answers whether text may go in a cell: "ok", "warn" for text a lenient rule marks, or "no" for a strict rule that
// refuses it; then a tab character and the rule's help text.
func (s *Session) Check(tab, a, text string) string {
	g := s.root.Tab(tab)
	if g == nil {
		return "ok"
	}
	ok, rule := s.ts.eval(g).Check(a, text)
	switch {
	case ok:
		return "ok"
	case rule != nil && rule.Strict:
		return "no\t" + rule.Help
	}
	return "warn\t" + rule.Help
}

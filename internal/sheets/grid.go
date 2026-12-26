// Package sheets is Hearth's spreadsheet: a grid of cells with formulas, kept as a document of kind sheet, so folder
// access, history, archive and search are the ones every document has. Several people edit one sheet at once through
// internal/collab; this package is the Kind that layer calls to apply and rebase their edits.
package sheets

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	// MaxRows and MaxCols bound a sheet so one body stays a size a browser can hold and the server can rewrite.
	MaxRows = 100000
	MaxCols = 18278 // A to ZZZ, the same as Google Sheets
	// StartRows and StartCols are what a new sheet shows.
	StartRows = 100
	StartCols = 26
)

var ErrBad = errors.New("that edit does not fit the sheet")

// Format is how a cell looks. A cell's value never depends on it.
type Format struct {
	B   bool   `json:"b,omitempty"`
	I   bool   `json:"i,omitempty"`
	U   bool   `json:"u,omitempty"`
	Fmt string `json:"fmt,omitempty"` // number format: 0, 0.00, #,##0, #,##0.00, 0%, 0.00%, $#,##0.00, yyyy-mm-dd
	Bg  string `json:"bg,omitempty"`
	Fg  string `json:"fg,omitempty"`
	Al  string `json:"al,omitempty"` // l, c, r
	// Beyond the colors and the number format: strikethrough, wrapping (wrap or clip; empty lets the text run over),
	// vertical alignment (t, m, b), size in points, font family, indent steps, rotation in degrees, and the four borders,
	// each written "style color" with style one of thin, medium, thick, dashed, dotted, double.
	St  bool   `json:"st,omitempty"`
	Wr  string `json:"wr,omitempty"`
	Va  string `json:"va,omitempty"`
	Sz  int    `json:"sz,omitempty"`
	Ff  string `json:"ff,omitempty"`
	Ind int    `json:"ind,omitempty"`
	Rot int    `json:"rot,omitempty"`
	Bt  string `json:"bt,omitempty"`
	Br  string `json:"br,omitempty"`
	Bb  string `json:"bb,omitempty"`
	Bl  string `json:"bl,omitempty"`
	// Hr is the address a cell links to (web address, mailto: or #tab); Chip is the kind of smart chip a cell shows (person,
	// date, file), with Hr as where the chip goes. The cell's value is the text it shows.
	Hr   string `json:"hr,omitempty"`
	Chip string `json:"chip,omitempty"`
	// Dir is the direction the text of the cell runs: rtl or ltr; empty follows what is typed.
	Dir string `json:"dir,omitempty"`
}

// safeLink says whether an address may be written into a link: a web address, a mailto: address, or a place in the sheet.
func safeLink(u string) bool {
	l := strings.ToLower(strings.TrimSpace(u))
	return len(l) < 2000 && (strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:") || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "/"))
}

// Cell is one cell: what was typed, and how it looks.
type Cell struct {
	V string  `json:"v,omitempty"`
	F *Format `json:"f,omitempty"`
}

// Chart is a chart drawn from a range of the sheet.
type Chart struct {
	ID    string `json:"id"`
	Type  string `json:"type"` // bar, line, pie
	Title string `json:"title,omitempty"`
	Range string `json:"range"` // A1:C6; the first row and first column are labels
	// The chart editor's options: a color for each series (#rrggbb, in order), titles for the two axes, a trendline over each
	// series (linear, exp, poly, log or power), the top of a gauge, and the region a geo chart draws (world, or a continent).
	Colors []string `json:"colors,omitempty"`
	XTitle string   `json:"xt,omitempty"`
	YTitle string   `json:"yt,omitempty"`
	Trend  string   `json:"trend,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Region string   `json:"region,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// valid says whether a chart's options are ones the page can draw.
func (c Chart) valid() bool {
	if len(c.Colors) > 24 || len(c.Title) > 200 || len(c.XTitle) > 80 || len(c.YTitle) > 80 || len(c.Range) > 80 {
		return false
	}
	for _, x := range c.Colors {
		if x != "" && !hexColor.MatchString(x) {
			return false
		}
	}
	switch c.Trend {
	case "", "linear", "exp", "poly", "log", "power":
	default:
		return false
	}
	switch c.Region {
	case "", "world", "africa", "asia", "europe", "northamerica", "southamerica", "oceania":
	default:
		return false
	}
	return true
}

// Merge is a block of cells shown as one, zero based and inclusive.
type Merge struct {
	R1 int `json:"r1"`
	C1 int `json:"c1"`
	R2 int `json:"r2"`
	C2 int `json:"c2"`
}

// Grid is the body of a sheet.
type Grid struct {
	Rows  int              `json:"rows"`
	Cols  int              `json:"cols"`
	Cells map[string]*Cell `json:"cells"`
	W     map[string]int   `json:"w,omitempty"`
	// Cw are the widths an Excel file gave its columns, in characters as the file wrote them, and H the heights it gave rows by hand,
	// in points, keyed by row index; Pics are the pictures floating over the cells (see layout.go). Saving writes them back as they were.
	Cw   map[string]float64 `json:"cw,omitempty"`
	H    map[int]float64    `json:"h,omitempty"`
	Pics []Pic              `json:"pics,omitempty"`
	// Fr and Fc are how many rows and columns stay in view while the rest scrolls; Merges are the merged blocks, each
	// shown as one cell holding what its top left cell holds.
	Fr     int        `json:"fr,omitempty"`
	Fc     int        `json:"fc,omitempty"`
	Merges []Merge    `json:"merges,omitempty"`
	Cond   []CondRule `json:"cond,omitempty"`
	Valid  []Valid    `json:"valid,omitempty"`
	Charts []Chart    `json:"charts,omitempty"`
	// Hide are the runs of rows and columns kept out of sight, Groups the runs that can be folded, Filter the filter over
	// a block, and Views the saved filter views (see filter.go).
	Hide   []Span   `json:"hide,omitempty"`
	Groups []Group  `json:"groups,omitempty"`
	Filter *Filter  `json:"filter,omitempty"`
	Views  []Filter `json:"views,omitempty"`
	// Pivots are the pivot table definitions of the tab (see pivot.go); each is drawn by a PIVOTTABLE formula.
	Pivots []Pivot `json:"pivots,omitempty"`
	// Prot are the protection rules of the tab (see protect.go).
	Prot []Protect `json:"prot,omitempty"`
	// Tables are the tables of the tab (see tables.go).
	Tables []Table `json:"tables,omitempty"`
	// Notes are the plain notes pinned to cells (see notes.go); they move with their cell.
	Notes []Note `json:"notes,omitempty"`
	// Slicers are the slicers of the tab (see slicers.go); each filters the charts and pivot tables made from its data.
	Slicers []Slicer `json:"slicers,omitempty"`
	// Notify are the conditional notification rules of the tab (see notifyrules.go).
	Notify []NotifyRule `json:"notify,omitempty"`
	// Timelines are the timeline views of the tab (see timelines.go).
	Timelines []Timeline `json:"timelines,omitempty"`

	// Name and ID belong to a tab. The grid a document holds is its first tab and has no ID; the others are in Tabs,
	// each a grid of its own. A document with one tab reads exactly as it did before tabs.
	Name string `json:"name,omitempty"`
	ID   string `json:"id,omitempty"`
	// Color is the color of the tab's label, #rrggbb; empty is none.
	Color string `json:"tc,omitempty"`
	// Dir is rtl for a sheet whose columns run right to left (Google's Direction button); empty is left to right.
	Dir  string  `json:"dir,omitempty"`
	Tabs []*Grid `json:"tabs,omitempty"`
	// Names are the sheet's named ranges; the first tab holds them for every tab.
	Names []Named `json:"names,omitempty"`
	// Print is how the sheet prints; the first tab holds it for every tab (printsetup.go).
	Print *PrintSetup `json:"print,omitempty"`
	// Settings are File > Settings, the theme and the sheet direction; the first tab holds them (settings.go).
	Settings *Settings `json:"settings,omitempty"`
	// Funcs are the named functions; the first tab holds them for every tab (namedfuncs.go).
	Funcs []NamedFunc `json:"funcs,omitempty"`

	// feeds are the answers to what IMPORT and AI formulas asked for; the first tab holds them for every tab (feeds.go).
	feeds *Feeds
}

// WithFeeds sets the answers the formulas of this sheet may read, and returns the sheet.
func (g *Grid) WithFeeds(f *Feeds) *Grid { g.feeds = f; return g }

// MaxTabs bounds how many tabs one sheet holds.
const MaxTabs = 50

// TabName is what a tab is called.
func (g *Grid) TabName() string {
	if g.Name == "" {
		return "Sheet1"
	}
	return g.Name
}

// All lists the tabs in order, the first being the document's own grid.
func (g *Grid) All() []*Grid { return append([]*Grid{g}, g.Tabs...) }

// Tab finds a tab by its ID; the empty ID is the first tab.
func (g *Grid) Tab(id string) *Grid {
	if id == "" {
		return g
	}
	for _, t := range g.Tabs {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// ByName finds a tab by its name, ignoring case.
func (g *Grid) ByName(name string) *Grid {
	for _, t := range g.All() {
		if strings.EqualFold(t.TabName(), name) {
			return t
		}
	}
	return nil
}

// New is an empty sheet.
func New() *Grid { return &Grid{Rows: StartRows, Cols: StartCols, Cells: map[string]*Cell{}} }

// Parse reads a body. An empty body is a new sheet.
func Parse(body string) (*Grid, error) {
	if strings.TrimSpace(body) == "" {
		return New(), nil
	}
	g := &Grid{}
	if err := json.Unmarshal([]byte(body), g); err != nil {
		return nil, fmt.Errorf("sheets: %w", err)
	}
	if g.Cells == nil {
		g.Cells = map[string]*Cell{}
	}
	if g.Rows < 1 {
		g.Rows = StartRows
	}
	if g.Cols < 1 {
		g.Cols = StartCols
	}
	return g, nil
}

// String writes the body. Keys sort, so the same sheet is the same text.
func (g *Grid) String() string {
	b, _ := json.Marshal(g)
	return string(b)
}

// ---- addresses ----

// ColName is the letters of a column, 0 is A.
func ColName(c int) string {
	s := ""
	for c >= 0 {
		s = string(rune('A'+c%26)) + s
		c = c/26 - 1
	}
	return s
}

// ColIndex reads letters back; -1 when they are not a column.
func ColIndex(s string) int {
	if s == "" {
		return -1
	}
	n := 0
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return -1
		}
		n = n*26 + int(r-'A') + 1
	}
	return n - 1
}

// ParseAddr reads A1 into zero based row and column.
func ParseAddr(a string) (row, col int, ok bool) {
	i, c := 0, 0
	for i < len(a) && i < 3 && a[i] >= 'A' && a[i] <= 'Z' {
		c = c*26 + int(a[i]-'A') + 1
		i++
	}
	if i == 0 || i == len(a) || len(a)-i > 7 {
		return 0, 0, false
	}
	r := 0
	for j := i; j < len(a); j++ {
		if !isDigit(a[j]) {
			return 0, 0, false
		}
		r = r*10 + int(a[j]-'0')
	}
	if r < 1 {
		return 0, 0, false
	}
	return r - 1, c - 1, true
}

// Addr writes zero based row and column as A1.
func Addr(row, col int) string { return ColName(col) + strconv.Itoa(row+1) }

// ---- edits ----

// SetCell changes one cell. V present sets the value (empty clears it); F present sets the look (null clears it).
type SetCell struct {
	C string          `json:"c"`
	V *string         `json:"v,omitempty"`
	F json.RawMessage `json:"f,omitempty"`
}

// Op is one edit of a sheet.
type Op struct {
	T     string    `json:"t"` // set, ins, del, w, chart
	Cells []SetCell `json:"cells,omitempty"`
	Axis  string    `json:"axis,omitempty"` // r or c
	At    int       `json:"at,omitempty"`
	N     int       `json:"n,omitempty"`
	Col   string    `json:"col,omitempty"`
	Px    int       `json:"px,omitempty"`
	Chart *Chart    `json:"chart,omitempty"`
	ID    string    `json:"id,omitempty"`
	Named *Named    `json:"named,omitempty"` // the named range a name edit sets; absent, the edit removes the one with ID
	Tab   string    `json:"tab,omitempty"`   // which tab a cell, row, column or chart edit is for; empty is the first
	Name  string    `json:"name,omitempty"`  // the name of a tab being added or renamed
	// Merge is the block a merge or unmerge edit is for; Un makes it an unmerge; Rows and Cols of a freeze edit are how
	// many to keep in view (a freeze edit sets both, so none is zero to unfreeze).
	Merge *Merge `json:"merge,omitempty"`
	Un    bool   `json:"un,omitempty"`
	Rows  int    `json:"rows,omitempty"`
	Cols  int    `json:"cols,omitempty"`
	// Cond and Rule are the conditional formatting rule and the validation rule an edit sets, keyed by ID; with ID set and
	// the rule absent, the edit removes it.
	// Keys and Header belong to a sort edit: the block is Merge, each key a column and a direction, and Header leaves the
	// block's first row where it is.
	Keys   []SortKey `json:"keys,omitempty"`
	Header bool      `json:"header,omitempty"`
	Cond   *CondRule `json:"cond,omitempty"`
	Rule   *Valid    `json:"rule,omitempty"`
	// Filter is the filter a filter or filter view edit sets; with it absent the edit removes the filter, or the view
	// named by ID. Hide, group and fold edits use Axis, At and N for the run, and Un to show, ungroup or open it.
	Filter *Filter `json:"filter,omitempty"`
	// Pivot is the definition a pivot edit sets; with it absent the edit removes the pivot named by ID.
	Pivot *Pivot `json:"pivot,omitempty"`
	// Prot is the protection rule a protect edit sets; absent, the edit lifts the rule named by ID.
	Prot *Protect `json:"prot,omitempty"`
	// Table is the table a table edit sets; absent, the edit removes the table named by ID.
	Table *Table `json:"table,omitempty"`
	// PrintSetup is the print setup a print edit sets; absent, the edit returns printing to its defaults.
	PrintSetup *PrintSetup `json:"ps,omitempty"`
	// Note is the text of a note edit, for the cell named by ID; empty lifts the note.
	Note string `json:"note,omitempty"`
	// Timeline is the timeline view a tview edit sets; absent, the edit removes the one named by ID.
	Timeline *Timeline `json:"tview,omitempty"`
	// Notify is the rule a notify edit sets; absent, the edit removes the one named by ID.
	Notify *NotifyRule `json:"notify,omitempty"`
	// Slicer is the slicer a slicer edit sets; absent, the edit removes the one named by ID.
	Slicer *Slicer `json:"slicer,omitempty"`
	// Func is the named function a func edit sets; absent, the edit removes the one named by ID.
	Func *NamedFunc `json:"func,omitempty"`
	// Settings is what a settings edit sets; absent, the edit returns every setting to its default.
	Settings *Settings `json:"settings,omitempty"`
	// Dir is the direction a dir edit sets for the tab: rtl, or empty for left to right.
	Dir string `json:"dir,omitempty"`
	// Color is the tab color a tabcolor edit sets, #rrggbb, or empty to clear it.
	Color string `json:"color,omitempty"`
}

// Kind is the editing layer's view of a sheet.
type Kind struct{}

func (Kind) Name() string { return "grid" }

func (Kind) Apply(body string, raw json.RawMessage) (string, error) {
	g, err := Parse(body)
	if err != nil {
		return "", err
	}
	var op Op
	if err := json.Unmarshal(raw, &op); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBad, err)
	}
	if err := g.Apply(op); err != nil {
		return "", err
	}
	return g.String(), nil
}

func (Kind) Transform(raw, done json.RawMessage) (json.RawMessage, error) {
	var a, b Op
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBad, err)
	}
	if err := json.Unmarshal(done, &b); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBad, err)
	}
	return json.Marshal(TransformOp(a, b))
}

// Apply changes the sheet. Edits to one tab go to that tab; adding, renaming, moving and removing tabs change the sheet.
func (g *Grid) Apply(op Op) error {
	switch op.T {
	case "print":
		if !op.PrintSetup.valid() {
			return ErrBad
		}
		g.Print = op.PrintSetup
		return nil
	case "addtab", "duptab":
		return g.addTab(op)
	case "rntab":
		t := g.Tab(op.Tab)
		if t == nil {
			return nil // the tab was removed first
		}
		if err := g.checkName(op.Name, t); err != nil {
			return err
		}
		old := t.TabName()
		t.Name = op.Name
		g.renameRefs(old, op.Name)
		for i := range g.Names {
			g.Names[i].Range = mapQualified(g.Names[i].Range, func(q, ref string) (string, bool) {
				if strings.EqualFold(q, old) {
					return quoteTab(op.Name) + "!" + ref, true
				}
				return "", false
			})
		}
		return nil
	case "deltab":
		gone := ""
		if t := g.Tab(op.Tab); t != nil {
			gone = t.TabName()
		}
		if err := g.delTab(op.Tab); err != nil {
			return err
		}
		var keep []Named
		for _, x := range g.Names {
			if !strings.EqualFold(strings.Trim(strings.SplitN(x.Range, "!", 2)[0], "'"), gone) {
				keep = append(keep, x)
			}
		}
		g.Names = keep
		return nil
	case "mvtab":
		for i, t := range g.Tabs {
			if t.ID == op.Tab {
				to := min(max(op.At, 0), len(g.Tabs)-1)
				g.Tabs = append(g.Tabs[:i], g.Tabs[i+1:]...)
				g.Tabs = append(g.Tabs[:to], append([]*Grid{t}, g.Tabs[to:]...)...)
				return nil
			}
		}
		return nil
	case "noop":
		return nil
	case "settings":
		return g.setSettings(op)
	case "func":
		return g.setFunc(op)
	case "name":
		return g.setNamed(op)
	case "tabcolor":
		t := g.Tab(op.Tab)
		if t == nil {
			return nil
		}
		if op.Color != "" && !validColor(op.Color) {
			return ErrBad
		}
		t.Color = op.Color
		return nil
	}
	t := g.Tab(op.Tab)
	if t == nil {
		return nil // an edit for a tab that has since gone is dropped, the way a removed row drops its cells
	}
	op.Tab = ""
	if err := t.applyIn(op); err != nil {
		return err
	}
	if op.T == "ins" || op.T == "del" {
		// other tabs may point into the tab that moved
		g.moveNames(op.Axis == "r", op.T == "del", op.At, op.N, t.TabName())
		for _, o := range g.All() {
			if o == t {
				continue
			}
			o.movePivots(op.Axis == "r", op.T == "del", op.At, op.N, false, t.TabName())
			for _, c := range o.Cells {
				if strings.HasPrefix(c.V, "=") {
					c.V = rewriteRefsFor(c.V, op.Axis == "r", op.T == "del", op.At, op.N, false, t.TabName())
				}
			}
		}
	}
	return nil
}

func (g *Grid) checkName(name string, self *Grid) error {
	if strings.TrimSpace(name) == "" || len(name) > 100 {
		return ErrBad
	}
	for _, o := range g.All() {
		if o != self && strings.EqualFold(o.TabName(), name) {
			return ErrBad
		}
	}
	return nil
}

func (g *Grid) addTab(op Op) error {
	if len(g.Tabs)+1 >= MaxTabs || op.ID == "" || g.Tab(op.ID) != nil || len(op.ID) > 40 {
		return ErrBad
	}
	name := op.Name
	if name == "" {
		for i := len(g.Tabs) + 2; ; i++ {
			name = "Sheet" + strconv.Itoa(i)
			if g.ByName(name) == nil {
				break
			}
		}
	}
	if err := g.checkName(name, nil); err != nil {
		return err
	}
	nt := &Grid{ID: op.ID, Name: name, Rows: StartRows, Cols: StartCols, Cells: map[string]*Cell{}}
	if op.T == "duptab" {
		src := g.Tab(op.Tab)
		if src == nil {
			return ErrBad
		}
		b, _ := json.Marshal(src)
		if err := json.Unmarshal(b, nt); err != nil {
			return ErrBad
		}
		nt.ID, nt.Name, nt.Tabs = op.ID, name, nil
		if nt.Cells == nil {
			nt.Cells = map[string]*Cell{}
		}
	}
	g.Tabs = append(g.Tabs, nt)
	return nil
}

func (g *Grid) delTab(id string) error {
	if len(g.Tabs) == 0 {
		return ErrBad // a sheet keeps at least one tab
	}
	gone := g.Tab(id)
	if gone == nil {
		return nil
	}
	if id == "" {
		// the first tab goes: the next one becomes the document's own grid
		next := g.Tabs[0]
		rest := g.Tabs[1:]
		*g = Grid{Rows: next.Rows, Cols: next.Cols, Cells: next.Cells, W: next.W, Cw: next.Cw, H: next.H, Pics: next.Pics, Charts: next.Charts, Name: next.Name, Tabs: rest}
	} else {
		for i, t := range g.Tabs {
			if t.ID == id {
				g.Tabs = append(g.Tabs[:i], g.Tabs[i+1:]...)
				break
			}
		}
	}
	// anything pointing at the removed tab is a #REF! now
	for _, o := range g.All() {
		for _, c := range o.Cells {
			if strings.HasPrefix(c.V, "=") {
				c.V = dropTabRefs(c.V, gone.TabName())
			}
		}
	}
	return nil
}

// renameRefs follows a renamed tab in every formula that names it.
func (g *Grid) renameRefs(old, name string) {
	for _, o := range g.All() {
		for _, c := range o.Cells {
			if strings.HasPrefix(c.V, "=") {
				c.V = mapQualified(c.V, func(q, ref string) (string, bool) {
					if strings.EqualFold(q, old) {
						return quoteTab(name) + "!" + ref, true
					}
					return "", false
				})
			}
		}
	}
}

// dropTabRefs turns every reference to a removed tab into #REF!.
func dropTabRefs(f, gone string) string {
	return mapQualified(f, func(q, ref string) (string, bool) {
		if strings.EqualFold(q, gone) {
			return "#REF!", true
		}
		return "", false
	})
}

var plainTab = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
var cellLike = regexp.MustCompile(`(?i)^[A-Z]{1,3}[0-9]{1,6}$`)

// quoteTab writes a tab's name the way a formula needs it.
func quoteTab(name string) string {
	if plainTab.MatchString(name) && !cellLike.MatchString(name) {
		return name
	}
	return "'" + strings.ReplaceAll(name, "'", "''") + "'"
}

var qualRE = regexp.MustCompile(`(?i)(?:'((?:[^']|'')+)'|([A-Za-z_][A-Za-z0-9_.]*))!(\$?[A-Z]{1,3}\$?[0-9]{1,6}(?::\$?[A-Z]{1,3}\$?[0-9]{1,6})?)`)

// mapQualified rewrites the Tab!A1 references of a formula, leaving string literals alone.
func mapQualified(f string, fn func(q, ref string) (string, bool)) string {
	var out strings.Builder
	i := 0
	for i < len(f) {
		if f[i] == '"' {
			j := i + 1
			for j < len(f) {
				if f[j] == '"' {
					if j+1 < len(f) && f[j+1] == '"' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(f) {
				j = len(f) - 1
			}
			out.WriteString(f[i : j+1])
			i = j + 1
			continue
		}
		next := strings.IndexByte(f[i:], '"')
		seg := f[i:]
		if next >= 0 {
			seg = f[i : i+next]
		}
		out.WriteString(qualRE.ReplaceAllStringFunc(seg, func(m string) string {
			sm := qualRE.FindStringSubmatch(m)
			q := sm[2]
			if sm[1] != "" || strings.HasPrefix(m, "'") {
				q = strings.ReplaceAll(sm[1], "''", "'")
			}
			if r, ok := fn(q, sm[3]); ok {
				return r
			}
			return m
		}))
		i += len(seg)
	}
	return out.String()
}

func (g *Grid) applyIn(op Op) error {
	switch op.T {
	case "freeze":
		if op.Rows < 0 || op.Cols < 0 || op.Rows > g.Rows || op.Cols > g.Cols || op.Rows > 500 || op.Cols > 26 {
			return ErrBad
		}
		g.Fr, g.Fc = op.Rows, op.Cols
		return nil
	case "dir":
		if op.Dir != "" && op.Dir != "rtl" {
			return ErrBad
		}
		g.Dir = op.Dir
		return nil
	case "merge":
		return g.mergeBlock(op)
	case "sort":
		return g.sortBlock(op)
	case "cf":
		return g.setCond(op)
	case "dv":
		return g.setValid(op)
	case "hide":
		return g.hideSpan(op)
	case "group":
		return g.groupSpan(op)
	case "fold":
		return g.foldGroup(op)
	case "filter":
		return g.setFilter(op)
	case "fview":
		return g.setView(op)
	case "pivot":
		return g.setPivot(op)
	case "protect":
		return g.setProtect(op, "")
	case "table":
		return g.setTable(op)
	case "note":
		return g.setNote(op)
	case "slicer":
		return g.setSlicer(op)
	case "notify":
		return g.setNotify(op)
	case "tview":
		return g.setTimeline(op)
	case "set":
		for _, s := range op.Cells {
			r, c, ok := ParseAddr(s.C)
			if !ok || r >= MaxRows || c >= MaxCols {
				return ErrBad
			}
			cell := g.Cells[s.C]
			if cell == nil {
				cell = &Cell{}
			}
			if s.V != nil {
				if len(*s.V) > 20000 {
					return ErrBad
				}
				cell.V = *s.V
			}
			if len(s.F) > 0 {
				if string(s.F) == "null" {
					cell.F = nil
				} else {
					var f Format
					if err := json.Unmarshal(s.F, &f); err != nil {
						return ErrBad
					}
					if f.Rot < -90 || f.Rot > 90 {
						return ErrBad // a text angle is from 90 degrees down to 90 up
					}
					if f.Dir != "" && f.Dir != "rtl" && f.Dir != "ltr" {
						return ErrBad
					}
					if (f.Hr != "" && !safeLink(f.Hr)) || (f.Chip != "" && f.Chip != "person" && f.Chip != "date" && f.Chip != "file") {
						return ErrBad
					}
					if f == (Format{}) {
						cell.F = nil
					} else {
						cell.F = &f
					}
				}
			}
			if cell.V == "" && cell.F == nil {
				delete(g.Cells, s.C)
			} else {
				g.Cells[s.C] = cell
			}
			if r >= g.Rows {
				g.Rows = r + 1
			}
			if c >= g.Cols {
				g.Cols = c + 1
			}
		}
	case "ins", "del":
		if op.N < 1 || op.At < 0 || (op.Axis != "r" && op.Axis != "c") {
			return ErrBad
		}
		return g.structure(op)
	case "w":
		if ColIndex(op.Col) < 0 || op.Px < 0 || op.Px > 2000 {
			return ErrBad
		}
		delete(g.Cw, op.Col) // the file's own width no longer says how wide the column is
		if op.Px == 0 {
			delete(g.W, op.Col)
		} else {
			if g.W == nil {
				g.W = map[string]int{}
			}
			g.W[op.Col] = op.Px
		}
	case "chart":
		if op.ID == "" {
			return ErrBad
		}
		out := g.Charts[:0:0]
		replaced := false
		for _, c := range g.Charts {
			if c.ID == op.ID {
				replaced = true
				if op.Chart != nil {
					nc := *op.Chart
					nc.ID = op.ID
					out = append(out, nc)
				}
				continue
			}
			out = append(out, c)
		}
		if op.Chart != nil && !op.Chart.valid() {
			return ErrBad
		}
		if !replaced && op.Chart != nil {
			nc := *op.Chart
			nc.ID = op.ID
			out = append(out, nc)
		}
		g.Charts = out
	default:
		return ErrBad
	}
	return nil
}

func (g *Grid) structure(op Op) error {
	row := op.Axis == "r"
	limit := MaxCols
	if row {
		limit = MaxRows
	}
	size := g.Cols
	if row {
		size = g.Rows
	}
	if op.T == "ins" && size+op.N > limit {
		return ErrBad
	}
	moved := map[string]*Cell{}
	for k, c := range g.Cells {
		r, col, _ := ParseAddr(k)
		idx := col
		if row {
			idx = r
		}
		switch {
		case idx < op.At:
		case op.T == "ins":
			idx += op.N
		case idx < op.At+op.N:
			continue // deleted
		default:
			idx -= op.N
		}
		if row {
			r = idx
		} else {
			col = idx
		}
		moved[Addr(r, col)] = c
	}
	g.Cells = moved
	if op.T == "ins" {
		size += op.N
	} else {
		size = max(size-op.N, 1)
		if !row && size < 1 {
			size = 1
		}
	}
	if row {
		g.Rows = size
	} else {
		g.Cols = size
	}
	if !row && g.W != nil {
		w := map[string]int{}
		for k, px := range g.W {
			i := ColIndex(k)
			switch {
			case i < op.At:
			case op.T == "ins":
				i += op.N
			case i < op.At+op.N:
				continue
			default:
				i -= op.N
			}
			w[ColName(i)] = px
		}
		g.W = w
	}
	for _, c := range g.Cells {
		if strings.HasPrefix(c.V, "=") {
			c.V = rewriteRefsFor(c.V, row, op.T == "del", op.At, op.N, true, g.TabName())
		}
	}
	for i := range g.Charts {
		g.Charts[i].Range = RewriteRefs(g.Charts[i].Range, row, op.T == "del", op.At, op.N)
	}
	g.moveLayoutSizes(row, op)
	g.moveMerges(row, op)
	g.shiftRules(row, op)
	g.moveLayout(row, op)
	g.movePivots(row, op.T == "del", op.At, op.N, true, g.TabName())
	g.moveProt(row, op)
	g.moveTables(row, op)
	g.moveNotes(row, op)
	g.moveSlicers(row, op)
	g.moveNotify(row, op)
	g.moveTimelines(row, op)
	return nil
}

// shiftSpan moves the span [lo, hi] for a row or column insert or delete; ok is false when a delete takes all of it.
func shiftSpan(lo, hi int, del bool, at, n int) (int, int, bool) {
	if !del {
		if lo >= at {
			lo += n
		}
		if hi >= at {
			hi += n
		}
		return lo, hi, true
	}
	if lo >= at && hi < at+n {
		return 0, 0, false
	}
	shift := func(x int, isHi bool) int {
		switch {
		case x < at:
			return x
		case x < at+n:
			if isHi {
				return at - 1
			}
			return at
		}
		return x - n
	}
	return shift(lo, false), shift(hi, true), true
}

// moveMerges carries the merged blocks and the frozen counts along when rows or columns are inserted or deleted.
func (g *Grid) moveMerges(row bool, op Op) {
	var kept []Merge
	for _, m := range g.Merges {
		if row {
			lo, hi, ok := shiftSpan(m.R1, m.R2, op.T == "del", op.At, op.N)
			if !ok {
				continue
			}
			m.R1, m.R2 = lo, hi
		} else {
			lo, hi, ok := shiftSpan(m.C1, m.C2, op.T == "del", op.At, op.N)
			if !ok {
				continue
			}
			m.C1, m.C2 = lo, hi
		}
		if m.R1 == m.R2 && m.C1 == m.C2 {
			continue
		}
		kept = append(kept, m)
	}
	g.Merges = kept
	// the frozen edge: rows or columns before the change stay, an insert inside the frozen part grows it, a delete shrinks it
	f := &g.Fc
	if row {
		f = &g.Fr
	}
	if *f > 0 {
		switch {
		case op.T == "ins" && op.At < *f:
			*f += op.N
		case op.T == "del" && op.At < *f:
			*f -= min(op.N, *f-op.At)
		}
	}
}

// mergeBlock merges a block, or unmerges every block it touches. Merging keeps the top left cell's content, the way
// Sheets does, and clears the rest.
func (g *Grid) mergeBlock(op Op) error {
	m := op.Merge
	if m == nil {
		return ErrBad
	}
	b := Merge{min(m.R1, m.R2), min(m.C1, m.C2), max(m.R1, m.R2), max(m.C1, m.C2)}
	if b.R1 < 0 || b.C1 < 0 || b.R2 >= MaxRows || b.C2 >= MaxCols {
		return ErrBad
	}
	touches := func(x Merge) bool { return x.R1 <= b.R2 && x.R2 >= b.R1 && x.C1 <= b.C2 && x.C2 >= b.C1 }
	var kept []Merge
	for _, x := range g.Merges {
		if !touches(x) {
			kept = append(kept, x)
		}
	}
	if !op.Un && (b.R1 != b.R2 || b.C1 != b.C2) {
		for r := b.R1; r <= b.R2; r++ {
			for c := b.C1; c <= b.C2; c++ {
				if r == b.R1 && c == b.C1 {
					continue
				}
				if cell := g.Cells[Addr(r, c)]; cell != nil {
					cell.V = ""
					if cell.F == nil {
						delete(g.Cells, Addr(r, c))
					}
				}
			}
		}
		kept = append(kept, b)
		g.Rows = max(g.Rows, b.R2+1)
		g.Cols = max(g.Cols, b.C2+1)
	}
	g.Merges = kept
	return nil
}

// TransformOp rebases a over b, which was committed first. Two edits of one cell end with the later one, so a set needs
// no change; what moves is what a row or column change carries along. A browser rebases its unsent edits over what it
// receives the same way, then replays them on the settled sheet, so every copy is the server's sheet plus its own edits.
func TransformOp(a, b Op) Op {
	switch b.T {
	case "deltab":
		if a.Tab == b.Tab && a.T != "addtab" && a.T != "duptab" {
			return Op{T: "noop"} // the tab it was for is gone
		}
		return a
	}
	if a.Tab != b.Tab || b.T == "addtab" || b.T == "duptab" || b.T == "rntab" || b.T == "mvtab" || b.T == "noop" {
		return a
	}
	switch b.T {
	case "ins", "del":
		switch a.T {
		case "set":
			var kept []SetCell
			for _, s := range a.Cells {
				r, c, ok := ParseAddr(s.C)
				if !ok {
					continue
				}
				idx := c
				if b.Axis == "r" {
					idx = r
				}
				switch {
				case idx < b.At:
				case b.T == "ins":
					idx += b.N
				case idx < b.At+b.N:
					continue
				default:
					idx -= b.N
				}
				if b.Axis == "r" {
					r = idx
				} else {
					c = idx
				}
				s.C = Addr(r, c)
				// a formula typed before the rows moved still points where the person saw it
				if s.V != nil && strings.HasPrefix(*s.V, "=") {
					v := RewriteRefs(*s.V, b.Axis == "r", b.T == "del", b.At, b.N)
					s.V = &v
				}
				kept = append(kept, s)
			}
			a.Cells = kept
		case "w":
			if b.Axis == "c" {
				i := ColIndex(a.Col)
				switch {
				case i < b.At:
				case b.T == "ins":
					i += b.N
				case i < b.At+b.N:
					return Op{T: "set"} // the column is gone
				default:
					i -= b.N
				}
				a.Col = ColName(i)
			}
		case "ins", "del":
			if a.Axis != b.Axis {
				return a
			}
			a = transformStructure(a, b)
		case "sort":
			return Op{T: "noop"} // rows moved under it: the sort is dropped rather than applied to the wrong block
		case "cf", "dv":
			rng := ""
			if a.Cond != nil {
				rng = a.Cond.Range
			} else if a.Rule != nil {
				rng = a.Rule.Range
			} else {
				return a
			}
			rng = shiftRanges(rng, b.Axis == "r", b.T == "del", b.At, b.N)
			if rng == "" {
				return Op{T: "noop"}
			}
			if a.Cond != nil {
				c := *a.Cond
				c.Range = rng
				a.Cond = &c
			} else {
				v := *a.Rule
				v.Range = rng
				a.Rule = &v
			}
		case "hide", "group", "fold":
			if a.Axis != b.Axis {
				return a
			}
			lo, hi, ok := shiftSpan(a.At, a.At+a.N-1, b.T == "del", b.At, b.N)
			if !ok {
				return Op{T: "noop"}
			}
			a.At, a.N = lo, hi-lo+1
		case "note":
			if cell := RewriteRefs(a.ID, b.Axis == "r", b.T == "del", b.At, b.N); cell == "" || strings.Contains(cell, "#REF!") {
				return Op{T: "noop"}
			} else {
				a.ID = cell
			}
		case "protect":
			if a.Prot != nil && strings.TrimSpace(a.Prot.Range) != "" {
				np := *a.Prot
				if np.Range = shiftRanges(np.Range, b.Axis == "r", b.T == "del", b.At, b.N); np.Range == "" {
					return Op{T: "noop"}
				}
				a.Prot = &np
			}
		case "table":
			if a.Table != nil {
				nt := *a.Table
				if nt.Range = shiftRanges(nt.Range, b.Axis == "r", b.T == "del", b.At, b.N); nt.Range == "" {
					return Op{T: "noop"}
				}
				a.Table = &nt
			}
		case "tview":
			if a.Timeline != nil {
				nt, ok := shiftTimeline(*a.Timeline, b.Axis == "r", b.T == "del", b.At, b.N)
				if !ok {
					return Op{T: "noop"}
				}
				a.Timeline = &nt
			}
		case "notify":
			if a.Notify != nil {
				nr := *a.Notify
				if nr.Range = shiftRanges(nr.Range, b.Axis == "r", b.T == "del", b.At, b.N); nr.Range == "" {
					return Op{T: "noop"}
				}
				if nr.ToRange != "" {
					nr.ToRange = shiftRanges(nr.ToRange, b.Axis == "r", b.T == "del", b.At, b.N)
				}
				var cs []NotifyCond
				for _, c := range nr.Conds {
					if c.Range = shiftRanges(c.Range, b.Axis == "r", b.T == "del", b.At, b.N); c.Range != "" {
						cs = append(cs, c)
					}
				}
				nr.Conds = cs
				a.Notify = &nr
			}
		case "slicer":
			if a.Slicer != nil {
				ns := *a.Slicer
				if ns.Range = shiftRanges(ns.Range, b.Axis == "r", b.T == "del", b.At, b.N); ns.Range == "" {
					return Op{T: "noop"}
				}
				if b.Axis == "c" {
					col, ok := ShiftCell(Addr(0, ns.Crit.Col), false, b.T == "del", b.At, b.N)
					if !ok {
						return Op{T: "noop"}
					}
					_, ns.Crit.Col, _ = ParseAddr(col)
					if ns.Def != nil {
						d := *ns.Def
						d.Col = ns.Crit.Col
						ns.Def = &d
					}
				}
				a.Slicer = &ns
			}
		case "pivot":
			if a.Pivot != nil {
				np := *a.Pivot
				np.Src = RewriteRefs(np.Src, b.Axis == "r", b.T == "del", b.At, b.N)
				a.Pivot = &np
			}
		case "filter", "fview":
			if a.Filter == nil {
				return a
			}
			nf := shiftFilter(*a.Filter, b.Axis == "r", b.T == "del", b.At, b.N)
			if nf == nil {
				return Op{T: "noop"}
			}
			a.Filter = nf
		case "merge":
			if a.Merge == nil {
				return a
			}
			m := *a.Merge
			if b.Axis == "r" {
				lo, hi, ok := shiftSpan(m.R1, m.R2, b.T == "del", b.At, b.N)
				if !ok {
					return Op{T: "noop"}
				}
				m.R1, m.R2 = lo, hi
			} else {
				lo, hi, ok := shiftSpan(m.C1, m.C2, b.T == "del", b.At, b.N)
				if !ok {
					return Op{T: "noop"}
				}
				m.C1, m.C2 = lo, hi
			}
			a.Merge = &m
		}
	}
	return a
}

func transformStructure(a, b Op) Op {
	switch {
	case a.T == "ins" && b.T == "ins":
		if b.At <= a.At {
			a.At += b.N
		}
	case a.T == "ins" && b.T == "del":
		switch {
		case b.At+b.N <= a.At:
			a.At -= b.N
		case b.At < a.At:
			a.N = 0 // the rows it would have gone between are being removed
		}
	case a.T == "del" && b.T == "ins":
		switch {
		case b.At <= a.At:
			a.At += b.N
		case b.At < a.At+a.N:
			a.N += b.N
		}
	case a.T == "del" && b.T == "del":
		s, e := a.At, a.At+a.N
		bs, be := b.At, b.At+b.N
		ov := max(0, min(e, be)-max(s, bs))
		a.N -= ov
		switch {
		case a.N == 0:
		case e <= bs:
		case s >= be:
			a.At -= b.N
		default:
			a.At = min(s, bs)
		}
	}
	if (a.T == "ins" || a.T == "del") && a.N < 1 {
		return Op{T: "set"} // everything it would have removed is already gone
	}
	return a
}

// ---- references in formulas ----

var refRE = regexp.MustCompile(`(?i)(\$?)([A-Z]{1,3})(\$?)([0-9]{1,6})(?::(\$?)([A-Z]{1,3})(\$?)([0-9]{1,6}))?`)

func identChar(b byte) bool {
	return b == '_' || b == '.' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// RewriteRefs moves the cell references of a formula when rows or columns are inserted or removed, the way a
// spreadsheet does: a reference past the change follows its cell, a reference to a removed cell becomes #REF!.
func RewriteRefs(f string, row, del bool, at, n int) string {
	return rewriteRefsFor(f, row, del, at, n, true, "")
}

// qualifierBefore reads the tab name written just before a reference, "" when there is none.
func qualifierBefore(f string, s int) string {
	if s < 2 || f[s-1] != '!' {
		return ""
	}
	if f[s-2] == '\'' {
		j := s - 3
		for j >= 0 {
			if f[j] == '\'' {
				if j > 0 && f[j-1] == '\'' {
					j -= 2
					continue
				}
				break
			}
			j--
		}
		if j < 0 {
			return ""
		}
		return strings.ReplaceAll(f[j+1:s-2], "''", "'")
	}
	j := s - 2
	for j >= 0 && identChar(f[j]) {
		j--
	}
	return f[j+1 : s-1]
}

// rewriteRefsFor is RewriteRefs for a formula that lives on a tab: references with no tab named belong to the formula's
// own tab and move only when that tab is the one that changed (selfIsTarget); references that name a tab move when it
// is the tab that changed.
func rewriteRefsFor(f string, row, del bool, at, n int, selfIsTarget bool, target string) string {
	var out strings.Builder
	i := 0
	for i < len(f) {
		if f[i] == '"' { // a string literal is not a reference
			j := i + 1
			for j < len(f) {
				if f[j] == '"' {
					if j+1 < len(f) && f[j+1] == '"' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(f) {
				j = len(f) - 1
			}
			out.WriteString(f[i : j+1])
			i = j + 1
			continue
		}
		loc := refRE.FindStringSubmatchIndex(f[i:])
		if loc == nil {
			out.WriteString(f[i:])
			break
		}
		// do not look past the next string literal
		if q := strings.IndexByte(f[i:], '"'); q >= 0 && q < loc[0] {
			out.WriteString(f[i : i+q])
			i += q
			continue
		}
		s, e := i+loc[0], i+loc[1]
		boundOK := (s == 0 || !identChar(f[s-1])) && (e >= len(f) || (!identChar(f[e]) && f[e] != '('))
		if !boundOK {
			out.WriteString(f[i:e])
			i = e
			continue
		}
		out.WriteString(f[i:s])
		m := refRE.FindStringSubmatch(f[s:e])
		q := qualifierBefore(f, s)
		if (q == "" && selfIsTarget) || (q != "" && target != "" && strings.EqualFold(q, target)) {
			out.WriteString(moveRef(m, row, del, at, n))
		} else {
			out.WriteString(f[s:e])
		}
		i = e
	}
	return out.String()
}

func moveRef(m []string, row, del bool, at, n int) string {
	type pt struct {
		cabs, rabs string
		col        string
		row        int
	}
	read := func(ca, c, ra, r string) pt {
		rr, _ := strconv.Atoi(r)
		return pt{ca, ra, c, rr - 1}
	}
	a := read(m[1], strings.ToUpper(m[2]), m[3], m[4])
	idx := func(p pt) int {
		if row {
			return p.row
		}
		return ColIndex(p.col)
	}
	set := func(p pt, v int) pt {
		if row {
			p.row = v
		} else {
			p.col = ColName(v)
		}
		return p
	}
	write := func(p pt) string { return p.cabs + p.col + p.rabs + strconv.Itoa(p.row+1) }
	if m[6] == "" { // one cell
		v := idx(a)
		switch {
		case v < at:
		case !del:
			v += n
		case v < at+n:
			return "#REF!"
		default:
			v -= n
		}
		return write(set(a, v))
	}
	b := read(m[5], strings.ToUpper(m[6]), m[7], m[8])
	lo, hi := idx(a), idx(b)
	if lo > hi {
		lo, hi = hi, lo
		a, b = b, a
	}
	if !del {
		if lo >= at {
			lo += n
		}
		if hi >= at {
			hi += n
		}
	} else {
		if lo >= at && hi < at+n {
			return "#REF!"
		}
		shift := func(v int, isHi bool) int {
			switch {
			case v < at:
				return v
			case v < at+n:
				if isHi {
					return at - 1
				}
				return at
			default:
				return v - n
			}
		}
		lo, hi = shift(lo, false), shift(hi, true)
	}
	return write(set(a, lo)) + ":" + write(set(b, hi))
}

// SortedKeys lists the occupied cells in reading order.
func (g *Grid) SortedKeys() []string {
	type k struct {
		s    string
		r, c int
	}
	var ks []k
	for a := range g.Cells {
		r, c, _ := ParseAddr(a)
		ks = append(ks, k{a, r, c})
	}
	sort.Slice(ks, func(i, j int) bool {
		if ks[i].r != ks[j].r {
			return ks[i].r < ks[j].r
		}
		return ks[i].c < ks[j].c
	})
	out := make([]string, len(ks))
	for i := range ks {
		out[i] = ks[i].s
	}
	return out
}

// MaxRules bounds the rules of one kind on a tab.
const MaxRules = 200

func (g *Grid) setCond(op Op) error {
	id := op.ID
	if op.Cond != nil {
		id = op.Cond.ID
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	var out []CondRule
	replaced := false
	for _, c := range g.Cond {
		if c.ID != id {
			out = append(out, c)
			continue
		}
		replaced = true
		if op.Cond != nil {
			out = append(out, *op.Cond)
		}
	}
	if !replaced && op.Cond != nil {
		if len(out) >= MaxRules || len(parseRanges(op.Cond.Range)) == 0 {
			return ErrBad
		}
		out = append(out, *op.Cond)
	}
	g.Cond = out
	return nil
}

func (g *Grid) setValid(op Op) error {
	id := op.ID
	if op.Rule != nil {
		id = op.Rule.ID
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	var out []Valid
	replaced := false
	for _, v := range g.Valid {
		if v.ID != id {
			out = append(out, v)
			continue
		}
		replaced = true
		if op.Rule != nil {
			out = append(out, *op.Rule)
		}
	}
	if !replaced && op.Rule != nil {
		if len(out) >= MaxRules || len(parseRanges(op.Rule.Range)) == 0 {
			return ErrBad
		}
		out = append(out, *op.Rule)
	}
	g.Valid = out
	return nil
}

// SortKey is a column to sort by, as its absolute zero based index, and whether it runs high to low.
type SortKey struct {
	Col  int  `json:"col"`
	Desc bool `json:"desc,omitempty"`
}

// sortBlock sorts the rows of a block by its keys. Numbers sort before text, empty cells go last whichever way it runs,
// equal rows keep their order, and a formula that points at its own row follows it, as when it is copied.
func (g *Grid) sortBlock(op Op) error {
	m := op.Merge
	if m == nil || len(op.Keys) == 0 || len(op.Keys) > 8 {
		return ErrBad
	}
	b := Merge{min(m.R1, m.R2), min(m.C1, m.C2), max(m.R1, m.R2), max(m.C1, m.C2)}
	if b.R1 < 0 || b.C1 < 0 || b.R2 >= MaxRows || b.C2 >= MaxCols || b.R2-b.R1 > 20000 {
		return ErrBad
	}
	for _, k := range op.Keys {
		if k.Col < b.C1 || k.Col > b.C2 {
			return ErrBad
		}
	}
	for _, x := range g.Merges {
		if x.R1 <= b.R2 && x.R2 >= b.R1 && x.C1 <= b.C2 && x.C2 >= b.C1 {
			return ErrBad // a merged block cannot be sorted
		}
	}
	first := b.R1
	if op.Header {
		first++
	}
	if first >= b.R2 {
		return nil
	}
	e := NewEval(g)
	type row struct {
		from int
		keys []Val
	}
	rows := make([]row, 0, b.R2-first+1)
	for r := first; r <= b.R2; r++ {
		ks := make([]Val, len(op.Keys))
		for i, k := range op.Keys {
			ks[i] = e.Cell(Addr(r, k.Col))
		}
		rows = append(rows, row{r, ks})
	}
	blank := func(v Val) bool { return v.K == 0 || (v.K == 's' && v.S == "") }
	sort.SliceStable(rows, func(i, j int) bool {
		for n, k := range op.Keys {
			x, y := rows[i].keys[n], rows[j].keys[n]
			bx, by := blank(x), blank(y)
			if bx || by {
				if bx && by {
					continue
				}
				return by
			}
			c := compare(x, y)
			if c == 0 {
				continue
			}
			if k.Desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
	old := map[string]*Cell{}
	for r := first; r <= b.R2; r++ {
		for c := b.C1; c <= b.C2; c++ {
			a := Addr(r, c)
			if cell := g.Cells[a]; cell != nil {
				old[a] = cell
				delete(g.Cells, a)
			}
		}
	}
	for i, rw := range rows {
		to := first + i
		for c := b.C1; c <= b.C2; c++ {
			cell := old[Addr(rw.from, c)]
			if cell == nil {
				continue
			}
			if strings.HasPrefix(cell.V, "=") && to != rw.from {
				cell.V = "=" + shiftFormula(cell.V[1:], to-rw.from, 0)
			}
			g.Cells[Addr(to, c)] = cell
		}
	}
	return nil
}

// validColor says whether s is a #rrggbb color.
func validColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}

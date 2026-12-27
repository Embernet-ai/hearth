// Package slides is Hearth's presentation maker: a deck of slides, each a set of text boxes, shapes and pictures, kept as a
// document of kind deck so folder access, history, archive and search are the ones every document has. Several people edit one
// deck at once through internal/collab; this package is the Kind that layer calls.
package slides

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	// Width and Height are the slide's own size, 16 by 9. Everything on a slide is placed on this canvas and scaled to fit.
	Width, Height   = 1280, 720
	maxSlides       = 300
	maxEls          = 300
	maxPictureBytes = 900 << 10
)

var ErrBad = errors.New("that edit does not fit the deck")

// El is one thing on a slide.
type El struct {
	ID     string  `json:"id"`
	T      string  `json:"t"` // text, rect, ellipse, img
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	Text   string  `json:"text,omitempty"`
	Size   float64 `json:"size,omitempty"`
	B      bool    `json:"b,omitempty"`
	I      bool    `json:"i,omitempty"`
	U      bool    `json:"u,omitempty"`
	C      string  `json:"c,omitempty"` // text color
	Al     string  `json:"al,omitempty"`
	Fill   string  `json:"fill,omitempty"`
	Fill2  string  `json:"fill2,omitempty"` // the second color of a gradient
	GK     string  `json:"gk,omitempty"`    // gradient kind: linear or radial; empty means a flat fill
	GA     float64 `json:"ga,omitempty"`    // a linear gradient's angle in degrees, 0 left to right and 90 top to bottom, as PowerPoint counts
	Stroke string  `json:"stroke,omitempty"`
	SW     float64 `json:"sw,omitempty"`
	Src    string  `json:"src,omitempty"` // a picture, as a data: address
	Rot    float64 `json:"rot,omitempty"` // degrees, clockwise
	Op     float64 `json:"op,omitempty"`  // opacity 0 to 1; 0 means fully opaque (unset)
	Font   string  `json:"font,omitempty"`
	St     bool    `json:"st,omitempty"`   // strikethrough
	LS     float64 `json:"ls,omitempty"`   // line spacing, a multiple of the text size
	List   string  `json:"list,omitempty"` // ul or ol
	VA     string  `json:"va,omitempty"`   // t, m or b
	Fit    string  `json:"fit,omitempty"`  // shrink: the text gets smaller until it fits the box
	WA     string  `json:"wa,omitempty"`   // word art: the look a text box is drawn in (outline, shadow, glow, gradient, neon, retro)
	Link   string  `json:"link,omitempty"` // an address, mailto: or #slide:<id>
	Alt    string  `json:"alt,omitempty"`  // text for a screen reader
	Dash   string  `json:"dash,omitempty"` // dash or dot
	AH     bool    `json:"ah,omitempty"`   // arrowhead at the end of a line
	AT     bool    `json:"at,omitempty"`   // arrowhead at the start of a line
	FX     bool    `json:"fx,omitempty"`   // flipped across
	FY     bool    `json:"fy,omitempty"`   // flipped down
	Cr     string  `json:"cr,omitempty"`   // a picture's crop as "left,top,right,bottom", each 0 to 0.9 of its size
	Mask   string  `json:"mask,omitempty"` // a picture shown through a shape
	Br     float64 `json:"br,omitempty"`   // brightness, -1 to 1
	Ct     float64 `json:"ct,omitempty"`   // contrast, -1 to 1
	Gs     bool    `json:"gs,omitempty"`   // shown in gray
	Sh     bool    `json:"sh,omitempty"`   // drop shadow
	Tbl    string  `json:"tbl,omitempty"`  // a table's rows, as JSON: {"rows":[["a","b"]],"head":true,"cw":[1,2]}
	URL    string  `json:"url,omitempty"`  // a video or audio address: https, or a path on this site
	VS     float64 `json:"vs,omitempty"`   // seconds into the media to start
	VE     float64 `json:"ve,omitempty"`   // seconds into the media to stop; 0 plays to the end
	Auto   bool    `json:"auto,omitempty"` // starts by itself when the slide shows
	Loop   bool    `json:"loop,omitempty"`
	Sheet  string  `json:"sheet,omitempty"` // a chart's source: the Sheets document it was made from
	CID    string  `json:"cid,omitempty"`   // and the chart's id inside that sheet
	Snap   string  `json:"snap,omitempty"`  // the chart's data as last read from the sheet, as JSON
	Runs   []Run   `json:"runs,omitempty"`  // formatting of stretches of the text, over the text's UTF-16 positions
	G      string  `json:"g,omitempty"`     // the group it belongs to; items with the same g move and select together
	PB     float64 `json:"pb,omitempty"`    // space before each paragraph, in px
	PA     float64 `json:"pa,omitempty"`    // space after each paragraph, in px
	LI     float64 `json:"li,omitempty"`    // left indent of every paragraph, in px
	FI     float64 `json:"fi,omitempty"`    // extra indent of a paragraph's first line, in px; negative hangs it
	BL     string  `json:"bl,omitempty"`    // sup or sub: the whole text raised or lowered
	Rc     string  `json:"rc,omitempty"`    // a picture's recolor: a name from recolors
	CA     string  `json:"ca,omitempty"`    // a connector's start: the id of the item it is attached to
	CAS    string  `json:"cas,omitempty"`   // and the side of it, t, r, b or l
	CB     string  `json:"cb,omitempty"`    // a connector's end item
	CBS    string  `json:"cbs,omitempty"`   // and its side
}

// recolors are the looks a picture can be given; the browser draws them with a filter, the server's SVG with the same filter.
var recolors = map[string]bool{"": true, "sepia": true, "invert": true, "blue": true, "red": true, "green": true, "purple": true, "warm": true, "cool": true}

var sides = map[string]bool{"": true, "t": true, "r": true, "b": true, "l": true}

// Run is one stretch of an item's text, from position S up to E in UTF-16 units, that differs from the item's own style. A field left empty
// means the stretch keeps the item's own.
type Run struct {
	S    int     `json:"s"`
	E    int     `json:"e"`
	B    *bool   `json:"b,omitempty"`
	I    *bool   `json:"i,omitempty"`
	U    *bool   `json:"u,omitempty"`
	St   *bool   `json:"st,omitempty"`
	C    string  `json:"c,omitempty"`
	Size float64 `json:"size,omitempty"`
	Font string  `json:"font,omitempty"`
	Link string  `json:"link,omitempty"`
	BL   string  `json:"bl,omitempty"` // sup or sub
}

const maxRuns = 400

func validRuns(rs []Run) bool {
	if len(rs) > maxRuns {
		return false
	}
	for _, r := range rs {
		if r.S < 0 || r.E <= r.S || r.E > 20000 || (r.C != "" && !colorRE.MatchString(r.C)) || (r.Size != 0 && (r.Size < 6 || r.Size > 400)) || (r.Font != "" && !fontRE.MatchString(r.Font)) || !validLink(r.Link) || (r.BL != "" && r.BL != "sup" && r.BL != "sub") {
			return false
		}
	}
	return true
}

// Anim is one object animation: which item, how it arrives, and what starts it.
type Anim struct {
	ID string `json:"id"`
	Fx string `json:"fx"`           // appear, fade, fly, zoom, spin
	On string `json:"on"`           // click, with (the one before) or after (the one before)
	Bp bool   `json:"bp,omitempty"` // by paragraph: each paragraph of the item arrives on its own click
}

var animFx = map[string]bool{"appear": true, "fade": true, "fly": true, "zoom": true, "spin": true}

// ElTypes are the kinds of item a slide holds.
var ElTypes = map[string]bool{"text": true, "rect": true, "ellipse": true, "img": true, "round": true, "tri": true, "diamond": true, "star": true,
	"rarrow": true, "larrow": true, "line": true, "arrow": true, "table": true, "video": true, "audio": true, "chart": true, "eq": true, "elbow": true, "curve": true}

// wordArt are the looks a text box can take on; the page draws them, a file format that has no such look keeps the plain text.
var wordArt = map[string]bool{"": true, "outline": true, "shadow": true, "glow": true, "gradient": true, "neon": true, "retro": true}

var transitions = map[string]bool{"": true, "none": true, "fade": true, "slide": true, "zoom": true, "flip": true, "cube": true, "gallery": true, "dissolve": true}

// validMedia accepts an https address or a path on this site, and nothing that could break out of an attribute.
func validMedia(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 2000 || strings.ContainsAny(s, "\\\"'<> \n\r") {
		return false
	}
	return strings.HasPrefix(s, "https://") || (strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//"))
}

// ChartSnap is a chart's data, kept in the deck so it draws without the sheet and goes into files.
type ChartSnap struct {
	Type   string   `json:"type"` // bar, line or pie
	Title  string   `json:"title,omitempty"`
	Labels []string `json:"labels"`
	Series []struct {
		Name string    `json:"name"`
		V    []float64 `json:"v"`
	} `json:"series"`
}

func validSnap(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 40000 {
		return false
	}
	var c ChartSnap
	if json.Unmarshal([]byte(s), &c) != nil || (c.Type != "bar" && c.Type != "line" && c.Type != "pie") || len(c.Labels) > 200 || len(c.Series) < 1 || len(c.Series) > 12 {
		return false
	}
	for _, sr := range c.Series {
		if len(sr.V) != len(c.Labels) || len(sr.Name) > 200 {
			return false
		}
	}
	for _, l := range c.Labels {
		if len(l) > 200 {
			return false
		}
	}
	return true
}

var masks = map[string]bool{"": true, "ellipse": true, "round": true, "tri": true, "diamond": true, "star": true}

// validCrop reads "l,t,r,b": four fractions, each 0 to 0.9, with the sides on each axis leaving at least a tenth of the picture.
func validCrop(s string) bool {
	if s == "" {
		return true
	}
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return false
	}
	var v [4]float64
	for i, p := range parts {
		f, err := strconv.ParseFloat(p, 64)
		if err != nil || f < 0 || f > 0.9 {
			return false
		}
		v[i] = f
	}
	return v[0]+v[2] <= 0.9 && v[1]+v[3] <= 0.9
}

// Table is what an item of kind table holds.
type Table struct {
	Rows [][]string        `json:"rows"`
	Head bool              `json:"head,omitempty"`
	CW   []float64         `json:"cw,omitempty"` // column widths as proportions
	MG   [][4]int          `json:"mg,omitempty"` // merged cells: row, column, rows spanned, columns spanned
	FL   map[string]string `json:"fl,omitempty"` // cell fill colors, keyed "row,column"
	VA   map[string]string `json:"va,omitempty"` // cell vertical alignment, "t", "m" or "b", keyed "row,column"
	BC   string            `json:"bc,omitempty"` // border color
	BW   *float64          `json:"bw,omitempty"` // border weight in px, 0 for no borders
	BD   string            `json:"bd,omitempty"` // border dash: solid, dot or dash
	RH   []float64         `json:"rh,omitempty"` // row heights as proportions
}

const (
	maxTblRows, maxTblCols, maxTblCell, maxTblBytes = 50, 20, 2000, 60000
)

// validMerges checks that every merge sits inside the table and no two cover the same cell.
func validMerges(mg [][4]int, rows, cols int) bool {
	if len(mg) > 200 {
		return false
	}
	seen := map[[2]int]bool{}
	for _, m := range mg {
		if m[0] < 0 || m[1] < 0 || m[2] < 1 || m[3] < 1 || m[2]*m[3] < 2 || m[0]+m[2] > rows || m[1]+m[3] > cols {
			return false
		}
		for r := m[0]; r < m[0]+m[2]; r++ {
			for c := m[1]; c < m[1]+m[3]; c++ {
				if seen[[2]int{r, c}] {
					return false
				}
				seen[[2]int{r, c}] = true
			}
		}
	}
	return true
}

// validFills checks that every cell fill names a cell of the table and a six digit color.
func validFills(fl map[string]string, rows, cols int) bool {
	if len(fl) > rows*cols {
		return false
	}
	for k, v := range fl {
		var r, c int
		if n, err := fmt.Sscanf(k, "%d,%d", &r, &c); n != 2 || err != nil || k != fmt.Sprintf("%d,%d", r, c) || r < 0 || c < 0 || r >= rows || c >= cols || !colorRE.MatchString(v) {
			return false
		}
	}
	return true
}

// validCellKeys checks that every key names a cell of the table and every value passes ok.
func validCellKeys(m map[string]string, rows, cols int, ok func(string) bool) bool {
	if len(m) > rows*cols {
		return false
	}
	for k, v := range m {
		var r, c int
		if n, err := fmt.Sscanf(k, "%d,%d", &r, &c); n != 2 || err != nil || k != fmt.Sprintf("%d,%d", r, c) || r < 0 || c < 0 || r >= rows || c >= cols || !ok(v) {
			return false
		}
	}
	return true
}

// borders says the table's border color, weight in px and dash, with the defaults when the table names none.
func (t *Table) borders(defColor string) (color string, weight float64, dash string) {
	color, weight, dash = defColor, 1, t.BD
	if t.BC != "" {
		color = t.BC
	}
	if t.BW != nil {
		weight = *t.BW
	}
	return
}

// mergeAt says whether the cell at r, c opens a merge (and which), or sits under one.
func (t *Table) mergeAt(r, c int) (m [4]int, opens, covered bool) {
	for _, g := range t.MG {
		if g[0] == r && g[1] == c {
			return g, true, false
		}
		if r >= g[0] && r < g[0]+g[2] && c >= g[1] && c < g[1]+g[3] {
			covered = true
		}
	}
	return m, false, covered
}

// ParseTable reads a table's JSON.
func ParseTable(s string) (*Table, error) {
	var t Table
	if err := json.Unmarshal([]byte(s), &t); err != nil {
		return nil, ErrBad
	}
	return &t, nil
}

func validTable(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > maxTblBytes {
		return false
	}
	t, err := ParseTable(s)
	if err != nil || len(t.Rows) < 1 || len(t.Rows) > maxTblRows {
		return false
	}
	cols := len(t.Rows[0])
	if cols < 1 || cols > maxTblCols {
		return false
	}
	for _, r := range t.Rows {
		if len(r) != cols {
			return false
		}
		for _, c := range r {
			if len(c) > maxTblCell {
				return false
			}
		}
	}
	if !validMerges(t.MG, len(t.Rows), cols) || !validFills(t.FL, len(t.Rows), cols) {
		return false
	}
	if !validCellKeys(t.VA, len(t.Rows), cols, func(v string) bool { return v == "t" || v == "m" || v == "b" }) {
		return false
	}
	if (t.BC != "" && !colorRE.MatchString(t.BC)) || (t.BW != nil && !(*t.BW >= 0 && *t.BW <= 12)) || (t.BD != "" && t.BD != "solid" && t.BD != "dot" && t.BD != "dash") {
		return false
	}
	if len(t.RH) != 0 {
		if len(t.RH) != len(t.Rows) {
			return false
		}
		for _, h := range t.RH {
			if !(h > 0 && h < 1000) {
				return false
			}
		}
	}
	if len(t.CW) != 0 {
		if len(t.CW) != cols {
			return false
		}
		for _, w := range t.CW {
			if !(w > 0 && w < 1000) {
				return false
			}
		}
	}
	return true
}

var fontRE = regexp.MustCompile(`^[A-Za-z0-9 ._-]{1,60}$`)

func validLink(s string) bool {
	return s == "" || (len(s) <= 2000 && (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "mailto:") || strings.HasPrefix(s, "#slide:")) && !strings.ContainsAny(s, "\\\"<> \n"))
}

// Slide is one slide.
type Slide struct {
	ID    string  `json:"id"`
	Bg    string  `json:"bg,omitempty"`
	Notes string  `json:"notes,omitempty"`
	An    []Anim  `json:"an,omitempty"`    // object animations, in the order they play
	Tr    string  `json:"tr,omitempty"`    // transition into this slide
	Skip  bool    `json:"skip,omitempty"`  // left out when presenting
	Name  string  `json:"name,omitempty"`  // a layout's name
	BgImg string  `json:"bgimg,omitempty"` // a picture behind the slide, as a data: address
	Bg2   string  `json:"bg2,omitempty"`   // the second color of a background gradient
	BgK   string  `json:"bgk,omitempty"`   // gradient kind: linear or radial
	BgA   float64 `json:"bga,omitempty"`   // a linear gradient's angle in degrees
	Els   []El    `json:"els"`
	Src   string  `json:"src,omitempty"` // the part of the PowerPoint file this slide was read from
	SH    string  `json:"sh,omitempty"`  // what the slide looked like when it was read, so a save can tell it was not touched
	Lay   string  `json:"lay,omitempty"` // the layout part that slide sat on in the file
	Sg    []Sugg  `json:"sg,omitempty"`  // edits proposed in suggesting mode, waiting for someone to accept or reject them
}

// Sugg is one proposed edit of one item: the fields it would change, or its removal.
type Sugg struct {
	ID    string         `json:"id"`
	El    string         `json:"el"`
	Patch map[string]any `json:"patch,omitempty"`
	Del   bool           `json:"del,omitempty"`
	By    string         `json:"by,omitempty"`
	Name  string         `json:"name,omitempty"`
}

const maxSuggestions = 200

// Deck is the body of a presentation.
type Deck struct {
	V      int     `json:"v"`
	W      int     `json:"w"`
	H      int     `json:"h"`
	Slides []Slide `json:"slides"`
	// Master is the slide every slide sits on: its items show behind each slide's own, and its background is the one a slide with none uses.
	// "{n}" in a master text is each slide's number.
	Master *Slide `json:"master,omitempty"`
	// Layouts are the arrangements a new slide can start from, edited like the master; the built-in ones are in the page.
	Layouts []Slide `json:"layouts,omitempty"`
}

const maxLayouts = 40

// New is a deck with one title slide.
func New(title string) *Deck {
	return &Deck{V: 1, W: Width, H: Height, Slides: []Slide{{ID: "s1", Els: []El{
		{ID: "e1", T: "text", X: 100, Y: 250, W: 1080, H: 130, Text: title, Size: 64, B: true, Al: "c"},
		{ID: "e2", T: "text", X: 100, Y: 400, W: 1080, H: 70, Text: "Click to add a subtitle", Size: 28, C: "#666666", Al: "c"},
	}}}}
}

// Parse reads a body. An empty body is a new deck.
func Parse(body string) (*Deck, error) {
	if strings.TrimSpace(body) == "" {
		return New("Untitled presentation"), nil
	}
	d := &Deck{}
	if err := json.Unmarshal([]byte(body), d); err != nil {
		return nil, fmt.Errorf("slides: %w", err)
	}
	if d.W < 1 || d.H < 1 {
		d.W, d.H = Width, Height
	}
	return d, nil
}

// String writes the body.
func (d *Deck) String() string {
	b, _ := json.Marshal(d)
	return string(b)
}

// Op is one edit of a deck. Everything is addressed by id, so edits made at the same time do not move each other.
type Op struct {
	T     string         `json:"t"` // s+ add a slide, s- remove, s> move, s~ set background or notes, e put an element, e- remove, ez reorder
	At    int            `json:"at,omitempty"`
	To    int            `json:"to,omitempty"`
	ID    string         `json:"id,omitempty"`
	Slide *Slide         `json:"slide,omitempty"`
	SID   string         `json:"sid,omitempty"`
	El    map[string]any `json:"el,omitempty"`
	Bg    *string        `json:"bg,omitempty"`
	Notes *string        `json:"notes,omitempty"`
	Z     string         `json:"z,omitempty"`  // front, back, fwd or bwd
	An    []Anim         `json:"an,omitempty"` // an: the slide's whole animation list
	W     int            `json:"w,omitempty"`  // sz: the new slide size
	H     int            `json:"h,omitempty"`
	Tr    *string        `json:"tr,omitempty"`
	BgImg *string        `json:"bgimg,omitempty"`
	Bg2   *string        `json:"bg2,omitempty"`
	BgK   *string        `json:"bgk,omitempty"`
	BgA   *float64       `json:"bga,omitempty"`
	Skip  *bool          `json:"skip,omitempty"`
	Sg    *Sugg          `json:"sg,omitempty"` // sg+: the proposal to add; sg-: ID names the proposal to drop (accepted or rejected), SID its slide
}

// Kind is the editing layer's view of a deck.
type Kind struct{}

func (Kind) Name() string { return "deck" }

func (Kind) Apply(body string, raw json.RawMessage) (string, error) {
	d, err := Parse(body)
	if err != nil {
		return "", err
	}
	var op Op
	if err := json.Unmarshal(raw, &op); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBad, err)
	}
	if err := d.Apply(op); err != nil {
		return "", err
	}
	return d.String(), nil
}

// Transform: edits are by id, so what was committed first does not change what a later edit means. An edit of something that
// has since been removed finds nothing and does nothing.
func (Kind) Transform(op, _ json.RawMessage) (json.RawMessage, error) { return op, nil }

var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (d *Deck) slide(id string) int {
	for i := range d.Slides {
		if d.Slides[i].ID == id {
			return i
		}
	}
	return -1
}

func (d *Deck) layout(id string) int {
	for i := range d.Layouts {
		if d.Layouts[i].ID == id {
			return i
		}
	}
	return -1
}

// setBackground applies the background fields of an s~ edit to a slide, the master or a layout.
func setBackground(t *Slide, op Op) error {
	if op.Bg != nil {
		if *op.Bg != "" && !colorRE.MatchString(*op.Bg) {
			return ErrBad
		}
	}
	if op.Bg2 != nil && *op.Bg2 != "" && !colorRE.MatchString(*op.Bg2) {
		return ErrBad
	}
	if op.BgK != nil && *op.BgK != "" && *op.BgK != "linear" && *op.BgK != "radial" {
		return ErrBad
	}
	if op.BgA != nil && (*op.BgA < 0 || *op.BgA > 360) {
		return ErrBad
	}
	if op.BgImg != nil && len(*op.BgImg) > maxPictureBytes || (op.BgImg != nil && *op.BgImg != "" && !strings.HasPrefix(*op.BgImg, "data:image/")) {
		return ErrBad
	}
	if op.Bg != nil {
		t.Bg = *op.Bg
	}
	if op.Bg2 != nil {
		t.Bg2 = *op.Bg2
	}
	if op.BgK != nil {
		t.BgK = *op.BgK
	}
	if op.BgA != nil {
		t.BgA = *op.BgA
	}
	if op.BgImg != nil {
		t.BgImg = *op.BgImg
	}
	return nil
}

func clamp(i, lo, hi int) int { return max(lo, min(hi, i)) }

func validID(s string) bool { return s != "" && len(s) <= 40 && !strings.ContainsAny(s, " \"<>&") }

func num(v any, lo, hi float64) (float64, bool) {
	f, ok := v.(float64)
	return f, ok && f >= lo && f <= hi
}

func (e *El) set(k string, v any) error {
	switch k {
	case "id", "t":
		return nil // fixed when made
	case "x", "y":
		f, ok := num(v, -5000, 10000)
		if !ok {
			return ErrBad
		}
		if k == "x" {
			e.X = f
		} else {
			e.Y = f
		}
	case "w", "h":
		f, ok := num(v, 1, 10000)
		if !ok {
			return ErrBad
		}
		if k == "w" {
			e.W = f
		} else {
			e.H = f
		}
	case "size":
		f, ok := num(v, 6, 400)
		if !ok {
			return ErrBad
		}
		e.Size = f
	case "sw":
		f, ok := num(v, 0, 50)
		if !ok {
			return ErrBad
		}
		e.SW = f
	case "text":
		s, ok := v.(string)
		if !ok || len(s) > 20000 {
			return ErrBad
		}
		e.Text = s
	case "b", "i", "u":
		b, ok := v.(bool)
		if !ok {
			return ErrBad
		}
		switch k {
		case "b":
			e.B = b
		case "i":
			e.I = b
		default:
			e.U = b
		}
	case "c", "fill", "fill2", "stroke":
		s, ok := v.(string)
		if !ok || (s != "" && !colorRE.MatchString(s)) {
			return ErrBad
		}
		switch k {
		case "c":
			e.C = s
		case "fill":
			e.Fill = s
		case "fill2":
			e.Fill2 = s
		default:
			e.Stroke = s
		}
	case "gk":
		s, ok := v.(string)
		if !ok || (s != "" && s != "linear" && s != "radial") {
			return ErrBad
		}
		e.GK = s
	case "ga":
		f, ok := num(v, -360, 360)
		if !ok {
			return ErrBad
		}
		e.GA = f
	case "al":
		s, ok := v.(string)
		if !ok || (s != "" && s != "l" && s != "c" && s != "r") {
			return ErrBad
		}
		e.Al = s
	case "rot":
		f, ok := num(v, -360, 360)
		if !ok {
			return ErrBad
		}
		e.Rot = f
	case "op":
		f, ok := num(v, 0, 1)
		if !ok {
			return ErrBad
		}
		e.Op = f
	case "pb", "pa", "li", "fi":
		lo := 0.0
		if k == "fi" {
			lo = -400
		}
		f, ok := num(v, lo, 400)
		if !ok {
			return ErrBad
		}
		switch k {
		case "pb":
			e.PB = f
		case "pa":
			e.PA = f
		case "li":
			e.LI = f
		default:
			e.FI = f
		}
	case "bl", "rc", "ca", "cas", "cb", "cbs":
		s, ok := v.(string)
		if !ok {
			return ErrBad
		}
		switch k {
		case "bl":
			if s != "" && s != "sup" && s != "sub" {
				return ErrBad
			}
			e.BL = s
		case "rc":
			if !recolors[s] {
				return ErrBad
			}
			e.Rc = s
		case "ca", "cb":
			if s != "" && !validID(s) {
				return ErrBad
			}
			if k == "ca" {
				e.CA = s
			} else {
				e.CB = s
			}
		default:
			if !sides[s] {
				return ErrBad
			}
			if k == "cas" {
				e.CAS = s
			} else {
				e.CBS = s
			}
		}
	case "ls":
		f, ok := num(v, 0, 4)
		if !ok {
			return ErrBad
		}
		e.LS = f
	case "font":
		s, ok := v.(string)
		if !ok || (s != "" && !fontRE.MatchString(s)) {
			return ErrBad
		}
		e.Font = s
	case "st", "ah", "at", "fx", "fy":
		b, ok := v.(bool)
		if !ok {
			return ErrBad
		}
		switch k {
		case "st":
			e.St = b
		case "ah":
			e.AH = b
		case "at":
			e.AT = b
		case "fx":
			e.FX = b
		default:
			e.FY = b
		}
	case "list", "va", "dash", "fit", "wa":
		s, ok := v.(string)
		if !ok {
			return ErrBad
		}
		switch k {
		case "wa":
			if !wordArt[s] {
				return ErrBad
			}
			e.WA = s
		case "list":
			if s != "" && s != "ul" && s != "ol" {
				return ErrBad
			}
			e.List = s
		case "va":
			if s != "" && s != "t" && s != "m" && s != "b" {
				return ErrBad
			}
			e.VA = s
		case "fit":
			if s != "" && s != "shrink" {
				return ErrBad
			}
			e.Fit = s
		default:
			if s != "" && s != "dash" && s != "dot" {
				return ErrBad
			}
			e.Dash = s
		}
	case "br", "ct":
		f, ok := num(v, -1, 1)
		if !ok {
			return ErrBad
		}
		if k == "br" {
			e.Br = f
		} else {
			e.Ct = f
		}
	case "gs", "sh":
		b, ok := v.(bool)
		if !ok {
			return ErrBad
		}
		if k == "gs" {
			e.Gs = b
		} else {
			e.Sh = b
		}
	case "mask":
		s, ok := v.(string)
		if !ok || !masks[s] {
			return ErrBad
		}
		e.Mask = s
	case "cr":
		s, ok := v.(string)
		if !ok || !validCrop(s) {
			return ErrBad
		}
		e.Cr = s
	case "url":
		s, ok := v.(string)
		if !ok || !validMedia(s) {
			return ErrBad
		}
		e.URL = s
	case "vs", "ve":
		f, ok := num(v, 0, 86400)
		if !ok {
			return ErrBad
		}
		if k == "vs" {
			e.VS = f
		} else {
			e.VE = f
		}
	case "auto", "loop":
		b, ok := v.(bool)
		if !ok {
			return ErrBad
		}
		if k == "auto" {
			e.Auto = b
		} else {
			e.Loop = b
		}
	case "sheet", "cid":
		s, ok := v.(string)
		if !ok || (s != "" && !validID(s)) {
			return ErrBad
		}
		if k == "sheet" {
			e.Sheet = s
		} else {
			e.CID = s
		}
	case "snap":
		s, ok := v.(string)
		if !ok || !validSnap(s) {
			return ErrBad
		}
		e.Snap = s
	case "runs":
		raw, err := json.Marshal(v)
		if err != nil {
			return ErrBad
		}
		var rs []Run
		if v != nil && (json.Unmarshal(raw, &rs) != nil || !validRuns(rs)) {
			return ErrBad
		}
		e.Runs = rs
	case "tbl":
		s, ok := v.(string)
		if !ok || !validTable(s) {
			return ErrBad
		}
		e.Tbl = s
	case "g":
		s, ok := v.(string)
		if !ok || (s != "" && !validID(s)) {
			return ErrBad
		}
		e.G = s
	case "link":
		s, ok := v.(string)
		if !ok || !validLink(s) {
			return ErrBad
		}
		e.Link = s
	case "alt":
		s, ok := v.(string)
		if !ok || len(s) > 500 {
			return ErrBad
		}
		e.Alt = s
	case "src":
		s, ok := v.(string)
		if !ok || len(s) > maxPictureBytes || (s != "" && !strings.HasPrefix(s, "data:image/")) {
			return ErrBad
		}
		e.Src = s
	default:
		return ErrBad
	}
	return nil
}

// Apply changes the deck.
func (d *Deck) Apply(op Op) error {
	switch op.T {
	case "sg+":
		i := d.slide(op.SID)
		if i < 0 {
			return nil
		}
		g := op.Sg
		if g == nil || !validID(g.ID) || !validID(g.El) || len(g.Name) > 100 || len(g.By) > 80 || len(d.Slides[i].Sg) >= maxSuggestions {
			return ErrBad
		}
		for _, x := range d.Slides[i].Sg {
			if x.ID == g.ID {
				return nil
			}
		}
		var target *El
		for k := range d.Slides[i].Els {
			if d.Slides[i].Els[k].ID == g.El {
				target = &d.Slides[i].Els[k]
			}
		}
		if target == nil {
			return nil
		}
		if !g.Del {
			// the proposal must be an edit the item would accept, so accepting it later cannot fail
			probe := *target
			if len(g.Patch) == 0 {
				return ErrBad
			}
			for k, v := range g.Patch {
				if err := probe.set(k, v); err != nil {
					return err
				}
			}
		}
		d.Slides[i].Sg = append(d.Slides[i].Sg, *g)
	case "sg-":
		i := d.slide(op.SID)
		if i < 0 {
			return nil
		}
		keep := d.Slides[i].Sg[:0]
		for _, x := range d.Slides[i].Sg {
			if x.ID != op.ID {
				keep = append(keep, x)
			}
		}
		d.Slides[i].Sg = keep
	case "s+":
		if op.Slide == nil || !validID(op.Slide.ID) || len(d.Slides) >= maxSlides || len(op.Slide.Els) > maxEls {
			return ErrBad
		}
		if d.slide(op.Slide.ID) >= 0 {
			return nil
		}
		s := *op.Slide
		s.Els = append([]El{}, op.Slide.Els...) // our own copy, so a later edit never reaches back into the op

		if s.Bg != "" && !colorRE.MatchString(s.Bg) || !transitions[s.Tr] || (s.Bg2 != "" && !colorRE.MatchString(s.Bg2)) || (s.BgK != "" && s.BgK != "linear" && s.BgK != "radial") || len(s.BgImg) > maxPictureBytes || (s.BgImg != "" && !strings.HasPrefix(s.BgImg, "data:image/")) {
			return ErrBad
		}
		for _, e := range s.Els {
			if !validID(e.ID) {
				return ErrBad
			}
		}
		at := clamp(op.At, 0, len(d.Slides))
		d.Slides = append(d.Slides, Slide{})
		copy(d.Slides[at+1:], d.Slides[at:])
		d.Slides[at] = s
	case "ly+":
		if op.Slide == nil || !validID(op.Slide.ID) || len(op.Slide.Els) > maxEls || len(op.Slide.Name) > 120 {
			return ErrBad
		}
		for _, e := range op.Slide.Els {
			if !validID(e.ID) || !ElTypes[e.T] {
				return ErrBad
			}
		}
		l := Slide{ID: op.Slide.ID, Name: op.Slide.Name, Els: append([]El{}, op.Slide.Els...)}
		o := op.Slide
		if err := setBackground(&l, Op{Bg: &o.Bg, Bg2: &o.Bg2, BgK: &o.BgK, BgA: &o.BgA, BgImg: &o.BgImg}); err != nil {
			return err
		}
		if k := d.layout(l.ID); k >= 0 {
			d.Layouts[k] = l
			return nil
		}
		if len(d.Layouts) >= maxLayouts {
			return ErrBad
		}
		at := clamp(op.At, 0, len(d.Layouts))
		d.Layouts = append(d.Layouts, Slide{})
		copy(d.Layouts[at+1:], d.Layouts[at:])
		d.Layouts[at] = l
	case "ly-":
		if k := d.layout(op.ID); k >= 0 {
			d.Layouts = append(d.Layouts[:k], d.Layouts[k+1:]...)
		}
	case "an":
		i := d.slide(op.ID)
		if i < 0 {
			return nil
		}
		if len(op.An) > maxEls {
			return ErrBad
		}
		seen := map[string]bool{}
		for _, a := range op.An {
			if !validID(a.ID) || !animFx[a.Fx] || (a.On != "click" && a.On != "with" && a.On != "after") || seen[a.ID] {
				return ErrBad
			}
			seen[a.ID] = true
		}
		d.Slides[i].An = append([]Anim(nil), op.An...)
	case "sz":
		if op.W < 400 || op.W > 4000 || op.H < 300 || op.H > 4000 {
			return ErrBad
		}
		kx, ky := float64(op.W)/float64(d.W), float64(op.H)/float64(d.H)
		r1 := func(v float64) float64 { return math.Round(v*10) / 10 }
		for i := range d.Slides {
			for k := range d.Slides[i].Els {
				e := &d.Slides[i].Els[k]
				e.X, e.W, e.Y, e.H = r1(e.X*kx), r1(e.W*kx), r1(e.Y*ky), r1(e.H*ky)
			}
		}
		d.W, d.H = op.W, op.H
	case "s-":
		if i := d.slide(op.ID); i >= 0 {
			d.Slides = append(d.Slides[:i], d.Slides[i+1:]...)
		}
	case "s>":
		if i := d.slide(op.ID); i >= 0 {
			s := d.Slides[i]
			d.Slides = append(d.Slides[:i], d.Slides[i+1:]...)
			to := clamp(op.To, 0, len(d.Slides))
			d.Slides = append(d.Slides, Slide{})
			copy(d.Slides[to+1:], d.Slides[to:])
			d.Slides[to] = s
		}
	case "s~":
		if op.ID == "master" || strings.HasPrefix(op.ID, "ly:") {
			var t *Slide
			if op.ID == "master" {
				if d.Master == nil {
					d.Master = &Slide{ID: "master", Els: []El{}}
				}
				t = d.Master
			} else if k := d.layout(op.ID[3:]); k >= 0 {
				t = &d.Layouts[k]
			} else {
				return nil
			}
			if err := setBackground(t, op); err != nil {
				return err
			}
			if op.Notes != nil && t != d.Master {
				if len(*op.Notes) > 120 {
					return ErrBad
				}
				t.Name = *op.Notes // a layout's name travels in notes
			}
			return nil
		}
		i := d.slide(op.ID)
		if i < 0 {
			return nil
		}
		if err := setBackground(&d.Slides[i], op); err != nil {
			return err
		}
		if op.Notes != nil {
			if len(*op.Notes) > 20000 {
				return ErrBad
			}
			d.Slides[i].Notes = *op.Notes
		}
		if op.Tr != nil {
			if !transitions[*op.Tr] {
				return ErrBad
			}
			d.Slides[i].Tr = *op.Tr
		}
		if op.Skip != nil {
			d.Slides[i].Skip = *op.Skip
		}
	case "e", "e-", "ez":
		var s *Slide
		if op.SID == "master" {
			if d.Master == nil {
				d.Master = &Slide{ID: "master", Els: []El{}}
			}
			s = d.Master
		} else if strings.HasPrefix(op.SID, "ly:") {
			k := d.layout(op.SID[3:])
			if k < 0 {
				return nil
			}
			s = &d.Layouts[k]
		} else {
			i := d.slide(op.SID)
			if i < 0 {
				return nil
			}
			s = &d.Slides[i]
		}
		id, _ := op.El["id"].(string)
		if op.T != "e" {
			id = op.ID
		}
		at := -1
		for k := range s.Els {
			if s.Els[k].ID == id {
				at = k
			}
		}
		switch op.T {
		case "e-":
			if at >= 0 {
				s.Els = append(s.Els[:at], s.Els[at+1:]...)
			}
		case "ez":
			if at >= 0 {
				e := s.Els[at]
				s.Els = append(s.Els[:at], s.Els[at+1:]...)
				switch op.Z {
				case "back":
					s.Els = append([]El{e}, s.Els...)
				case "bwd", "fwd":
					to := at - 1
					if op.Z == "fwd" {
						to = at + 1
					}
					to = clamp(to, 0, len(s.Els))
					s.Els = append(s.Els, El{})
					copy(s.Els[to+1:], s.Els[to:])
					s.Els[to] = e
				default:
					s.Els = append(s.Els, e)
				}
			}
		default:
			if !validID(id) {
				return ErrBad
			}
			var e El
			if at >= 0 {
				e = s.Els[at]
			} else {
				t, _ := op.El["t"].(string)
				if !ElTypes[t] || len(s.Els) >= maxEls {
					return ErrBad
				}
				e = El{ID: id, T: t, W: 100, H: 60}
			}
			for k, v := range op.El {
				if err := e.set(k, v); err != nil {
					return err
				}
			}
			if at >= 0 {
				s.Els[at] = e
			} else {
				s.Els = append(s.Els, e)
			}
		}
	default:
		return ErrBad
	}
	return nil
}

// mediaText is how a video or audio item travels into a file format that has no place for one: a text box holding its address.
func mediaText(e El) El {
	if e.T == "chart" {
		return chartTable(e)
	}
	if e.T == "eq" {
		// no file format here has an equation we can write, so the formula travels as its LaTeX text
		return El{ID: e.ID, T: "text", X: e.X, Y: e.Y, W: e.W, H: e.H, Text: e.Text, Size: e.Size, C: e.C, I: true, Al: e.Al, Alt: e.Alt}
	}
	if e.T != "video" && e.T != "audio" {
		return e
	}
	return El{ID: e.ID, T: "text", X: e.X, Y: e.Y, W: e.W, H: e.H, Text: e.URL, Size: 20, C: "#1c7ed6", U: true, Alt: e.Alt}
}

// chartTable is how a chart travels into a file format that has no place for one: a table of the numbers it shows.
func chartTable(e El) El {
	var c ChartSnap
	if json.Unmarshal([]byte(e.Snap), &c) != nil || len(c.Series) == 0 {
		return El{ID: e.ID, T: "text", X: e.X, Y: e.Y, W: e.W, H: e.H, Text: "Chart", Size: 20}
	}
	head := []string{""}
	for _, sr := range c.Series {
		head = append(head, sr.Name)
	}
	rows := [][]string{head}
	for i, l := range c.Labels {
		row := []string{l}
		for _, sr := range c.Series {
			row = append(row, strconv.FormatFloat(sr.V[i], 'f', -1, 64))
		}
		rows = append(rows, row)
		if len(rows) >= maxTblRows {
			break
		}
	}
	b, _ := json.Marshal(Table{Rows: rows, Head: true})
	return El{ID: e.ID, T: "table", X: e.X, Y: e.Y, W: e.W, H: e.H, Size: 18, Tbl: string(b), Alt: e.Alt}
}

// Seg is a stretch of one line of text with one style.
type Seg struct {
	Text string
	El   El // the item's own style with the stretch's changes laid over it
}

// Segments splits the text into lines and each line into stretches, laying each run over the item's own style. A run that reaches past the
// text is clipped, so text edited somewhere else never breaks the file.
func (e El) Segments() [][]Seg {
	units := utf16.Encode([]rune(e.Text))
	at := func(p int) El {
		v := e
		v.Runs = nil
		for _, r := range e.Runs {
			if p < r.S || p >= r.E {
				continue
			}
			if r.B != nil {
				v.B = *r.B
			}
			if r.I != nil {
				v.I = *r.I
			}
			if r.U != nil {
				v.U = *r.U
			}
			if r.St != nil {
				v.St = *r.St
			}
			if r.C != "" {
				v.C = r.C
			}
			if r.Size != 0 {
				v.Size = r.Size
			}
			if r.Font != "" {
				v.Font = r.Font
			}
			if r.Link != "" {
				v.Link = r.Link
			}
			if r.BL != "" {
				v.BL = r.BL
			}
		}
		return v
	}
	var out [][]Seg
	var line []Seg
	start := 0
	flush := func(to int) {
		// split units[start:to] where the style changes
		from := start
		for from < to {
			st := at(from)
			end := from + 1
			for end < to && sameStyle(at(end), st) {
				end++
			}
			line = append(line, Seg{Text: string(utf16.Decode(units[from:end])), El: st})
			from = end
		}
	}
	for i := 0; i <= len(units); i++ {
		if i == len(units) || units[i] == '\n' {
			flush(i)
			out = append(out, line)
			line = nil
			start = i + 1
		}
	}
	return out
}

func sameStyle(a, b El) bool {
	return a.B == b.B && a.I == b.I && a.U == b.U && a.St == b.St && a.C == b.C && a.Size == b.Size && a.Font == b.Font && a.Link == b.Link && a.BL == b.BL
}

// Baked is the deck with its master laid onto every slide, for a file format that has no master of ours.
func (d *Deck) Baked() *Deck {
	if d.Master == nil || (len(d.Master.Els) == 0 && d.Master.Bg == "" && d.Master.BgImg == "" && d.Master.Bg2 == "") {
		return d
	}
	c := *d
	c.Slides = make([]Slide, len(d.Slides))
	for i, sl := range d.Slides {
		n := sl
		if n.Bg == "" && n.BgImg == "" && n.Bg2 == "" {
			n.Bg, n.Bg2, n.BgK, n.BgA, n.BgImg = d.Master.Bg, d.Master.Bg2, d.Master.BgK, d.Master.BgA, d.Master.BgImg
		}
		els := make([]El, 0, len(d.Master.Els)+len(sl.Els))
		for _, m := range d.Master.Els {
			m.ID = "m" + m.ID
			m.Text = strings.ReplaceAll(m.Text, "{n}", strconv.Itoa(i+1))
			m.Runs = nil
			els = append(els, m)
		}
		n.Els = append(els, sl.Els...)
		c.Slides[i] = n
	}
	c.Master = nil
	return &c
}

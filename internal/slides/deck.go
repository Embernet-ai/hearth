// Package slides is Hearth's presentation maker: a deck of slides, each a set of text boxes, shapes and pictures, kept as a
// document of kind deck so folder access, history, archive and search are the ones every document has. Several people edit one
// deck at once through internal/collab; this package is the Kind that layer calls.
package slides

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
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
	C      string  `json:"c,omitempty"` // text colour
	Al     string  `json:"al,omitempty"`
	Fill   string  `json:"fill,omitempty"`
	Stroke string  `json:"stroke,omitempty"`
	SW     float64 `json:"sw,omitempty"`
	Src    string  `json:"src,omitempty"` // a picture, as a data: address
}

// Slide is one slide.
type Slide struct {
	ID    string `json:"id"`
	Bg    string `json:"bg,omitempty"`
	Notes string `json:"notes,omitempty"`
	Els   []El   `json:"els"`
}

// Deck is the body of a presentation.
type Deck struct {
	V      int     `json:"v"`
	W      int     `json:"w"`
	H      int     `json:"h"`
	Slides []Slide `json:"slides"`
}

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
	Z     string         `json:"z,omitempty"` // front or back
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
	case "c", "fill", "stroke":
		s, ok := v.(string)
		if !ok || (s != "" && !colorRE.MatchString(s)) {
			return ErrBad
		}
		switch k {
		case "c":
			e.C = s
		case "fill":
			e.Fill = s
		default:
			e.Stroke = s
		}
	case "al":
		s, ok := v.(string)
		if !ok || (s != "" && s != "l" && s != "c" && s != "r") {
			return ErrBad
		}
		e.Al = s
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
	case "s+":
		if op.Slide == nil || !validID(op.Slide.ID) || len(d.Slides) >= maxSlides || len(op.Slide.Els) > maxEls {
			return ErrBad
		}
		if d.slide(op.Slide.ID) >= 0 {
			return nil
		}
		s := *op.Slide
		if s.Els == nil {
			s.Els = []El{}
		}
		if s.Bg != "" && !colorRE.MatchString(s.Bg) {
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
		i := d.slide(op.ID)
		if i < 0 {
			return nil
		}
		if op.Bg != nil {
			if *op.Bg != "" && !colorRE.MatchString(*op.Bg) {
				return ErrBad
			}
			d.Slides[i].Bg = *op.Bg
		}
		if op.Notes != nil {
			if len(*op.Notes) > 20000 {
				return ErrBad
			}
			d.Slides[i].Notes = *op.Notes
		}
	case "e", "e-", "ez":
		i := d.slide(op.SID)
		if i < 0 {
			return nil
		}
		s := &d.Slides[i]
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
				if op.Z == "back" {
					s.Els = append([]El{e}, s.Els...)
				} else {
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
				if t != "text" && t != "rect" && t != "ellipse" && t != "img" || len(s.Els) >= maxEls {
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

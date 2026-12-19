package slides

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

func el(m map[string]any) map[string]any { return m }

func sampleOps() []Op {
	return []Op{
		{T: "s+", At: 1, Slide: &Slide{ID: "s2", Bg: "#fff3bf", Els: []El{{ID: "a", T: "text", X: 80, Y: 60, W: 600, H: 90, Text: "Why now\nTwo lines", Size: 40, B: true, C: "#1c7ed6", Al: "l"}}}},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e3", "t": "rect", "x": 40.0, "y": 40.0, "w": 200.0, "h": 100.0, "fill": "#2f9e44", "stroke": "#000000", "sw": 3.0})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "text": "Quarterly review", "i": true, "u": true})},
		{T: "e-", SID: "s1", ID: "e2"},
		{T: "ez", SID: "s1", ID: "e3", Z: "back"},
		{T: "s~", ID: "s1", Bg: ptr("#e7f5ff"), Notes: ptr("Open with the numbers.")},
		{T: "s>", ID: "s1", To: 1},
		{T: "s-", ID: "gone"},
		{T: "e", SID: "gone", El: el(map[string]any{"id": "x", "t": "text"})},
	}
}

func ptr(s string) *string { return &s }

func TestOpsApply(t *testing.T) {
	d := New("Deck")
	for _, op := range sampleOps() {
		if err := d.Apply(op); err != nil {
			t.Fatalf("%+v: %v", op, err)
		}
	}
	if d.Slides[0].ID != "s2" || d.Slides[1].ID != "s1" {
		t.Fatalf("order %v", d.Slides)
	}
	s1 := d.Slides[1]
	if s1.Bg != "#e7f5ff" || s1.Notes == "" || len(s1.Els) != 2 || s1.Els[0].ID != "e3" || s1.Els[1].Text != "Quarterly review" || !s1.Els[1].I {
		t.Fatalf("%+v", s1)
	}
}

func TestBadEditsAreRefused(t *testing.T) {
	for _, op := range []Op{
		{T: "nope"},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "z", "t": "bomb"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "fill": "red"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "x": 1e9})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "src": "http://x/y.png"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "script": "x"})},
		{T: "s+", Slide: &Slide{ID: "has space"}},
	} {
		if err := New("x").Apply(op); err == nil {
			t.Errorf("%+v was accepted", op)
		}
	}
}

func TestVectors(t *testing.T) {
	type apply struct {
		Op  Op              `json:"op"`
		Out json.RawMessage `json:"out"`
	}
	d := New("Deck")
	var out []apply
	for _, op := range sampleOps() {
		if err := d.Apply(op); err != nil {
			t.Fatal(err)
		}
		out = append(out, apply{op, json.RawMessage(d.String())})
	}
	got, _ := json.MarshalIndent(map[string]any{"start": json.RawMessage(New("Deck").String()), "applies": out}, "", " ")
	path := "../collab/testdata/deck-vectors.json"
	if os.Getenv("UPDATE_VECTORS") != "" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil || string(want) != string(got) {
		t.Fatalf("the vectors are out of date: run UPDATE_VECTORS=1 go test ./internal/slides (%v)", err)
	}
}

func TestPPTXRoundTrip(t *testing.T) {
	d := New("Quarterly review")
	for _, op := range sampleOps() {
		_ = d.Apply(op)
	}
	// a one pixel picture
	png := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	if err := d.Apply(Op{T: "e", SID: "s2", El: el(map[string]any{"id": "p", "t": "img", "x": 700.0, "y": 100.0, "w": 300.0, "h": 200.0, "src": png})}); err != nil {
		t.Fatal(err)
	}
	data, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, notes, err := FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Fatal(notes)
	}
	if len(back.Slides) != len(d.Slides) {
		t.Fatalf("%d slides, want %d", len(back.Slides), len(d.Slides))
	}
	for i, s := range d.Slides {
		b := back.Slides[i]
		if b.Bg != s.Bg {
			t.Errorf("slide %d background %q want %q", i, b.Bg, s.Bg)
		}
		if len(b.Els) != len(s.Els) {
			t.Fatalf("slide %d: %d elements, want %d", i, len(b.Els), len(s.Els))
		}
		for j, e := range s.Els {
			g := b.Els[j]
			wantC, wantAl := e.C, e.Al
			if e.T == "text" && wantC == "" {
				wantC = "#000000"
			}
			if wantAl == "l" {
				wantAl = ""
			}
			if g.T != e.T || g.Text != e.Text || g.B != e.B || g.I != e.I || g.U != e.U || g.Fill != e.Fill || (e.T == "text" && g.C != wantC) || g.Al != wantAl {
				t.Errorf("slide %d element %d: got %+v want %+v", i, j, g, e)
			}
			if math.Abs(g.X-e.X) > 1 || math.Abs(g.Y-e.Y) > 1 || math.Abs(g.W-e.W) > 1 || math.Abs(g.H-e.H) > 1 || math.Abs(g.Size-e.Size) > 0.6 {
				t.Errorf("slide %d element %d: placed %+v want %+v", i, j, g, e)
			}
		}
	}
	pics := 0
	for _, e := range back.Slides[0].Els {
		if e.T == "img" && strings.HasPrefix(e.Src, "data:image/png") {
			pics++
		}
	}
	if pics != 1 {
		t.Errorf("the picture was lost: %d", pics)
	}
}

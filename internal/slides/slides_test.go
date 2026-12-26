package slides

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"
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
		{T: "e", SID: "s1", El: el(map[string]any{"id": "ln", "t": "arrow", "x": 100.0, "y": 500.0, "w": 400.0, "h": 4.0, "stroke": "#1c7ed6", "sw": 4.0, "ah": true, "dash": "dash"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e3", "t": "rect", "rot": 15.0, "op": 0.5, "alt": "A green box", "link": "https://hearth.example/x"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "font": "Georgia", "st": true, "ls": 1.5, "list": "ul", "va": "m", "link": "#slide:s2"})},
		{T: "ez", SID: "s1", ID: "e3", Z: "fwd"},
		{T: "ez", SID: "s1", ID: "ln", Z: "bwd"},
		{T: "s~", ID: "s2", Tr: ptr("fade"), Skip: &yes},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "g": "grp1"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "pic", "t": "img", "x": 10.0, "y": 10.0, "w": 100.0, "h": 100.0, "src": "data:image/png;base64,AAAA", "cr": "0.1,0.1,0.2,0.2", "mask": "ellipse", "br": 0.2, "ct": -0.3, "gs": true, "sh": true})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 600.0, "h": 150.0, "size": 22.0, "tbl": `{"rows":[["Item","Qty"],["Pumps","4"]],"head":true,"cw":[2,1]}`})},
		{T: "an", ID: "s1", An: []Anim{{ID: "e1", Fx: "fade", On: "click"}, {ID: "ln", Fx: "fly", On: "with"}}},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "vd", "t": "video", "x": 20.0, "y": 20.0, "w": 320.0, "h": 180.0, "url": "https://www.youtube.com/watch?v=abc123", "vs": 5.0, "ve": 20.0, "auto": true, "loop": true})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "au", "t": "audio", "x": 20.0, "y": 220.0, "w": 320.0, "h": 40.0, "url": "/files/theme.mp3"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "ch", "t": "chart", "x": 400.0, "y": 20.0, "w": 400.0, "h": 250.0, "sheet": "sheet1", "cid": "c1", "snap": `{"type":"bar","title":"Sales","labels":["Q1","Q2"],"series":[{"name":"North","v":[3,5.5]},{"name":"South","v":[2,4]}]}`})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "runs": []any{map[string]any{"s": 0.0, "e": 4.0, "b": true, "c": "#d9480f"}, map[string]any{"s": 5.0, "e": 8.0, "i": true, "size": 40.0, "font": "Georgia"}}})},
		{T: "e", SID: "master", El: el(map[string]any{"id": "ft", "t": "text", "x": 40.0, "y": 650.0, "w": 300.0, "h": 40.0, "text": "Hearth {n}", "size": 18.0})},
		{T: "s~", ID: "master", Bg: ptr("#f1f3f5")},
		{T: "sz", W: 1024, H: 768},
		{T: "s-", ID: "gone"},
		{T: "e", SID: "gone", El: el(map[string]any{"id": "x", "t": "text"})},
	}
}

// sampleOps2 are the edits of group 2 (paragraph spacing, baseline, connectors, backgrounds, layouts); they are in the vectors but not in the file round trips.
func sampleOps2() []Op {
	return []Op{
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "pb": 6.0, "pa": 12.0, "li": 30.0, "fi": -15.0, "bl": "sup"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "pic", "rc": "sepia"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "cx", "t": "elbow", "x": 100.0, "y": 100.0, "w": 200.0, "h": 120.0, "ca": "e3", "cas": "r", "cb": "pic", "cbs": "t", "ah": true, "stroke": "#000000", "sw": 3.0})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "runs": []any{map[string]any{"s": 0.0, "e": 4.0, "bl": "sub"}}})},
		{T: "s~", ID: "s1", Bg: ptr("#112233"), Bg2: ptr("#aabbcc"), BgK: ptr("radial"), BgA: &ang, BgImg: ptr("data:image/png;base64,AAAA")},
		{T: "an", ID: "s1", An: []Anim{{ID: "e1", Fx: "fade", On: "click", Bp: true}}},
		{T: "ly+", At: 0, Slide: &Slide{ID: "l1", Name: "Photo left", Bg: "#ffffff", Els: []El{{ID: "a", T: "text", X: 1, Y: 1, W: 100, H: 50, Text: "Title"}}}},
		{T: "e", SID: "ly:l1", El: el(map[string]any{"id": "b", "t": "rect", "x": 5.0, "y": 5.0, "w": 20.0, "h": 20.0, "fill": "#ff0000"})},
		{T: "s~", ID: "ly:l1", Bg2: ptr("#00ff00"), BgK: ptr("linear"), Notes: ptr("Photo right")},
		{T: "ly+", At: 1, Slide: &Slide{ID: "l2", Name: "Gone soon"}},
		{T: "ly-", ID: "l2"},
	}
}

var ang = 45.0

func ptr(s string) *string { return &s }

var yes = true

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
	if s1.Bg != "#e7f5ff" || s1.Notes == "" || len(s1.Els) != 8 || s1.Els[0].ID != "e1" || s1.Els[1].ID != "ln" || s1.Els[2].ID != "e3" || s1.Els[0].Text != "Quarterly review" || !s1.Els[0].I {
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
		{T: "s+", Slide: &Slide{ID: "ok", Tr: "spin"}},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "cr": "0.6,0,0.6,0"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "mask": "bomb"})},
		{T: "sz", W: 10, H: 10},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "runs": []any{map[string]any{"s": 4.0, "e": 2.0}}})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "runs": []any{map[string]any{"s": 0.0, "e": 2.0, "c": "red"}}})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "ch", "snap": `{"type":"radar","labels":[],"series":[]}`})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "ch", "snap": `{"type":"bar","labels":["a","b"],"series":[{"name":"x","v":[1]}]}`})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "ch", "sheet": "has space"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "vd", "url": "javascript:alert(1)"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "vd", "url": "//evil.example/x.mp4"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "vd", "url": "https://a.example/x\"onload=1"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "vd", "ve": -3.0})},
		{T: "an", ID: "s1", An: []Anim{{ID: "e1", Fx: "spiral", On: "click"}}},
		{T: "an", ID: "s1", An: []Anim{{ID: "e1", Fx: "fade", On: "click"}, {ID: "e1", Fx: "zoom", On: "with"}}},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "tbl": `{"rows":[["a","b"],["c"]]}`})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "tbl": `not json`})},
		{T: "s~", ID: "s1", Tr: ptr("spin")},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "link": "javascript:alert(1)"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "rot": 900.0})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "font": "a;b"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "list": "roman"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "op": 2.0})},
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
	for _, op := range append(sampleOps(), sampleOps2()...) {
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
	d = d.Baked() // a file has no master of ours, so it carries the master on every slide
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
			e = mediaText(e)
			g := b.Els[j]
			wantC, wantAl := e.C, e.Al
			if e.T == "text" && wantC == "" {
				wantC = "#000000"
			}
			if wantAl == "l" {
				wantAl = ""
			}
			wantT := e.T
			if wantT == "arrow" {
				wantT = "line"
			}
			if g.T != wantT || g.Text != e.Text || g.B != e.B || g.I != e.I || g.U != e.U || g.Fill != e.Fill || (e.T == "text" && g.C != wantC) || g.Al != wantAl {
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

func TestPPTXKeepsTheNewFormatting(t *testing.T) {
	d := New("x")
	for _, op := range []Op{
		{T: "e", SID: "s1", El: el(map[string]any{"id": "r", "t": "round", "x": 50.0, "y": 50.0, "w": 200.0, "h": 100.0, "fill": "#2f9e44", "rot": 30.0, "alt": "Green card", "text": "Hi", "va": "m", "size": 30.0})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "t", "t": "text", "x": 50.0, "y": 300.0, "w": 400.0, "h": 100.0, "text": "one\ntwo", "size": 30.0, "font": "Georgia", "st": true, "list": "ul", "ls": 1.5})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "a", "t": "arrow", "x": 100.0, "y": 500.0, "w": 400.0, "h": 40.0, "stroke": "#1c7ed6", "sw": 4.0, "dash": "dot", "fx": true})},
	} {
		if err := d.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	data, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "pc", "t": "img", "x": 700.0, "y": 100.0, "w": 300.0, "h": 200.0, "rot": 10.0, "alt": "Plant", "cr": "0.1,0.2,0.1,0", "mask": "ellipse",
		"src": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="})}); err != nil {
		t.Fatal(err)
	}
	data, err = d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err = FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	var r, tx, a, pc El
	for _, e := range back.Slides[0].Els {
		switch {
		case e.Alt == "Green card":
			r = e
		case e.Font == "Georgia":
			tx = e
		case e.T == "line":
			a = e
		case e.T == "img":
			pc = e
		}
	}
	if r.T != "round" || r.Rot != 30 || r.VA != "m" {
		t.Errorf("shape %+v", r)
	}
	if !tx.St || tx.List != "ul" || tx.LS != 1.5 {
		t.Errorf("text %+v", tx)
	}
	if pc.Cr != "0.1,0.2,0.1,0" || pc.Mask != "ellipse" || pc.Alt != "Plant" || pc.Rot != 10 {
		t.Errorf("picture %+v", pc)
	}
	if !a.AH || a.Dash != "dot" || !a.FX || a.Stroke != "#1c7ed6" {
		t.Errorf("line %+v", a)
	}
}

func TestPPTXTableRoundTrip(t *testing.T) {
	d := New("x")
	tbl := `{"rows":[["Item","Qty"],["Pumps","4"],["Valves, \"big\"","12\nunits"]],"head":true,"cw":[66.67,33.33]}`
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 600.0, "h": 150.0, "size": 22.0, "tbl": tbl})}); err != nil {
		t.Fatal(err)
	}
	data, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, notes, err := FromPPTX(data)
	if err != nil || len(notes) != 0 {
		t.Fatal(err, notes)
	}
	var got El
	for _, e := range back.Slides[0].Els {
		if e.T == "table" {
			got = e
		}
	}
	a, _ := ParseTable(got.Tbl)
	if a == nil || !a.Head || len(a.Rows) != 3 || a.Rows[2][0] != `Valves, "big"` || a.Rows[2][1] != "12\nunits" || math.Abs(a.CW[0]-66.67) > 0.1 {
		t.Fatalf("table came back as %+v", got)
	}
}

func TestODPRoundTrip(t *testing.T) {
	d := New("Quarterly review")
	for _, op := range sampleOps() {
		_ = d.Apply(op)
	}
	png := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	for _, op := range []Op{
		{T: "e", SID: "s2", El: el(map[string]any{"id": "p", "t": "img", "x": 700.0, "y": 100.0, "w": 300.0, "h": 200.0, "src": png, "alt": "A pixel"})},
		{T: "e", SID: "s2", El: el(map[string]any{"id": "r", "t": "round", "x": 50.0, "y": 400.0, "w": 300.0, "h": 120.0, "fill": "#2f9e44", "rot": 20.0, "text": "Hi", "size": 30.0, "c": "#ffffff", "va": "m"})},
		{T: "e", SID: "s2", El: el(map[string]any{"id": "l", "t": "arrow", "x": 100.0, "y": 600.0, "w": 400.0, "h": 40.0, "stroke": "#1c7ed6", "sw": 4.0, "fy": true})},
		{T: "e", SID: "s2", El: el(map[string]any{"id": "tx", "t": "text", "x": 400.0, "y": 300.0, "w": 400.0, "h": 120.0, "text": "one\ntwo", "size": 28.0, "list": "ol", "font": "Georgia", "st": true})},
		{T: "e", SID: "s2", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 150.0, "w": 600.0, "h": 120.0, "size": 20.0, "tbl": `{"rows":[["Item","Qty"],["Pumps","4"]],"head":true,"cw":[66.67,33.33]}`})},
	} {
		if err := d.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	data, err := d.ODP()
	if err != nil {
		t.Fatal(err)
	}
	back, notes, err := FromODP(data)
	if err != nil || len(notes) != 0 {
		t.Fatal(err, notes)
	}
	d = d.Baked()
	if len(back.Slides) != len(d.Slides) || back.W != d.W || back.H != d.H {
		t.Fatalf("%d slides %dx%d, want %d %dx%d", len(back.Slides), back.W, back.H, len(d.Slides), d.W, d.H)
	}
	for i, s := range d.Slides {
		b := back.Slides[i]
		if b.Bg != s.Bg || b.Notes != s.Notes || b.Skip != s.Skip || len(b.Els) != len(s.Els) {
			t.Fatalf("slide %d: %+v want %+v", i, b, s)
		}
		for j, e := range s.Els {
			e = mediaText(e)
			g := b.Els[j]
			want := e.T
			if want == "arrow" {
				want = "line"
			}
			if g.T != want || g.Text != e.Text || g.Fill != e.Fill || g.B != e.B || g.I != e.I || g.U != e.U || g.St != e.St || g.List != e.List || g.Font != e.Font || g.Alt != e.Alt || g.Rot != e.Rot {
				t.Errorf("slide %d element %d: got %+v want %+v", i, j, g, e)
			}
			if math.Abs(g.X-e.X) > 1.5 || math.Abs(g.Y-e.Y) > 1.5 || math.Abs(g.W-e.W) > 1.5 || math.Abs(g.H-e.H) > 1.5 {
				t.Errorf("slide %d element %d: placed %+v want %+v", i, j, g, e)
			}
		}
	}
	if _, _, err := FromODP([]byte("not a zip")); err == nil {
		t.Error("a non file was accepted")
	}
}

func TestPPTXKeepsRunsOfText(t *testing.T) {
	d := New("x")
	bt := true
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "rt", "t": "text", "x": 50.0, "y": 300.0, "w": 700.0, "h": 200.0, "text": "Hello big world\nsecond line", "size": 30.0,
		"runs": []any{map[string]any{"s": 6.0, "e": 9.0, "b": true, "c": "#d9480f", "size": 48.0}, map[string]any{"s": 16.0, "e": 22.0, "i": true}}})}); err != nil {
		t.Fatal(err)
	}
	_ = bt
	segs := d.Slides[0].Els[len(d.Slides[0].Els)-1].Segments()
	if len(segs) != 2 || len(segs[0]) != 3 || segs[0][1].Text != "big" || !segs[0][1].El.B || segs[0][1].El.Size != 48 || segs[1][0].Text != "second" || !segs[1][0].El.I {
		t.Fatalf("segments %+v", segs)
	}
	data, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	var got El
	for _, e := range back.Slides[0].Els {
		if strings.HasPrefix(e.Text, "Hello") {
			got = e
		}
	}
	if got.Text != "Hello big world\nsecond line" || len(got.Runs) != 2 || got.Runs[0].S != 6 || got.Runs[0].E != 9 || got.Runs[0].B == nil || !*got.Runs[0].B || got.Runs[0].C != "#d9480f" || got.Runs[1].S != 16 || got.Runs[1].I == nil || !*got.Runs[1].I {
		t.Fatalf("runs came back as %+v (%q)", got.Runs, got.Text)
	}
}

func TestMasterIsBakedIntoEverySlide(t *testing.T) {
	d := New("x")
	_ = d.Apply(Op{T: "s+", At: 1, Slide: &Slide{ID: "s2", Els: []El{}}})
	_ = d.Apply(Op{T: "e", SID: "master", El: el(map[string]any{"id": "ft", "t": "text", "x": 40.0, "y": 650.0, "w": 300.0, "h": 40.0, "text": "Page {n}", "size": 18.0})})
	_ = d.Apply(Op{T: "s~", ID: "master", Bg: ptr("#f1f3f5")})
	b := d.Baked()
	if b.Master != nil || len(b.Slides) != 2 || b.Slides[0].Els[0].Text != "Page 1" || b.Slides[1].Els[0].Text != "Page 2" || b.Slides[1].Bg != "#f1f3f5" || len(d.Slides[1].Els) != 0 {
		t.Fatalf("%+v / %+v", b.Slides, d.Slides)
	}
	if (&Deck{V: 1, W: 1280, H: 720}).Baked().Master != nil {
		t.Fatal("a deck with no master changed")
	}
}

func TestODPKeepsWordStylesAndMergedCells(t *testing.T) {
	tr := true
	d := New("Words")
	tbl := `{"rows":[["Item","Qty","Note"],["Pumps","4","x"],["Valves","12","y"]],"head":true,"mg":[[0,1,1,2],[1,0,2,1]]}`
	for _, op := range []Op{
		{T: "e", SID: "s1", El: el(map[string]any{"id": "w", "t": "text", "x": 80.0, "y": 80.0, "w": 700.0, "h": 200.0, "size": 28.0, "fit": "shrink", "text": "plain bold & red \u00e9 big\nsecond line ok", "c": "#111111"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 600.0, "h": 150.0, "size": 20.0, "tbl": tbl})},
	} {
		if err := d.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	runs := []Run{{S: 6, E: 10, B: &tr}, {S: 13, E: 16, C: "#e03131"}, {S: 19, E: 22, Size: 48}, {S: 30, E: 36, I: &tr, U: &tr}}
	for i := range d.Slides[0].Els {
		if d.Slides[0].Els[i].ID == "w" {
			d.Slides[0].Els[i].Runs = runs
		}
	}
	data, err := d.ODP()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromODP(data)
	if err != nil {
		t.Fatal(err)
	}
	var w, tb El
	for _, e := range back.Slides[0].Els {
		switch e.T {
		case "text":
			w = e
		case "table":
			tb = e
		}
	}
	if w.Fit != "shrink" {
		t.Errorf("shrink to fit came back as %q", w.Fit)
	}
	if w.Text != "plain bold & red \u00e9 big\nsecond line ok" {
		t.Fatalf("text came back as %q", w.Text)
	}
	if len(w.Runs) != 4 {
		t.Fatalf("runs came back as %+v", w.Runs)
	}
	for i, r := range runs {
		g := w.Runs[i]
		if g.S != r.S || g.E != r.E || g.C != r.C || g.Size != r.Size || (r.B != nil) != (g.B != nil) || (r.I != nil) != (g.I != nil) || (r.U != nil) != (g.U != nil) {
			t.Errorf("run %d came back as %+v want %+v", i, g, r)
		}
	}
	a, err := ParseTable(tb.Tbl)
	if err != nil || len(a.MG) != 2 || a.MG[0] != [4]int{0, 1, 1, 2} || a.MG[1] != [4]int{1, 0, 2, 1} {
		t.Fatalf("merges came back as %+v", tb.Tbl)
	}
	// the same table through pptx
	px, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	pb, _, err := FromPPTX(px)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range pb.Slides[0].Els {
		if e.T == "text" && strings.HasPrefix(e.Text, "plain") && e.Fit != "shrink" {
			t.Errorf("pptx shrink to fit came back as %q", e.Fit)
		}
		if e.T == "table" {
			a, _ := ParseTable(e.Tbl)
			if len(a.MG) != 2 {
				t.Fatalf("pptx merges came back as %+v", e.Tbl)
			}
		}
	}
}

func TestMergedCellsMustFit(t *testing.T) {
	good := `{"rows":[["a","b"],["c","d"]],"mg":[[0,0,1,2]]}`
	if !validTable(good) {
		t.Fatal("a plain merge was refused")
	}
	for _, bad := range []string{`{"rows":[["a","b"],["c","d"]],"mg":[[0,0,3,1]]}`, `{"rows":[["a","b"],["c","d"]],"mg":[[0,0,1,2],[0,1,2,1]]}`, `{"rows":[["a","b"]],"mg":[[0,0,1,1]]}`} {
		if validTable(bad) {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestEquationAndWordArt(t *testing.T) {
	d := New("Deck")
	ops := []Op{
		{T: "e", SID: "s1", El: el(map[string]any{"id": "wa1", "t": "text", "x": 100.0, "y": 560.0, "w": 600.0, "h": 90.0, "size": 60.0, "b": true, "text": "Big idea", "wa": "gradient"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "eq1", "t": "eq", "x": 700.0, "y": 560.0, "w": 400.0, "h": 90.0, "size": 36.0, "text": `e^{i\pi}+1=0`, "c": "#1c7ed6"})},
	}
	for _, op := range ops {
		if err := d.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "wa1", "wa": "sparkle"})}); err == nil {
		t.Error("an unknown word art look was accepted")
	}
	// both travel into a file: word art keeps its words, an equation keeps its LaTeX
	for _, name := range []string{"pptx", "odp"} {
		var data []byte
		var err error
		var back *Deck
		if name == "pptx" {
			data, err = d.PPTX()
			if err == nil {
				back, _, err = FromPPTX(data)
			}
		} else {
			data, err = d.ODP()
			if err == nil {
				back, _, err = FromODP(data)
			}
		}
		if err != nil {
			t.Fatal(name, err)
		}
		var texts []string
		for _, e := range back.Slides[0].Els {
			texts = append(texts, e.Text)
		}
		joined := strings.Join(texts, "|")
		if !strings.Contains(joined, "Big idea") || !strings.Contains(joined, `e^{i\pi}+1=0`) {
			t.Errorf("%s lost the word art or the equation: %q", name, joined)
		}
	}
}

// TestWriteInteropSamples writes a deck with merged cells, shrink to fit, word art, an equation and a grouped diagram as .pptx and .odp into
// $INTEROP_OUT, for opening in LibreOffice. It writes nothing unless that variable is set.
func TestWriteInteropSamples(t *testing.T) {
	dir := os.Getenv("INTEROP_OUT")
	if dir == "" {
		t.Skip("INTEROP_OUT not set")
	}
	d := New("Interop sample")
	ops := []Op{
		{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 700.0, "h": 220.0, "size": 22.0,
			"tbl": `{"rows":[["Item","Qty","Note"],["Pumps","4","a"],["Valves","12","b"]],"head":true,"mg":[[1,0,2,1],[0,1,1,2]]}`})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "fi", "t": "text", "x": 60.0, "y": 150.0, "w": 420.0, "h": 80.0, "size": 40.0, "fit": "shrink", "text": "This long sentence overflows its small box and spills out"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "wa", "t": "text", "x": 520.0, "y": 150.0, "w": 400.0, "h": 90.0, "size": 54.0, "b": true, "wa": "gradient", "text": "Word art"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "eq", "t": "eq", "x": 800.0, "y": 300.0, "w": 400.0, "h": 90.0, "size": 32.0, "text": `e^{i\pi}+1=0`})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "n1", "t": "round", "x": 60.0, "y": 560.0, "w": 240.0, "h": 100.0, "fill": "#c2410c", "text": "Step 1", "size": 28.0, "c": "#ffffff", "al": "c", "g": "dg"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "ar", "t": "arrow", "x": 310.0, "y": 610.0, "w": 80.0, "h": 1.0, "stroke": "#868e96", "sw": 4.0, "ah": true, "g": "dg"})},
		{T: "e", SID: "s1", El: el(map[string]any{"id": "n2", "t": "round", "x": 400.0, "y": 560.0, "w": 240.0, "h": 100.0, "fill": "#1c7ed6", "text": "Step 2", "size": 28.0, "c": "#ffffff", "al": "c", "g": "dg"})},
	}
	for _, op := range ops {
		if err := d.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	px, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	od, err := d.ODP()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/interop.pptx", px, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/interop.odp", od, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A twenty slide deck of text, shapes, pictures and a table goes out as pptx and odp and comes back with every text box, shape and picture,
// and the time to read it is logged (go test -run ImportFidelity -v).
func TestImportFidelity(t *testing.T) {
	png := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	d := New("Twenty slides")
	shapes := []string{"rect", "ellipse", "star", "round", "tri", "diamond"}
	var text, shape, pic int
	for i := 1; i <= 20; i++ {
		id := fmt.Sprintf("s%d", i+1)
		if err := d.Apply(Op{T: "s+", At: i, Slide: &Slide{ID: id, Els: []El{
			{ID: fmt.Sprintf("t%d", i), T: "text", X: 80, Y: 40, W: 1100, H: 90, Size: 44, B: true, Text: fmt.Sprintf("Slide %d: quarterly plan", i)},
			{ID: fmt.Sprintf("b%d", i), T: "text", X: 80, Y: 160, W: 640, H: 260, Size: 26, List: "ul", Text: "First point\nSecond point with more words\nThird point"},
			{ID: fmt.Sprintf("h%d", i), T: shapes[i%6], X: 800, Y: 180, W: 300, H: 200, Fill: "#1c7ed6"},
		}}}); err != nil {
			t.Fatal(err)
		}
		text += 2
		shape++
		if i%3 == 0 && pic < 6 {
			if err := d.Apply(Op{T: "e", SID: id, El: el(map[string]any{"id": fmt.Sprintf("p%d", i), "t": "img", "x": 80.0, "y": 440.0, "w": 360.0, "h": 240.0, "src": png})}); err != nil {
				t.Fatal(err)
			}
			pic++
		}
	}
	count := func(back *Deck) (tx, sh, pc int) {
		for _, s := range back.Slides {
			for _, e := range s.Els {
				switch e.T {
				case "text":
					tx++
				case "img":
					pc++
				case "table":
				default:
					sh++
				}
			}
		}
		return
	}
	for _, name := range []string{"pptx", "odp"} {
		var data []byte
		var err error
		if name == "pptx" {
			data, err = d.PPTX()
		} else {
			data, err = d.ODP()
		}
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		var back *Deck
		if name == "pptx" {
			back, _, err = FromPPTX(data)
		} else {
			back, _, err = FromODP(data)
		}
		took := time.Since(start)
		if err != nil {
			t.Fatal(name, err)
		}
		tx, sh, pc := count(back)
		t.Logf("%s: %d bytes, read in %v, slides %d of %d (the empty first slide is kept), text %d of %d, shapes %d of %d, pictures %d of %d", name, len(data), took, len(back.Slides), len(d.Slides), tx, text+2, sh, shape, pc, pic)
		if tx < text || sh != shape || pc != pic {
			t.Errorf("%s kept text %d of %d, shapes %d of %d, pictures %d of %d", name, tx, text, sh, shape, pc, pic)
		}
	}
}

func TestGradientFillTravels(t *testing.T) {
	d := New("Deck")
	for _, id := range []string{"g1", "g2"} {
		kind := map[string]string{"g1": "linear", "g2": "radial"}[id]
		if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": id, "t": "rect", "x": 40.0, "y": 40.0, "w": 300.0, "h": 200.0, "fill": "#c2410c", "fill2": "#1c7ed6", "gk": kind, "ga": 45.0})}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "g1", "gk": "conic"})}); err == nil {
		t.Error("an unknown gradient kind was accepted")
	}
	px, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromPPTX(px)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]El{}
	for _, e := range back.Slides[0].Els {
		if e.Fill2 != "" {
			got[e.GK] = e
		}
	}
	if l := got["linear"]; l.Fill != "#c2410c" || l.Fill2 != "#1c7ed6" || l.GA != 45 {
		t.Errorf("a linear gradient came back as %+v", l)
	}
	if r := got["radial"]; r.Fill != "#c2410c" || r.Fill2 != "#1c7ed6" {
		t.Errorf("a radial gradient came back as %+v", r)
	}
}

func TestSuggestionsAreProposalsUntilAccepted(t *testing.T) {
	d := New("Deck")
	if err := d.Apply(Op{T: "sg+", SID: "s1", Sg: &Sugg{ID: "g1", El: "e1", Patch: map[string]any{"text": "A better title"}, By: "p1", Name: "Alice"}}); err != nil {
		t.Fatal(err)
	}
	if err := d.Apply(Op{T: "sg+", SID: "s1", Sg: &Sugg{ID: "g2", El: "e2", Del: true, By: "p1", Name: "Alice"}}); err != nil {
		t.Fatal(err)
	}
	if got := d.Slides[0].Els[0].Text; got == "A better title" {
		t.Fatal("a suggestion changed the item")
	}
	if len(d.Slides[0].Sg) != 2 {
		t.Fatalf("want 2 suggestions, have %d", len(d.Slides[0].Sg))
	}
	if err := d.Apply(Op{T: "sg+", SID: "s1", Sg: &Sugg{ID: "g3", El: "e1", Patch: map[string]any{"size": 5000.0}}}); err == nil {
		t.Error("a suggestion no item would accept was kept")
	}
	// accepting is the edit itself and dropping the proposal
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "e1", "text": "A better title"})}); err != nil {
		t.Fatal(err)
	}
	if err := d.Apply(Op{T: "sg-", SID: "s1", ID: "g1"}); err != nil {
		t.Fatal(err)
	}
	if len(d.Slides[0].Sg) != 1 || d.Slides[0].Sg[0].ID != "g2" {
		t.Fatalf("rejecting or accepting left %+v", d.Slides[0].Sg)
	}
}

// every shape of the larger gallery is accepted, drawn by the server, and kept through pptx and odp
func TestMoreShapesTravel(t *testing.T) {
	d := New("Shapes")
	for i, sd := range shapeDefs {
		op := Op{T: "e", SID: d.Slides[0].ID, El: el(map[string]any{"id": "sh" + sd.ID, "t": sd.ID, "x": 20.0 + float64(i)*40, "y": 20.0, "w": 100.0, "h": 80.0, "fill": "#1c7ed6"})}
		if err := d.Apply(op); err != nil {
			t.Fatalf("%s refused: %v", sd.ID, err)
		}
	}
	svg, err := d.SlideSVG(1)
	if err != nil || strings.Count(svg, "<polygon") != len(shapeDefs) {
		t.Fatalf("svg has %d polygons, want %d (%v)", strings.Count(svg, "<polygon"), len(shapeDefs), err)
	}
	for name, mk := range map[string]func() ([]byte, error){"pptx": d.PPTX, "odp": d.ODP} {
		data, err := mk()
		if err != nil {
			t.Fatal(name, err)
		}
		var back *Deck
		if name == "pptx" {
			back, _, err = FromPPTX(data)
		} else {
			back, _, err = FromODP(data)
		}
		if err != nil {
			t.Fatal(name, err)
		}
		seen := map[string]bool{}
		for _, e := range back.Slides[0].Els {
			seen[e.T] = true
		}
		for _, sd := range shapeDefs {
			if !seen[sd.ID] {
				t.Errorf("%s lost the %s shape", name, sd.ID)
			}
		}
	}
}

func TestCellFillTravels(t *testing.T) {
	d := New("x")
	tbl := `{"rows":[["Item","Qty"],["Pumps","4"],["Valves","12"]],"head":true,"fl":{"1,1":"#ffe066","2,0":"#b2f2bb"}}`
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 600.0, "h": 150.0, "size": 22.0, "tbl": tbl})}); err != nil {
		t.Fatal(err)
	}
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 600.0, "h": 150.0, "size": 22.0, "tbl": `{"rows":[["a"]],"fl":{"3,3":"#ffe066"}}`})}); err == nil {
		t.Error("a fill outside the table was accepted")
	}
	data, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range back.Slides[0].Els {
		if e.T == "table" {
			a, _ := ParseTable(e.Tbl)
			if a.FL["1,1"] != "#ffe066" || a.FL["2,0"] != "#b2f2bb" || len(a.FL) != 2 {
				t.Fatalf("fills came back as %v", a.FL)
			}
			return
		}
	}
	t.Fatal("no table came back")
}

// A deck made by python-pptx (and by PowerPoint's own Title and Content layout) holds its body text in a placeholder with no type and no box of its own,
// <p:ph idx="1"/>. Opening such a file in place and saving it back dropped that text from the user's file.
func TestPPTXKeepsTheTextOfAContentPlaceholder(t *testing.T) {
	data, err := os.ReadFile("testdata/office/content-placeholder.pptx")
	if err != nil {
		t.Fatal(err)
	}
	dk, _, err := FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, sl := range dk.Slides {
		for _, e := range sl.Els {
			all = append(all, e.Text)
		}
	}
	got := strings.Join(all, "|")
	if !strings.Contains(got, "opsproof original title") || !strings.Contains(got, "opsproof body") {
		t.Fatalf("slide text after import = %q, want the title and the body", got)
	}
}

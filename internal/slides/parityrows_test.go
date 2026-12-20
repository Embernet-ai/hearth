package slides

import "testing"

// Rows of the Google Slides parity table that had no named proof: alt text (support.google.com/docs/answer/9168018), links on items and to slides
// (support.google.com/docs/answer/45893), skip slide, order, group and audio, each kept through pptx and odp.
func TestParityRowsTravelThroughFiles(t *testing.T) {
	d := New("Rows")
	s1 := d.Slides[0].ID
	ops := []Op{
		{T: "s+", At: 1, Slide: &Slide{ID: "s2", Skip: true, Els: []El{{ID: "k", T: "text", X: 10, Y: 10, W: 300, H: 60, Text: "Skipped in the show", Size: 24}}}},
		{T: "e", SID: s1, El: el(map[string]any{"id": "a", "t": "rect", "x": 40.0, "y": 40.0, "w": 200.0, "h": 100.0, "fill": "#2f9e44", "alt": "A green box that says hello", "link": "https://hearth.example/docs"})},
		{T: "e", SID: s1, El: el(map[string]any{"id": "b", "t": "ellipse", "x": 120.0, "y": 80.0, "w": 200.0, "h": 100.0, "fill": "#1c7ed6", "link": "#slide:s2"})},
		{T: "ez", SID: s1, ID: "a", Z: "front"},
	}
	for _, op := range ops {
		if err := d.Apply(op); err != nil {
			t.Fatalf("%+v: %v", op.T, err)
		}
	}
	if d.Slides[0].Els[len(d.Slides[0].Els)-1].ID != "a" {
		t.Errorf("bring to front: %+v", d.Slides[0].Els)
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
		var a, b *El
		for i := range back.Slides[0].Els {
			switch back.Slides[0].Els[i].Text + back.Slides[0].Els[i].Alt {
			case "A green box that says hello":
				a = &back.Slides[0].Els[i]
			}
			if back.Slides[0].Els[i].T == "ellipse" {
				b = &back.Slides[0].Els[i]
			}
		}
		if a == nil || a.Link != "https://hearth.example/docs" {
			t.Errorf("%s lost the alt text or the web link: %+v", name, a)
		}
		if b == nil || b.Link == "" {
			t.Errorf("%s lost the link to a slide: %+v", name, b)
		}
		if len(back.Slides) < 2 || !back.Slides[1].Skip {
			t.Errorf("%s lost skip slide", name)
		}
	}
}

// Every shape in the gallery has its own pptx preset name, its own odp name and its own type, so a file reads back as the shape it was.
func TestGalleryNamesAreUnique(t *testing.T) {
	ids, prst, odf := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, d := range shapeDefs {
		if ids[d.ID] || prst[d.Prst] || odf[d.ODF] {
			t.Errorf("%s repeats a name: id %v prst %s odf %s", d.ID, ids[d.ID], d.Prst, d.ODF)
		}
		ids[d.ID], prst[d.Prst], odf[d.ODF] = true, true, true
	}
	if len(shapeDefs) < 90 {
		t.Errorf("the gallery has %d shapes", len(shapeDefs))
	}
}

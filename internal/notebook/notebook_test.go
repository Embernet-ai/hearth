package notebook

import (
	"strings"
	"testing"
)

func TestKeywordsDropFillerAndRepeats(t *testing.T) {
	got := keywords("What is the torque spec for the Line 3 gearbox? Tell me the torque again.")
	want := []string{"torque", "spec", "line", "gearbox"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("keywords %v, want %v", got, want)
	}
}

func TestPassagesStayShortAndKeepEverything(t *testing.T) {
	var paras []string
	for i := 0; i < 12; i++ {
		paras = append(paras, strings.Repeat("The gearbox on line three needs a torque check every shift. ", 6))
	}
	c := candidate{src: Source{Title: "Runbook"}, text: strings.Join(paras, "\n\n")}
	ps := passages(c)
	if len(ps) < 6 {
		t.Fatalf("only %d passages", len(ps))
	}
	total := 0
	for _, p := range ps {
		if len(p.text) > passageChars+80 {
			t.Fatalf("a passage of %d characters", len(p.text))
		}
		total += len(strings.Fields(p.text))
	}
	if want := 12 * 6 * 11; total != want {
		t.Fatalf("words kept %d, want %d", total, want)
	}
}

func TestVectorsRoundTripAndCosineRanks(t *testing.T) {
	v := []float32{0.25, -1.5, 3}
	back := decode(encode(v))
	for i := range v {
		if back[i] != v[i] {
			t.Fatalf("vector changed: %v", back)
		}
	}
	q := []float32{1, 0, 0}
	if cosine(q, []float32{2, 0, 0}) <= cosine(q, []float32{1, 1, 0}) || cosine(q, []float32{0, 1, 0}) != 0 {
		t.Fatal("cosine does not rank by direction")
	}
	if cosine(q, []float32{1, 0}) != 0 {
		t.Fatal("vectors of different length must score zero")
	}
}

func TestPickLimitsPerSourceAndNumbersInOrder(t *testing.T) {
	var ps []passage
	for i := 0; i < 6; i++ {
		ps = append(ps, passage{src: Source{EntityType: "document", EntityID: "a", Title: "A"}, text: "a", score: 0.9 - float64(i)/100})
	}
	ps = append(ps, passage{src: Source{EntityType: "file", EntityID: "f", Title: "F"}, text: "f", score: 0.8})
	use := pick(ps, true)
	per := map[int]int{}
	for _, p := range use {
		per[p.src.N]++
	}
	if per[1] != perSource || per[2] != 1 {
		t.Fatalf("passages per source %v", per)
	}
}

func TestBuildSourcesMarksTheCitedOnes(t *testing.T) {
	use := []passage{{src: Source{N: 1, Title: "A"}, text: "alpha"}, {src: Source{N: 2, Title: "B"}, text: "beta"}}
	out := buildSources(use, "The answer is in the runbook [2].")
	if len(out) != 1 || !out[0].Cited || out[0].N != 2 {
		t.Fatalf("sources %+v", out)
	}
	if all := buildSources(use, "No numbers here."); len(all) != 2 {
		t.Fatalf("with no citation every passage shown is listed: %+v", all)
	}
}

func TestWordScore(t *testing.T) {
	if wordScore([]string{"torque", "gearbox"}, "Check the gearbox torque") != 1 || wordScore([]string{"torque"}, "nothing here") != 0 {
		t.Fatal("word score is wrong")
	}
}

func TestPickDropsPassagesFarBehindTheBest(t *testing.T) {
	ps := []passage{{src: Source{EntityType: "document", EntityID: "a"}, text: "a", score: 0.80}, {src: Source{EntityType: "document", EntityID: "b"}, text: "b", score: 0.45}}
	if use := pick(ps, true); len(use) != 1 || use[0].src.EntityID != "a" {
		t.Fatalf("picked %+v", use)
	}
	if use := pick([]passage{{src: Source{EntityID: "x"}, text: "x", score: 0}}, false); len(use) != 0 {
		t.Fatalf("a passage sharing no word was picked: %+v", use)
	}
}

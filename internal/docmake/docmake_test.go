package docmake

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestBuildSheetAndDeck(t *testing.T) {
	g, err := BuildSheet(Sheet{Rows: [][]string{{"Item", "Cost"}, {"Belts", "400"}, {"", ""}, {"Total", "=SUM(B2:B3)"}}})
	if err != nil || g.Cells["A1"].F == nil || !g.Cells["A1"].F.B || g.Fr != 1 || g.Cells["B4"].V != "=SUM(B2:B3)" {
		t.Fatalf("sheet: %v %v", g, err)
	}
	if _, ok := g.Cells["A3"]; ok {
		t.Fatal("an empty cell is not stored")
	}
	if _, err := BuildSheet(Sheet{}); !errors.As(err, new(AskError)) {
		t.Fatalf("empty sheet: %v", err)
	}
	if _, err := BuildSheet(Sheet{Rows: make([][]string, MaxRows+1)}); err == nil {
		t.Fatal("too many rows")
	}
	d, err := BuildDeck(Outline{Title: "T", Slides: []Slide{{Title: "A", Bullets: []string{"x", " "}, Notes: "n"}}})
	if err != nil || len(d.Slides) != 2 || len(d.Slides[0].Els) != 1 || d.Slides[1].Els[1].Text != "\u2022 x" {
		t.Fatalf("deck: %+v %v", d, err)
	}
	if _, err := BuildDeck(Outline{Title: "T"}); err == nil {
		t.Fatal("a deck needs slides")
	}
}

func TestMakeFromModelAnswers(t *testing.T) {
	ctx := context.Background()
	c := func(_ context.Context, _, sys, _ string) (string, error) {
		if strings.Contains(sys, "spreadsheet") {
			return "```json\n{\"title\":\"X\",\"rows\":[[\"a\"],[\"1\"]]}\n```", nil
		}
		return "not json", nil
	}
	title, g, err := MakeSheet(ctx, c, "x")
	if err != nil || title != "X" || g.Cells["A2"].V != "1" {
		t.Fatalf("%q %v %v", title, g, err)
	}
	if _, _, err := MakeDeck(ctx, c, "x"); err == nil || !strings.Contains(err.Error(), "not an outline") {
		t.Fatalf("a bad answer is named: %v", err)
	}
	if _, _, err := MakeSheet(ctx, c, " "); !errors.As(err, new(AskError)) {
		t.Fatalf("empty prompt: %v", err)
	}
}

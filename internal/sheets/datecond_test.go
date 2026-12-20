package sheets

import (
	"bytes"
	"strconv"
	"testing"
	"time"
)

// Date is, Date is before and Date is after, with today, tomorrow, yesterday, in the past week, month or year, and an exact date:
// the options Google Sheets gives conditional formatting (support.google.com/docs/answer/78413).
func TestDateConditionalRules(t *testing.T) {
	now := time.Now().UTC()
	day := func(off int) string { return strconv.Itoa(int(serial(now.AddDate(0, 0, off)))) }
	g := grid(map[string]string{"A1": day(0), "A2": day(1), "A3": day(-1), "A4": day(-5), "A5": day(-20), "A6": day(-400), "A7": "text", "A8": "2030-06-15"})
	cases := []struct {
		kind, when, exact string
		want              string
	}{
		{"dateis", "today", "", "A1"},
		{"dateis", "tomorrow", "", "A2"},
		{"dateis", "yesterday", "", "A3"},
		{"dateis", "week", "", "A1 A3 A4"},
		{"dateis", "month", "", "A1 A3 A4 A5"},
		{"dateis", "year", "", "A1 A3 A4 A5"},
		{"datebefore", "today", "", "A3 A4 A5 A6"},
		{"dateafter", "today", "", "A2 A8"},
		{"dateis", "exact", "2030-06-15", "A8"},
		{"datebefore", "exact", "2030-06-15", "A1 A2 A3 A4 A5 A6"},
		{"dateafter", "exact", "2030-06-14", "A8"},
	}
	for _, c := range cases {
		g.Cond = []CondRule{{ID: "d", Range: "A1:A8", Kind: c.kind, V1: c.when, V2: c.exact, Look: &Format{Bg: "#ffc9c9"}}}
		e := NewEval(g)
		var got string
		for _, a := range []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7", "A8"} {
			if l := e.Look(a); l != nil && l.Bg == "#ffc9c9" {
				if got != "" {
					got += " "
				}
				got += a
			}
		}
		if got != c.want {
			t.Errorf("%s %s %s: got [%s] want [%s]", c.kind, c.when, c.exact, got, c.want)
		}
	}
}

func TestDateRulesInXLSX(t *testing.T) {
	g := grid(map[string]string{"A1": "1"})
	g.Cond = []CondRule{
		{ID: "d1", Range: "A1:A9", Kind: "dateis", V1: "yesterday", Look: &Format{Bg: "#fff3bf"}},
		{ID: "d2", Range: "B1:B9", Kind: "dateafter", V1: "exact", V2: "2030-06-14", Look: &Format{Bg: "#b2f2bb"}},
	}
	data, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var sawPeriod bool
	for _, c := range back.Cond {
		if c.Kind == "dateis" && c.V1 == "yesterday" && c.Look != nil && c.Look.Bg == "#fff3bf" {
			sawPeriod = true
		}
	}
	if !sawPeriod {
		t.Fatalf("the yesterday rule did not come back: %+v", back.Cond)
	}
	if len(back.Cond) < 1 {
		t.Fatal("no rules back")
	}
}

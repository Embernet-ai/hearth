package sheets

import (
	"context"
	"encoding/json"
	"testing"
)

func openCustom(t *testing.T, shape, cells string) *Session {
	t.Helper()
	s, err := Open(shape, cells)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCustomFunctionAsksThenShows(t *testing.T) {
	cells := "\x1fA1\x1f3\x1e\x1fB1\x1f4\x1e\x1fC1\x1f=double(A1:B1)\x1e\x1fG1\x1f=DOUBLE(A1)+1\x1e\x1fE1\x1f=SUM(A1:B1)\x1e"
	s := openCustom(t, `{"rows":10,"cols":10,"customs":["double"]}`, cells)
	s.Get("", "C1") // a formula asks when it is drawn
	s.Get("", "G1")
	var want []Request
	_ = json.Unmarshal([]byte(s.Wanted()), &want)
	if len(want) != 2 {
		t.Fatalf("asked %d: %s", len(want), s.Wanted())
	}
	byFn := map[string]Request{}
	for _, q := range want {
		byFn[q.Key] = q
	}
	if got := s.Get("", "C1"); got != "sLoading..." {
		t.Fatalf("C1 before the answer: %q", got)
	}
	// the arguments reach the script as JSON with their types
	var two Request
	for _, q := range want {
		if q.Args[0] == "[[3,4]]" {
			two = q
		}
	}
	if two.Fn != "CUSTOM:DOUBLE" || two.Args[0] != "[[3,4]]" {
		t.Fatalf("%+v", want)
	}
	s.Feed(`[{"k":` + jsonStr(two.Key) + `,"rows":[[6,8]]}]`)
	if got := s.Get("", "C1"); got != "n6" {
		t.Fatalf("C1: %q", got)
	}
	// a built in function is not replaced by a script function of the same name
	s2 := openCustom(t, `{"rows":10,"cols":10,"customs":["sum"]}`, cells)
	if got := s2.Get("", "E1"); got != "n7" {
		t.Fatalf("SUM went to the script: %q", got)
	}
	// a function the sheet's script does not define is still #NAME?
	s3 := openCustom(t, `{"rows":10,"cols":10}`, cells)
	if got := s3.Get("", "C1"); got != "e#NAME?" {
		t.Fatalf("undefined: %q", got)
	}
}

func TestCustomFunctionRefusesVolatileArguments(t *testing.T) {
	s := openCustom(t, `{"rows":10,"cols":10,"customs":["f"]}`, "\x1fA1\x1f=F(RAND())\x1e")
	if got := s.Get("", "A1"); got != "e#VALUE!" {
		t.Fatalf("%q", got)
	}
	s.Get("", "A1")
	if s.Wanted() != "[]" {
		t.Fatalf("asked the server about a volatile call: %s", s.Wanted())
	}
}

func TestCustomResolverRoutesToTheScript(t *testing.T) {
	g := New()
	v := "=TRIPLE(2)"
	g.Cells["A1"] = &Cell{V: v}
	r := &Resolver{Customs: []string{"triple"}, Custom: func(_ context.Context, name string, args []string) ([][]any, error) {
		if name != "TRIPLE" || len(args) != 1 || args[0] != "2" {
			t.Fatalf("%s %v", name, args)
		}
		return [][]any{{float64(6)}}, nil
	}}
	ResolveFeeds(context.Background(), g, r)
	if got := NewEval(g).Cell("A1"); got.K != 'n' || got.N != 6 {
		t.Fatalf("%+v", got)
	}
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }

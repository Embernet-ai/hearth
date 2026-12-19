package collab

import (
	"encoding/json"
	"math/rand"
	"os"
	"testing"
)

func randText(r *rand.Rand, n int) string {
	const al = "abcd\u00e9 "
	rs := []rune(al)
	out := make([]rune, n)
	for i := range out {
		out[i] = rs[r.Intn(len(rs))]
	}
	return string(out)
}

func randOp(r *rand.Rand, doc string) TextOp {
	n := ilen(doc)
	var ss []Splice
	pos := n
	for k := r.Intn(3) + 1; k > 0 && pos >= 0; k-- {
		end := r.Intn(pos + 1)
		start := r.Intn(end + 1)
		if r.Intn(3) == 0 {
			start = end
		}
		ins := ""
		if r.Intn(2) == 0 {
			ins = randText(r, r.Intn(4))
		}
		if start == end && ins == "" {
			ins = "x"
		}
		// do not split a surrogate pair: keep to even units is not possible with BMP mix, so only use BMP in docs
		ss = append(ss, Splice{P: start, D: end - start, I: ins})
		pos = start - 1
	}
	return TextOp{S: ss}
}

func TestTransformConverges(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 200000; i++ {
		doc := randText(r, r.Intn(10))
		a, b := randOp(r, doc), randOp(r, doc)
		da, err := ApplyText(doc, a)
		if err != nil {
			t.Fatal(err)
		}
		db, err := ApplyText(doc, b)
		if err != nil {
			t.Fatal(err)
		}
		bPrime := TransformText(b, a, false)
		aPrime := TransformText(a, b, true)
		x, e1 := ApplyText(da, bPrime)
		y, e2 := ApplyText(db, aPrime)
		if e1 != nil || e2 != nil || x != y {
			t.Fatalf("diverged\ndoc=%q\na=%+v\nb=%+v\nx=%q (%v)\ny=%q (%v)", doc, a, b, x, e1, y, e2)
		}
	}
}

func TestNoTextLost(t *testing.T) {
	doc := "hello world"
	del := TextOp{S: []Splice{{P: 0, D: 11}}}
	ins := TextOp{S: []Splice{{P: 5, I: " big"}}}
	d1, _ := ApplyText(doc, del)
	out, err := ApplyText(d1, TransformText(ins, del, true))
	if err != nil || out != " big" {
		t.Fatalf("got %q %v", out, err)
	}
}

func TestDiffText(t *testing.T) {
	op := DiffText("hello world", "hello brave world")
	got, _ := ApplyText("hello world", op)
	if got != "hello brave world" {
		t.Fatal(got)
	}
	if len(DiffText("a", "a").S) != 0 {
		t.Fatal("same text should be no op")
	}
}

// TestVectors writes, or checks, the answers the browser's copy of the rules is held to (editor/test/collab.mjs).
func TestVectors(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	type vec struct {
		Doc    string `json:"doc"`
		A      TextOp `json:"a"`
		B      TextOp `json:"b"`
		AOverB TextOp `json:"aOverB"`
		BOverA TextOp `json:"bOverA"`
		Result string `json:"result"`
	}
	var out []vec
	for i := 0; i < 400; i++ {
		doc := randText(r, r.Intn(10))
		a, b := randOp(r, doc), randOp(r, doc)
		aob, boa := TransformText(a, b, true), TransformText(b, a, false)
		da, _ := ApplyText(doc, b)
		res, err := ApplyText(da, aob)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, vec{doc, a, b, aob, boa, res})
	}
	got, _ := json.MarshalIndent(out, "", " ")
	path := "testdata/text-vectors.json"
	if os.Getenv("UPDATE_VECTORS") != "" {
		_ = os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil || string(want) != string(got) {
		t.Fatalf("the vectors are out of date: run UPDATE_VECTORS=1 go test ./internal/collab (%v)", err)
	}
}

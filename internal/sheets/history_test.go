package sheets

import (
	"testing"
	"time"
)

func TestRangeHistory(t *testing.T) {
	var k Kind
	body := grid(map[string]string{"A1": "1", "B2": "5", "D4": "x"}).String()
	snap := func(v int64, by string, op Op) Snapshot {
		var err error
		if body, err = k.Apply(body, opJSON(t, op)); err != nil {
			t.Fatal(err)
		}
		return Snapshot{Version: v, By: by, At: time.Unix(v*60, 0), Body: body}
	}
	val := func(a, v string) Op { return Op{T: "set", Cells: []SetCell{{C: a, V: &v}}} }
	first := Snapshot{Version: 1, By: "Ann", Body: body}
	s2 := snap(2, "Bob", val("B2", "6"))
	s3 := snap(3, "Ann", val("D4", "elsewhere"))
	s4 := snap(4, "Cy", val("A1", "=B2*2"))
	got, err := RangeHistory([]Snapshot{first, s2, s3, s4}, "", "A1:C3")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Version != 4 || got[1].Version != 2 {
		t.Fatalf("versions: %+v", got)
	}
	if got[0].By != "Cy" || got[0].Changes[0] != (CellChange{C: "A1", From: "1", To: "=B2*2"}) {
		t.Fatalf("latest: %+v", got[0])
	}
	if got[1].Changes[0] != (CellChange{C: "B2", From: "5", To: "6"}) || got[1].Cells["A1"] != "1" || got[1].Cells["B2"] != "6" {
		t.Fatalf("earlier: %+v", got[1])
	}
	if _, err := RangeHistory(nil, "", "A1:Z999"); err != ErrRangeTooBig {
		t.Fatalf("too big: %v", err)
	}
	if _, err := RangeHistory(nil, "", "nonsense"); err == nil {
		t.Fatal("a bad range is refused")
	}
}

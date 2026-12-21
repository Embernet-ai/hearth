package slides

import "testing"

const fmtTbl = `{"rows":[["Item","Qty"],["Pumps","4"],["Valves","12"]],"head":true,"fl":{"1,1":"#ffe066"},"va":{"1,0":"b","2,1":"m"},"bc":"#c92a2a","bw":3,"bd":"dash","rh":[20,60,20]}`

func tableOf(t *testing.T, d *Deck) *Table {
	t.Helper()
	for _, e := range d.Slides[0].Els {
		if e.T == "table" {
			a, err := ParseTable(e.Tbl)
			if err != nil {
				t.Fatal(err)
			}
			return a
		}
	}
	t.Fatal("no table came back")
	return nil
}

func putTable(t *testing.T, tbl string) *Deck {
	d := New("x")
	if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 600.0, "h": 200.0, "size": 22.0, "tbl": tbl})}); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTableBordersAlignmentAndRowHeightsAreChecked(t *testing.T) {
	for _, bad := range []string{
		`{"rows":[["a"]],"va":{"0,0":"x"}}`,
		`{"rows":[["a"]],"va":{"5,5":"t"}}`,
		`{"rows":[["a"]],"bc":"red"}`,
		`{"rows":[["a"]],"bw":99}`,
		`{"rows":[["a"]],"bd":"wavy"}`,
		`{"rows":[["a"],["b"]],"rh":[1]}`,
		`{"rows":[["a"]],"rh":[0]}`,
	} {
		d := New("x")
		if err := d.Apply(Op{T: "e", SID: "s1", El: el(map[string]any{"id": "tb", "t": "table", "x": 60.0, "y": 300.0, "w": 600.0, "h": 150.0, "tbl": bad})}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	putTable(t, fmtTbl)
}

func checkFmt(t *testing.T, got *Table, odp bool) {
	t.Helper()
	if got.VA["1,0"] != "b" || got.VA["2,1"] != "m" || len(got.VA) != 2 {
		t.Errorf("vertical alignment came back as %v", got.VA)
	}
	if got.BC != "#c92a2a" || got.BW == nil || *got.BW != 3 {
		t.Errorf("borders came back as %q %v", got.BC, got.BW)
	}
	if !odp && got.BD != "dash" {
		t.Errorf("dash came back as %q", got.BD)
	}
	if len(got.RH) != 3 || got.RH[1] < 55 || got.RH[1] > 65 {
		t.Errorf("row heights came back as %v", got.RH)
	}
	if got.FL["1,1"] != "#ffe066" {
		t.Errorf("fill came back as %v", got.FL)
	}
}

func TestTableFormatTravelsThroughPptx(t *testing.T) {
	data, err := putTable(t, fmtTbl).PPTX()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromPPTX(data)
	if err != nil {
		t.Fatal(err)
	}
	checkFmt(t, tableOf(t, back), false)
}

func TestTableFormatTravelsThroughOdp(t *testing.T) {
	data, err := putTable(t, fmtTbl).ODP()
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := FromODP(data)
	if err != nil {
		t.Fatal(err)
	}
	checkFmt(t, tableOf(t, back), true)
}

func TestNoBordersTravel(t *testing.T) {
	d := putTable(t, `{"rows":[["a","b"],["c","d"]],"bw":0}`)
	for name, rt := range map[string]func() (*Deck, error){
		"pptx": func() (*Deck, error) {
			b, err := d.PPTX()
			if err != nil {
				return nil, err
			}
			r, _, err := FromPPTX(b)
			return r, err
		},
		"odp": func() (*Deck, error) {
			b, err := d.ODP()
			if err != nil {
				return nil, err
			}
			r, _, err := FromODP(b)
			return r, err
		},
	} {
		back, err := rt()
		if err != nil {
			t.Fatal(name, err)
		}
		if got := tableOf(t, back); got.BW == nil || *got.BW != 0 {
			t.Errorf("%s: no borders came back as %v", name, got.BW)
		}
	}
}

func TestTablePDFDrawsFormat(t *testing.T) {
	if _, err := putTable(t, fmtTbl).PDF("t"); err != nil {
		t.Fatal(err)
	}
}

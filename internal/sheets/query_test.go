package sheets

import "testing"

var queryCases = [][2]string{
	{`=QUERY(A1:C5,"select A, C where C > 70 order by C desc",1)`, "Name,Pay|Ann,100|Di,90|Bob,80"},
	{`=QUERY(A1:C5,"select B, sum(C) group by B",1)`, "Dept,sum Pay|Eng,180|Ops,150"},
	{`=QUERY(A1:C5,"select count(A)",1)`, "count Name|4"},
	{`=QUERY(A1:C5,"select * where B = 'Ops'",1)`, "Name,Dept,Pay|Cy,Ops,60|Di,Ops,90"},
	{`=QUERY(A1:C5,"select A where A contains 'n'",1)`, "Name|Ann"},
	{`=QUERY(A1:C5,"select A where A starts with 'B' or A ends with 'y'",1)`, "Name|Bob|Cy"},
	{`=QUERY(A1:C5,"select A limit 2 offset 1",1)`, "Name|Bob|Cy"},
	{`=QUERY(A1:C5,"select B, avg(C) group by B label avg(C) 'Mean'",1)`, "Dept,Mean|Eng,90|Ops,75"},
	{`=QUERY(A1:C5,"select A where not B = 'Eng' and C >= 60",1)`, "Name|Cy|Di"},
	{`=QUERY(A1:C5,"select max(C), min(C)",1)`, "max Pay,min Pay|100,60"},
	{`=QUERY(A1:C5,"select A, C * 2 where C is not null order by A desc limit 1",1)`, "Name,Pay * 2|Di,180"},
	{`=QUERY(A1:C5,"select Col1 where Col3 = 60",1)`, "Name|Cy"},
	{`=QUERY(A1:C5,"select A where A like 'A%'",1)`, "Name|Ann"},
	{`=QUERY(A1:C5,"select A where A matches 'B.b'",1)`, "Name|Bob"},
	{`=QUERY(A1:C5,"select A, sum(C) group by A pivot B",1)`, "Name,Eng sum Pay,Ops sum Pay|Ann,100,|Bob,80,|Cy,,60|Di,,90"},
	{`=QUERY(A2:C5,"select A, C where C > 85",0)`, "Ann,100|Di,90"},
	{`=QUERY(A1:C5,"select Q",1)`, "#VALUE!"},
	{`=QUERY(A1:C5,"select A where C > 1000",1)`, "#N/A"},
}

func TestQuery(t *testing.T) {
	for _, c := range queryCases {
		g := grid(map[string]string{"A1": "Name", "B1": "Dept", "C1": "Pay", "A2": "Ann", "B2": "Eng", "C2": "100", "A3": "Bob", "B3": "Eng", "C3": "80",
			"A4": "Cy", "B4": "Ops", "C4": "60", "A5": "Di", "B5": "Ops", "C5": "90"})
		g.Cells["H1"] = &Cell{V: c[0]}
		e := NewEval(g)
		want := c[1]
		rows := 1
		for _, ch := range want {
			if ch == '|' {
				rows++
			}
		}
		first := want
		for i, ch := range want {
			if ch == '|' {
				first = want[:i]
				break
			}
		}
		cols := 1
		for _, ch := range first {
			if ch == ',' {
				cols++
			}
		}
		if got := readBlock(e, rows, cols); got != want {
			t.Errorf("%s = %q, want %q", c[0], got, want)
		}
	}
}

// TestQueryFormat: the format clause is applied, so the filled cells show under the pattern while staying numbers.
func TestQueryFormat(t *testing.T) {
	g := grid(map[string]string{"A1": "Name", "B1": "Pay", "C1": "Day", "A2": "Ann", "B2": "1234.5", "C2": "=DATE(2026,3,9)", "A3": "Bob", "B3": "80", "C3": "=DATE(2027,12,1)"})
	g.Cells["H1"] = &Cell{V: `=QUERY(A1:C3,"select A, B, C format B '#,##0.00', C 'yyyy-MM-dd'",1)`}
	e := NewEval(g)
	for _, c := range []struct{ a, want string }{{"I2", "1,234.50"}, {"I3", "80.00"}, {"J2", "2026-03-09"}, {"J3", "2027-12-01"}, {"H2", "Ann"}} {
		v := e.Cell(c.a)
		if got := Display(v, nil); got != c.want {
			t.Errorf("%s shows %q, want %q", c.a, got, c.want)
		}
	}
	if v := e.Cell("I2"); v.K != 'n' || v.N != 1234.5 {
		t.Errorf("a formatted cell stays a number: %+v", v)
	}
	// the session answer carries the format to the page
	s, err := Open(`{"rows":20,"cols":20}`, "\x1fH1\x1f"+`=QUERY(A1:B3,"select B format B '0.0'",1)`+"\x1e\x1fB1\x1fPay\x1e\x1fB2\x1f7\x1e")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get("", "H2"); got != "n7\x1f0.0" {
		t.Errorf("session answer %q", got)
	}
}

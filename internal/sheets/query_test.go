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

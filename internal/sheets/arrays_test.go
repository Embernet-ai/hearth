package sheets

import (
	"strings"
	"testing"
)

// each case is a formula in H1 and what the cells from H1 down and across read, rows split by | and columns by comma.
var arrCases = [][2]string{
	{"=SEQUENCE(3)", "1|2|3"},
	{"=SEQUENCE(2,3,10,5)", "10,15,20|25,30,35"},
	{"=TRANSPOSE(A1:B2)", "1,3|2,4"},
	{"=TRANSPOSE({1,2,3})", "1|2|3"},
	{"={1,2;3,4}", "1,2|3,4"},
	{"=A1:B2", "1,2|3,4"},
	{"=SORT(A1:B3,1,FALSE)", "5,6|3,4|1,2"},
	{"=SORT(C1:C4)", "a|b|c|d"},
	{"=SORT(A1:B3,2,TRUE)", "1,2|3,4|5,6"},
	{"=UNIQUE(D1:D5)", "x|y|z"},
	{"=UNIQUE(D1:D5,FALSE,TRUE)", "z"},
	{"=FILTER(A1:B3,A1:A3>1)", "3,4|5,6"},
	{"=FILTER(A1:A3,A1:A3>99)", "#N/A"},
	{"=FILTER(A1:B3,A1:A3>1,B1:B3<6)", "3,4"},
	{"=ARRAYFORMULA(A1:A3*2)", "2|6|10"},
	{"=ARRAYFORMULA(IF(A1:A3>2,\"big\",\"small\"))", "small|big|big"},
	{"=ARRAYFORMULA(UPPER(C1:C2))", "D|B"},
	{"=ARRAYFORMULA(A1:A3+B1:B3)", "3|7|11"},
	{"=SPLIT(\"a,b;c\",\",;\")", "a,b,c"},
	{"=SPLIT(\"a--b\",\"--\",FALSE)", "a,b"},
	{"=FLATTEN(A1:B2)", "1|3|2|4"},
	{"=TOCOL(A1:B2,0,TRUE)", "1|3|2|4"},
	{"=TOROW(A1:B2)", "1,2,3,4"},
	{"=VSTACK(A1:B1,A2:B2)", "1,2|3,4"},
	{"=HSTACK(A1:A2,B1:B2)", "1,2|3,4"},
	{"=CHOOSECOLS(A1:B2,2)", "2|4"},
	{"=CHOOSEROWS(A1:B3,1,-1)", "1,2|5,6"},
	{"=WRAPROWS(SEQUENCE(5),2,0)", "1,2|3,4|5,0"},
	{"=WRAPCOLS(SEQUENCE(5),2,0)", "1,3,5|2,4,0"},
	{"=ARRAY_CONSTRAIN(A1:B3,2,1)", "1|3"},
	{"=MMULT(A1:B2,A1:B2)", "7,10|15,22"},
	{"=MUNIT(2)", "1,0|0,1"},
	{"=MDETERM(A1:B2)", "-2"},
	{"=ARRAYFORMULA(ROUND(MINVERSE(A1:B2),6))", "-2,1|1.5,-0.5"},
	{"=FREQUENCY(A1:A3,{2})", "1|2"},
	{"=TREND(B1:B3,A1:A3,{7})", "8"},
	{"=ARRAYFORMULA(ROUND(GROWTH({1;2;4},{1;2;3},{4}),6))", "8"},
	{"=LINEST(B1:B3,A1:A3)", "1,1"},
	{"=MAP(A1:A3,LAMBDA(x,x*10))", "10|30|50"},
	{"=MAP(A1:A2,B1:B2,LAMBDA(x,y,x+y))", "3|7"},
	{"=REDUCE(0,A1:A3,LAMBDA(a,v,a+v))", "9"},
	{"=SCAN(0,A1:A3,LAMBDA(a,v,a+v))", "1|4|9"},
	{"=MAKEARRAY(2,2,LAMBDA(r,c,r*c))", "1,2|2,4"},
	{"=BYROW(A1:B2,LAMBDA(r,SUM(r)))", "3|7"},
	{"=BYCOL(A1:B2,LAMBDA(c,SUM(c)))", "4,6"},
	{"=LET(x,5,y,x*2,x+y)", "15"},
	{"=SUM(FILTER(A1:A3,A1:A3>1))", "8"},
	{"=SUMPRODUCT((A1:A3>1)*B1:B3)", "10"},
	{"=ROWS(FILTER(A1:A3,A1:A3>1))", "2"},
	{"=INDEX(SORT(A1:A3,1,FALSE),1)", "5"},
	{"=COUNTA(UNIQUE(D1:D5))", "3"},
	{"=SORTN(A1:A3,2,0,1,FALSE)", "5|3"},
	{"=MODE.MULT(1,1,2,2,3)", "1|2"},
	{"=LAMBDA(x,x)", "#VALUE!"},
	{"=SEQUENCE(2,2)", "1,2|3,4"},
}

func readBlock(e *Eval, rows, cols int) string {
	var rs []string
	for r := 0; r < rows; r++ {
		var cs []string
		for c := 0; c < cols; c++ {
			cs = append(cs, e.Cell(Addr(r, 7+c)).Text())
		}
		rs = append(rs, strings.Join(cs, ","))
	}
	return strings.Join(rs, "|")
}

func TestArrays(t *testing.T) {
	for _, c := range arrCases {
		g := grid(map[string]string{"A1": "1", "B1": "2", "A2": "3", "B2": "4", "A3": "5", "B3": "6",
			"C1": "d", "C2": "b", "C3": "a", "C4": "c", "D1": "x", "D2": "y", "D3": "x", "D4": "z", "D5": "y"})
		g.Cells["H1"] = &Cell{V: c[0]}
		e := NewEval(g)
		want := c[1]
		rows := strings.Count(want, "|") + 1
		cols := strings.Count(strings.Split(want, "|")[0], ",") + 1
		got := readBlock(e, rows, cols)
		if got != want {
			t.Errorf("%s = %q, want %q", c[0], got, want)
		}
	}
}

func TestSpillBlocked(t *testing.T) {
	g := grid(map[string]string{"H1": "=SEQUENCE(3)", "H2": "in the way"})
	if got := NewEval(g).Cell("H1").Text(); got != "#REF!" {
		t.Errorf("anchor = %q, want #REF!", got)
	}
	if got := NewEval(g).Cell("H2").Text(); got != "in the way" {
		t.Errorf("neighbor = %q", got)
	}
}

func TestSpillReadByOthers(t *testing.T) {
	g := grid(map[string]string{"A1": "=SEQUENCE(3)", "C1": "=A3*10", "C2": "=SUM(A1:A3)"})
	e := NewEval(g)
	if got := e.Cell("C1").Text(); got != "30" {
		t.Errorf("C1 = %q", got)
	}
	if got := e.Cell("C2").Text(); got != "6" {
		t.Errorf("C2 = %q", got)
	}
	v := FormulaValues(g)
	if v["A3"].Text() != "3" {
		t.Errorf("spilled cell missing from FormulaValues: %v", v["A3"])
	}
}

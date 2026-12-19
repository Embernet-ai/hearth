package sheets

import "testing"

var fnCases3 = [][2]string{
	{`=IMSUM("3+4i","1-2i")`, "4+2i"}, {`=IMABS("3+4i")`, "5"}, {`=IMPRODUCT("1+2i","3+4i")`, "-5+10i"}, {`=IMDIV("-238+240i","10+24i")`, "5+12i"},
	{`=IMCONJUGATE("3+4i")`, "3-4i"}, {`=IMREAL("3+4i")`, "3"}, {`=IMAGINARY("3+4i")`, "4"}, {`=COMPLEX(3,4)`, "3+4i"}, {`=COMPLEX(0,1,"j")`, "j"},
	{`=IMSQRT("-4")`, "2i"}, {`=IMPOWER("2+3i",2)`, "-5+12i"}, {`=IMSUB("13+4i","5+3i")`, "8+i"}, {`=IMEXP("0")`, "1"},
	{`=IMARGUMENT("3+4i")`, "0.9272952180016122"}, {`=IMLN("1")`, "0"}, {`=IMLOG10("10")`, "1"}, {`=IMLOG2("8")`, "3"},
	{`=IMSIN("0")`, "0"}, {`=IMCOS("0")`, "1"}, {`=IMTAN("0")`, "0"}, {`=IMSINH("0")`, "0"}, {`=IMCOSH("0")`, "1"}, {`=IMTANH("0")`, "0"},
	{`=IMSEC("0")`, "1"}, {`=IMSECH("0")`, "1"}, {`=IMCSC("0")`, "#NUM!"}, {`=IMCSCH("0")`, "#NUM!"}, {`=IMCOT("0")`, "#NUM!"}, {`=IMCOTH("0")`, "#NUM!"},
	{`=CONVERT(1,"mi","km")`, "1.609344"}, {`=CONVERT(100,"C","F")`, "212"}, {`=CONVERT(1,"hr","min")`, "60"}, {`=CONVERT(1,"kg","lbm")`, "2.2046226218487757"},
	{`=CONVERT(1,"kg","m")`, "#N/A"},
	{`=NETWORKDAYS.INTL(DATE(2024,3,4),DATE(2024,3,10),11)`, "6"}, {`=NETWORKDAYS.INTL(DATE(2024,3,4),DATE(2024,3,10))`, "5"},
	{`=WORKDAY.INTL(DATE(2024,3,8),1,11)`, "45360"}, {`=WORKDAY.INTL(DATE(2024,3,8),1,"0000011")`, "45362"},
	{`=OFFSET(A1,1,1)`, "4"}, {`=SUM(OFFSET(A1,0,0,2,2))`, "10"}, {`=SHEET()`, "1"}, {`=SHEETS()`, "1"},
	{`=CELL("row",B3)`, "3"}, {`=CELL("col",B3)`, "2"}, {`=CELL("address",B3)`, "$B$3"}, {`=CELL("contents",A2)`, "3"}, {`=CELL("type",Z9)`, "b"},
	{`=DETECTLANGUAGE("this is the best thing that was made")`, "en"}, {`=DETECTLANGUAGE("el gato come pescado en la casa con su amigo")`, "es"},
	{`=DETECTLANGUAGE("こんにちは世界")`, "ja"}, {`=DETECTLANGUAGE("Привет мир")`, "ru"}, {`=DETECTLANGUAGE("der Hund ist in dem Haus und die Katze auch")`, "de"},
	{`=DETECTLANGUAGE("je suis dans la maison avec vous")`, "fr"}, {`=DETECTLANGUAGE("你好世界")`, "zh"}, {`=DETECTLANGUAGE("안녕하세요")`, "ko"},
	{`=BETA.INV(0.5,2,2)`, "0.5"}, {`=BETAINV(0.5,2,2)`, "0.5"}, {`=F.INV(0.5,5,5)`, "1"}, {`=F.INV.RT(0.5,5,5)`, "1"}, {`=FINV(0.5,5,5)`, "1"},
	{`=HYPGEOM.DIST(1,4,8,20,FALSE)`, "0.3632610939112487"}, {`=HYPGEOMDIST(1,4,8,20)`, "0.3632610939112487"},
	{`=NEGBINOM.DIST(10,5,0.25,FALSE)`, "0.05504866037517786"}, {`=NEGBINOMDIST(10,5,0.25)`, "0.05504866037517786"},
	{`=PROB({0;1;2;3},{0.2;0.3;0.1;0.4},2)`, "0.1"}, {`=PROB({0;1;2;3},{0.2;0.3;0.1;0.4},1,3)`, "0.8"},
	{`=T.TEST({3,4,5,8,9,1,2,4,5},{6,19,3,2,14,4,5,17,1},2,1)`, "0.19601582"}, {`=TTEST({3,4,5,8,9,1,2,4,5},{6,19,3,2,14,4,5,17,1},2,1)`, "0.19601582"},
	{`=F.TEST({6,7,9,15,21},{20,28,31,38,40})`, "0.64831785"}, {`=FTEST({6,7,9,15,21},{20,28,31,38,40})`, "0.64831785"},
	{`=CHISQ.TEST({58,35;11,25;10,23},{45.35,47.65;17.56,18.44;16.09,16.91})`, "0.0003082"},
}

func TestFunctionLibrary3(t *testing.T) {
	g := grid(map[string]string{"A1": "1", "B1": "2", "A2": "3", "B2": "4", "A3": "5", "B3": "6"})
	for _, c := range fnCases3 {
		g.Cells["H1"] = &Cell{V: c[0]}
		got := NewEval(g).Cell("H1").Text()
		if got != c[1] && !close3(got, c[1]) {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

func close3(a, b string) bool {
	x, y := FromTyped(a), FromTyped(b)
	if x.K != 'n' || y.K != 'n' {
		return false
	}
	d := x.N - y.N
	if d < 0 {
		d = -d
	}
	return d < 2e-5*(1+absf(y.N)) && d < 1e-6+1e-4*absf(y.N)
}

func TestDatabase(t *testing.T) {
	g := grid(map[string]string{
		"A1": "Tree", "B1": "Height", "C1": "Age", "D1": "Yield",
		"A2": "Apple", "B2": "18", "C2": "20", "D2": "14",
		"A3": "Pear", "B3": "12", "C3": "12", "D3": "10",
		"A4": "Cherry", "B4": "13", "C4": "14", "D4": "9",
		"A5": "Apple", "B5": "14", "C5": "15", "D5": "10",
		"A6": "Pear", "B6": "9", "C6": "8", "D6": "8",
		"A7": "Apple", "B7": "8", "C7": "9", "D7": "6",
		"F1": "Tree", "G1": "Height", "H1": "Height",
		"F2": "Apple", "G2": ">10",
		"F3": "Pear",
	})
	for f, want := range map[string]string{
		`=DSUM(A1:D7,"Yield",F1:G2)`:     "24",
		`=DCOUNT(A1:D7,"Yield",F1:G2)`:   "2",
		`=DCOUNTA(A1:D7,"Tree",F1:G2)`:   "2",
		`=DAVERAGE(A1:D7,"Yield",F1:G2)`: "12",
		`=DMAX(A1:D7,"Yield",F1:G2)`:     "14",
		`=DMIN(A1:D7,"Yield",F1:G2)`:     "10",
		`=DPRODUCT(A1:D7,"Yield",F1:G2)`: "140",
		`=DGET(A1:D7,"Yield",F1:G2)`:     "#NUM!",
		`=DSUM(A1:D7,"Yield",F1:G3)`:     "42",
		`=DSTDEV(A1:D7,4,F1:G2)`:         "2.8284271247461903",
		`=DSTDEVP(A1:D7,4,F1:G2)`:        "2",
		`=DVAR(A1:D7,4,F1:G2)`:           "8",
		`=DVARP(A1:D7,4,F1:G2)`:          "4",
	} {
		g.Cells["J1"] = &Cell{V: f}
		got := NewEval(g).Cell("J1").Text()
		if got != want && !close3(got, want) {
			t.Errorf("%s = %q, want %q", f, got, want)
		}
	}
}

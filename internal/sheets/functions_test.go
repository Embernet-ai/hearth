package sheets

import (
	"strings"
	"testing"
)

// each case is one formula and the value Google Sheets gives for it.
var fnCases = [][2]string{
	{"=SIGN(-4)", "-1"}, {"=EXP(0)", "1"}, {"=LN(1)", "0"}, {"=LOG10(1000)", "3"}, {"=LOG(8,2)", "3"}, {"=LOG(100)", "2"},
	{"=SIN(0)", "0"}, {"=COS(0)", "1"}, {"=TAN(0)", "0"}, {"=ASIN(0)", "0"}, {"=ACOS(1)", "0"}, {"=ATAN(0)", "0"},
	{"=SINH(0)", "0"}, {"=COSH(0)", "1"}, {"=TANH(0)", "0"}, {"=ASINH(0)", "0"}, {"=ACOSH(1)", "0"}, {"=ATANH(0)", "0"},
	{"=DEGREES(PI())", "180"}, {"=RADIANS(180)=PI()", "TRUE"}, {"=FACT(5)", "120"}, {"=ATAN2(1,1)*4", "3.141592653589793"},
	{"=TRUNC(-2.7)", "-2"}, {"=TRUNC(2.789,2)", "2.78"}, {"=ROUNDUP(2.11,1)", "2.2"}, {"=ROUNDDOWN(2.99,1)", "2.9"},
	{"=CEILING(2.1,1)", "3"}, {"=FLOOR(2.9,1)", "2"}, {"=MROUND(10,3)", "9"}, {"=QUOTIENT(7,2)", "3"},
	{"=EVEN(3)", "4"}, {"=ODD(2)", "3"}, {"=ISEVEN(4)", "TRUE"}, {"=ISODD(4)", "FALSE"},
	{"=COMBIN(5,2)", "10"}, {"=PERMUT(5,2)", "20"}, {"=GCD(12,18)", "6"}, {"=LCM(4,6)", "12"},
	{"=SUMSQ(1,2,3)", "14"}, {"=ROMAN(1994)", "MCMXCIV"}, {"=ARABIC(\"MCMXCIV\")", "1994"},
	{"=RAND()<1", "TRUE"}, {"=RANDBETWEEN(3,3)", "3"},
	{"=SUMPRODUCT(A1:A3,B1:B3)", "32"}, {"=COUNTBLANK(C1:C3)", "3"},
	{"=SUMIFS(A1:A3,B1:B3,\">4\")", "5"}, {"=COUNTIFS(A1:A3,\">1\",B1:B3,\"<6\")", "1"}, {"=AVERAGEIFS(A1:A3,B1:B3,\">4\")", "2.5"},
	{"=MAXIFS(A1:A3,B1:B3,\">4\")", "3"}, {"=MINIFS(A1:A3,B1:B3,\">4\")", "2"}, {"=AVERAGEIF(A1:A3,\">1\")", "2.5"},
	{"=SUBTOTAL(9,A1:A3)", "6"},
	{"=STDEV(A1:A3)", "1"}, {"=STDEV.S(A1:A3)", "1"}, {"=STDEV.P(2,4,4,4,5,5,7,9)", "2"}, {"=STDEVP(2,4,4,4,5,5,7,9)", "2"},
	{"=VAR(A1:A3)", "1"}, {"=VAR.S(A1:A3)", "1"}, {"=VAR.P(2,4,4,4,5,5,7,9)", "4"}, {"=VARP(2,4,4,4,5,5,7,9)", "4"},
	{"=AVERAGEA(A1:A3)", "2"}, {"=GEOMEAN(1,4)", "2"}, {"=HARMEAN(1,4)", "1.6"}, {"=MODE(1,2,2,3)", "2"},
	{"=LARGE(A1:A3,1)", "3"}, {"=SMALL(A1:A3,1)", "1"}, {"=PERCENTILE(A1:A3,0.5)", "2"}, {"=QUARTILE(A1:A3,2)", "2"},
	{"=RANK(2,A1:A3)", "2"}, {"=RANK(2,A1:A3,1)", "2"},
	{"=CORREL(A1:A3,A1:A3)", "1"}, {"=SLOPE(B1:B3,A1:A3)", "1"}, {"=INTERCEPT(A1:A3,A1:A3)", "0"}, {"=RSQ(A1:A3,A1:A3)", "1"},
	{"=FORECAST(4,A1:A3,A1:A3)", "4"}, {"=COUNTUNIQUE(1,1,2)", "2"},
	{"=EXACT(\"a\",\"a\")", "TRUE"}, {"=FIND(\"c\",\"abcabc\",4)", "6"}, {"=SEARCH(\"B\",\"abc\")", "2"}, {"=SEARCH(\"a*c\",\"xxabc\")", "3"},
	{"=SUBSTITUTE(\"aaa\",\"a\",\"b\",2)", "aba"}, {"=SUBSTITUTE(\"aaa\",\"a\",\"b\")", "bbb"}, {"=REPLACE(\"abcdef\",2,3,\"X\")", "aXef"},
	{"=REPT(\"ab\",3)", "ababab"}, {"=PROPER(\"hello wORLD\")", "Hello World"}, {"=CLEAN(\"a\"&CHAR(7)&\"b\")", "ab"},
	{"=VALUE(\"1,234.5\")", "1234.5"}, {"=VALUE(\"50%\")", "0.5"}, {"=T(\"x\")", "x"}, {"=N(5)", "5"}, {"=CHAR(65)", "A"}, {"=UNICHAR(8364)", "€"},
	{"=CODE(\"A\")", "65"}, {"=UNICODE(\"€\")", "8364"},
	{"=TEXTJOIN(\"-\",TRUE,\"a\",\"\",\"b\")", "a-b"}, {"=JOIN(\",\",A1:A3)", "1,2,3"},
	{"=REGEXMATCH(\"abc123\",\"[0-9]+\")", "TRUE"}, {"=REGEXEXTRACT(\"abc123\",\"[0-9]+\")", "123"}, {"=REGEXREPLACE(\"a1b2\",\"[0-9]\",\"#\")", "a#b#"},
	{"=TEXT(1234.5,\"#,##0.00\")", "1,234.50"}, {"=TEXT(0.256,\"0%\")", "26%"}, {"=TEXT(DATE(2024,3,5),\"yyyy-mm-dd\")", "2024-03-05"},
	{"=DOLLAR(1234.5)", "$1,234.50"}, {"=FIXED(1234.567,1)", "1,234.6"}, {"=ISEMAIL(\"a@b.co\")", "TRUE"}, {"=ISURL(\"https://x.io\")", "TRUE"},
	{"=HYPERLINK(\"https://x.io\",\"x\")", "x"},
	{"=IFS(1>2,\"a\",2>1,\"b\")", "b"}, {"=SWITCH(2,1,\"a\",2,\"b\",\"z\")", "b"}, {"=SWITCH(9,1,\"a\",\"z\")", "z"}, {"=XOR(TRUE,FALSE)", "TRUE"},
	{"=IFNA(NA(),\"x\")", "x"}, {"=TRUE()", "TRUE"}, {"=FALSE()", "FALSE"}, {"=ISERROR(1/0)", "TRUE"}, {"=ISERR(NA())", "FALSE"}, {"=ISNA(NA())", "TRUE"},
	{"=ISLOGICAL(TRUE)", "TRUE"}, {"=ISNONTEXT(1)", "TRUE"}, {"=ISREF(A1)", "TRUE"}, {"=ERROR.TYPE(1/0)", "2"}, {"=TYPE(\"a\")", "2"}, {"=CHOOSE(2,\"a\",\"b\")", "b"},
	{"=DATE(2024,1,31)", "45322"}, {"=YEAR(DATE(2024,3,5))", "2024"}, {"=MONTH(DATE(2024,3,5))", "3"}, {"=DAY(DATE(2024,3,5))", "5"},
	{"=HOUR(TIME(13,45,10))", "13"}, {"=MINUTE(TIME(13,45,10))", "45"}, {"=SECOND(TIME(13,45,10))", "10"},
	{"=WEEKDAY(DATE(2024,3,5))", "3"}, {"=WEEKDAY(DATE(2024,3,5),2)", "2"}, {"=ISOWEEKNUM(DATE(2024,3,5))", "10"}, {"=WEEKNUM(DATE(2024,1,1))", "1"},
	{"=DATEVALUE(\"2024-03-05\")", "45356"}, {"=TIMEVALUE(\"12:00\")", "0.5"}, {"=EDATE(DATE(2024,1,31),1)", "45351"}, {"=EOMONTH(DATE(2024,1,15),1)", "45351"},
	{"=DAYS(DATE(2024,3,5),DATE(2024,3,1))", "4"}, {"=DAYS360(DATE(2024,1,1),DATE(2024,12,31))", "360"},
	{"=DATEDIF(DATE(2020,1,15),DATE(2024,3,10),\"Y\")", "4"}, {"=DATEDIF(DATE(2020,1,15),DATE(2024,3,10),\"M\")", "49"}, {"=DATEDIF(DATE(2020,1,15),DATE(2024,3,10),\"D\")", "1516"},
	{"=YEARFRAC(DATE(2024,1,1),DATE(2025,1,1))", "1"}, {"=NETWORKDAYS(DATE(2024,3,4),DATE(2024,3,8))", "5"}, {"=WORKDAY(DATE(2024,3,8),1)", "45362"},
	{"=TODAY()>45000", "TRUE"}, {"=NOW()>45000", "TRUE"},
	{"=HLOOKUP(10,D1:E2,2,FALSE)", "20"}, {"=INDEX(A1:B3,2,2)", "5"}, {"=MATCH(5,B1:B3,0)", "2"}, {"=MATCH(3,A1:A3,1)", "3"},
	{"=XMATCH(2,A1:A3)", "2"}, {"=XLOOKUP(5,B1:B3,A1:A3)", "2"}, {"=XLOOKUP(99,B1:B3,A1:A3,\"none\")", "none"}, {"=XLOOKUP(5,B1:B3,A1:A3,\"x\",1)", "2"},
	{"=LOOKUP(2,A1:A3,B1:B3)", "5"}, {"=ROW(B7)", "7"}, {"=COLUMN(C1)", "3"}, {"=ROWS(A1:B3)", "3"}, {"=COLUMNS(A1:B3)", "2"},
	{"=ADDRESS(2,3)", "$C$2"}, {"=INDIRECT(\"B2\")", "5"},
	{"=PMT(0.05/12,360,200000)", "-1073.6432460242797"}, {"=FV(0.05,10,-100)", "1257.7892544231262"}, {"=PV(0.05,10,-100)", "772.1734929184818"},
	{"=NPER(0.05,-100,1000)", "14.206699082890461"}, {"=NPV(0.1,100,100)", "173.55371900826447"}, {"=SLN(1000,100,9)", "100"}, {"=DDB(1000,100,5,1)", "400"},
	{"=EFFECT(0.1,2)", "0.10250000000000004"}, {"=NOMINAL(0.1025,2)", "0.1"},
	{"=BIN2DEC(\"101\")", "5"}, {"=DEC2BIN(5)", "101"}, {"=DEC2HEX(255)", "FF"}, {"=HEX2DEC(\"FF\")", "255"}, {"=DEC2OCT(8)", "10"}, {"=OCT2DEC(\"10\")", "8"},
	{"=BITAND(6,3)", "2"}, {"=BITOR(6,3)", "7"}, {"=BITXOR(6,3)", "5"}, {"=BITLSHIFT(1,3)", "8"}, {"=BITRSHIFT(8,3)", "1"}, {"=DELTA(2,2)", "1"}, {"=GESTEP(1,2)", "0"},
}

func TestFunctionLibrary(t *testing.T) {
	g := grid(map[string]string{"A1": "1", "A2": "2", "A3": "3", "B1": "4", "B2": "5", "B3": "6", "D1": "a", "E1": "10", "D2": "b", "E2": "20"})
	for _, c := range fnCases {
		g.Cells["H1"] = &Cell{V: c[0]}
		got := NewEval(g).Cell("H1").Text()
		want := c[1]
		if got != want && !closeTo(got, want) {
			t.Errorf("%s = %q, want %q", c[0], got, want)
		}
	}
}

func closeTo(a, b string) bool {
	x, y := FromTyped(a), FromTyped(b)
	if x.K != 'n' || y.K != 'n' {
		return false
	}
	d := x.N - y.N
	if d < 0 {
		d = -d
	}
	return d < 1e-6*(1+absf(y.N))
}

func absf(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func TestFunctionCount(t *testing.T) {
	if n := len(FunctionNames()); n < 215 {
		t.Errorf("only %d functions", n)
	}
	for _, n := range FunctionNames() {
		if n != strings.ToUpper(n) {
			t.Errorf("%s is not upper case", n)
		}
	}
}

var fnCases2 = [][2]string{
	{"=ADD(1,2)", "3"}, {"=MINUS(5,2)", "3"}, {"=MULTIPLY(3,4)", "12"}, {"=DIVIDE(1,4)", "0.25"}, {"=POW(2,3)", "8"}, {"=EQ(1,1)", "TRUE"},
	{"=NE(1,2)", "TRUE"}, {"=GT(2,1)", "TRUE"}, {"=GTE(1,1)", "TRUE"}, {"=LT(1,2)", "TRUE"}, {"=LTE(2,1)", "FALSE"}, {"=UMINUS(2)", "-2"},
	{"=UPLUS(2)", "2"}, {"=UNARY_PERCENT(50)", "0.5"}, {"=ISBETWEEN(5,1,5,TRUE,FALSE)", "FALSE"}, {"=ISBETWEEN(3,1,5)", "TRUE"},
	{"=COT(1)", "0.6420926159343306"}, {"=CSC(1)", "1.1883951057781212"}, {"=SEC(0)", "1"}, {"=SECH(0)", "1"}, {"=COTH(1)", "1.3130352854993315"},
	{"=CSCH(1)", "0.8509181282393216"}, {"=ACOT(1)", "0.7853981633974483"}, {"=ACOTH(2)", "0.5493061443340549"}, {"=SQRTPI(1)", "1.7724538509055159"},
	{"=ERF(1)", "0.8427007929497149"}, {"=ERFC(1)", "0.15729920705028513"}, {"=GAMMALN(5)", "3.1780538303479458"}, {"=GAMMA(5)", "24"},
	{"=FACTDOUBLE(7)", "105"}, {"=CEILING.MATH(2.1)", "3"}, {"=FLOOR.MATH(2.9)", "2"}, {"=COMBINA(3,2)", "6"}, {"=PERMUTATIONA(3,2)", "9"},
	{"=MULTINOMIAL(2,3,4)", "1260"}, {"=BASE(255,16)", "FF"}, {"=DECIMAL(\"FF\",16)", "255"}, {"=SERIESSUM(2,0,1,A1:A3)", "17"},
	{"=BIN2HEX(\"1111\")", "F"}, {"=HEX2BIN(\"F\")", "1111"}, {"=OCT2HEX(\"17\")", "F"}, {"=BIN2OCT(\"1000\")", "10"},
	{"=AVEDEV(1,2,3,4)", "1"}, {"=DEVSQ(1,2,3,4)", "5"}, {"=SKEW(1,2,4,8)", "1.1376243669576886"}, {"=SKEW.P(1,2,4,8)", "0.6568077344996994"},
	{"=KURT(1,2,4,8,9)", "-2.6802653605307203"}, {"=TRIMMEAN(A1:A3,0.5)", "2"}, {"=AVERAGE.WEIGHTED(A1:A3,A1:A3)", "2.3333333333333335"},
	{"=COVAR(A1:A3,B1:B3)", "0.6666666666666666"}, {"=COVARIANCE.S(A1:A3,B1:B3)", "1"}, {"=FORECAST.LINEAR(4,B1:B3,A1:A3)", "7"},
	{"=STEYX(B1:B4,A1:A4)", "0"}, {"=STANDARDIZE(5,3,2)", "1"}, {"=VARA(1,2,3)", "1"}, {"=STDEVPA(2,4,4,4,5,5,7,9)", "2"},
	{"=MAXA(1,TRUE,\"x\")", "1"}, {"=MINA(1,2)", "1"}, {"=PERCENTRANK(A1:A3,2)", "0.5"}, {"=RANK.AVG(2,A1:A3)", "2"},
	{"=SUMX2MY2(A1:A3,B1:B3)", "-63"}, {"=SUMX2PY2(A1:A3,B1:B3)", "91"}, {"=SUMXMY2(A1:A3,B1:B3)", "27"},
	{"=FISHER(0.5)", "0.5493061443340548"}, {"=FISHERINV(0.5)", "0.46211715726000974"}, {"=PHI(0)", "0.3989422804014327"}, {"=GAUSS(1)", "0.3413447460685429"},
	{"=NORM.S.DIST(1.96,TRUE)", "0.9750021048517795"}, {"=NORMSDIST(0)", "0.5"}, {"=NORM.S.INV(0.975)", "1.959963984540054"}, {"=NORMSINV(0.5)", "0"},
	{"=NORM.DIST(110,100,15,TRUE)", "0.7475074624530771"}, {"=NORMDIST(100,100,15,FALSE)", "0.026596152026762182"}, {"=NORM.INV(0.5,10,2)", "10"},
	{"=LOGNORM.DIST(1,0,1,TRUE)", "0.5"}, {"=LOGNORMDIST(1)", "0.5"}, {"=LOGNORM.INV(0.5,0,1)", "1"}, {"=EXPON.DIST(1,1,TRUE)", "0.6321205588285577"},
	{"=POISSON.DIST(2,3,FALSE)", "0.22404180765538775"}, {"=POISSON(2,3,TRUE)", "0.42319008112684353"}, {"=BINOM.DIST(2,5,0.5,FALSE)", "0.3125"},
	{"=BINOMDIST(2,5,0.5,TRUE)", "0.5"}, {"=BINOM.INV(5,0.5,0.5)", "2"}, {"=WEIBULL.DIST(1,1,1,TRUE)", "0.6321205588285577"},
	{"=GAMMA.DIST(2,2,1,TRUE)", "0.5939941502901619"}, {"=GAMMA.INV(0.5939941502901619,2,1)", "2"}, {"=CHISQ.DIST(3,2,TRUE)", "0.7768698398515702"},
	{"=CHISQ.DIST.RT(3,2)", "0.22313016014842982"}, {"=CHISQ.INV(0.7768698398515702,2)", "3"}, {"=CHISQ.INV.RT(0.22313016014842982,2)", "3"},
	{"=T.DIST(1,10,TRUE)", "0.8295534338489701"}, {"=T.DIST.RT(1,10)", "0.17044656615102993"}, {"=T.DIST.2T(1,10)", "0.34089313230205986"},
	{"=T.INV(0.8295534338489701,10)", "1"}, {"=T.INV.2T(0.05,10)", "2.228138851986274"}, {"=F.DIST(1,5,5,TRUE)", "0.5"}, {"=F.DIST.RT(1,5,5)", "0.5"},
	{"=BETA.DIST(0.5,2,2,TRUE)", "0.5"}, {"=CONFIDENCE.NORM(0.05,2.5,50)", "0.6929519390069176"}, {"=Z.TEST(A1:A3,2,1)", "0.5"},
	{"=LEFTB(\"abc\",2)", "ab"}, {"=LENB(\"abc\")", "3"}, {"=ENCODEURL(\"a b&c\")", "a%20b%26c"}, {"=ISDATE(\"2024-03-05\")", "TRUE"},
	{"=ISFORMULA(H2)", "TRUE"}, {"=FORMULATEXT(H2)", "=1+1"}, {"=TO_TEXT(5)", "5"}, {"=TO_PURE_NUMBER(5)", "5"}, {"=EPOCHTODATE(86400)", "25570"},
	{"=SYD(1000,100,5,1)", "300"}, {"=RRI(2,100,121)", "0.1"}, {"=PDURATION(0.1,100,121)", "2"}, {"=ISPMT(0.1,1,3,300)", "-20"},
	{"=DOLLARDE(1.02,16)", "1.125"}, {"=DOLLARFR(1.125,16)", "1.02"}, {"=FVSCHEDULE(1,A1:A3)", "24"}, {"=DB(1000,100,5,1)", "369"},
	{"=MIRR(C1:C3,0.1,0.1)", "0.12249721603218244"}, {"=CUMIPMT(0.01,12,1000,1,1,0)", "-10"}, {"=CUMPRINC(0.01,12,1000,1,12,0)", "-1000"},
}

func TestFunctionLibrary2(t *testing.T) {
	g := grid(map[string]string{"A1": "1", "A2": "2", "A3": "3", "A4": "4", "B1": "4", "B2": "5", "B3": "6", "B4": "7", "C1": "-100", "C2": "60", "C3": "60", "H2": "=1+1"})
	for _, c := range fnCases2 {
		g.Cells["H1"] = &Cell{V: c[0]}
		got := NewEval(g).Cell("H1").Text()
		if got != c[1] && !closeTo(got, c[1]) {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

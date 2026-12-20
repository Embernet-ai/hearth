package sheets

import (
	"math/rand"
	"regexp"
	"strconv"
	"testing"
)

var (
	oNum  = regexp.MustCompile(`^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
	oTokN = regexp.MustCompile(`^([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?`)
	oRef  = regexp.MustCompile(`^(?i)\$?[A-Z]{1,3}\$?[0-9]{1,6}`)
	oName = regexp.MustCompile(`^(?i)[A-Z_][A-Z0-9_.]*`)
	oAddr = regexp.MustCompile(`^([A-Z]{1,3})([0-9]{1,6})$`)
)

// The hand scanners must agree with the regular expressions they replaced on every string tried.
func TestScannersAgreeWithRegexps(t *testing.T) {
	alpha := []byte("aAzZ09.eE+-$_ ()1:Q")
	rng := rand.New(rand.NewSource(7))
	try := func(s string) {
		if got, want := isNumber(s), oNum.MatchString(s); got != want {
			t.Fatalf("isNumber(%q)=%v want %v", s, got, want)
		}
		if got, want := scanNum(s), len(oTokN.FindString(s)); got != want {
			t.Fatalf("scanNum(%q)=%d want %d", s, got, want)
		}
		if got, want := scanRef(s), len(oRef.FindString(s)); got != want {
			t.Fatalf("scanRef(%q)=%d want %d", s, got, want)
		}
		if got, want := scanName(s), len(oName.FindString(s)); got != want {
			t.Fatalf("scanName(%q)=%d want %d", s, got, want)
		}
		r, c, ok := ParseAddr(s)
		m := oAddr.FindStringSubmatch(s)
		wantOK := m != nil
		if m != nil {
			wr, _ := strconv.Atoi(m[2])
			wantOK = wr >= 1
			if wantOK && (r != wr-1 || c != ColIndex(m[1])) {
				t.Fatalf("ParseAddr(%q)=%d,%d", s, r, c)
			}
		}
		if ok != wantOK {
			t.Fatalf("ParseAddr(%q) ok=%v want %v", s, ok, wantOK)
		}
	}
	for i := 0; i < 400000; i++ {
		b := make([]byte, rng.Intn(9))
		for j := range b {
			b[j] = alpha[rng.Intn(len(alpha))]
		}
		try(string(b))
	}
	for _, s := range []string{"A1", "AAA99999", "AAAA1", "A123456", "$A$1", "A$1", "$A1", "1.5e3", ".5", "5.", "1e", "1e+", "-.5", "ZZZ1", "A0", "", "$", "1.e2"} {
		try(s)
	}
}

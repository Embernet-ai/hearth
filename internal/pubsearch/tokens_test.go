package pubsearch

import (
	"reflect"
	"sync"
	"testing"
)

func TestTokens(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"Zero inbound ports", []string{"zero", "inbound", "ports"}},
		{"Café Ünïcode", []string{"cafe", "unicode"}},
		{"CODESYS, IEC 61131-3", []string{"codesys", "iec", "61131", "3"}},
		{"产品数据", []string{"产品", "品数", "数据"}},
		{"データ", []string{"デー", "ータ"}},
		{"नमस्ते दुनिया", []string{"नमस्ते", "दुनिया"}},
		{"Ελληνικά άλφα", []string{"ελληνικα", "αλφα"}},
		{"한국어 검색", []string{"한국", "국어", "검색"}},
		{"أمان الشبكة", []string{"أمان", "الشبكة"}},
		{"HotLoop 数", []string{"hotloop", "数"}},
		{"", nil},
	}
	for _, c := range cases {
		got := Tokens(c.in)
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Tokens(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTokensAreSafeToCallFromManyGoroutines(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if got := Tokens("Café Ünïcode Ελληνικά"); len(got) != 3 || got[0] != "cafe" {
					t.Errorf("Tokens under load = %q", got)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestQuery(t *testing.T) {
	if got := Query("zero inbo"); got != "'zero' & 'inbo':*" {
		t.Errorf("Query = %q", got)
	}
	if got := Query("'; DROP TABLE x; --"); got != "'drop' & 'table' & 'x':*" {
		t.Errorf("Query must carry no syntax, got %q", got)
	}
	if got := Query("   !!! "); got != "" {
		t.Errorf("Query of punctuation = %q, want empty", got)
	}
}

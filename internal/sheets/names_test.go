package sheets

import (
	"os"
	"strings"
	"testing"
)

// TestGoogleList writes which of Google's published functions the engine has, when HEARTH_GOOGLE_LIST names the list.
func TestGoogleList(t *testing.T) {
	p := os.Getenv("HEARTH_GOOGLE_LIST")
	if p == "" {
		t.Skip("no list")
	}
	b, _ := os.ReadFile(p)
	have := map[string]bool{}
	for _, n := range FunctionNames() {
		have[n] = true
	}
	var miss []string
	h := 0
	for _, n := range strings.Fields(string(b)) {
		if have[n] {
			h++
		} else {
			miss = append(miss, n)
		}
	}
	t.Logf("have %d, missing %d: %s", h, len(miss), strings.Join(miss, " "))
}

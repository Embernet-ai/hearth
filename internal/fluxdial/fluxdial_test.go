package fluxdial

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckIdentity(t *testing.T) {
	for name, tc := range map[string]struct {
		in      string
		wantErr string
	}{
		"empty":  {"", "empty"},
		"json":   {`{"ztAPI":"x"}`, ""},
		"jwt":    {"aaa.bbb.ccc", "enrollment token"},
		"random": {"hello world", "not an enrolled"},
	} {
		err := checkIdentity([]byte(tc.in))
		if tc.wantErr == "" && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: got %v, want %q", name, err, tc.wantErr)
		}
	}
}

func TestNewRefusesBadInput(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "none.json"), "svc"); err == nil {
		t.Error("a missing identity file must fail")
	}
	p := filepath.Join(t.TempDir(), "id.json")
	_ = os.WriteFile(p, []byte("aaa.bbb.ccc"), 0o600)
	if _, err := New(p, "svc"); err == nil || !strings.Contains(err.Error(), "enrollment token") {
		t.Errorf("a token must be refused plainly, got %v", err)
	}
	if _, err := New(p, " "); err == nil {
		t.Error("an empty service name must fail")
	}
}

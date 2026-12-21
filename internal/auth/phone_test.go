package auth

import "testing"

func TestTidyPhone(t *testing.T) {
	good := map[string]string{
		"":                       "",
		"  ":                     "",
		"+1 (216) 555-0100":      "+1 (216) 555-0100",
		"216.555.0100":           "216.555.0100",
		"  216   555  0100 x22 ": "216 555 0100 x22",
	}
	for in, want := range good {
		got, err := TidyPhone(in)
		if err != nil || got != want {
			t.Errorf("TidyPhone(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"call me", "12345", "+1 216 555 0100 <script>", "1+2165550100", "123456789012345678901234567890123"} {
		if _, err := TidyPhone(in); err == nil {
			t.Errorf("TidyPhone(%q) was accepted", in)
		}
	}
}

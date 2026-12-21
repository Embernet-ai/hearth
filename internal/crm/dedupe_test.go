package crm

import "testing"

func TestPlaceholderNamesAreNotKeys(t *testing.T) {
	for _, n := range []string{"", "(no name)", "LinkedIn Lead (no name in HubSpot)", "Info", "marketing", "Stealth", "unknown", "Single"} {
		if k := personKey(n); k != "" {
			t.Errorf("personKey(%q) = %q, want no key", n, k)
		}
	}
	if personKey("Dana Whitfield") == "" || personKey("dana  whitfield") != personKey("Dana Whitfield") {
		t.Error("a full name must be a key, whatever its case or spacing")
	}
	if personKey("Alex Nelson Alex Nelson") != personKey("Alex Nelson") {
		t.Error("a name typed twice is the same name")
	}
}

func TestCompatibleNames(t *testing.T) {
	yes := [][2]string{
		{"Nick Schubert", "Nicholas Schubert"},
		{"Bill (Dibby) Caputo", "Bill Caputo"},
		{"Dana Whitfield", "dana whitfield"},
		{"Mike La Rosa", "Michael La Rosa"},
		{"Jon Q Smith", "Jon Smith"},
	}
	no := [][2]string{
		{"Etienne Borm Jr", "Etienne Borm Sr"},
		{"Javier Rodriguez", "Matt Dailey"},
		{"Tim Ryder", "Daylin Ryder"},
		{"Info", "Info"},
		{"Chris", "Chris"},
	}
	for _, p := range yes {
		if !compatibleNames(p[0], p[1]) {
			t.Errorf("%q and %q should be one person", p[0], p[1])
		}
	}
	for _, p := range no {
		if compatibleNames(p[0], p[1]) {
			t.Errorf("%q and %q should not be one person", p[0], p[1])
		}
	}
}

func TestCompanyKeyIgnoresFormAndPlaceholders(t *testing.T) {
	if companyKey("Columbus McKinnon, Inc.") != companyKey("columbus mckinnon") {
		t.Error("Inc and punctuation must not make a firm different")
	}
	if companyKey("Acme") == companyKey("Acme Robotics") {
		t.Error("different names must not match")
	}
	for _, n := range []string{"Stealth", "(no name)", "", "Self-employed"} {
		if companyKey(n) != "" {
			t.Errorf("companyKey(%q) must be empty", n)
		}
	}
}

func TestMailDomainSkipsWebmail(t *testing.T) {
	if mailDomain("a@gmail.com") != "" || mailDomain("a@acme.com") != "acme.com" || mailDomain("none") != "" {
		t.Error("mailDomain")
	}
}

package mapping

import "testing"

// The six numbers that stopped the hourly CRM sync on 2026-12-02 (EmberOps answered 417 InvalidPhoneNumberError), and the
// ordinary ones that must go through as typed.
func TestOpsPhoneGivesEmberOpsOneNumberItAccepts(t *testing.T) {
	for in, want := range map[string]string{
		`+526622895500\\\\\\;5215`:    "+526622895500",
		"804-965-1020 x1628":          "804-965-1020",
		"M:  2246783463":              "2246783463",
		"859-986-2359;2198":           "859-986-2359",
		"W:  8662516404,  6082037482": "8662516404",
		"1-800-473-6879;3469437":      "1-800-473-6879",
		"+1 2144576402":               "+1 2144576402",
		"(614) 438-4796":              "(614) 438-4796",
		"'+1 4196027750":              "+1 4196027750",
		"":                            "",
		"call the front desk":         "",
		"123456789012345678901234":    "",
	} {
		if got := OpsPhone(in); got != want {
			t.Errorf("OpsPhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestContactDocSendsOnlyAPhoneEmberOpsAccepts(t *testing.T) {
	d := TZ{}.ContactDoc(Rec{"id": "c1", "name": "Rame Burgueno", "phone": `+526622895500\;5215`})
	ph, _ := d["phone_nos"].([]any)
	if len(ph) != 1 || ph[0].(Doc)["phone"] != "+526622895500" {
		t.Fatalf("phone_nos = %v", d["phone_nos"])
	}
	d = TZ{}.ContactDoc(Rec{"id": "c2", "name": "No Number", "phone": "ask reception"})
	if v, ok := d["phone_nos"]; ok {
		if l, _ := v.([]any); len(l) != 0 {
			t.Fatalf("a text with no number was sent: %v", v)
		}
	}
}

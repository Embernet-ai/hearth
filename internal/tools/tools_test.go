package tools

import "testing"

func TestParseReadsCardsAndRefusesMistakes(t *testing.T) {
	got, err := Parse(`[{"name":"Ops","description":"Orders","href":"https://ops.example"},{"name":"Vord","description":"Account","href":"https://vord.example","note":"Sign in with Vord"}]`)
	if err != nil || len(got) != 2 || got[1].Note != "Sign in with Vord" {
		t.Fatalf("Parse = %+v, %v", got, err)
	}
	if got, err := Parse("  "); err != nil || got != nil {
		t.Errorf("empty config = %v, %v, want no tools and no error", got, err)
	}
	for name, raw := range map[string]string{
		"not a list": `{"name":"x"}`,
		"no name":    `[{"name":" ","href":"https://a.example"}]`,
		"bad scheme": `[{"name":"a","href":"javascript:alert(1)"}]`,
		"no host":    `[{"name":"a","href":"https://"}]`,
		"no address": `[{"name":"a"}]`,
	} {
		if _, err := Parse(raw); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestWithPhoneAddsTheRungCard(t *testing.T) {
	cards, _ := Parse(`[{"name":"Ops","description":"Orders","href":"https://ops.example"}]`)
	got, err := WithPhone(cards, " https://phone.example/ ")
	if err != nil || len(got) != 2 || got[1].Name != "Rung" || got[1].Href != "https://phone.example/" {
		t.Fatalf("WithPhone = %+v, %v", got, err)
	}
	if got, err := WithPhone(nil, ""); err != nil || got != nil {
		t.Errorf("no phone address = %v, %v, want the cards untouched", got, err)
	}
	// A card the installation already worded for that address is kept, not doubled.
	own, _ := Parse(`[{"name":"Phone","description":"Our phone","href":"https://phone.example"}]`)
	if got, _ := WithPhone(own, "https://phone.example"); len(got) != 1 || got[0].Name != "Phone" {
		t.Errorf("own card = %+v, want it kept alone", got)
	}
	if _, err := WithPhone(nil, "javascript:alert(1)"); err == nil {
		t.Error("a bad address must be refused at startup")
	}
	if PhoneBase(" https://phone.example/ ") != "https://phone.example" {
		t.Error("PhoneBase should trim the slash")
	}
}

func TestParseKeepsTheCategory(t *testing.T) {
	got, err := Parse(`[{"name":"Ops","description":"Orders","href":"https://ops.example","category":"Run the plant floor"}]`)
	if err != nil || len(got) != 1 || got[0].Category != "Run the plant floor" {
		t.Fatalf("Parse = %+v, %v", got, err)
	}
}

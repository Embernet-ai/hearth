package auth

import (
	"encoding/json"
	"testing"
)

// The required Organization is read from the token's organization claim: Keycloak writes it as an object keyed by alias, and a list of aliases
// is accepted too. A person outside the Organization, or a token with no claim at all, is refused, and no required Organization is no check.
func TestTheOrganizationClaimMustNameTheRequiredOrganization(t *testing.T) {
	cases := []struct {
		name     string
		required string
		claim    string
		ok       bool
	}{
		{"object with the alias", "acme", `{"acme":{"id":"o1"}}`, true},
		{"object among several", "acme", `{"globex":{},"acme":{}}`, true},
		{"list with the alias", "acme", `["acme"]`, true},
		{"another organization", "acme", `{"globex":{}}`, false},
		{"another organization in a list", "acme", `["globex"]`, false},
		{"no claim", "acme", ``, false},
		{"null claim", "acme", `null`, false},
		{"a claim of the wrong shape", "acme", `"acme"`, false},
		{"an alias that only contains the name", "acme", `{"acme-two":{}}`, false},
		{"nothing required, no claim", "", ``, true},
		{"nothing required, another organization", "", `{"globex":{}}`, true},
	}
	for _, c := range cases {
		var raw json.RawMessage
		if c.claim != "" {
			raw = json.RawMessage(c.claim)
		}
		if err := checkOrganization(c.required, raw); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
	}
}

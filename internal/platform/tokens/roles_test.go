package tokens

import (
	"encoding/json"
	"testing"
)

// Every place the browser sign-in accepts a role is a place a token's role is accepted too, and a token with none is refused. Halyard's
// Vord sign-in and the MCP endpoint ask HasRole, and the sign-in asks HeldValues, so they cannot disagree about who is staff.
func TestHasRoleReadsEveryPlaceTheWebDoorReads(t *testing.T) {
	cases := map[string]struct {
		claims string
		want   bool
	}{
		"a realm role":              {`{"realm_access":{"roles":["fireball-staff"]}}`, true},
		"a hearth client role":      {`{"resource_access":{"hearth":{"roles":["fireball-staff"]}}}`, true},
		"another client's role":     {`{"resource_access":{"other":{"roles":["fireball-staff"]}}}`, true},
		"a group path":              {`{"groups":["/Fireball/fireball-staff"]}`, true},
		"the whole group name":      {`{"groups":["fireball-staff"]}`, true},
		"a plain roles claim":       {`{"roles":["fireball-staff"]}`, true},
		"capital letters":           {`{"realm_access":{"roles":["Fireball-Staff"]}}`, true},
		"none at all":               {`{}`, false},
		"a different role":          {`{"realm_access":{"roles":["fireball-sales"]},"resource_access":{"hearth":{"roles":["viewer"]}},"groups":["/Fireball/sales"]}`, false},
		"a role that only contains": {`{"realm_access":{"roles":["fireball-staff-emeritus"]}}`, false},
	}
	for name, c := range cases {
		var claims Claims
		if err := json.Unmarshal([]byte(c.claims), &claims); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := claims.HasRole("fireball-staff"); got != c.want {
			t.Errorf("%s: HasRole = %v, want %v", name, got, c.want)
		}
		if got := HeldValues(claims.RealmAccess.Roles, claims.ResourceAccess, claims.Groups, claims.Roles)["fireball-staff"]; got != c.want {
			t.Errorf("%s: HeldValues = %v, want %v", name, got, c.want)
		}
	}
	if !(Claims{}).HasRole("") {
		t.Error("an empty role asks for nothing")
	}
}

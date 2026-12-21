package auth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
)

// A signed search from the University's host acts as the named person with the identity a session would give: a contractor stays narrowed, an
// ordinary person is not, and a suspended person is not found at all, so they cannot be searched for.
func TestActAsGivesASessionsIdentityAndRefusesASuspendedPerson(t *testing.T) {
	db := freshInstall(t)
	ctx := context.Background()
	svc := auth.New(db, authz.New(db), false)
	owner, err := svc.Setup(ctx, "Fireball", "Pat", "owner@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	var orgID string
	if err := db.QueryRow(ctx, `SELECT id::text FROM orgs LIMIT 1`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `SELECT audit_purge_org($1)`, orgID) })
	add := func(name, email string) string {
		id, err := svc.AddPerson(ctx, orgID, owner, name, email, "a-long-enough-password")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	contractor, plain, gone := add("Carol", "carol@example.com"), add("Ana", "ana@example.com"), add("Gus", "gus@example.com")
	if err := svc.SetContractor(ctx, orgID, owner, contractor, true); err != nil {
		t.Fatal(err)
	}
	as := func(email string) *auth.Identity {
		t.Helper()
		o, p, err := svc.PrincipalByEmail(ctx, email)
		if err != nil {
			t.Fatalf("%s: %v", email, err)
		}
		c, err := svc.ActAs(ctx, o, p)
		if err != nil {
			t.Fatal(err)
		}
		return auth.From(c)
	}
	if id := as("carol@example.com"); id == nil || !id.Contractor || id.PrincipalID != contractor {
		t.Errorf("a contractor is not narrowed: %+v", id)
	}
	if id := as("ana@example.com"); id == nil || id.Contractor || id.PrincipalID != plain {
		t.Errorf("an ordinary person came out wrong: %+v", id)
	}
	if err := svc.SetPersonStatus(ctx, orgID, owner, gone, "suspended"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PrincipalByEmail(ctx, "gus@example.com"); !errors.Is(err, auth.ErrNoPerson) {
		t.Errorf("a suspended person was found: %v", err)
	}
}

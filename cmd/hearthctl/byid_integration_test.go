package main

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// A proof person's sign-in email is gone once their account is deleted, so the email finder cannot name them, but the id still does:
// -unmanage, -leave and a capability revoke take the id, and find a suspended person. A grant (an active person is needed) still refuses one,
// and an id from another org is never taken.
func TestByEmailOrIDFindsASuspendedPersonByIDAndNobodyFromAnotherOrg(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	defer pools.Close()
	orgA, orgB, gone, live := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, o := range []string{orgA, orgB} {
		if _, err := pools.Web.Exec(ctx, `INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'byid')`, o, "byid-"+o[:8]); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, o := range []string{orgA, orgB} {
			_, _ = pools.Web.Exec(ctx, `DELETE FROM principals WHERE org_id=$1`, o)
			_, _ = pools.Web.Exec(ctx, `DELETE FROM orgs WHERE id=$1`, o)
		}
	})
	if _, err := pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name, status) VALUES ($1,$2,'user','Gone','suspended'), ($3,$2,'user','Live','active')`, gone, orgA, live); err != nil {
		t.Fatal(err)
	}
	any, act := byEmailOrID(personByEmailAnyStatus, false), byEmailOrID(personByEmail, true)
	if id, err := any(ctx, pools.Web, orgA, gone); err != nil || id != gone {
		t.Errorf("a suspended person by id: %q %v", id, err)
	}
	if _, err := act(ctx, pools.Web, orgA, gone); err == nil {
		t.Error("a grant found a suspended person")
	}
	if id, err := act(ctx, pools.Web, orgA, live); err != nil || id != live {
		t.Errorf("an active person by id: %q %v", id, err)
	}
	if _, err := any(ctx, pools.Web, orgB, gone); err == nil {
		t.Error("an id from another org was taken")
	}
	if _, err := any(ctx, pools.Web, orgA, uuid.NewString()); err == nil {
		t.Error("an id that is nobody was taken")
	}
}

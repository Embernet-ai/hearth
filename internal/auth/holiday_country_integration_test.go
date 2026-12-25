package auth_test

// The country a person is based in, set by an admin, against a real Postgres.

import (
	"context"
	"errors"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
)

func TestHolidayCountryIsSetByAnAdminAndOnlyToAWorkCountry(t *testing.T) {
	db := freshInstall(t)
	ctx := context.Background()
	svc := auth.New(db, authz.New(db), false)
	owner, err := svc.Setup(ctx, "Fireball", "Pat", "owner@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	var orgID string
	if err := db.QueryRow(ctx, `SELECT id::text FROM orgs LIMIT 1`).Scan(&orgID); err != nil {
		t.Fatalf("read org: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `SELECT audit_purge_org($1)`, orgID) })
	who, err := svc.AddPerson(ctx, orgID, owner, "Lucas", "lucas@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatalf("add person: %v", err)
	}
	if c, _ := svc.HolidayCountry(ctx, orgID, who); c != "" {
		t.Fatalf("a new person has no country, got %q", c)
	}
	if err := svc.SetHolidayCountry(ctx, orgID, owner, who, "ar"); err != nil {
		t.Fatalf("set AR: %v", err)
	}
	if c, _ := svc.HolidayCountry(ctx, orgID, who); c != "AR" {
		t.Errorf("country = %q, want AR", c)
	}
	// Chile and Bolivia are calendars to look at, not places somebody works from
	for _, c := range []string{"CL", "BO", "FR"} {
		if err := svc.SetHolidayCountry(ctx, orgID, owner, who, c); !errors.Is(err, auth.ErrHolidayCountry) {
			t.Errorf("%s: err = %v, want ErrHolidayCountry", c, err)
		}
	}
	// somebody who is not an admin cannot set it, not even their own
	if err := svc.SetHolidayCountry(ctx, orgID, who, who, "US"); !errors.Is(err, auth.ErrNotOwner) {
		t.Errorf("a member set a country: %v", err)
	}
	if err := svc.SetHolidayCountry(ctx, orgID, owner, who, ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if c, _ := svc.HolidayCountry(ctx, orgID, who); c != "" {
		t.Errorf("cleared country = %q", c)
	}
}

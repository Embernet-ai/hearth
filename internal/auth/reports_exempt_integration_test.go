package auth_test

// A daily report exemption that ends on its own date, against a real Postgres.

import (
	"context"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
)

func TestReportsExemptEndsOnItsDate(t *testing.T) {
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

	day := func(s string) time.Time {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	check := func(label, d string, want bool) {
		t.Helper()
		got, err := svc.ReportsExempt(ctx, orgID, who, day(d))
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if got != want {
			t.Errorf("%s: exempt on %s = %v, want %v", label, d, got, want)
		}
	}

	check("not set", "2026-12-22", false)
	if err := svc.SetReportsExempt(ctx, orgID, owner, who, true, ""); err != nil {
		t.Fatalf("exempt with no date: %v", err)
	}
	check("no date", "2026-12-22", true)
	check("no date", "2040-01-01", true)

	if err := svc.SetReportsExempt(ctx, orgID, owner, who, true, "2027-01-04"); err != nil {
		t.Fatalf("exempt until: %v", err)
	}
	check("until", "2027-01-03", true)
	check("until", "2027-01-04", false)
	check("until", "2027-01-05", false)

	if err := svc.SetReportsExempt(ctx, orgID, owner, who, true, "next week"); err != auth.ErrExemptUntil {
		t.Errorf("bad date error = %v, want ErrExemptUntil", err)
	}
}

package auth

// Guest access: somebody from outside the company signs in through the identity provider with the guest role and
// sees only what was shared with them. A guest is never staff, never joins the organisation's default access, and an
// outsider with no shares sees nothing at all.

import (
	"context"
	"errors"
	"testing"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

func guestRP(f *oidcFx) *OIDC {
	return f.rp(OIDCConfig{
		Issuer: f.idp.srv.URL, AllowedDomains: []string{"fireball.test"}, RequiredRoles: []string{"fireball-staff"},
		GuestRoles: []string{"hearth-guest"}, GuestDomains: []string{"cardinal.test"},
	})
}

func (f *oidcFx) idClaims(sub, email string, roles ...string) map[string]any {
	return f.idp.base(f.idp.srv.URL, f.client, sub, map[string]any{
		"email": email, "email_verified": true, "name": sub,
		"realm_access": map[string]any{"roles": roles},
	})
}

func (f *oidcFx) principalOf(sub string) (id string, guest, contractor bool) {
	f.t.Helper()
	err := f.db.QueryRow(context.Background(), `SELECT p.id::text, p.guest, p.contractor FROM user_identities ui
		JOIN principals p ON p.id = ui.principal_id WHERE ui.subject = $1`, sub).Scan(&id, &guest, &contractor)
	if err != nil {
		f.t.Fatalf("no principal for %s: %v", sub, err)
	}
	return id, guest, contractor
}

func TestAFirstGuestSignInMakesAGuestAndNeverStaff(t *testing.T) {
	f := newOIDCFx(t, false)
	o := guestRP(f)

	if err := f.signIn(o, f.idClaims("anand", "anand@cardinal.test", "hearth-guest")); err != nil {
		t.Fatalf("a guest with the guest role at a guest domain was refused: %v", err)
	}
	gid, guest, contractor := f.principalOf("anand")
	if !guest || !contractor {
		t.Errorf("a first guest sign-in made guest=%v contractor=%v, want both", guest, contractor)
	}
	if len(f.capsOf(gid)) != 0 {
		t.Errorf("a guest holds capabilities: %v", f.capsOf(gid))
	}

	// The guest holds no org-wide subject; staff does.
	az := authz.New(f.db)
	gs, err := az.SubjectsFor(context.Background(), f.org, gid)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range gs {
		if s.Kind == core.SubjectOrg || s.Kind == core.SubjectSuper {
			t.Errorf("a guest holds the %s subject", s.Kind)
		}
	}
	if err := f.signIn(o, f.idClaims("staffer", "pat@fireball.test", "fireball-staff")); err != nil {
		t.Fatalf("staff was refused: %v", err)
	}
	sid, sGuest, sContractor := f.principalOf("staffer")
	if sGuest || sContractor {
		t.Errorf("staff became guest=%v contractor=%v", sGuest, sContractor)
	}
	ss, _ := az.SubjectsFor(context.Background(), f.org, sid)
	hasOrg := false
	for _, s := range ss {
		if s.Kind == core.SubjectOrg {
			hasOrg = true
		}
	}
	if !hasOrg {
		t.Error("staff lost the org subject")
	}

	// A guest sign-in again is the same guest, not a second account.
	if err := f.signIn(o, f.idClaims("anand", "anand@cardinal.test", "hearth-guest")); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = f.db.QueryRow(context.Background(), `SELECT count(*) FROM principals WHERE guest`).Scan(&n)
	if n != 1 {
		t.Errorf("%d guest principals after two sign-ins, want 1", n)
	}
}

func TestOnlyTheRightRoleAtTheRightDomainGetsInAsAGuest(t *testing.T) {
	f := newOIDCFx(t, false)
	o := guestRP(f)
	for name, c := range map[string]map[string]any{
		"guest role at a staff-less other domain": f.idClaims("g1", "x@elsewhere.test", "hearth-guest"),
		"right domain, no role":                   f.idClaims("g2", "x@cardinal.test"),
		"right domain, wrong role":                f.idClaims("g3", "x@cardinal.test", "something-else"),
		"staff role at the guest domain":          f.idClaims("g4", "x@cardinal.test", "fireball-staff"),
	} {
		if err := f.signIn(o, c); err == nil {
			t.Errorf("%s signed in", name)
		}
	}
	var n int
	_ = f.db.QueryRow(context.Background(), `SELECT count(*) FROM user_identities`).Scan(&n)
	if n != 0 {
		t.Errorf("%d identities were linked by refused sign-ins", n)
	}
	// Guests are off with no guest domain, whatever role the token holds.
	off := f.rp(OIDCConfig{Issuer: f.idp.srv.URL, AllowedDomains: []string{"fireball.test"}, RequiredRoles: []string{"fireball-staff"}, GuestRoles: []string{"hearth-guest"}})
	if err := f.signIn(off, f.idClaims("g5", "x@cardinal.test", "hearth-guest")); err == nil {
		t.Error("a guest signed in with no guest domain configured")
	}
}

func TestTheGuestDoorNeverOpensAStaffAccount(t *testing.T) {
	f := newOIDCFx(t, false)
	o := guestRP(f)
	if err := f.signIn(o, f.idClaims("colleague", "col@fireball.test", "fireball-staff")); err != nil {
		t.Fatal(err)
	}
	// The same identity, now presenting only the guest role at a guest address: refused, not signed in as staff.
	if err := f.signIn(o, f.idClaims("colleague", "col@cardinal.test", "hearth-guest")); err == nil {
		t.Error("a staff identity signed in through the guest door")
	}
	// A local account that belongs to the company is never adopted by a guest with the same address.
	if _, err := f.svc.AddPerson(context.Background(), f.org, f.owner, "Local Lou", "lou@cardinal.test", "a-long-enough-password"); err != nil {
		t.Fatal(err)
	}
	if err := f.signIn(o, f.idClaims("lou", "lou@cardinal.test", "hearth-guest")); err == nil {
		t.Error("a guest adopted a company account by address")
	}
	// A guest is never resolved for the assistant or a token.
	if err := f.signIn(o, f.idClaims("anand", "anand@cardinal.test", "hearth-guest")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.svc.ResolveFederated(context.Background(), f.idp.srv.URL, "anand"); !errors.Is(err, ErrNotBound) {
		t.Errorf("a guest was resolved for a bearer token: %v", err)
	}
	// And a guest stays a guest: the people page cannot clear it.
	gid, _, _ := f.principalOf("anand")
	if err := f.svc.SetContractor(context.Background(), f.org, f.owner, gid, false); !errors.Is(err, ErrIsGuest) {
		t.Errorf("a guest was made an ordinary account: %v", err)
	}
}

func TestAGuestSeesOnlyWhatWasSharedWithThemAndAnOutsiderSeesNothing(t *testing.T) {
	f := newOIDCFx(t, false)
	o := guestRP(f)
	ctx := context.Background()
	for sub, email := range map[string]string{"anand": "anand@cardinal.test", "raghav": "raghav@cardinal.test"} {
		if err := f.signIn(o, f.idClaims(sub, email, "hearth-guest")); err != nil {
			t.Fatal(err)
		}
	}
	anand, _, _ := f.principalOf("anand")
	raghav, _, _ := f.principalOf("raghav")
	az := authz.New(f.db)
	ds := docs.New(f.db, az)
	subj := func(id string) core.Subjects {
		s, err := az.SubjectsFor(ctx, f.org, id)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`, `DELETE FROM entity_links WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM task_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`} {
			_, _ = f.db.Exec(c, q, f.org)
		}
	})
	owner := subj(f.owner)
	// Work orders, so the member half of this test is about sharing and not about the task rule; the guest half runs on a task below.
	mk := func(title string) *docs.Document {
		kind := docs.KindWorkOrder
		if title == "Shared with Anand" {
			kind = docs.KindTask // a guest reaches a task shared with them by name, whoever it is assigned to
		}
		d, err := ds.Create(ctx, f.org, owner, docs.CreateParams{Kind: kind, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	shared, orgWide, private := mk("Shared with Anand"), mk("Shared with everybody here"), mk("Internal only")
	if err := ds.Share(ctx, f.org, owner, shared.ID, core.Subject{Kind: core.SubjectPrincipal, ID: anand}, core.AccessView, f.owner); err != nil {
		t.Fatal(err)
	}
	if err := ds.Share(ctx, f.org, owner, orgWide.ID, core.Subject{Kind: core.SubjectOrg, ID: f.org}, core.AccessView, f.owner); err != nil {
		t.Fatal(err)
	}

	titles := func(who string) map[string]bool {
		rows, err := ds.Search(ctx, f.org, subj(who), docs.Query{})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, r := range rows {
			out[r.Title] = true
		}
		list, err := ds.List(ctx, f.org, subj(who), docs.ListParams{})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range list {
			if !out[d.Title] {
				t.Errorf("%s: the list shows %q, the search does not", who, d.Title)
			}
		}
		return out
	}
	if got := titles(anand); len(got) != 1 || !got["Shared with Anand"] {
		t.Errorf("a guest sees %v, want only what was shared with them", got)
	}
	if got := titles(raghav); len(got) != 0 {
		t.Errorf("an outsider guest with no shares sees %v, want nothing (not even what is shared with the organisation)", got)
	}
	// What an ordinary member sees is unchanged: the organisation-wide one, and not the private one.
	member := guestMember(t, f)
	if got := titles(member); !got["Shared with everybody here"] || got["Internal only"] || got["Shared with Anand"] {
		t.Errorf("an ordinary member sees %v", got)
	}
	for _, id := range []string{private.ID, orgWide.ID, shared.ID} {
		if _, err := ds.Get(ctx, f.org, subj(raghav), id); err == nil {
			t.Errorf("an outsider opened %s", id)
		}
	}
	if _, err := ds.Get(ctx, f.org, subj(anand), private.ID); err == nil {
		t.Error("a guest opened a private document")
	}
	if _, err := ds.Get(ctx, f.org, subj(anand), shared.ID); err != nil {
		t.Errorf("a guest could not open what was shared with them: %v", err)
	}
}

func guestMember(t *testing.T, f *oidcFx) string {
	t.Helper()
	id, err := f.svc.AddPerson(context.Background(), f.org, f.owner, "Member Mo", "mo@fireball.test", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

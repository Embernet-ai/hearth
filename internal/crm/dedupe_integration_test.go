package crm_test

// Finding and merging duplicates the way the live data has them: many records in one group, a person who matches by address and by
// phone, a switchboard shared by different people, and placeholder names. Fails against the code before the dedupe fix.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
)

func TestDuplicatesIgnorePlaceholdersAndSwitchboardsAndGroupOverlaps(t *testing.T) {
	f := setup(t)
	f.deskCleanup(t)
	f.salesTeam(t)
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)
	mk := func(c crm.Contact) *crm.Contact {
		t.Helper()
		c.AllowDuplicate = true
		made, err := f.svc.CreateContact(ctx, f.org, alice, c)
		if err != nil {
			t.Fatalf("create %s: %v", c.Name, err)
		}
		f.svc.Share(ctx, f.org, alice, made.Ref())
		return made
	}
	// 60 imports that all came in with no name: nobody's duplicate of anybody.
	for i := 0; i < 60; i++ {
		mk(crm.Contact{Name: "(no name)", Email: fmt.Sprintf("lead%d@leads.example", i)})
	}
	// A shared switchboard: four different people, one number.
	for i, n := range []string{"Pat Lane", "Rae Cook", "Sol Marsh", "Ivy Bell"} {
		mk(crm.Contact{Name: n, Email: fmt.Sprintf("p%d@board.example", i), Phone: "+1 216 555 0100"})
	}
	// One person three times: two by name and number, a third by the address that is the first one's extra address.
	a := mk(crm.Contact{Name: "Nicholas Schubert", Email: "nick@sch.example", Phone: "+1 330 555 0111"})
	b := mk(crm.Contact{Name: "Nick Schubert", Email: "n.schubert@sch2.example", Phone: "(330) 555-0111"})
	c := mk(crm.Contact{Name: "N. Schubert", Email: "nick.s@other.example"})
	if _, err := f.pools.Web.Exec(ctx, `UPDATE contacts SET extra_emails = ARRAY['nick.s@other.example'] WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	// Etienne Borm Jr and Sr share a number and are two people.
	mk(crm.Contact{Name: "Etienne Borm Jr", Email: "j@borm.example", Phone: "+1 519 555 0199"})
	mk(crm.Contact{Name: "Etienne Borm Sr", Email: "s@borm.example", Phone: "+1 519 555 0199"})

	groups, err := f.svc.Duplicates(ctx, f.org, bob, core.EntityContact)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		var got []string
		for _, g := range groups {
			var n []string
			for _, r := range g.Records {
				n = append(n, r.Name)
			}
			got = append(got, g.Reason+": "+strings.Join(n, ", "))
		}
		t.Fatalf("groups = %d %v, want only the one person found three ways", len(groups), got)
	}
	ids := map[string]bool{}
	for _, r := range groups[0].Records {
		ids[r.ID] = true
	}
	if len(ids) != 3 || !ids[a.ID] || !ids[b.ID] || !ids[c.ID] {
		t.Errorf("group = %+v, want the three Schuberts in one group", groups[0].Records)
	}
	if groups[0].Records[0].ID != a.ID {
		t.Errorf("first record is %s, want the most complete one (%s) to be offered as the one to keep", groups[0].Records[0].Name, a.Name)
	}
}

func TestMergeFoldsMoreThanTwentyAndSurvivesAStalePage(t *testing.T) {
	f := setup(t)
	f.deskCleanup(t)
	f.salesTeam(t)
	t.Cleanup(func() { _, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM crm_merges WHERE org_id=$1`, f.org) })
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)
	co, _ := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "Bulk Co", Kind: crm.KindProspect})
	f.svc.Share(ctx, f.org, alice, co.Ref())
	var ids []string
	var keep *crm.Contact
	for i := 0; i < 45; i++ {
		c, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{AllowDuplicate: true, Name: "Ola Bulk", Email: fmt.Sprintf("ola%d@bulk.example", i), CompanyID: &co.ID})
		if err != nil {
			t.Fatal(err)
		}
		f.svc.Share(ctx, f.org, alice, c.Ref())
		if i == 0 {
			keep = c
			continue
		}
		ids = append(ids, c.ID)
		f.svc.AddActivity(ctx, f.org, alice, crm.Activity{Kind: crm.ActNote, Body: fmt.Sprintf("note %d", i), Targets: []core.Ref{c.Ref()}})
	}
	// A custom field and list membership on a loser, an external reference, and mail filed against it.
	loser := ids[0]
	var def string
	if err := f.pools.Web.QueryRow(ctx, `INSERT INTO property_defs (id, org_id, key, display_name, data_type, applies_to)
		VALUES (gen_random_uuid(), $1, 'notify_lists', 'Lists', 'text', ARRAY['contact']) ON CONFLICT (org_id, key) DO UPDATE SET key = 'notify_lists' RETURNING id::text`, f.org).Scan(&def); err != nil {
		t.Fatalf("def: %v", err)
	}
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM external_refs WHERE org_id=$1 AND source='dedupe-test'`, f.org)
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM property_values WHERE def_id=$1`, def)
	})
	for id, v := range map[string]string{keep.ID: "press,partners", loser: "partners,industry"} {
		if _, err := f.pools.Web.Exec(ctx, `INSERT INTO property_values (entity_type, entity_id, def_id, value, updated_by) VALUES ('contact',$1,$2,to_jsonb($3::text),$4)`, id, def, v, f.alice); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'dedupe-test','x1','contact',$2)`, f.org, loser); err != nil {
		t.Fatal(err)
	}

	if err := f.svc.Merge(ctx, f.org, bob, core.EntityContact, keep.ID, ids[:30]); err != nil {
		t.Fatalf("merging 30 at once: %v", err)
	}
	// The page was stale: it still offers the 30 already folded in, plus the rest. That is not a failure.
	if err := f.svc.Merge(ctx, f.org, bob, core.EntityContact, keep.ID, ids); err != nil {
		t.Fatalf("merging with ids already merged away: %v", err)
	}
	if err := f.svc.Merge(ctx, f.org, bob, core.EntityContact, keep.ID, ids[:30]); err != nil {
		t.Fatalf("merging only already merged records: %v", err)
	}
	if g, _ := f.svc.Duplicates(ctx, f.org, bob, core.EntityContact); len(g) != 0 {
		t.Errorf("%d groups left", len(g))
	}
	if acts, _ := f.svc.ActivitiesFor(ctx, f.org, bob, keep.Ref()); len(acts) != 44 {
		t.Errorf("survivor has %d notes, want all 44", len(acts))
	}
	var lists string
	f.pools.Web.QueryRow(ctx, `SELECT value #>> '{}' FROM property_values WHERE entity_type='contact' AND entity_id=$1 AND def_id=$2`, keep.ID, def).Scan(&lists)
	if lists != "press,partners,industry" {
		t.Errorf("lists = %q, want the union press,partners,industry", lists)
	}
	var ref string
	f.pools.Web.QueryRow(ctx, `SELECT entity_id::text FROM external_refs WHERE org_id=$1 AND source='dedupe-test'`, f.org).Scan(&ref)
	if ref != keep.ID {
		t.Errorf("the external reference points at %s, want the survivor", ref)
	}
	if err := f.svc.Merge(ctx, f.org, bob, core.EntityContact, keep.ID, make([]string, 201)); err == nil {
		t.Error("201 ids were accepted")
	}
}

func TestCreateRefusesWhatIsAlreadyHere(t *testing.T) {
	f := setup(t)
	f.deskCleanup(t)
	ctx := context.Background()
	alice := f.subj(t, f.alice)
	co, err := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "Columbus McKinnon, Inc.", Kind: crm.KindProspect})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "columbus mckinnon", Kind: crm.KindProspect})
	if !errors.Is(err, crm.ErrDuplicate) || crm.ExistingRecord(err) != co.ID {
		t.Fatalf("a firm already here: got %v, want ErrDuplicate naming %s", err, co.ID)
	}
	if _, err := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "columbus mckinnon", Kind: crm.KindProspect, AllowDuplicate: true}); err != nil {
		t.Errorf("allow_duplicate refused: %v", err)
	}
	p, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Dana Whitfield", Email: "dana@cm.example", CompanyID: &co.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "dana  whitfield", Email: "dw@cm.example", CompanyID: &co.ID})
	if !errors.Is(err, crm.ErrDuplicate) || crm.ExistingRecord(err) != p.ID {
		t.Fatalf("a person already at the firm: got %v", err)
	}
	if _, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "(no name)", Email: "x1@cm.example", CompanyID: &co.ID}); err != nil {
		t.Errorf("a placeholder name must not be matched: %v", err)
	}
	if _, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "(no name)", Email: "x2@cm.example", CompanyID: &co.ID}); err != nil {
		t.Errorf("a second placeholder name must not be matched: %v", err)
	}
	if _, err := f.pools.Web.Exec(ctx, `UPDATE contacts SET extra_emails = ARRAY['dana.home@cm.example'] WHERE id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "D Whitfield", Email: "Dana.Home@cm.example"}); !errors.Is(err, crm.ErrDuplicate) {
		t.Errorf("an address that is somebody's extra address: got %v, want ErrDuplicate", err)
	}
}

// Firms imported with no kind at all merge: the merge keeps what the survivor has instead of writing an empty kind.
func TestMergeCompaniesThatHaveNoKind(t *testing.T) {
	f := setup(t)
	f.deskCleanup(t)
	f.salesTeam(t)
	t.Cleanup(func() { _, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM crm_merges WHERE org_id=$1`, f.org) })
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)
	a, _ := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "Kindless Works", Kind: crm.KindProspect})
	b, _ := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "Kindless Works", Kind: crm.KindProspect, AllowDuplicate: true})
	for _, c := range []*crm.Company{a, b} {
		f.svc.Share(ctx, f.org, alice, c.Ref())
		if _, err := f.pools.Web.Exec(ctx, `UPDATE companies SET kind = NULL WHERE id = $1`, c.ID); err != nil {
			t.Skipf("kind cannot be empty here: %v", err)
		}
	}
	if err := f.svc.Merge(ctx, f.org, bob, core.EntityCompany, a.ID, []string{b.ID}); err != nil {
		t.Fatalf("merging firms with no kind: %v", err)
	}
}

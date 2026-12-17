package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// The customer import end to end against a real Postgres: companies matched and
// made, sites, contacts under their company, deals, the one task linked, docs in
// the space they lived in, every custom field carried, and a second run that
// finds nothing missing and writes nothing.
func TestClickUpCRMApplyAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	org, admin, eric := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'CRM Import Test')`, org, "ci-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Yessid Vargas')`, admin, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Eric Seme')`, eric, org)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'yessid@fireballz.ai','')`, admin, org)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'eric@fireballz.ai','')`, eric, org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	exec(`INSERT INTO teams (id, org_id, name) VALUES (gen_random_uuid(), $1, 'Sales')`, org)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`,
			`DELETE FROM entity_links WHERE org_id=$1`, `DELETE FROM external_refs WHERE org_id=$1`,
			`DELETE FROM property_values WHERE def_id IN (SELECT id FROM property_defs WHERE org_id=$1)`,
			`DELETE FROM property_defs WHERE org_id=$1`,
			`DELETE FROM company_sites WHERE org_id=$1`, `DELETE FROM deals WHERE org_id=$1`,
			`DELETE FROM contacts WHERE org_id=$1`, `DELETE FROM messages WHERE org_id=$1`, `DELETE FROM channel_members WHERE channel_id IN (SELECT id FROM channels WHERE org_id=$1)`, `DELETE FROM channels WHERE org_id=$1`, `DELETE FROM company_types WHERE org_id=$1`,
			`DELETE FROM companies WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_assignees WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM task_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM spaces WHERE org_id=$1`, `DELETE FROM teams WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})

	// Hearth already has Cast Nylons, a customer folder's company, with one person.
	az := authz.New(db)
	subj, err := az.SubjectsFor(ctx, org, admin)
	if err != nil {
		t.Fatal(err)
	}
	svc := crm.New(db, az)
	cast, err := svc.CreateCompany(ctx, org, subj, crm.Company{Name: "Cast Nylons Limited", Domain: "castnylon.com", Kind: crm.KindProspect})
	if err != nil {
		t.Fatal(err)
	}
	// A task the first import made, which the customer data must link to and not duplicate.
	dsvc := docs.New(db, az)
	taskDoc, err := dsvc.Create(ctx, org, subj, docs.CreateParams{Kind: docs.KindTask, Title: "Sensata welding machine"})
	if err != nil {
		t.Fatal(err)
	}
	task := taskDoc.ID
	exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup','TASKP1','document',$2)`, org, task)

	t0 := time.Date(2026, 5, 1, 15, 0, 0, 0, time.UTC)
	snap := &clickup.CRMSnapshot{
		Members: []clickup.Person{{ExternalID: "7", Email: "eric@fireballz.ai"}},
		Nodes: []clickup.Node{
			{ID: "s1", Name: "White Team Service", Kind: clickup.NodeSpace},
			{ID: "f1", Name: "Cast Nylon", Kind: clickup.NodeFolder, ParentID: "s1"},
			{ID: "l1", Name: "CNY0324 Process Update", Kind: clickup.NodeList, ParentID: "f1"},
			{ID: "s2", Name: "White Team Projects", Kind: clickup.NodeSpace},
			{ID: "f2", Name: "CNY0500 Line Retrofit", Kind: clickup.NodeFolder, ParentID: "s2"},
			{ID: "f3", Name: "NIN8888 Ninchino Contracting", Kind: clickup.NodeFolder, ParentID: "s2"},
			{ID: "s3", Name: "White Team", Kind: clickup.NodeSpace},
			{ID: "l3", Name: "Vendors", Kind: clickup.NodeList, ParentID: "s3"},
			{ID: "s4", Name: "Sales", Kind: clickup.NodeSpace},
			{ID: "l4", Name: "Prospecting", Kind: clickup.NodeList, ParentID: "s4"},
		},
		Tasks: []clickup.CRMTask{
			{Task: clickup.Task{ExternalID: "v1", Title: "USDUCT", Status: "approved vendor"}, Space: "White Team", ListName: "Vendors"},
			{Task: clickup.Task{ExternalID: "v2", Title: "David Black", Status: "new vendor", Fields: []clickup.FieldValue{
				{Name: "Email address", Type: "email", Value: "dblack@us-duct.com"},
				{Name: "Address", Type: "text", Value: "Kernersville, NC 27284 US"},
				{Name: "Job Title", Type: "text", Value: "Sales"}}}, Space: "White Team", ListName: "Vendors"},
			{Task: clickup.Task{ExternalID: "TASKP1", Title: "Sensata - custom welding machine", Body: "Contacts: Maria Solmen - msolmen@sensata.com",
				Assignees: []string{"Eric Seme"}, Fields: []clickup.FieldValue{{Name: "Source of Lead", Type: "text", Value: "Automate show"}}},
				Space: "Sales", ListName: "Prospecting"},
			{Task: clickup.Task{ExternalID: "ic1", Title: "Phillips Scott", Fields: []clickup.FieldValue{
				{Name: "Email address", Type: "email", Value: "sphillips@thesearchlite.com"},
				{Name: "Primary Phone", Type: "phone", Value: "+1 555 100 2000"},
				{Name: "Address", Type: "text", Value: "1 Main St, Dayton OH"}}}, Space: "Sales", ListName: "Imported Contacts"},
			{Task: clickup.Task{ExternalID: "ic2", Title: "Scott Phillips", Fields: []clickup.FieldValue{
				{Name: "Email address", Type: "email", Value: "SPhillips@TheSearchLite.com"}}}, Space: "Sales", ListName: "Imported Contacts"},
			{Task: clickup.Task{ExternalID: "ic3", Title: "Maria Solmen", Fields: []clickup.FieldValue{
				{Name: "Email address", Type: "email", Value: "msolmen@sensata.com"}}}, Space: "Sales", ListName: "Imported Contacts"},
			{Task: clickup.Task{ExternalID: "ic4", Title: "No Email Person"}, Space: "Sales", ListName: "Imported Contacts"},
		},
		Docs: []clickup.CRMDoc{
			{Doc: clickup.Doc{ID: "8cmwy2t-1", Name: "Project Docs", Content: "Scope of the retrofit", ParentID: "f2", ParentType: 5}, CreatorEmail: "eric@fireballz.ai"},
			{Doc: clickup.Doc{ID: "8cmwy2t-2", Name: "Getting Started Guide", Content: "Start here", ParentID: "9014507609", ParentType: 12}},
			{Doc: clickup.Doc{ID: "8cmwy2t-3", Name: "Already there", ParentType: 12}},
		},
	}
	snap.Chat = []clickup.ChatChannel{{
		ID: "8cmwy2t-9", Type: "DM", Visibility: "PRIVATE", CreatorID: "7",
		Members: []clickup.ChatMember{{ID: "7", Name: "Eric Seme", Email: "eric@fireballz.ai"}, {ID: "99", Name: "Pat Outsider"}},
		Messages: []clickup.ChatMessage{
			{ID: "m1", UserID: "7", Content: "Did Cast Nylon sign?", At: &t0},
			{ID: "m2", UserID: "99", Content: "Yes, Friday", At: &t0, ParentID: "m1"},
		},
	}, {
		ID: "6-1-8", Type: "CHANNEL", Name: "Corporate", Visibility: "PUBLIC", CreatorID: "7",
		Members:  []clickup.ChatMember{{ID: "7", Name: "Eric Seme", Email: "eric@fireballz.ai"}},
		Messages: []clickup.ChatMessage{{ID: "m3", UserID: "7", Content: "Welcome", At: &t0}},
	}}
	gapSnap := &clickup.Snapshot{Comments: map[string][]clickup.Comment{"ic1": {{ID: "cm1", Body: "Met at Automate", Author: "eric@fireballz.ai", At: &t0}}},
		Attachments: map[string][]clickup.Attachment{"ic1": {{ID: "at1"}}}}
	// One of the docs is already in Hearth, from the first import.
	there, err := dsvc.Create(ctx, org, subj, docs.CreateParams{Kind: docs.KindWiki, Title: "Already there"})
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup','8cmwy2t-3','document',$2)`, org, there.ID)

	logf := func(string, ...any) {}
	before, err := planFor(ctx, db, org, snap, "yessid@fireballz.ai", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if b := before.Tally(); b["companies"].Present != 0 || b["docs"].Total != 3 || b["docs"].Present != 1 {
		t.Fatalf("before: %+v", b)
	}
	if err := applyCRMFor(ctx, db, org, admin, snap, gapSnap, "yessid@fireballz.ai", logf); err != nil {
		t.Fatal(err)
	}
	after, err := planFor(ctx, db, org, snap, "yessid@fireballz.ai", false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range after.Companies {
		if !c.Done {
			t.Logf("company still missing: key=%s name=%q kind=%s match=%v", c.Key, c.Name, c.Kind, c.Match != nil)
		}
	}
	for k, c := range after.Tally() {
		if c.Present != c.Total {
			t.Errorf("%s still missing after apply: %+v", k, c)
		}
	}
	st, _ := loadCRMState(ctx, db, org)
	if l := after.LinkTally(st); l.Present != l.Total {
		t.Errorf("links missing after apply: %+v", l)
	}

	count := func(q string, a ...any) int {
		t.Helper()
		var n int
		if err := db.QueryRow(ctx, q, a...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	// Matched, never duplicated: the one Cast Nylons, with the project as its site and two folders as service history.
	if n := count(`SELECT count(*) FROM companies WHERE org_id=$1 AND name ILIKE 'cast nylon%' AND deleted_at IS NULL`, org); n != 1 {
		t.Errorf("Cast Nylons made %d times", n)
	}
	sites, err := svc.Sites(ctx, org, subj, cast.ID)
	if err != nil || len(sites) != 1 || sites[0].Kind != "project" {
		t.Fatalf("sites: %v %v", sites, err)
	}
	spaces, err := svc.ServiceSpaces(ctx, org, subj, cast.ID)
	if err != nil || len(spaces) != 2 || !strings.HasPrefix(spaces[0].Path, "White Team") {
		t.Fatalf("service spaces: %v %v", spaces, err)
	}
	// The vendor, its contact under it, the contact's address as a site, owner as the fallback.
	var vendor, contactCo string
	if err := db.QueryRow(ctx, `SELECT id::text FROM companies WHERE org_id=$1 AND name='USDUCT'`, org).Scan(&vendor); err != nil {
		t.Fatalf("vendor: %v", err)
	}
	if err := db.QueryRow(ctx, `SELECT coalesce(company_id::text,'') FROM contacts WHERE org_id=$1 AND email='dblack@us-duct.com'`, org).Scan(&contactCo); err != nil || contactCo != vendor {
		t.Fatalf("contact company %q want %q (%v)", contactCo, vendor, err)
	}
	if vs, _ := svc.Sites(ctx, org, subj, vendor); len(vs) != 1 || vs[0].Location != "Kernersville, NC 27284 US" {
		t.Fatalf("vendor sites: %v", vs)
	}
	// The deal is Eric's, at a new prospect, with the field carried; the task is linked and there is still one task.
	var owner, dealCompany string
	if err := db.QueryRow(ctx, `SELECT coalesce(owner_id::text,''), coalesce(company_id::text,'') FROM deals WHERE org_id=$1 AND name LIKE 'Sensata%'`, org).Scan(&owner, &dealCompany); err != nil || owner != eric {
		t.Fatalf("deal owner %q want %q (%v)", owner, eric, err)
	}
	if n := count(`SELECT count(*) FROM property_values v JOIN property_defs d ON d.id=v.def_id WHERE d.org_id=$1 AND d.key LIKE 'crm_deal_%' AND v.value::text LIKE '%Automate show%'`, org); n != 1 {
		t.Errorf("the Source of Lead value was not carried onto the deal")
	}
	if n := count(`SELECT count(*) FROM entity_links WHERE org_id=$1 AND from_id=$2 AND kind='crm-source'`, org, task); n < 2 {
		t.Errorf("the task is linked to %d CRM records, want the company, the contact and the deal", n)
	}
	if n := count(`SELECT count(*) FROM documents WHERE org_id=$1 AND kind='task'`, org); n != 1 {
		t.Errorf("there are %d tasks, want the one", n)
	}
	// Docs: the project doc in its folder and linked to the customer, the workspace doc in the Knowledge base, the existing one untouched.
	if n := count(`SELECT count(*) FROM documents d JOIN spaces s ON s.id=d.space_id WHERE d.org_id=$1 AND d.title='Project Docs' AND s.name='CNY0500 Line Retrofit'`, org); n != 1 {
		t.Errorf("project doc not in its folder")
	}
	if n := count(`SELECT count(*) FROM documents d JOIN grants g ON g.entity_type='document' AND g.entity_id=d.id AND g.subject_key=$3 AND g.level='admin' WHERE d.org_id=$1 AND d.title='Project Docs' AND d.owner_id=$2`, org, eric, core.Subject{Kind: core.SubjectPrincipal, ID: eric}.Key()); n != 1 {
		t.Errorf("the doc Eric made in ClickUp is not owned by Eric with admin on it")
	}
	if n := count(`SELECT count(*) FROM documents d JOIN spaces s ON s.id=d.space_id WHERE d.org_id=$1 AND d.title='Getting Started Guide' AND s.name='Knowledge base'`, org); n != 1 {
		t.Errorf("workspace doc not in the Knowledge base")
	}
	if n := count(`SELECT count(*) FROM documents WHERE org_id=$1 AND title='Already there'`, org); n != 1 {
		t.Errorf("a doc already in Hearth was made again")
	}
	// Chat: a private direct message keeps only its members, a reply sits under its message, a person with no account
	// is named in the words, and the owner running the import is not let into it.
	var dm string
	if err := db.QueryRow(ctx, `SELECT id::text FROM channels WHERE org_id=$1 AND visibility='private'`, org).Scan(&dm); err != nil {
		t.Fatalf("the direct message was not made: %v", err)
	}
	if n := count(`SELECT count(*) FROM channel_members WHERE channel_id=$1`, dm); n != 1 {
		t.Errorf("the direct message has %d members, want only Eric", n)
	}
	if n := count(`SELECT count(*) FROM channel_members WHERE channel_id=$1 AND principal_id=$2`, dm, eric); n != 1 {
		t.Errorf("Eric is not in his own direct message")
	}
	if n := count(`SELECT count(*) FROM messages WHERE channel_id=$1 AND parent_id IS NOT NULL AND body LIKE '[Pat Outsider in ClickUp]%'`, dm); n != 1 {
		t.Errorf("the reply by somebody with no account did not land as a reply that names them")
	}
	if n := count(`SELECT count(*) FROM messages WHERE org_id=$1 AND channel_id IS NOT NULL`, org); n != 3 {
		t.Errorf("%d messages, want 3", n)
	}
	// Every chat brought from ClickUp lands archived: marked as from ClickUp, out of the list, nothing deleted.
	if n := count(`SELECT count(*) FROM channels WHERE org_id=$1 AND source='clickup' AND archived_at IS NOT NULL`, org); n != 2 {
		t.Errorf("%d chats are marked clickup and archived, want both of them", n)
	}
	// Imported Contacts: one contact for the two tasks that share an email (matched case-insensitively), the existing
	// Sensata contact matched and not made again, one with no email still made, the comment carried as a note, no task made.
	if n := count(`SELECT count(*) FROM contacts WHERE org_id=$1 AND lower(email)='sphillips@thesearchlite.com' AND deleted_at IS NULL`, org); n != 1 {
		t.Errorf("Phillips Scott is %d contacts, want 1", n)
	}
	if n := count(`SELECT count(*) FROM contacts WHERE org_id=$1 AND lower(email)='msolmen@sensata.com' AND deleted_at IS NULL`, org); n != 1 {
		t.Errorf("Maria Solmen is %d contacts, want 1 (matched by email)", n)
	}
	if n := count(`SELECT count(*) FROM contacts WHERE org_id=$1 AND name='No Email Person' AND deleted_at IS NULL`, org); n != 1 {
		t.Errorf("a contact with no email was not made")
	}
	if n := count(`SELECT count(*) FROM contacts WHERE org_id=$1 AND lower(email)='sphillips@thesearchlite.com' AND phone='+1 555 100 2000' AND notes LIKE '%1 Main St%'`, org); n != 1 {
		t.Errorf("the phone or address of Phillips Scott was not carried")
	}
	if n := count(`SELECT count(*) FROM crm_activities a JOIN crm_activity_targets t ON t.activity_id=a.id JOIN contacts c ON c.id=t.target_id WHERE a.org_id=$1 AND c.email='sphillips@thesearchlite.com' AND a.body LIKE '[eric@fireballz.ai in ClickUp] Met at Automate'`, org); n != 1 {
		t.Errorf("the ClickUp comment was not carried onto the contact")
	}
	// The home page numbers.
	cs, err := svc.CustomerSummary(ctx, org, subj, time.Now().AddDate(0, -1, 0))
	if err != nil || cs.Customers < 1 || cs.Sites < 2 {
		t.Fatalf("customer summary: %+v %v", cs, err)
	}

	// A second run writes nothing.
	nCompanies := count(`SELECT count(*) FROM companies WHERE org_id=$1`, org)
	nDocs := count(`SELECT count(*) FROM documents WHERE org_id=$1`, org)
	nDeals := count(`SELECT count(*) FROM deals WHERE org_id=$1`, org)
	nContacts := count(`SELECT count(*) FROM contacts WHERE org_id=$1`, org)
	nMsgs := count(`SELECT count(*) FROM messages WHERE org_id=$1`, org)
	if err := applyCRMFor(ctx, db, org, admin, snap, nil, "yessid@fireballz.ai", logf); err != nil {
		t.Fatal(err)
	}
	if count(`SELECT count(*) FROM companies WHERE org_id=$1`, org) != nCompanies || count(`SELECT count(*) FROM documents WHERE org_id=$1`, org) != nDocs ||
		count(`SELECT count(*) FROM deals WHERE org_id=$1`, org) != nDeals || count(`SELECT count(*) FROM contacts WHERE org_id=$1`, org) != nContacts ||
		count(`SELECT count(*) FROM messages WHERE org_id=$1`, org) != nMsgs {
		t.Fatal("a second run wrote records")
	}
}

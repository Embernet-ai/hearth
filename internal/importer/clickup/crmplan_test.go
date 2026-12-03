package clickup

import (
	"strings"
	"testing"
	"time"
)

func crmFixture() (*CRMSnapshot, *CRMState) {
	snap := &CRMSnapshot{
		Nodes: []Node{
			{ID: "s1", Name: "White Team Service", Kind: NodeSpace},
			{ID: "f1", Name: "Cast Nylon", Kind: NodeFolder, ParentID: "s1"},
			{ID: "l1", Name: "CNY0324 Process Update", Kind: NodeList, ParentID: "f1"},
			{ID: "f2", Name: "On Site Customer Requirements", Kind: NodeFolder, ParentID: "s1"},
			{ID: "s2", Name: "White Team Projects", Kind: NodeSpace},
			{ID: "f3", Name: "CNY0500 Line Retrofit", Kind: NodeFolder, ParentID: "s2"},
			{ID: "f4", Name: "XYZ0001 Support services", Kind: NodeFolder, ParentID: "s2"},
			{ID: "f5", Name: "NIN8888 Ninchino Contracting", Kind: NodeFolder, ParentID: "s2"},
			{ID: "s3", Name: "White Team", Kind: NodeSpace},
			{ID: "l3", Name: "Vendors", Kind: NodeList, ParentID: "s3"},
			{ID: "s4", Name: "Sales", Kind: NodeSpace},
			{ID: "l4", Name: "Prospecting", Kind: NodeList, ParentID: "s4"},
		},
		Tasks: []CRMTask{
			{Task: Task{ExternalID: "v1", Title: "USDUCT", Status: "approved vendor"}, Space: "White Team", ListName: "Vendors"},
			{Task: Task{ExternalID: "v2", Title: "David Black", Status: "new vendor", Fields: []FieldValue{
				{Name: "Email address", Type: "email", Value: "dblack@us-duct.com"},
				{Name: "Address", Type: "text", Value: "Kernersville, NC 27284 US"},
				{Name: "Work Phone", Type: "phone", Value: "+1 855 487 3828"}}}, Space: "White Team", ListName: "Vendors"},
			{Task: Task{ExternalID: "v3", Title: "Phoenix Contact — send AJ usage forecast", Status: "qualify vendor"}, Space: "White Team", ListName: "Vendors"},
			{Task: Task{ExternalID: "p1", Title: "Sensata — custom welding machine", Body: "Contacts: Maria Solmen — msolmen@sensata.com, (555) 100-2000", Assignees: []string{"Eric Seme"}}, Space: "Sales", ListName: "Prospecting"},
			{Task: Task{ExternalID: "p2", Title: "Call Eric Baker at Alanod Westlake Metal — PLC service"}, Space: "Sales", ListName: "Prospecting"},
			{Task: Task{ExternalID: "p3", Title: "A. Dosing control and electronic batch tickets — full scope"}, Space: "Sales", ListName: "Prospecting"},
			{Task: Task{ExternalID: "p4", Title: "Follow up with Zed"}, Space: "Sales", ListName: "Prospecting"},
		},
		Docs: []CRMDoc{{Doc: Doc{ID: "8cmwy2t-1", Name: "Project Docs", ParentID: "f3", ParentType: 5}}},
	}
	st := &CRMState{
		Companies: []HearthCompany{
			{ID: "h1", Name: "Cast Nylons Limited", Domain: "castnylon.com", Kind: "prospect", Contacts: 3},
			{ID: "h2", Name: "Sensata Technologies", Domain: "sensata.com"},
			{ID: "h3", Name: "Alanod - Westlake Metal Ind", Kind: "customer"},
		},
		Contacts: []HearthContact{{ID: "c1", Name: "Maria Solmen", Email: "msolmen@sensata.com", CompanyID: "h2"}},
		DealsAt:  map[string]map[string]string{}, Refs: map[string]string{}, TaskDocs: map[string]string{"p1": "d1", "p2": "d2"},
		DocRefs: map[string]string{}, People: map[string]string{"eric seme": "u-eric"}, Links: map[string]bool{},
		SpaceByPath: map[string]string{},
	}
	return snap, st
}

func TestPlanCustomersSitesVendorsAndSales(t *testing.T) {
	snap, st := crmFixture()
	p := Plan(snap, st, "u-fallback")

	byName := map[string]*CompanyPlan{}
	for _, c := range p.Companies {
		byName[c.Name] = c
	}
	// The service folder matches the company Hearth has, and the project is its site.
	cn := byName["Cast Nylon"]
	if cn == nil || cn.Match == nil || cn.Match.ID != "h1" {
		t.Fatalf("Cast Nylon should match h1: %+v", cn)
	}
	if len(cn.Sites) != 1 || cn.Sites[0].Kind != "project" || len(cn.Service) != 2 {
		t.Fatalf("Cast Nylon sites/service: %+v", cn)
	}
	for _, c := range p.Companies {
		if strings.Contains(c.Name, "Support services") || strings.HasPrefix(c.Name, "A. Dosing") {
			t.Fatalf("made a company of %q", c.Name)
		}
	}
	if byName["On Site Customer Requirements"] != nil {
		t.Fatal("a requirements folder is not a customer")
	}
	// A project named only by a short title is its own customer.
	if byName["Ninchino Contracting"] == nil || byName["Ninchino Contracting"].Match != nil {
		t.Fatalf("Ninchino should be a new customer: %+v", byName["Ninchino Contracting"])
	}
	// The vendor and its contact, joined by the email domain.
	us := byName["USDUCT"]
	if us == nil || us.Kind != "vendor" || len(us.Sites) != 1 {
		t.Fatalf("USDUCT: %+v", us)
	}
	var db *ContactPlan
	for _, c := range p.Contacts {
		if c.Email == "dblack@us-duct.com" {
			db = c
		}
	}
	if db == nil || db.CompanyKey != us.Key || db.Phone != "+1 855 487 3828" {
		t.Fatalf("David Black: %+v", db)
	}
	// An action about a vendor stays work and makes no company.
	if byName["Phoenix Contact"] != nil {
		t.Fatal("an action task made a vendor company")
	}
	// A prospect task is a deal at the company Hearth has, owned by the assignee.
	var sd *DealPlan
	for _, d := range p.Deals {
		if strings.HasPrefix(d.Name, "Sensata") {
			sd = d
		}
	}
	if sd == nil || sd.Owner != "u-eric" || sd.Stage != "screening" || p.deal(sd).Match.ID != "h2" {
		t.Fatalf("Sensata deal: %+v", sd)
	}
	// Its body's email is a contact Hearth already has, matched by email.
	var ms *ContactPlan
	for _, c := range p.Contacts {
		if c.Email == "msolmen@sensata.com" {
			ms = c
		}
	}
	if ms == nil || ms.Match == nil || ms.Match.ID != "c1" || ms.Name != "Maria Solmen" {
		t.Fatalf("Maria Solmen: %+v", ms)
	}
	// "Call ... at Alanod" is work linked to the customer, not a deal.
	for _, d := range p.Deals {
		if strings.HasPrefix(d.Name, "Call") || strings.HasPrefix(d.Name, "A. Dosing") {
			t.Fatalf("deal made of %q", d.Name)
		}
	}
	al := byName["Alanod - Westlake Metal Ind"]
	if al == nil || len(al.Tasks) != 1 || al.Tasks[0] != "p2" {
		t.Fatalf("Alanod link: %+v", al)
	}
	// Spaces are made as the first import mirrored ClickUp: a folder is a folder and a list is a project.
	if p.Kinds["white team service/cast nylon"] != "folder" || p.Kinds["white team service/cast nylon/cny0324 process update"] != "project" ||
		p.Kinds["white team/vendors"] != "project" {
		t.Fatalf("kinds: %v", p.Kinds)
	}
	// A doc filed under a customer's project folder links to the customer.
	if len(p.Docs) != 1 || p.Docs[0].CompanyKey != cn.Key || p.Docs[0].Done {
		t.Fatalf("doc: %+v", p.Docs[0])
	}
}

func (p *CRMPlan) deal(d *DealPlan) *CompanyPlan {
	for _, c := range p.Companies {
		if c.Key == d.CompanyKey {
			return c
		}
	}
	return &CompanyPlan{Match: &HearthCompany{}}
}

func TestPlanReadsZeroMissingOnceRecorded(t *testing.T) {
	snap, st := crmFixture()
	p := Plan(snap, st, "u-fallback")
	first := p.Tally()
	if first["companies"].Present != 0 || first["docs"].Present != 0 {
		t.Fatalf("nothing is recorded yet: %+v", first)
	}
	for _, c := range p.Companies {
		st.Refs["company:"+c.Key] = "e"
		for _, s := range c.Sites {
			st.Refs["site:"+c.Key+":"+s.Key] = "e"
		}
	}
	for _, c := range p.Contacts {
		st.Refs["contact:"+c.Key] = "e"
	}
	for _, d := range p.Deals {
		st.Refs["deal:"+d.Key] = "e"
	}
	st.Refs["doc:8cmwy2t-1"] = "e"
	again := Plan(snap, st, "u-fallback").Tally()
	for k, c := range again {
		if c.Present != c.Total {
			t.Fatalf("%s still missing after recording: %+v", k, c)
		}
	}
	if len(again) != len(first) {
		t.Fatalf("the plan changed shape on the second read: %v vs %v", first, again)
	}
}

func TestSquashAndFieldText(t *testing.T) {
	if Squash("Cast Nylons, Inc.") != "castnylons" || Squash("R & D Equipment") != "randdequipment" {
		t.Fatalf("squash: %q %q", Squash("Cast Nylons, Inc."), Squash("R & D Equipment"))
	}
	f := FieldValue{Type: "select", Options: []string{"A", "B"}, Value: float64(1)}
	if fieldText(f) != "B" {
		t.Fatalf("dropdown reads %q", fieldText(f))
	}
	if PropKey("All Phone #s") != "all_phone_s" || PropKey("2nd Contact") != "f_2nd_contact" || PropKey("!!!") != "field" {
		t.Fatalf("prop keys: %q %q %q", PropKey("All Phone #s"), PropKey("2nd Contact"), PropKey("!!!"))
	}
	if !subsequence("rndequip", "randdequipment") || subsequence("zzz", "abc") {
		t.Fatal("subsequence")
	}
}

// A company this tool made is in Hearth's list on the next read. It must be found again under the key it was
// recorded with, not as a fresh match under a new one, or the second read would call it missing.
func TestPlanFindsItsOwnCompanyAgain(t *testing.T) {
	snap, st := crmFixture()
	first := Plan(snap, st, "u-fallback")
	var nin *CompanyPlan
	for _, c := range first.Companies {
		if c.Name == "Ninchino Contracting" {
			nin = c
		}
	}
	if nin == nil {
		t.Fatal("no Ninchino")
	}
	st.Companies = append(st.Companies, HearthCompany{ID: "made1", Name: "Ninchino Contracting", Kind: "customer"})
	st.Refs["company:"+nin.Key] = "made1"
	again := Plan(snap, st, "u-fallback")
	n := 0
	for _, c := range again.Companies {
		if c.Name == "Ninchino Contracting" {
			n++
			if !c.Done || c.Key != nin.Key {
				t.Fatalf("Ninchino not found under its key: %+v", c)
			}
		}
		if strings.HasPrefix(c.Key, "match:made1") {
			t.Fatalf("the company it made came back as a new match: %+v", c)
		}
	}
	if n != 1 {
		t.Fatalf("Ninchino planned %d times", n)
	}
}

func TestPlanChatKeepsMembersAndNamesPeopleWithNoAccount(t *testing.T) {
	snap, st := crmFixture()
	snap.Members = []Person{{ExternalID: "7", Email: "eric@fireballz.ai", DisplayName: "Eric Seme"}}
	st.People["eric@fireballz.ai"] = "u-eric"
	at := time0()
	snap.Chat = []ChatChannel{{ID: "dm1", Type: "DM", Visibility: "PRIVATE", CreatorID: "7",
		Members:  []ChatMember{{ID: "7", Name: "Eric Seme", Email: "eric@fireballz.ai"}, {ID: "99", Name: "Pat Outsider"}},
		Messages: []ChatMessage{{ID: "a", UserID: "7", Content: "hi", At: &at}, {ID: "b", UserID: "99", Content: "yes", At: &at, ParentID: "a"}, {ID: "c", UserID: "7", Content: "  "}}}}
	st.Refs["msg:a"] = "m-a"
	p := Plan(snap, st, "u-fallback")
	if len(p.Chat) != 1 {
		t.Fatalf("chat: %+v", p.Chat)
	}
	c := p.Chat[0]
	if !c.Private || len(c.Members) != 1 || c.Members[0] != "u-eric" || c.Creator != "u-eric" || !strings.HasPrefix(c.Name, "Direct message: Eric Seme") {
		t.Fatalf("channel: %+v", c)
	}
	if len(c.Messages) != 2 || !c.Messages[0].Done || c.Messages[1].Done || c.Messages[1].Author != "u-fallback" ||
		!strings.HasPrefix(c.Messages[1].Body, "[Pat Outsider in ClickUp] ") || c.Messages[1].ParentID != "a" {
		t.Fatalf("messages: %+v", c.Messages)
	}
	if tl := p.Tally(); tl["chat channels"].Total != 1 || tl["chat messages"].Total != 2 || tl["chat messages"].Present != 1 {
		t.Fatalf("tally: %+v", tl)
	}
}

func time0() time.Time { return time.Date(2026, 5, 1, 15, 0, 0, 0, time.UTC) }

func TestPlanImportedContactsAreContactsMatchedByEmailAndNeverTasks(t *testing.T) {
	snap, st := crmFixture()
	st.Contacts = append(st.Contacts, HearthContact{ID: "c9", Name: "Pat Existing", Email: "pat@acme.com"})
	st.Companies = append(st.Companies, HearthCompany{ID: "h9", Name: "Acme Motors", Kind: "customer"})
	st.Contacts = append(st.Contacts, HearthContact{ID: "c10", Name: "Dana Doe", CompanyID: "h9"})
	mk := func(id, title string, fs ...FieldValue) CRMTask {
		return CRMTask{Task: Task{ExternalID: id, Title: title, Fields: fs}, Space: "Sales", Folder: "CRM", ListName: "Imported Contacts"}
	}
	em := func(v string) FieldValue { return FieldValue{Name: "Email address", Type: "email", Value: v} }
	snap.Tasks = append(snap.Tasks,
		mk("i1", "Existing Pat", em("PAT@acme.com")),
		mk("i2", "Dana Doe", FieldValue{Name: "Company", Type: "text", Value: "Acme Motors"}),
		mk("i3", "New Person", em("new@example.org; other@example.org"), FieldValue{Name: "Primary Phone", Type: "phone", Value: "555 1212"},
			FieldValue{Name: "Group", Type: "select", Options: []string{"1 - Has Job Title", "2 - Has Address"}, Value: float64(1)}),
		mk("i4", "Same New Person", em("NEW@example.org")),
		mk("i5", "No Email Person"))
	p := Plan(snap, st, "u-fallback")
	by := map[string]*ContactPlan{}
	for _, c := range p.Contacts {
		if c.Imported {
			by[c.Name+"|"+c.Email] = c
		}
	}
	if c := by["Existing Pat|pat@acme.com"]; c == nil || c.Match == nil || c.Match.ID != "c9" || c.How != "email" {
		t.Fatalf("an existing contact is matched by email: %+v", c)
	}
	if c := by["Dana Doe|"]; c == nil || c.Match == nil || c.Match.ID != "c10" || c.How != "name" {
		t.Fatalf("no email: matched by name at the company the task names: %+v", c)
	}
	np := by["New Person|new@example.org"]
	if np == nil || np.Match != nil || np.Phone != "555 1212" || np.Props["Group"] != "2 - Has Address" || len(np.Tasks) != 2 {
		t.Fatalf("a new person is one contact, with the phone and the dropdown's words, from both tasks: %+v", np)
	}
	if by["No Email Person|"] == nil {
		t.Fatal("a contact with no email is still a contact")
	}
	for _, d := range p.Deals {
		if strings.Contains(d.Name, "Person") {
			t.Fatalf("a contact became a deal: %+v", d)
		}
	}
}

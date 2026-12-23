package web

// The pages a person sees are drawn in the browser from page data, and what each role is shown is decided by the views in
// ui/src/views/pages. This file builds the page values that decide it (somebody with no grants, a super admin, an owner, a
// request waiting to be decided) and writes them as the JSON the server sends, to ui/src/views/fixtures. The view specs next
// to the views read those files, so a fixture is the wire format and never a hand-written guess of it.
//
//	go test ./internal/web -run TestViewFixtures -update-fixtures
//
// regenerates them. Without the flag the test fails when a file is out of date, so a change to the page value that the views
// have not been checked against shows up here.

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/Embernet-ai/hearth/internal/github"
	"github.com/Embernet-ai/hearth/internal/reportappr"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/connect"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/crm/crmviews"
	"github.com/Embernet-ai/hearth/internal/crm/csvimport"
	"github.com/Embernet-ai/hearth/internal/deptreq"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/reportroll"
	"github.com/Embernet-ai/hearth/internal/social"
	"github.com/Embernet-ai/hearth/internal/teams"
	"github.com/Embernet-ai/hearth/internal/timelog"
	"github.com/Embernet-ai/hearth/internal/timeoff"
	"github.com/Embernet-ai/hearth/internal/tools"
	"github.com/Embernet-ai/hearth/internal/workspace"
)

var updateFixtures = flag.Bool("update-fixtures", false, "write ui/src/views/fixtures")

// connectorsEmberOps is the Connectors page of an installation whose records are in EmberOps: Files has no home there.
func connectorsEmberOps() *ConnectorsView {
	v := connectorsFixture(true)
	for i := range v.Providers {
		if v.Providers[i].Key != "microsoft" {
			continue
		}
		v.Providers[i].Connectors = append(v.Providers[i].Connectors, ConnectorView{Key: "files", Label: "Files", Describes: "Browse and change files.",
			Unavailable: "On this installation documents are kept in EmberOps, so there is nothing in Hearth to attach cloud files to."})
	}
	return v
}

// connectorsFixture is the Connectors page for an administrator or an ordinary member: Microsoft 365 set up, with
// the calendar on and the person connected, and Google Workspace not set up on this installation.
func connectorsFixture(admin bool) *ConnectorsView {
	v := &ConnectorsView{Admin: admin, Providers: []ProviderView{
		{Key: "microsoft", Label: "Microsoft 365", Configured: true, Tenant: "8f1c2b7e-0000-4a1d-9c3e-5d2f7a6b1c90",
			TenantHelp: "The Microsoft Entra directory (tenant) ID.",
			Connectors: []ConnectorView{
				{Key: "calendar", Label: "Calendar", Describes: "Two-way.", Enabled: true, MeetLinks: true, Connections: 3, Covered: true},
				{Key: "contacts", Label: "Contacts", Describes: "Imports.", Enabled: false},
				{Key: "chat", Label: "Chat notifications", Describes: "Copies notifications.", Enabled: true},
			},
			Mine:      &MineView{Email: "dana@contoso.test", Live: true},
			Calendars: []connect.CalendarChoice{{ID: "primary", Name: "Calendar", Primary: true, Synced: true}, {ID: "c2", Name: "Plant 3 shifts"}},
			Spaces:    []connect.Space{{ID: "s1", Name: "Plant 3"}},
		},
		{Key: "google", Label: "Google Workspace", Configured: false},
	}}
	if admin {
		v.Providers[0].People = []PersonConnView{{PrincipalID: "p1", Name: "Dana", Email: "dana@contoso.test",
			Statuses: []StatusView{{Label: "Calendar", Items: 12}}}}
	}
	return v
}

func fixtures() map[string]page {
	// A fixed clock, so the files do not change from one run to the next.
	end := time.Date(2026, 11, 16, 9, 30, 0, 0, time.UTC)
	min := 90
	quarter := 45
	estimate := 195
	waiting := []timelog.Entry{
		{ID: "e1", PrincipalID: "p1", PersonName: "Gabriel", StartedAt: end, EndedAt: &end, Minutes: &min},
		{ID: "e2", PrincipalID: "p2", PersonName: "Aria", StartedAt: end, EndedAt: &end, Minutes: &min},
		{ID: "e3", PrincipalID: "p1", PersonName: "Gabriel", StartedAt: end, EndedAt: &end, Minutes: &min},
		{ID: "e4", PrincipalID: "p3", PersonName: "Constanza", StartedAt: end, EndedAt: &end, Minutes: &min},
	}
	chart := map[string]*authz.Structure{
		"p1": {Departments: []authz.Department{{ID: "white", Name: "White Team"}}},
		"p2": {Departments: []authz.Department{{ID: "eng", Name: "Engineering"}}},
	}
	approvals := func(dept, person string) page {
		v := approvalView(groupByPerson(waiting), chart, dept, person)
		return page{Title: "Approvals", Approvals: waiting, ApprovalGroups: v.People, Approval: v}
	}

	eng := &plant.Space{ID: "d1", Name: "Engineering", Path: "Engineering"}
	fin := &plant.Space{ID: "d2", Name: "Finance", Depth: 0}
	red := &plant.Space{ID: "d3", Name: "Red Team", Depth: 1, Path: "Engineering / Red Team"}
	dave := auth.Person{PrincipalID: "p1", DisplayName: "David", Email: "david@example.com", Status: "active"}
	everything := page{
		Title: "David", Person: &dave,
		Persons:     []auth.Person{dave, {PrincipalID: "p2", DisplayName: "Yara", Status: "active"}},
		Departments: []*plant.Space{eng, fin, red},
		Chart: map[string]*authz.Structure{"p1": {
			Departments: []authz.Department{{ID: "d1", Name: "Engineering"}},
			ApproverID:  "p2", Manages: []string{"Red Team"},
		}},
		PersonManaged: []authz.Department{{ID: "d3", Name: "Red Team"}},
		SpaceGrants:   map[string][]authz.Department{"p1": {{ID: "d2", Name: "Finance"}}},
		Grants:        map[string]authz.Held{"p1": {authz.Finance: true}},
		Grantable:     authz.Grantable, CanGrant: true, CanMovePeople: true, IsAdmin: true,
		AccessGroups: []AccessGroup{
			{Dept: AccessNode{Space: fin, Checked: true}, Open: true},
			{Dept: AccessNode{Space: eng, Checked: true}, Open: true,
				Parts: []AccessNode{{Space: red, Indent: 1, Covered: true}}},
		},
	}
	notAdmin := everything
	notAdmin.IsAdmin = false
	owner := dave
	owner.IsOwner = true
	ofOwner := everything
	ofOwner.Person = &owner

	readOnly := page{
		Title: "David", Person: &dave, Persons: []auth.Person{dave},
		Departments: []*plant.Space{eng}, AskDept: eng,
		Chart: map[string]*authz.Structure{"p1": {
			Departments:  []authz.Department{{ID: "d1", Name: "Engineering"}},
			ApproverName: "Yara",
		}},
		PersonManaged: []authz.Department{{ID: "d1", Name: "Engineering"}},
		AccessGroups:  []AccessGroup{{Dept: AccessNode{Space: eng, Checked: true}, Open: true}},
		Grantable:     authz.Grantable, CanGrant: false,
	}
	asks := page{Title: "David", Person: &dave, Persons: []auth.Person{dave},
		AskDept: eng, AskParts: []AskPart{{Space: red, Indent: 1}}, CanGrant: true, CanMovePeople: true}

	white := deptreq.Department{ID: "w1", Name: "White Team"}
	engd := deptreq.Department{ID: "e1", Name: "Engineering"}
	req := &deptreq.Request{ID: "r1", RequesterName: "Constanza", Status: "pending",
		Asked: []deptreq.Department{white}, Note: "contractor", CreatedAt: end}

	rollup := &docs.ReportEntry{ID: "11111111-1111-1111-1111-111111111111", Day: "2026-10-26",
		Author: "Gabriel", SpacePath: "Engineering / White Team"}

	// Time off: what an approver or an admin sees of somebody else's requests, and what the person sees of their own.
	leave := func(id, status string, half bool) *timeoff.Request {
		return &timeoff.Request{ID: id, RequesterID: "p2", RequesterName: "Aria", Kind: "vacation", Status: status, Days: 3, HalfDay: half,
			StartsOn: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), EndsOn: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
			Comments: "flying out Sunday", DeciderName: "Yessid", CreatedAt: end}
	}
	cancelled := leave("c1", "cancelled", false)
	cancelled.DecisionNote = "Cancelled by Yessid: the trip moved"

	released := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	owners := []auth.Person{{PrincipalID: "u1", DisplayName: "Ada Lovelace"}, {PrincipalID: "u2", DisplayName: "Alan Turing"}}
	mineID := "mine"
	all := map[string]page{
		"timeoff-decide": {Title: "Time off", TimeOffKinds: timeoff.Kinds,
			TimeOffToDecide: []*timeoff.Request{leave("t1", "pending", false), leave("t2", "approved", true), cancelled}},
		"timeoff-own": {Title: "Time off", TimeOffKinds: timeoff.Kinds,
			TimeOff: []*timeoff.Request{leave("t2", "approved", true), cancelled}},
		"settings-nobody":     {Title: "Settings"},
		"settings-finance":    {Title: "Settings", Can: authz.Held{authz.Finance: true}},
		"settings-owner":      {Title: "Settings", IsAdmin: true},
		"settings-connectors": {Title: "Settings", ConnectorsOn: true},

		"connectors-admin":    {Title: "Connectors", Connectors: connectorsFixture(true)},
		"connectors-member":   {Title: "Connectors", Connectors: connectorsFixture(false)},
		"connectors-emberops": {Title: "Connectors", Connectors: connectorsEmberOps()},
		"cloud-browse": {Title: "Cloud files", Cloud: &CloudView{
			Providers: []CloudProvider{{Key: "microsoft", Label: "Microsoft 365"}}, Provider: "microsoft", Label: "Microsoft 365",
			Drives: []connect.Drive{{ID: "d1", Name: "OneDrive", Kind: "personal"}}, DriveID: "d1",
			Items: []connect.FileItem{{ID: "fo", Name: "Quotes", Folder: true}, {ID: "fi", Name: "quote-118.pdf", WebURL: "https://files.example/fi"}},
			DocID: "doc1", DocTitle: "Quote 118"}},
		"cloud-none": {Title: "Cloud files", Cloud: &CloudView{}},
		"cloud-save": {Title: "Cloud files", Cloud: &CloudView{
			Providers: []CloudProvider{{Key: "google", Label: "Google Workspace"}}, Provider: "google", Label: "Google Workspace",
			Drives: []connect.Drive{{ID: "root", Name: "My Drive", Kind: "personal"}}, DriveID: "root",
			Items:   []connect.FileItem{{ID: "fo", Name: "Quotes", Folder: true}, {ID: "fi", Name: "quote-118.pdf", WebURL: "https://files.example/fi"}},
			Folders: []connect.FileItem{{ID: "fo", Name: "Quotes", Folder: true}},
			SaveDoc: "doc1", SaveFile: "file1", SaveName: "spec.txt"}},
		"mailbox-list": {Title: "Mailbox", Mailbox: &MailboxView{
			Providers: []CloudProvider{{Key: "microsoft", Label: "Microsoft 365"}}, Provider: "microsoft", Label: "Microsoft 365", Folder: "inbox",
			Messages: []connect.Message{{ID: "m1", Subject: "Quote 118", From: "priya@acme.test", Snippet: "Please find", Unread: true}}, Next: "cursor"}},
		"mailbox-open": {Title: "Mailbox", Mailbox: &MailboxView{
			Providers: []CloudProvider{{Key: "google", Label: "Google Workspace"}}, Provider: "google", Label: "Google Workspace", Folder: "inbox",
			Labels: []string{"Quotes"},
			Open:   &connect.Message{ID: "m1", Subject: "Quote 118", From: "priya@acme.test", To: []string{"dana@example.com"}, Body: "Hi Dana, the quote.", Attached: []string{"quote-118.pdf"}}}},
		"mailbox-none": {Title: "Mailbox", Mailbox: &MailboxView{}},

		"marketing-off": {Title: "Marketing", Marketing: &MarketingView{Tab: "emails"}},
		"marketing-emails": {Title: "Marketing", Marketing: &MarketingView{Configured: true, Tab: "emails",
			Emails:   []mautic.Email{{ID: 1, Name: "Spring offer", Subject: "Spring is here", Type: "list", Published: true, Sent: 120, Read: 48}, {ID: 2, Name: "Welcome", Subject: "Welcome", Type: "template"}},
			Segments: []mautic.Segment{{ID: 3, Name: "Customers", Contacts: 40}}}},
		"marketing-email-edit": {Title: "Marketing", Marketing: &MarketingView{Configured: true, Tab: "emails",
			Email:    &mautic.Email{ID: 1, Name: "Spring offer", Subject: "Spring is here", Type: "list", HTML: "<p>Hi</p>", Segments: []int64{3}},
			Segments: []mautic.Segment{{ID: 3, Name: "Customers"}}}},
		"marketing-campaigns": {Title: "Marketing", Marketing: &MarketingView{Configured: true, Tab: "campaigns",
			Campaigns: []mautic.Campaign{{ID: 5, Name: "Onboarding", Description: "First week", Published: true, Contacts: 12}}}},
		"marketing-campaign-new": {Title: "Marketing", Marketing: &MarketingView{Configured: true, Tab: "campaigns", New: true,
			Emails: []mautic.Email{{ID: 2, Name: "Welcome"}}, Segments: []mautic.Segment{{ID: 3, Name: "Customers"}}}},
		"marketing-segments": {Title: "Marketing", Marketing: &MarketingView{Configured: true, Tab: "segments",
			Segments: []mautic.Segment{{ID: 3, Name: "Customers", Description: "Paying", Contacts: 40}}}},
		"timereport-nobody-logged": {Title: "Time report", ReportFrom: "2026-11-01", ReportTo: "2026-11-30",
			ReportWhoOptions: []timelog.ReportTotal{{PrincipalID: "p1", PersonName: "Ann Lee"}, {PrincipalID: "p2", PersonName: "Bo Diaz"}},
			ReportNotice:     "Nothing to export: the people you chose have no finished time between 2026-11-01 and 2026-11-30. Widen the dates above, press Show, and try again."},
		"timereport-filtered": {Title: "Time report", ReportFrom: "2026-11-01", ReportTo: "2026-11-30",
			Totals:    []timelog.ReportTotal{{PrincipalID: "p1", PersonName: "Ann Lee", Minutes: 120}},
			ReportWho: []string{"p1"}, ReportWhoOptions: manyPeople(),
			ReportApproval: "pending", ReportTeam: "t1", ReportTag: "Billable", ReportFilterQS: "&approval=pending&team=t1&tag=Billable&people=p1",
			ReportTeams:      []*teams.Team{{ID: "t1", Name: "Field"}},
			ReportTagOptions: []timelog.Tag{{ID: "g1", Name: "Billable"}}},
		"timereport-person-approval": {Title: "Time report", ReportFrom: "2026-11-01", ReportTo: "2026-11-30", ReportPerson: "p1", ReportPersonName: "Carlos Torrijos", ReportTotal: 180,
			ReportWhoOptions:   manyPeople(),
			ReportTeams:        []*teams.Team{{ID: "t1", Name: "Field"}},
			ReportTagOptions:   []timelog.Tag{{ID: "g1", Name: "Onsite"}},
			ReportSpaceOptions: []*plant.Space{{ID: "s1", Name: "MCS1002 Beachwood Ohio", Path: "Engineering / White Team Service / MCSI / MCS1002 Beachwood Ohio"}},
			Report: []timelog.ReportRow{
				{ID: "a1", PrincipalID: "p1", PersonName: "Carlos Torrijos", DocTitle: "Panel Integration", LevelSpace: "White Team Service", LevelCustomer: "MCSI", LevelPhase: "MCS1002 Beachwood Ohio", Tags: []string{"Onsite"}, StartedAt: time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC), Minutes: 480, Approval: timelog.ApprovalApproved},
				{ID: "a2", PrincipalID: "p1", PersonName: "Carlos Torrijos", DocTitle: "Panel Integration", LevelSpace: "White Team Service", LevelCustomer: "MCSI", LevelPhase: "MCS1002 Beachwood Ohio", Tags: []string{"Onsite"}, StartedAt: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC), Minutes: 360, Approval: timelog.ApprovalPending,
					Note: "Electrical Assembly: assembly of electrical power and control cabinet including installation of components, drawings, client requirements review, equipment layout, cab mounting, wiring of the main disconnect and the drive cabinet, labeling, and a first power-up check with the customer."},
				{ID: "a3", PrincipalID: "p1", PersonName: "Carlos Torrijos", StartedAt: time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC), Minutes: 120, Approval: timelog.ApprovalPending, Note: "short note"}}},
		"marketing-contacts": {Title: "Marketing", Marketing: &MarketingView{Configured: true, Tab: "contacts", Total: 2,
			Contacts: []mautic.Contact{{ID: 7, First: "Ann", Last: "Lee", Email: "ann@example.com", Company: "Acme", Tags: []string{"vip"}, LastActive: "2026-11-20 10:00:00", DoNotEmail: true},
				{ID: 5, Email: "bob@example.com"}}}},
		"marketing-contact": {Title: "Marketing", Marketing: &MarketingView{Configured: true, Tab: "contacts",
			Contact:  &mautic.Contact{ID: 7, First: "Ann", Last: "Lee", Email: "ann@example.com", Company: "Acme", Tags: []string{"vip"}},
			Segments: []mautic.Segment{{ID: 3, Name: "Customers"}}, Emails: []mautic.Email{{ID: 11, Name: "Spring"}}}},
		"forms-off": {Title: "Forms", FormsArea: &FormsView{}},
		"forms-list": {Title: "Forms", FormsArea: &FormsView{Configured: true, Forms: []FormRow{
			{Form: forms.Form{ID: "f1", Name: "Feedback", Status: forms.InProgress, Questions: []forms.Question{{ID: "q1", Type: "openText", Headline: "Anything else?"}}}, Label: "Live"},
			{Form: forms.Form{ID: "f2", Name: "Event", Status: forms.Draft}, Label: "Scheduled", PublishDate: "2026-12-01"}}}},
		"forms-edit": {Title: "Forms", FormsArea: &FormsView{Configured: true,
			Form:      &FormRow{Form: forms.Form{ID: "f1", Name: "Feedback", Status: forms.InProgress}, Label: "Live", PublishDate: "2026-12-01"},
			Questions: "[text] Anything else?"}},
		"forms-results": {Title: "Forms", FormsArea: &FormsView{Configured: true,
			Form:     &FormRow{Form: forms.Form{ID: "f1", Name: "Feedback"}, Label: "Live"},
			Results:  &forms.Results{Total: 2, Finished: 1, Responses: []forms.Response{{ID: "r1", Created: "2026-11-20T10:00:00Z", Finished: true, Answers: map[string]any{"q1": "Great"}}}},
			Headings: map[string]string{"q1": "Anything else?"}, Order: []string{"q1"}}},
		"documents-dept": func() page {
			eng, white, emb := "e-eng", "e-white", "e-emb"
			sp := func(id, name, kind string, parent *string, n int) *plant.Space {
				return &plant.Space{ID: id, Name: name, Kind: kind, ParentID: parent, Documents: n}
			}
			root := &orgNode{Space: sp(eng, "Engineering", "department", nil, 0), Open: true, Selected: true}
			root.Children = []*orgNode{
				{Space: sp(emb, "Embernet", "folder", &eng, 12), Children: []*orgNode{{Space: sp("e-plat", "Platform", "folder", &emb, 40)}, {Space: sp("e-rel", "Releases", "folder", &emb, 7)}}},
				{Space: sp(white, "White Team", "folder", &eng, 88)},
				{Space: sp("e-red", "Red Team", "folder", &eng, 3)},
			}
			q := docs.Query{SpaceID: &eng, Direct: true}
			return page{Title: "Everything", Heading: "Everything", Wide: true, SpaceID: eng, SpaceName: "Engineering", Query: q, ViewKind: "table", Base: "/documents", Total: 0, Shown: 0, ClosedHidden: 1,
				Org:           []*orgNode{root, {Space: sp("s-sales", "Sales", "department", nil, 239)}},
				Crumbs:        []crumb{{ID: eng, Name: "Engineering"}},
				SpaceChildren: []*plant.Space{sp("p-click", "Line 3 backlog", "project", &eng, 14)},
				Tabs:          []ViewTab{{Kind: "table", Label: "Table", Href: "/documents?space=e-eng&view=table", On: true}, {Kind: "board", Label: "Board", Href: "/documents?space=e-eng&view=board"}},
				Statuses:      docs.Statuses}
		}(),
		"documents-sub": func() page {
			eng, emb, plat := "e-eng", "e-emb", "e-plat"
			sp := func(id, name, kind string, parent *string, n int) *plant.Space {
				return &plant.Space{ID: id, Name: name, Kind: kind, ParentID: parent, Documents: n}
			}
			root := &orgNode{Space: sp(eng, "Engineering", "department", nil, 0), Open: true}
			mid := &orgNode{Space: sp(emb, "Embernet", "folder", &eng, 12), Open: true}
			leaf := &orgNode{Space: sp(plat, "Platform", "folder", &emb, 40), Selected: true, Open: true,
				Children: []*orgNode{{Space: sp("e-api", "API", "folder", &plat, 5)}}}
			mid.Children = []*orgNode{leaf}
			root.Children = []*orgNode{mid}
			q := docs.Query{SpaceID: &plat}
			return page{Title: "Everything", Heading: "Everything", Wide: true, SpaceID: plat, Query: q, ViewKind: "table", Base: "/documents", Total: 45, Shown: 45,
				Org:      []*orgNode{root},
				Crumbs:   []crumb{{ID: eng, Name: "Engineering"}, {ID: emb, Name: "Embernet"}, {ID: plat, Name: "Platform"}},
				Tabs:     []ViewTab{{Kind: "table", Label: "Table", Href: "/documents?space=e-plat&view=table&inside=1", On: true}},
				Statuses: docs.Statuses}
		}(),
		"social-off":  {Title: "Social", SocialArea: &SocialView{}},
		"social-none": {Title: "Social", SocialArea: &SocialView{Configured: true}},
		"social-posts": {Title: "Social", SocialArea: &SocialView{Configured: true,
			Channels: []social.Channel{{ID: "c1", Name: "Fireball", Kind: "linkedin"}},
			Posts: []social.Post{{ID: "p1", Content: "Hello", PublishDate: "2026-11-22T10:00:00Z", State: "QUEUE"}, {ID: "p2", Content: "Draft", PublishDate: "2026-11-23T10:00:00Z", State: "DRAFT"},
				{ID: "p3", Content: "Out", PublishDate: "2026-11-20T10:00:00Z", State: "PUBLISHED"}}}},
		"social-activity": {Title: "Social", SocialArea: &SocialView{Configured: true, Tab: "activity",
			Notifications: []social.Notification{{ID: "n1", Content: "Your post to X was published successfully", CreatedAt: "2026-11-20T10:00:00.000Z"}}}},
		"social-media": {Title: "Social", SocialArea: &SocialView{Configured: true, Tab: "media",
			Media: []social.Media{{ID: "m1", OriginalName: "banner.png", Path: "https://u.example/banner.png", CreatedAt: "2026-11-20T09:12:00.000Z"}}}},
		"tools-list": {Title: "Tools", ToolsOn: true, ToolsList: &ToolsView{Tools: []tools.Tool{{Name: "Ops", Description: "Orders and invoices", Href: "https://ops.example"}, {Name: "Vord", Description: "Your account", Href: "https://vord.example", Note: "Sign in with Vord"}}}},
		"tools-none": {Title: "Tools", ToolsList: &ToolsView{}},

		"person-everything":   everything,
		"person-not-admin":    notAdmin,
		"person-of-the-owner": ofOwner,
		"person-read-only":    readOnly,
		"person-asks-access":  asks,
		"people": {Title: "People", SearchText: "dav",
			Persons: []auth.Person{{PrincipalID: "p1", DisplayName: "David", Status: "active"}},
			Grants:  map[string]authz.Held{"p1": {authz.Finance: true}}, Grantable: authz.Grantable},

		"approvals-overview": approvals("", ""),
		"approvals-white":    approvals("white", ""),
		"approvals-gabriel":  approvals("white", "p1"),
		"approvals-request": {Title: "Approvals", DeptToDecide: []*deptreq.Request{req},
			AllDepartments: []deptreq.Department{engd, white}, Approval: &ApprovalView{}},
		"deptrequest-pending": {Title: "My departments", AllDepartments: []deptreq.Department{engd, white}, MyDeptRequest: req},

		"imported": {Title: "Imported hours", ImportedCount: 3, ImportedMinutes: 600,
			ImportedByPerson: []ImportedGroup{{PersonID: "p1", PersonName: "Gabriel", Count: 2, Minutes: 480}},
			ImportedManual: []timelog.ImportedEntry{{ID: "e9", DocumentID: "d9", DocTitle: "Shared job",
				PersonName: "Pat", Minutes: 120, StartedAt: end, Assignees: []string{"Aria", "Gabriel"}}},
			People: []docs.People{{ID: "p1", Name: "Gabriel"}}},
		"pdf": {Title: "Safety manual", Doc: &docs.Document{ID: "d1", Kind: docs.KindPDF, Title: "Safety manual"},
			Attachments: []docs.Attachment{{FileID: "f1", Filename: "safety-manual.pdf", ContentType: "application/pdf", Size: 120000}}},

		"admindepartments": {Title: "Departments", CanManageSpaces: true, CanAdminSpaces: true,
			Spaces: []*plant.Space{
				{ID: "mine", Name: "White Team", Kind: "folder", Depth: 0, Path: "White Team", Documents: 2},
				{ID: "mine-sub", Name: "Standard Products", Kind: "folder", Depth: 1, ParentID: &mineID, Path: "White Team / Standard Products", Documents: 5},
				{ID: "theirs", Name: "Sales", Kind: "folder", Depth: 0, Path: "Sales", Documents: 1},
			},
			SpaceHasChildren: map[string]bool{"mine": true},
			ManageableSpaces: map[string]bool{"mine": true, "mine-sub": true}},

		"spaceaccess": {Title: "Access to Alpha",
			AccessSpace: &plant.Space{ID: "alpha", Name: "Alpha", Path: "Dept / Projects / Alpha"},
			Delegations: []plant.Delegation{
				{PersonID: "p1", Name: "Carol", Email: "carol@example.test", Contractor: true, Level: core.AccessEdit, ExpiresAt: &end},
				{PersonID: "p2", Name: "Dan", Level: core.AccessView, ExpiresAt: &end, Expired: true},
				{PersonID: "p3", Name: "Eve", Level: core.AccessComment},
			}},
		"spaceaccess-empty": {Title: "Access to Alpha",
			AccessSpace: &plant.Space{ID: "alpha", Name: "Alpha", Path: "Alpha"},
			Message:     "Nobody here signs in with that address. Ask an admin to add the account first."},

		"dailyreport-form": {Title: "File today's report", RepDay: "2026-10-26", RepSpace: "sp2",
			RepTree: []*plant.Space{{ID: "sp1", Path: "Engineering"}, {ID: "sp2", Path: "Daily reports"}},
			RepBody: "kept text", RepError: "Write what you did today, or add a photo."},
		"dailyreports-rollup": {Title: "Daily reports", RepFrom: "2026-10-20", RepTo: "2026-10-26",
			RepPDFHref: "/reports/daily.pdf?from=2026-10-20&to=2026-10-26",
			RepEntries: []*reportView{{
				ReportEntry: rollup, BodyHTML: "<p>Done: wiring</p>",
				Photos:   []docs.Attachment{{FileID: "f1", Filename: "panel.jpg"}},
				Comments: []*channels.Message{{AuthorName: "Yara", Body: "thanks", CreatedAt: end}},
			}}},
		"dailyreports-filed": {RepMineToday: "abc", RepFrom: "a", RepTo: "b"},
		// The roll call: Red Team with one missing, one waiting for approval and one exempt; Sales all filed.
		"dailyreports-roll": {Title: "Daily reports", RepFrom: "2026-12-16", RepTo: "2026-12-22", RollDay: "2026-12-22", RollToday: "2026-12-22",
			RepStatus: "submitted", RepOpen: true,
			RepRoll: &reportroll.Roll{Day: "2026-12-22", Departments: []reportroll.Department{
				{SpaceID: "rt", Path: "Engineering / Red Team",
					Missing: []reportroll.Person{{ID: "p-owen", Name: "Owen"}},
					Filed:   []reportroll.Person{{ID: "p-nidia", Name: "Nidia", DocID: "d-nidia", Status: "approved"}, {ID: "p-david", Name: "David", DocID: "d-david", Status: "submitted"}},
					Exempt:  []reportroll.Person{{ID: "p-lucas", Name: "Lucas", ExemptUntil: "2027-01-04"}, {ID: "p-patrick", Name: "Patrick"}},
					Away:    []reportroll.Person{{ID: "p-jeff", Name: "Jeff", OutUntil: "2027-01-01"}}},
				{SpaceID: "sales", Path: "Sales", Filed: []reportroll.Person{{ID: "p-jeff", Name: "Jeff", DocID: "d-jeff", Status: "approved"}}}}},
			RepEntries: []*reportView{{
				ReportEntry: &docs.ReportEntry{ID: "d-david", Day: "2026-12-22", Author: "David", SpacePath: "Finance", Status: "submitted", Approver: "Yessid"},
				BodyHTML:    "<p>Closed the month</p>", Excerpt: "Closed the month",
			}}},
		"github-none": {GitHubArea: &GitHubView{Configured: true}},
		"github-connected": {GitHubArea: &GitHubView{Configured: true, Connected: true, Login: "octo", Days: 30, Chosen: []string{"org/app"},
			Choices: []GitHubChoice{{Name: "org/app", Private: true, Chosen: true}, {Name: "org/site"}},
			Total:   &github.Metrics{Commits: 42, PRsOpened: 9, PRsMerged: 7, IssuesOpened: 4, IssuesClosed: 3, Releases: 2, Runs: 30, RunsPassed: 27, RunsFailed: 3},
			Repos:   []github.Metrics{{Repo: "org/app", Commits: 42, PRsOpened: 9, PRsMerged: 7, IssuesOpened: 4, IssuesClosed: 3, Releases: 2, LatestRelease: "v2.0.0", Runs: 30, RunsPassed: 27, RunsFailed: 3}}}},
		"dashboard-not-filed": {Dash: &dashboard{ReportDay: "2026-10-26"}},
		"dashboard-filed":     {Dash: &dashboard{ReportDay: "2026-10-26", ReportID: "rid"}},
		"dashboard-numbers": {Dash: &dashboard{ReportDay: "2026-10-26", Stats: &statsPanel{
			Person: personRef{ID: "me", Name: "Me"}, Self: true,
			Groups: []statGroup{
				{Key: "hours", Title: "Hours", Tiles: []statTile{
					{Label: "Logged this week", Value: "12h 30m", Detail: "5 entries", Period: "16 to 22 Nov", Href: "/time?from=2026-11-16",
						Of: "40h", Percent: 31, HasPercent: true, Note: "No weekly hours are set for this person, so the standard 40 hour week is used."},
					{Label: "Sent back", Value: "1h", Period: "1 to 17 Nov", Href: "/time?from=2026-11-01&span=month", Tone: "bad"},
				}},
				{Key: "work", Title: "Work", Tiles: []statTile{
					{Label: "Overdue", Value: "3", Period: "due before 17 Nov", Href: "/documents?f=status%3Aany_of%3Atodo", Tone: "bad"},
				}},
				{Key: "deals", Title: "Deals", Tiles: []statTile{
					{Label: "Open pipeline", Value: "$12,500", Detail: "4 open deals", Period: "right now", Href: "/deals?view=table&owner=me&open=1"},
				}},
				{Key: "customers", Title: "Customers", Tiles: []statTile{
					{Label: "Customers", Value: "19", Detail: "40 people on file", Period: "right now", Href: "/companies?kind=customer"},
					{Label: "Sites on file", Value: "14", Period: "right now", Href: "/companies?kind=customer"},
					{Label: "Open service work", Value: "7", Period: "right now", Href: "/companies?kind=customer"},
					{Label: "Service work done", Value: "2", Period: "November 2026", Href: "/reports/service"},
				}},
			},
			Weeks:       []barRow{{Label: "9 Nov", Value: "30h", Percent: 75, Href: "/time?from=2026-11-09"}, {Label: "16 Nov", Value: "12h 30m", Percent: 31, Href: "/time?from=2026-11-16", Current: true}},
			WeeksTarget: "40h",
			Stages:      []barRow{{Label: "Proposal", Value: "2, $10,000", Percent: 100, Href: "/deals?view=table&owner=me&stage=proposal"}},
			Recent: []recentRow{{Kind: "Deal won", Title: "Line upgrade", Detail: "$4,000", Href: "/deals/d1"},
				{Kind: "Service work", Title: "Pickle line fault", Detail: "Ohio Pickling", When: "2 Dec", Href: "/documents/d9"}},
		}}},
		"dashboard-numbers-picker": {Dash: &dashboard{Stats: &statsPanel{
			Person: personRef{ID: "p2", Name: "Aria"}, Self: false,
			People: []personRef{{ID: "me", Name: "Me"}, {ID: "p2", Name: "Aria"}},
			Groups: []statGroup{{Key: "work", Title: "Work", Tiles: []statTile{{Label: "Open and assigned", Value: "7", Period: "right now", Href: "/documents"}}}},
		}}},
		"time-colleague": {Title: "My time", TimeOf: &personRef{ID: "p2", Name: "Aria"}, TimeMonth: true,
			WeekFrom: end, WeekTo: end.AddDate(0, 1, 0), PrevWeek: "2026-10-01", NextWeek: "2026-12-01",
			MyMinutes: 600, MyTimeBack: "/time?from=2026-11-01&span=month&person=p2",
			MyTime: []timelog.Entry{{ID: "t1", PrincipalID: "p2", PersonName: "Aria", StartedAt: end, EndedAt: &end, Minutes: &min, Note: "wiring"}}},
		"time-own": {Title: "My time", WeekFrom: end, WeekTo: end.AddDate(0, 0, 7), PrevWeek: "2026-11-09", NextWeek: "2026-11-23",
			MyMinutes: 90, MyTimeBack: "/time?from=2026-11-16",
			MyTime: []timelog.Entry{{ID: "t1", PrincipalID: "me", PersonName: "Me", StartedAt: end, EndedAt: &end, Minutes: &min, Note: "wiring"}}},
		"contacts-typed": {Title: "Contacts", SalesOn: true, SalesNav: true, TypeSel: "vendor", ExportURL: "/contacts.csv",
			CompanyTypes: []crm.CompanyType{{Key: "client", Label: "Customer"}, {Key: "vendor", Label: "Vendor", ERPRole: "supplier"}, {Key: "reseller", Label: "Reseller or channel"}},
			TypeCounts: []crm.TypeCount{{Type: crm.CompanyType{Key: "client", Label: "Customer"}, Companies: 34, Contacts: 120},
				{Type: crm.CompanyType{Key: "vendor", Label: "Vendor"}, Companies: 15, Contacts: 41},
				{Type: crm.CompanyType{Key: "reseller", Label: "Reseller or channel"}, Companies: 2, Contacts: 3}},
			ContactRows: []*crm.ContactRow{
				{Contact: crm.Contact{ID: "p1", Name: "Vera Vendor", CompanyName: "Parts Supply Inc"}, CompanyTypeLabels: []string{"Vendor"}},
				{Contact: crm.Contact{ID: "p2", Name: "Pat Partner"}, TypeKeys: []string{"vendor", "reseller"}, TypeLabels: []string{"Vendor", "Reseller or channel"}}}},
		"followups-typed": {Title: "Follow-ups", SalesOn: true, TypeSel: "vendor",
			TypeCounts: []crm.TypeCount{{Type: crm.CompanyType{Key: "client", Label: "Customer"}}, {Type: crm.CompanyType{Key: "vendor", Label: "Vendor"}}},
			Desk:       &deskData{Status: "open"}},
		"companies-grouped": {Title: "Companies", SalesOn: true, CRMGroup: "kind",
			CRMGroupOptions: crm.GroupOptions("companies"), CRMRowGroups: []string{"vendor", "vendor", "customer"},
			CRMGroupCounts: map[string]int{"vendor": 12, "customer": 4}, CRMViewsOn: true, ListFrom: "/companies?group=kind",
			CRMViews: []*crmviews.View{{ID: "v1", OwnerID: "me", OwnerName: "Me", List: "companies", Name: "Vendors by owner", Query: "kind=vendor&group=owner"},
				{ID: "v2", OwnerID: "p2", OwnerName: "Aria", List: "companies", Name: "Open accounts", Query: "group=kind", Shared: true}},
			CompanyRows: []*crm.CompanyRow{
				{Company: crm.Company{ID: "c1", Name: "Baldor Electric", Kind: "vendor"}, OwnerName: "Aria"},
				{Company: crm.Company{ID: "c2", Name: "Acme Motors", Kind: "vendor"}},
				{Company: crm.Company{ID: "c3", Name: "Acme Paint", Kind: "customer"}, OwnerName: "Me"}},
			CompanyKinds: crm.Kinds, Me: "me"},
		"new-purchase-order": {Title: "New", Kind: "purchase_order", KindLabel: "purchase order", HasTask: true, SupplierRequired: true,
			Suppliers: []SupplierChoice{{ID: "s1", Name: "Grainger"}, {ID: "s2", Name: "Motion Industries", NoTaxID: true}}},
		"new-purchase-order-optional": {Title: "New", Kind: "purchase_order", KindLabel: "purchase order", HasTask: true,
			Suppliers: []SupplierChoice{{ID: "s1", Name: "Grainger"}}},
		"new-purchase-order-no-suppliers": {Title: "New", Kind: "purchase_order", KindLabel: "purchase order", HasTask: true, SupplierRequired: true},
		"new-task":                        {Title: "New", Kind: "task", KindLabel: "task", HasTask: true},
		"archive": {Title: "Archive", ArchiveGroups: []ArchiveGroup{
			{Title: "Documents and work", Items: []ArchiveItem{
				{Kind: "document", Label: "Work order", ID: "w1", Name: "Replace the infeed belt", By: "Dana Reyes", At: "2026-12-02 10:15"},
				{Kind: "document", Label: "Task", ID: "t1", Name: "Order grease", By: "", At: ""}}},
			{Title: "Sites", Items: []ArchiveItem{{Kind: "site", Label: "Site", ID: "s1", Name: "North plant", ParentID: "c1", By: "Pat Ryan", At: "2026-12-01 16:40"}}},
			{Title: "Marketing people", Items: []ArchiveItem{{Kind: "marketing_contact", Label: "Person", ID: "12", Name: "Ada Lovelace", By: "Pat Ryan", At: "2026-12-02 09:00"}}},
			{Title: "Custom fields", Items: []ArchiveItem{{Kind: "property", Label: "Custom field", ID: "p1", Name: "Region", Scope: "company", By: "Pat Ryan", At: "2026-12-02 11:30"}}},
			{Title: "Canvas cards", Items: []ArchiveItem{{Kind: "canvas_node", Label: "Canvas card", ID: "n1", Name: "Line 4 layout", ParentID: "cv1", By: "Dana Reyes", At: "2026-12-02 12:00"}}}}},
		"archive-empty":    {Title: "Archive"},
		"archive-restored": {Title: "Archive", Flash: "Restored."},
		"crmfavorites": {Title: "Favorites", SalesOn: true, FavoriteItems: []FavoriteItem{
			{Kind: "Company", Name: "Baldor Electric", Detail: "vendor", Href: "/companies/c1"},
			{Kind: "Contact", Name: "Ada Lovelace", Detail: "Acme Motors", Href: "/contacts/k1"},
			{Kind: "Deal", Name: "Press brake retrofit", Detail: "Proposal $12,500.00", Href: "/deals/d1"}}},
		"company-favorite": {Title: "Baldor Electric", SalesOn: true, IsFavorite: true, FavoriteType: "company",
			Company: &crm.Company{ID: "c1", Name: "Baldor Electric", Kind: "vendor"}, CompanyKinds: crm.Kinds, Details: &crm.Details{}},
		"company-plain": {Title: "Acme Motors", SalesOn: true, FavoriteType: "company",
			Company: &crm.Company{ID: "c2", Name: "Acme Motors", Kind: "vendor"}, CompanyKinds: crm.Kinds, Details: &crm.Details{}},
		"company-with-sites": {Title: "Cast Nylons", SalesOn: true, KBURL: "https://ops.example", FavoriteType: "company",
			Company: &crm.Company{ID: "c3", Name: "Cast Nylons", Kind: "customer"}, CompanyKinds: crm.Kinds, Details: &crm.Details{},
			Sites: []*crm.Site{
				{ID: "s1", CompanyID: "c3", Name: "CNY0500 Line Retrofit", Kind: "project", Location: "4300 Hamann Parkway, Willoughby, Ohio 44094",
					EquipmentNotes: "Two PowerFlex 755 drives and a CompactLogix on the extruder line."},
				{ID: "s2", CompanyID: "c3", Name: "Main address", Kind: "office", Street: "4300 Hamann Parkway", City: "Willoughby", State: "OH", Postcode: "44094"}},
			ServiceSpaces: []crm.ServiceSpace{{ID: "sp1", Name: "Cast Nylon", Path: "White Team Service / Cast Nylon"}}},
		"company-in-emberops": {Title: "Baldor Electric", SalesOn: true, FavoriteType: "company",
			Company: &crm.Company{ID: "c1", Name: "Baldor Electric", Kind: "customer"}, CompanyKinds: crm.Kinds, Details: &crm.Details{},
			EmberOps: []crm.EmberOpsLink{{Label: "Customer", URL: "https://ops.example/app/customer/Baldor%20Electric"}}},
		"document-time-refused": {Title: "Replace the guard switch", Doc: &docs.Document{ID: "d1", Kind: "task", Title: "Replace the guard switch",
			Task: &docs.TaskFields{Status: "todo"}},
			Tags:     []timelog.Tag{{ID: "t1", Name: "Onsite"}, {ID: "t2", Name: "Remote"}},
			TimeForm: &TimeForm{Error: "Minutes go from 0 to 59. Put whole hours in the Hours box.", Hours: "1", Mins: "75", On: "2026-11-18", Note: "wired the panel", Tags: []string{"t2"}}},
		"document-time-fix": {Title: "Replace the guard switch", Doc: &docs.Document{ID: "d1", Kind: "task", Title: "Replace the guard switch",
			Task: &docs.TaskFields{Status: "todo"}},
			TimeEntries: []timelog.Entry{
				{ID: "e1", PrincipalID: "me", PersonName: "Me", StartedAt: end, EndedAt: &end, Minutes: &min, Note: "wiring"},
				{ID: "e2", PrincipalID: "me", PersonName: "Me", StartedAt: end, EndedAt: &end, Minutes: &quarter, Note: "testing"}},
			TimeForm: &TimeForm{Fix: &EntryFix{ID: "e2", Error: "Enter how long it took: hours, minutes, or both.", Hours: "", Mins: "", On: "2026-11-16", Note: "testing"}}},
		"document-estimate-set": {Title: "Replace the guard switch", Doc: &docs.Document{ID: "d1", Kind: "task", Title: "Replace the guard switch",
			Task: &docs.TaskFields{Status: "todo"}}, Effort: &timelog.Effort{EstimateMinutes: &estimate}},
		"blocklist": {Title: "Block list", CanManageBlocklist: true,
			Blocklist: []blockRow{
				{ID: "b1", Kind: "company", Name: "TS Controls", Domain: "ts-controls.com", Reason: "per Eric 2026-12-03", By: "Eric", When: "2026-12-03"},
				{ID: "b2", Kind: "person", Name: "Pat Direct", Email: "pat@gmail.example", By: "Eric", When: "2026-12-03"}},
			BlocklistRemoved: []blockRow{{ID: "b3", Kind: "person", Name: "Lee Old", Email: "lee@old.example", Reason: "asked to come off", By: "Eric", When: "2026-11-01", RemovedBy: "Eric", RemovedAt: "2026-11-20"}}},
		"blocklist-reader": {Title: "Block list", Blocklist: []blockRow{{ID: "b1", Kind: "company", Name: "TS Controls", Domain: "ts-controls.com", By: "Eric", When: "2026-12-03"}}},
		"blocklist-empty":  {Title: "Block list", CanManageBlocklist: true},
		"retention-full": {Title: "Retention and legal hold", WS: &WSPage{Admin: true, Scopes: workspace.Scopes, Ran: "2 messages",
			Policies: []workspace.Policy{{ID: "p1", Scope: "messages", Days: 365, Enabled: true}},
			Swept:    map[string]int{"messages": 2},
			Holds: []workspace.Hold{{ID: "h1", Name: "Forecast matter", Matter: "Acme v. Us", CustodianNames: []string{"Ada Lovelace"}, CreatedBy: "Yara"},
				{ID: "h2", Name: "Old hold", ReleasedBy: "Yara", ReleasedAt: &released}},
			People: owners}},
		"ediscovery-results": {Title: "eDiscovery", WS: &WSPage{Admin: true, Term: "forecast", Searched: true, CSVURL: "/settings/ediscovery.csv?term=forecast", People: owners,
			Hits: []workspace.Hit{{Kind: "message", ID: "m1", Author: "Ada Lovelace", Title: "general", Excerpt: "quarterly forecast notes", Archived: true},
				{Kind: "document", ID: "d1", Author: "Grace Hopper", Title: "Forecast model"}}}},
		"matters-full": {Title: "Matters", WS: &WSPage{Admin: true, Ran: "Saved", Term: "filing", Searched: true, CSVURL: "/settings/matters/mt1/search.csv?term=filing", People: owners,
			Folders: []workspace.Folder{{ID: "f1", Path: "Clients / Acme"}, {ID: "f2", Path: "Clients / Acme / Filings"}},
			Matters: []workspace.Matter{{ID: "mt1", Name: "Doe v Acme", Client: "Acme", Reference: "2026-114", RetentionDays: func() *int { n := 2555; return &n }()},
				{ID: "mt2", Name: "Old case", ClosedAt: &released}},
			Matter: &workspace.Matter{ID: "mt1", Name: "Doe v Acme", Client: "Acme", Reference: "2026-114", Spaces: []string{"f1"}, Terms: []string{"Doe v Acme"}, RetentionDays: func() *int { n := 2555; return &n }()},
			Hits:   []workspace.Hit{{Kind: "email", ID: "e1", Author: "client@acme.example", Title: "Filing deadline"}, {Kind: "document", ID: "d1", Author: "Grace Hopper", Title: "Engagement letter", Archived: true}}}},
		"workspaceimport-full": {Title: "Import from Google Workspace or Microsoft 365", WSImport: &WorkspaceImportPage{Notice: "Started.",
			Choices: []connect.ImportChoice{{Provider: "google", Label: "Google Workspace", Files: true, Calendar: true, Mail: true}},
			Imports: []connect.Import{{ID: "i1", Provider: "google", Kind: "files", Status: "running", Folders: 3, Files: 12},
				{ID: "i2", Provider: "google", Kind: "calendar", Status: "done", Events: 840, Skipped: 1, Notes: []string{"a.pdf is over 50 MB and was left where it is"}},
				{ID: "i3", Provider: "google", Kind: "mail", Status: "done", Messages: 5200}}}},
		"usage-full": {Title: "Usage report", WS: &WSPage{Admin: true, From: "2026-11-12", To: "2026-12-12", Bytes: "3.2 MB", CSVURL: "/settings/usage.csv",
			Totals: workspace.UsageTotals{People: 3, ActivePeople: 2, Messages: 40, Documents: 5, Files: 7},
			Usage:  []workspace.UsageRow{{PrincipalID: "u1", Name: "Ada Lovelace", Messages: 30, Documents: 3, Files: 7, Bookings: 1, Devices: 2}, {PrincipalID: "u2", Name: "Alan Turing"}}}},
		"mail-notset":  {Title: "Mail", MX: &MXPage{Admin: true}},
		"mail-connect": {Title: "Mail", MX: &MXPage{Configured: true, Folder: "Inbox"}},
		"mail-list": {Title: "Mail", MX: &MXPage{Configured: true, Connected: true, Address: "sam@example.com", Folder: "Inbox", Total: 2,
			Folders:  []mail.Folder{{Name: "Inbox", Unseen: 1, Total: 2}, {Name: "Archive"}},
			Messages: []mail.Summary{{UID: 2, From: "Ada <ada@example.com>", Subject: "Slab pour on Friday", Date: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)}, {UID: 1, From: "Alan <alan@example.com>", Subject: "Parts order", Seen: true, Date: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}}}},
		"mail-message": {Title: "Mail", MX: &MXPage{Configured: true, Connected: true, Address: "sam@example.com", Folder: "Inbox",
			Message: &mail.Message{Summary: mail.Summary{UID: 2, From: "Ada <ada@example.com>", Subject: "Slab pour on Friday"}, To: []string{"sam@example.com"}, Text: "The pour is booked for 07:00.", Attachments: []string{"plan.pdf"}}}},
		"mail-write":      {Title: "Write mail", MX: &MXPage{Configured: true, Connected: true, Address: "sam@example.com", Compose: true, To: "ada@example.com", Subject: "Re: Slab pour on Friday"}},
		"mailserver-form": {Title: "Mail server", MX: &MXPage{Admin: true, Configured: true, Server: mail.Server{IMAPHost: "mail.example.com", IMAPPort: 993, IMAPSecurity: "tls", SMTPHost: "mail.example.com", SMTPPort: 465, SMTPSecurity: "tls"}}},
		"assistant-off":   {Title: "Assistant", AI: &AIPage{History: "[]"}},
		"assistant-chat": {Title: "Assistant", AI: &AIPage{On: true, Admin: true, Model: "llama3.1:8b", History: `[{"r":"user","t":"What is open on the slab job?"},{"r":"assistant","t":"Task 42: pour the slab."}]`,
			Turns: []AITurn{{Role: "user", Text: "What is open on the slab job?"}, {Role: "assistant", Text: "Task 42: pour the slab."}}}},
		"assistantsettings-ok": {Title: "Assistant settings", AI: &AIPage{On: true, Admin: true, Endpoint: "http://model.ns.svc.cluster.local:11434/v1", Model: "llama3.1:8b", KeySet: true,
			Test: &AITest{OK: true, Model: "llama3.1:8b", Models: []string{"llama3.1:8b", "gemma3:4b"}, Reply: "ready", Latency: "1.2s"}}},
		"assistantsettings-failed": {Title: "Assistant settings", AI: &AIPage{On: true, Admin: true, Endpoint: "http://model.ns.svc.cluster.local:11434/v1", Model: "llama3.1:8b",
			Test: &AITest{Model: "llama3.1:8b", Error: "assistant: the model server refused the API key"}}},
		"aiconnect-admin": {Title: "Connect your AI", AIConnect: &AIConnectPage{MCPURL: "https://hearth.fireballz.ai/mcp", ClientID: "hearth-mcp", Audience: "hearth-mcp", Role: "fireball-staff",
			AssistantOn: true, Prompt: dailyReportPrompt, ReportDay: "2026-12-22", ReportFiled: true, Admin: true, BYOAllowed: true,
			Lines:       []AIConnectLine{{Name: "Claude (claude.ai, Desktop, mobile)", Steps: "Settings, Connectors, Add custom connector.", DocsURL: "https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp"}},
			Connections: []AIConnection{{PrincipalID: "p1", Person: "Danny", Client: "claude", LastUsed: "2026-12-22 17:05", Calls: 4}, {PrincipalID: "p2", Person: "Jeff", Client: "grok", LastUsed: "2026-12-21 16:40", Calls: 2, Revoked: true}}}},
		"reportapprovals-admin": {Title: "Report approvals", RA: &RAPage{Admin: true, Waiting: []RAWaiting{{DocID: "d1", Title: "Daily report, 2026-12-22", Author: "David", Approver: "Yessid", Day: "2026-12-22", FiledAt: "2026-12-22 17:10"}},
			Departments: []reportappr.Department{{ID: "s1", Name: "Sales", AutoApprove: true}, {ID: "s2", Name: "Finance"}}}},
		"reportapprovals-empty": {Title: "Report approvals", RA: &RAPage{}},
		"teamview-all": {Title: "Team tasks", TeamPage: &TeamPage{Group: "person", Scope: "Every task, across every department.", Self: "p1",
			Assignable: []TeamPeopleOption{{ID: "p1", Name: "Yessid"}, {ID: "p2", Name: "Jeff"}},
			View: &docs.TeamView{Level: docs.TeamAll, Open: 3, Overdue: 1, Week: 1,
				People: []docs.TeamCount{{ID: "p2", Name: "Jeff", Open: 2, Overdue: 1, Week: 1}, {ID: "none", Name: "Unassigned", Open: 1}},
				Depts:  []docs.TeamCount{{ID: "s1", Name: "Sales", Open: 3, Overdue: 1, Week: 1}},
				Tasks: []docs.TeamTask{{ID: "t1", Title: "Call the plant", Status: "todo", AssigneeID: "p2", Assignee: "Jeff", DeptID: "s1", Dept: "Sales", Overdue: true, CanAssign: true},
					{ID: "t2", Title: "Quote follow-up", Status: "in_progress", AssigneeID: "p2", Assignee: "Jeff", DeptID: "s1", Dept: "Sales", CanAssign: true},
					{ID: "t3", Title: "Trade show list", Status: "todo", DeptID: "s1", Dept: "Sales", CanAssign: false}}}}},
		"aiconnect-person": {Title: "Connect your AI", AIConnect: &AIConnectPage{MCPURL: "https://hearth.fireballz.ai/mcp", ClientID: "hearth-mcp", Prompt: dailyReportPrompt, ReportDay: "2026-12-22", BYOAllowed: true}},
		"devices-admin": {Title: "Devices", WS: &WSPage{Admin: true, Devices: []workspace.Device{
			{ID: "s-aa", Kind: "session", Person: "Ada Lovelace", Label: "Firefox on Linux", IP: "10.0.0.5"},
			{ID: "p-bb", Kind: "push", Person: "Alan Turing", Label: "Android phone"}}}},
		"rooms-full": {Title: "Rooms", WS: &WSPage{Admin: true, Day: "2026-12-14",
			Rooms:    []workspace.Resource{{ID: "r1", Name: "Board room", Kind: "room", Capacity: 12, Location: "Second floor"}},
			Bookings: []workspace.Booking{{ID: "b1", Resource: "Board room", Title: "Planning", Host: "Ada Lovelace"}}}},
		"bookingpages-full": {Title: "Booking pages", WS: &WSPage{BookBase: "https://hearth.example/book/",
			Pages: []workspace.BookingPage{{ID: "bp1", Slug: "ada-intro", Title: "Talk to Ada", Minutes: 30}},
			Rooms: []workspace.Resource{{ID: "r1", Name: "Board room"}}}},
		"wiki-page": {Title: "Handbook", WS: &WSPage{PublicURL: "https://hearth.example/w/w1",
			Tree: []wikiRow{{WikiPage: workspace.WikiPage{ID: "w1", Slug: "handbook", Title: "Handbook", Published: true}}, {WikiPage: workspace.WikiPage{ID: "w2", Slug: "leave", Title: "Leave policy"}, Depth: 1}},
			Wiki: &workspace.WikiPage{ID: "w1", Slug: "handbook", Title: "Handbook", Version: 2, Published: true, UpdatedBy: "Ada Lovelace"}, WikiMD: "<p>Welcome to the team.</p>"}},
		"wiki-edit": {Title: "Handbook", WS: &WSPage{Editing: true, Tree: []wikiRow{{WikiPage: workspace.WikiPage{ID: "w1", Slug: "handbook", Title: "Handbook"}}},
			Parents: []workspace.WikiPage{{ID: "w1", Title: "Handbook"}}, Wiki: &workspace.WikiPage{ID: "w1", Slug: "handbook", Title: "Handbook", Version: 2, Body: "# Welcome"}}},
		"wiki-history": {Title: "Handbook: history", WS: &WSPage{Wiki: &workspace.WikiPage{Slug: "handbook", Title: "Handbook"},
			History: []workspace.WikiRevision{{Version: 2, Body: "# Welcome\nNew", EditedBy: "Ada Lovelace"}, {Version: 1, Body: "# Welcome", EditedBy: "Ada Lovelace"}}}},
		"contact-blocked": {Title: "Tom Sisk", SalesOn: true, Contact: &crm.Contact{ID: "k1", Name: "Tom Sisk", Email: "tom@ts-controls.com"}, Details: &crm.Details{},
			Blocked: &blockBanner{Message: "Blocked: TS Controls (ts-controls.com) is on the block list, added by Eric on 2026-12-03 (per Eric 2026-12-03). Nobody contacts them.",
				Covers: "TS Controls (ts-controls.com)", By: "Eric", Reason: "per Eric 2026-12-03", When: "2026-12-03"}},
		"company-blocked": {Title: "TS Controls", SalesOn: true, Company: &crm.Company{ID: "c9", Name: "TS Controls", Domain: "ts-controls.com", Kind: "vendor"}, CompanyKinds: crm.Kinds, Details: &crm.Details{},
			Blocked: &blockBanner{Message: "Blocked: TS Controls (ts-controls.com) is on the block list, added by Eric on 2026-12-03 (per Eric 2026-12-03). Nobody contacts them.",
				Covers: "TS Controls (ts-controls.com)", By: "Eric", Reason: "per Eric 2026-12-03", When: "2026-12-03"}},
		"deal-blocked": {Title: "Press brake retrofit", SalesOn: true, Deal: &crm.Deal{ID: "d1", Name: "Press brake retrofit", Stage: "proposal"}, DealStages: crm.Stages,
			Blocked: &blockBanner{Message: "Blocked: TS Controls (ts-controls.com) is on the block list, added by Eric on 2026-12-03. Nobody contacts them.",
				Covers: "TS Controls (ts-controls.com)", By: "Eric", When: "2026-12-03"}},
		"crmimport": {Title: "Import contacts, companies and deals", SalesOn: true},
		"crmimport-checked": {Title: "Import contacts, companies and deals", SalesOn: true, CRMImport: &CRMImportResult{
			Kind: "deals", Check: true, Total: 6, Created: 3, Skipped: 1, Failed: 2, CompaniesCreated: 1, MaxRows: 5000,
			Used:    []csvimport.Mapping{{Field: "name", Header: "Deal"}, {Field: "stage", Header: "Stage"}, {Field: "amount", Header: "Amount"}},
			Ignored: []string{"Owner region", "Lead source"},
			Problems: []string{"Line 3: \"haggling\" is not one of the stages (New, Screening, Meeting, Proposal, Customer, Won, Lost, No response)",
				"Line 5: no active person has the email nobody@example.com"}}},
		"setup":            {Title: "Set up", Message: "password is too short"},
		"setpassword":      {Title: "Choose a password", LinkEmail: "ana@example.com", Token: "tok"},
		"setpassword-done": {Title: "Choose a password", Done: true},
		"mail":             {Title: "Email", InboundReady: true, ScanURL: "https://hearth.example.com/inbound/mail"},
	}
	for name, p := range fillFixtures(end) {
		all[name] = p
	}
	return all
}

func TestViewFixtures(t *testing.T) {
	dir := filepath.Join("..", "..", "ui", "src", "views", "fixtures")
	if _, err := os.Stat(filepath.Join("..", "..", "ui")); err != nil {
		t.Skip("ui/ is not in this checkout")
	}
	for name, p := range fixtures() {
		raw, err := json.MarshalIndent(tree(reflect.ValueOf(p), true), "", " ")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw = append(raw, '\n')
		path := filepath.Join(dir, name+".json")
		if *updateFixtures {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		have, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(have, raw) {
			t.Errorf("ui/src/views/fixtures/%s.json is out of date: run go test ./internal/web -run TestViewFixtures -update-fixtures", name)
		}
	}
}

// manyPeople is the People selector's list for a real organisation: twenty-five names, the first two with time.
func manyPeople() []timelog.ReportTotal {
	out := []timelog.ReportTotal{{PrincipalID: "p1", PersonName: "Ann Lee", Minutes: 120}, {PrincipalID: "p2", PersonName: "Bo Diaz", Minutes: 480}}
	for i := 3; i <= 25; i++ {
		out = append(out, timelog.ReportTotal{PrincipalID: fmt.Sprintf("p%d", i), PersonName: fmt.Sprintf("Person Number %d with a Longer Name", i)})
	}
	return out
}

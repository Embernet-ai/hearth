package usearch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/search"
)

type docsFake struct {
	hits []search.Hit
	err  error
}

func (d docsFake) Search(ctx context.Context, org string, s core.Subjects, q search.Query) (*search.Results, error) {
	return &search.Results{Hits: d.hits, Engine: "postgres"}, d.err
}

type chatFake struct{ hits []ChatHit }

func (c chatFake) Messages(ctx context.Context, o, p, q string, n int) ([]ChatHit, error) {
	return c.hits, nil
}

type mailFake struct {
	msgs []mail.Summary
	err  error
}

func (m mailFake) Search(ctx context.Context, o, p, f, t string, a, b time.Time, n int) ([]mail.Summary, error) {
	return m.msgs, m.err
}

type opsFake struct {
	hits  []emberops.SearchHit
	err   error
	delay time.Duration
	calls int
	mu    sync.Mutex
}

func (o *opsFake) GlobalSearch(ctx context.Context, text string, n int) ([]emberops.SearchHit, error) {
	o.mu.Lock()
	o.calls++
	o.mu.Unlock()
	if o.delay > 0 {
		select {
		case <-time.After(o.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return o.hits, o.err
}

func collect(s *Service, who Who, q string, only ...string) (map[string]Event, bool) {
	got := map[string]Event{}
	done := false
	s.Run(context.Background(), who, q, only, func(e Event) {
		if e.Done {
			done = true
			return
		}
		got[e.Source] = e
	})
	return got, done
}

var alice = Who{OrgID: "o", PrincipalID: "a", Subjects: core.Subjects{}}

func TestResultsAreGroupedByKindInTheHouseOrder(t *testing.T) {
	s := &Service{Docs: docsFake{hits: []search.Hit{
		{EntityType: "file", EntityID: "f1", ParentID: "d9", Title: "bolts.pdf"},
		{EntityType: "document", EntityID: "t1", Kind: "task", Title: "Order bolts"},
		{EntityType: "document", EntityID: "d1", Kind: "wiki", Title: "Bolt torque"},
		{EntityType: "contact", EntityID: "c1", Title: "Bo Bolt"},
	}}}
	got, done := collect(s, alice, "bolt")
	if !done {
		t.Fatal("no final event")
	}
	var keys []string
	for _, g := range got[SourceDocs].Groups {
		keys = append(keys, g.Key)
	}
	if strings.Join(keys, ",") != "task,document,contact,file" {
		t.Fatalf("groups %v", keys)
	}
	file := got[SourceDocs].Groups[3].Items[0]
	if file.Href != "/documents/d9" || file.External {
		t.Fatalf("a file opens its document in place: %+v", file)
	}
}

func TestMarkupIsOurOwnAndNothingElse(t *testing.T) {
	s := &Service{Docs: docsFake{hits: []search.Hit{{EntityType: "document", EntityID: "d", Kind: "doc",
		Title: `<img src=x onerror=alert(1)> bolt`, Snippet: `a &lt;script&gt;bolt&lt;/script&gt; <mark>bolt</mark>`}}}}
	got, _ := collect(s, alice, "bolt")
	it := got[SourceDocs].Groups[0].Items[0]
	for _, v := range []string{it.Title, it.Snippet} {
		stripped := strings.ReplaceAll(strings.ReplaceAll(v, "<mark>", ""), "</mark>", "")
		if strings.ContainsAny(stripped, "<>") {
			t.Fatalf("raw markup survived: %q", v)
		}
	}
	if !strings.Contains(it.Snippet, "<mark>bolt</mark>") {
		t.Fatalf("the match is not marked: %q", it.Snippet)
	}
}

func TestOpsResultsOpenInEmberOpsInANewTab(t *testing.T) {
	ops := &opsFake{hits: []emberops.SearchHit{
		{Doctype: "Maintenance Work Order", Name: "MWO-1", Title: "Press brake bolt", Route: "/app/maintenance-work-order/MWO-1"},
		{Doctype: "Item", Name: "ITM 7", Title: "Bolt M8", Route: "/app/item/ITM 7"},
		{Doctype: "Item", Name: "evil", Title: "x", Route: "https://evil.example/app/item/x"},
		{Doctype: "Item", Name: "evil2", Title: "x", Route: "/app/../login"},
	}}
	s := &Service{Docs: docsFake{}, Ops: ops, OpsBase: "https://ops.example.com/"}
	got, _ := collect(s, alice, "bolt")
	var all []Item
	for _, g := range got[SourceOps].Groups {
		if g.System != "ops" {
			t.Fatalf("group %q is not marked as EmberOps", g.Key)
		}
		all = append(all, g.Items...)
	}
	if len(all) != 2 {
		t.Fatalf("%d ops items, want the two with a Desk route: %+v", len(all), all)
	}
	for _, it := range all {
		if !it.External || !strings.HasPrefix(it.Href, "https://ops.example.com/app/") {
			t.Fatalf("%+v", it)
		}
	}
	if all[1].Href != "https://ops.example.com/app/item/ITM%207" {
		t.Fatalf("name not escaped: %s", all[1].Href)
	}
	if got[SourceOps].Groups[0].Label != "Work orders" {
		t.Fatalf("label %q", got[SourceOps].Groups[0].Label)
	}
}

func TestASlowEmberOpsNeverHoldsUpHearth(t *testing.T) {
	ops := &opsFake{delay: 5 * time.Second}
	s := &Service{Docs: docsFake{hits: []search.Hit{{EntityType: "document", EntityID: "d", Kind: "doc", Title: "bolt"}}}, Ops: ops,
		OpsBase: "https://ops.example.com", OpsTimeout: 150 * time.Millisecond}
	var order []string
	started := time.Now()
	s.Run(context.Background(), alice, "bolt", nil, func(e Event) {
		if !e.Done {
			order = append(order, e.Source)
		}
	})
	if len(order) != 2 || order[0] != SourceDocs || order[1] != SourceOps {
		t.Fatalf("order %v", order)
	}
	if time.Since(started) > 2*time.Second {
		t.Fatal("waited for the slow source")
	}
	got, _ := collect(&Service{Docs: s.Docs, Ops: ops, OpsBase: s.OpsBase, OpsTimeout: 100 * time.Millisecond}, alice, "bolt")
	if got[SourceOps].Error == "" || len(got[SourceOps].Groups) != 0 || len(got[SourceDocs].Groups) == 0 {
		t.Fatalf("a timeout is a line in the answer, the rest stands: %+v", got)
	}
}

func TestNoEmberOpsSignInIsNotAFault(t *testing.T) {
	s := &Service{Docs: docsFake{}, Ops: &opsFake{err: emberops.ErrNoPerson}, OpsBase: "https://ops.example.com"}
	got, _ := collect(s, alice, "bolt")
	if got[SourceOps].Unavailable == "" || got[SourceOps].Error != "" {
		t.Fatalf("%+v", got[SourceOps])
	}
}

func TestAContractorOrGuestGetsDocumentsOnly(t *testing.T) {
	ops := &opsFake{}
	s := &Service{Docs: docsFake{}, Chat: chatFake{hits: []ChatHit{{ChannelID: "c", ChannelName: "x"}}}, Mail: mailFake{},
		People: peopleFake{}, Ops: ops, OpsBase: "https://ops.example.com"}
	who := alice
	who.Restricted, who.CanPeople = true, true
	got, _ := collect(s, who, "bolt")
	if len(got) != 1 || got[SourceDocs].Source == "" || ops.calls != 0 {
		t.Fatalf("a restricted account reached more than documents: %v ops calls %d", got, ops.calls)
	}
}

type peopleFake struct{}

func (peopleFake) People(ctx context.Context, o string) ([]Person, error) {
	return []Person{{"p1", "Bolton Reyes"}, {"p2", "Sam"}}, nil
}

func TestPeopleOnlyForSomeoneWhoMayOpenThem(t *testing.T) {
	s := &Service{Docs: docsFake{}, People: peopleFake{}}
	if got, _ := collect(s, alice, "bolt"); got[SourcePeople].Source != "" {
		t.Fatal("people listed to someone who cannot open them")
	}
	who := alice
	who.CanPeople = true
	got, _ := collect(s, who, "bolt")
	if g := got[SourcePeople].Groups; len(g) != 1 || len(g[0].Items) != 1 || g[0].Items[0].Href != "/people/p1" {
		t.Fatalf("%+v", got[SourcePeople])
	}
}

func TestMailWithNoMailboxIsUnavailableNotAnError(t *testing.T) {
	s := &Service{Docs: docsFake{}, Mail: mailFake{err: mail.ErrNoMailbox}}
	got, _ := collect(s, alice, "bolt")
	if got[SourceMail].Unavailable == "" || got[SourceMail].Error != "" {
		t.Fatalf("%+v", got[SourceMail])
	}
	s.Mail = mailFake{err: errors.New("imap exploded: secret detail")}
	got, _ = collect(s, alice, "bolt")
	if strings.Contains(got[SourceMail].Error, "secret") || got[SourceMail].Error == "" {
		t.Fatalf("the person is told something plain and nothing internal: %q", got[SourceMail].Error)
	}
}

func TestOnlyRunsTheSourcesNamed(t *testing.T) {
	ops := &opsFake{}
	s := &Service{Docs: docsFake{}, Chat: chatFake{}, Ops: ops, OpsBase: "https://ops.example.com"}
	got, _ := collect(s, alice, "bolt", SourceChat)
	if len(got) != 1 || ops.calls != 0 {
		t.Fatalf("%v", got)
	}
}

func TestShortQueriesSearchNothing(t *testing.T) {
	ops := &opsFake{}
	s := &Service{Docs: docsFake{}, Ops: ops, OpsBase: "https://ops.example.com"}
	got, done := collect(s, alice, " b ")
	if len(got) != 0 || !done || ops.calls != 0 {
		t.Fatalf("%v", got)
	}
}

func TestHighlight(t *testing.T) {
	if g := Highlight("Press BRAKE bolts & <b>nuts</b>", Terms(`"brake" OR bolt`)); g != "Press <mark>BRAKE</mark> <mark>bolt</mark>s &amp; &lt;b&gt;nuts&lt;/b&gt;" {
		t.Fatal(g)
	}
	if g := Highlight("a.b", Terms("a.b")); strings.Contains(g, "<mark>a.b") == false && g != "a.b" {
		t.Fatal(g)
	}
}

func TestDeskURL(t *testing.T) {
	for _, c := range []struct {
		base, route string
		ok          bool
	}{
		{"https://ops.example.com", "/app/asset/A 1", true},
		{"https://ops.example.com/", "/app/asset/x", true},
		{"https://ops.example.com", "/knowledge-base/Start Here", true},
		{"https://ops.example.com", "/knowledge-base", false},
		{"https://ops.example.com", "/knowledge-base/../app/x", false},
		{"https://ops.example.com", "/login", false},
		{"https://ops.example.com", "/app/asset/x?cmd=1", false},
		{"https://ops.example.com", "/app/a/../../x", false},
		{"javascript:alert(1)", "/app/asset/x", false},
	} {
		if _, ok := DeskURL(c.base, c.route); ok != c.ok {
			t.Errorf("%s %s: %v", c.base, c.route, ok)
		}
	}
}

type thothFake struct {
	hits []ThothHit
	err  error
}

func (t thothFake) Search(ctx context.Context, text string, n int) ([]ThothHit, error) {
	return t.hits, t.err
}

func TestThothTicketsAndRepliesComeBackAsTheirOwnApp(t *testing.T) {
	s := &Service{Docs: docsFake{}, Thoth: thothFake{hits: []ThothHit{
		{Type: "ticket", ID: "t1", Title: "#12 Printer <b>jam</b>", Snippet: "jam in tray", URL: "https://help.example.com/tickets/t1", Status: "new", Place: "Acme"},
		{Type: "reply", ID: "r1", Title: "#12 Printer jam", Snippet: "we cleared the jam", URL: "https://help.example.com/tickets/t1", Owner: "Sam"},
		{Type: "article", ID: "a1", Title: "Clearing a jam", URL: "https://help.example.com/knowledge/a1"},
	}}}
	got, _ := collect(s, alice, "jam", SourceThoth)
	ev := got[SourceThoth]
	if len(ev.Groups) != 3 || ev.Groups[0].System != "thoth" || ev.Groups[0].Key != "thoth:ticket" {
		t.Fatalf("groups %+v", ev.Groups)
	}
	it := ev.Groups[0].Items[0]
	if it.App != "thoth" || it.Type != "ticket" || !it.External || strings.Contains(strings.ReplaceAll(strings.ReplaceAll(it.Title, "<mark>", ""), "</mark>", ""), "<b>") {
		t.Fatalf("item %+v", it)
	}
}

func TestThothNotSignedInIsUnavailableNotAnError(t *testing.T) {
	s := &Service{Docs: docsFake{}, Thoth: thothFake{err: Unavailable("sign in again to search Thoth")}}
	got, _ := collect(s, alice, "jam", SourceThoth)
	if got[SourceThoth].Unavailable == "" || got[SourceThoth].Error != "" {
		t.Fatalf("%+v", got[SourceThoth])
	}
}

func TestTheUniversityIsItsOwnAppAndOpensInTheLMS(t *testing.T) {
	s := &Service{Docs: docsFake{}, OpsBase: "https://ops.example.com", Ops: &opsFake{hits: []emberops.SearchHit{
		{Doctype: "LMS Course", Name: "loto", Title: "Lockout tagout", Route: "/lms/courses/loto", Area: "university", Modified: "2026-12-05 10:00:00"},
		{Doctype: "Maintenance Work Order", Name: "MWO-1", Title: "Press", Route: "/app/maintenance-work-order/MWO-1", Subtitle: "Open"},
		{Doctype: "Quality Inspection", Name: "QI-1", Route: "/app/quality-inspection/QI-1"},
	}}}
	got, _ := collect(s, alice, "loto", SourceOps)
	by := map[string]Item{}
	sys := map[string]string{}
	for _, g := range got[SourceOps].Groups {
		by[g.Items[0].Type] = g.Items[0]
		sys[g.Items[0].Type] = g.System
	}
	if by["course"].App != "university" || sys["course"] != "university" || by["course"].Href != "https://ops.example.com/lms/courses/loto" || by["course"].Updated != "2026-12-05T10:00:00Z" {
		t.Fatalf("course %+v", by["course"])
	}
	if by["work_order"].App != "ops" || by["work_order"].Status != "Open" || by["inspection"].App != "ops" {
		t.Fatalf("ops %+v", by)
	}
}

func TestDeskURLRefusesOtherPaths(t *testing.T) {
	for _, bad := range []string{"/lmsx", "/api/method/x", "/lms/../app/x", "/app/x?y=1", "//evil.example/lms"} {
		if _, ok := DeskURL("https://ops.example.com", bad); ok {
			t.Fatalf("%q was accepted", bad)
		}
	}
	if u, ok := DeskURL("https://ops.example.com", "/lms"); !ok || u != "https://ops.example.com/lms" {
		t.Fatalf("%q %v", u, ok)
	}
}

type labelsFake struct{ m map[string]search.DocMeta }

func (l labelsFake) DocMeta(ctx context.Context, org string, ids []string) (map[string]search.DocMeta, error) {
	return l.m, nil
}

func TestDocumentsCarryTheirOwnerAndSpaceAndAFileTakesItsDocuments(t *testing.T) {
	s := &Service{Docs: docsFake{hits: []search.Hit{
		{EntityType: "document", EntityID: "d1", Kind: "doc", Title: "Bolt torque"},
		{EntityType: "file", EntityID: "f1", ParentID: "d1", Title: "bolts.pdf"},
	}}, Labels: labelsFake{m: map[string]search.DocMeta{"d1": {OwnerID: "p1", OwnerName: "Ann", SpaceID: "s1", SpaceName: "Operations"}}}}
	got, _ := collect(s, alice, "bolt")
	for _, g := range got[SourceDocs].Groups {
		it := g.Items[0]
		if it.OwnerID != "p1" || it.Owner != "Ann" || it.PlaceID != "s1" || it.Place != "Operations" {
			t.Fatalf("%s: %+v", g.Key, it)
		}
	}
}

func TestQuickLeavesASlowSourceOutAndTheNextAskFindsItsAnswerReady(t *testing.T) {
	ops := &opsFake{delay: 120 * time.Millisecond, hits: []emberops.SearchHit{{Doctype: "Asset", Name: "A1", Title: "Press", Route: "/app/asset/A1"}}}
	s := &Service{Docs: docsFake{}, OpsBase: "https://ops.example.com", Ops: ops, QuickWait: 75 * time.Millisecond}
	quick := Who{OrgID: "o", PrincipalID: "a", Quick: true}
	got, _ := collect(s, quick, "press", SourceOps)
	if got[SourceOps].Pending == false || len(got[SourceOps].Groups) != 0 || got[SourceOps].Error != "" {
		t.Fatalf("the slow source should be a note, not results: %+v", got[SourceOps])
	}
	time.Sleep(200 * time.Millisecond)
	got, _ = collect(s, quick, "press", SourceOps)
	if got[SourceOps].Error != "" || len(got[SourceOps].Groups) != 1 {
		t.Fatalf("the finished answer should be waiting: %+v", got[SourceOps])
	}
	ops.mu.Lock()
	calls := ops.calls
	ops.mu.Unlock()
	if calls != 1 {
		t.Fatalf("EmberOps was asked %d times for one query", calls)
	}
}

func TestOnePersonsAnswerIsNeverHandedToAnother(t *testing.T) {
	ops := &opsFake{hits: []emberops.SearchHit{{Doctype: "Asset", Name: "A1", Title: "Press", Route: "/app/asset/A1"}}}
	s := &Service{Docs: docsFake{}, OpsBase: "https://ops.example.com", Ops: ops}
	collect(s, Who{OrgID: "o", PrincipalID: "a"}, "press", SourceOps)
	collect(s, Who{OrgID: "o", PrincipalID: "b"}, "press", SourceOps)
	ops.mu.Lock()
	defer ops.mu.Unlock()
	if ops.calls != 2 {
		t.Fatalf("two people shared one answer: %d calls", ops.calls)
	}
}

type trainingFake struct{ hits []EntryHit }

func (f trainingFake) Training(ctx context.Context, o, p, q string, limit int) ([]EntryHit, error) {
	return f.hits, nil
}

func TestTrainingIsASourceOfItsOwnAndRestrictedAccountsDoNotGetIt(t *testing.T) {
	s := &Service{Docs: docsFake{}, Training: trainingFake{hits: []EntryHit{{ID: "a1", Title: "Safety 101", Detail: "You, overdue", Href: "/university", Status: "Overdue", Owner: "You"}}}}
	got, _ := collect(s, alice, "safety", SourceTraining)
	ev, ok := got[SourceTraining]
	if !ok || len(ev.Groups) != 1 || ev.Groups[0].Key != "training" || ev.Groups[0].Label != "Training" || ev.Groups[0].Items[0].Href != "/university" {
		t.Fatalf("training results: %+v", got)
	}
	who := alice
	who.Restricted = true
	if got, _ := collect(s, who, "safety"); got[SourceTraining].Source != "" {
		t.Fatalf("a restricted account was searched for training: %v", got)
	}
}

// EmberOps 2.0.14 answers a Help Article at /knowledge-base/<name>, and the search used to drop every such hit.
func TestKnowledgeBaseArticlesAreFound(t *testing.T) {
	s := &Service{Docs: docsFake{}, OpsBase: "https://ops.example.com", Ops: &opsFake{hits: []emberops.SearchHit{
		{Doctype: "Help Article", Name: "Start Here", Title: "Start Here!", Route: "/knowledge-base/Start Here", Snippet: "Have a hard time"},
	}}}
	got, _ := collect(s, alice, "start", SourceOps)
	g := got[SourceOps].Groups
	if len(g) != 1 || g[0].Label != "Knowledge base" || len(g[0].Items) != 1 {
		t.Fatalf("%+v", got[SourceOps])
	}
	if it := g[0].Items[0]; it.Type != "article" || it.Href != "https://ops.example.com/knowledge-base/Start%20Here" {
		t.Fatalf("%+v", it)
	}
}

// A person whose Vord session ended is told to sign in again, not that EmberOps is broken.
func TestAnEndedVordSessionIsASignInNoteNotAFault(t *testing.T) {
	for _, e := range []error{auth.ErrTokenExpired, auth.ErrNoUserToken} {
		s := &Service{Docs: docsFake{}, OpsBase: "https://ops.example.com", Ops: &opsFake{err: e}}
		got, _ := collect(s, alice, "start", SourceOps)
		if got[SourceOps].Unavailable != "sign in again to search EmberOps" || got[SourceOps].Error != "" {
			t.Fatalf("%v: %+v", e, got[SourceOps])
		}
	}
}

type publicFake struct{ hits []EntryHit }

func (p publicFake) Public(ctx context.Context, q string, n int) ([]EntryHit, error) {
	return p.hits, nil
}

func TestPublicSitesAreExternalResultsForStaffAndNothingForARestrictedAccount(t *testing.T) {
	hits := []EntryHit{{ID: "https://hotloop.io/docs/install", Title: "Install HotLoop", Detail: "Zero inbound ports", Href: "https://hotloop.io/docs/install", Place: "HotLoop Docs"}}
	s := &Service{Docs: docsFake{}, Public: publicFake{hits: hits}}
	got, _ := collect(s, alice, "inbound")
	e := got[SourcePublic]
	if len(e.Groups) != 1 || e.Groups[0].Key != "public" || e.Groups[0].Label != "Public sites" {
		t.Fatalf("public group missing: %+v", e)
	}
	it := e.Groups[0].Items[0]
	if !it.External || it.App != "public" || it.Href != "https://hotloop.io/docs/install" || it.Place != "HotLoop Docs" {
		t.Fatalf("public item wrong: %+v", it)
	}
	who := alice
	who.Restricted = true
	got, _ = collect(s, who, "inbound")
	if _, ok := got[SourcePublic]; ok {
		t.Fatalf("a restricted account reached the public source")
	}
}

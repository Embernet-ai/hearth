package usearch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestASuperAdminsHitsAreAskedOfThePermissionCheck(t *testing.T) {
	hits := []search.Hit{{EntityType: "document", EntityID: "open", Kind: "doc", Title: "Budget plan"}, {EntityType: "document", EntityID: "executive", Kind: "doc", Title: "Budget for Executive"}}
	asked := 0
	s := &Service{Docs: docsFake{hits: hits}, Visible: func(ctx context.Context, subj core.Subjects, h search.Hit) bool {
		asked++
		return h.EntityID != "executive"
	}}
	super := alice
	super.Subjects = core.Subjects{{Kind: core.SubjectSuper}}
	got, _ := collect(s, super, "budget")
	var titles []string
	for _, g := range got[SourceDocs].Groups {
		for _, it := range g.Items {
			titles = append(titles, it.Title)
		}
	}
	if len(titles) != 1 || asked != 2 {
		t.Fatalf("a super admin got %v after %d checks", titles, asked)
	}
}

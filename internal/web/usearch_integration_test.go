package web

// The top bar's search over HTTP, against a real Postgres and a fake EmberOps site: a person never sees a Hearth result they hold no
// grant for, never sees a chat message from a channel they are not in, and sees EmberOps records only as themselves, never as the
// service account. EmberOps' own permissions are the fake's CanRead.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/search"
)

type uResult struct {
	Events []struct {
		Source      string `json:"source"`
		Error       string `json:"error"`
		Unavailable string `json:"unavailable"`
		Groups      []struct {
			Key    string `json:"key"`
			Label  string `json:"label"`
			System string `json:"system"`
			Items  []struct {
				Title    string `json:"title"`
				Href     string `json:"href"`
				External bool   `json:"external"`
			} `json:"items"`
		} `json:"groups"`
	} `json:"events"`
}

// titles lists every item title the answer holds, with the system its group is in.
func (r uResult) titles() map[string]string {
	out := map[string]string{}
	for _, e := range r.Events {
		for _, g := range e.Groups {
			for _, it := range g.Items {
				out[strings.NewReplacer("<mark>", "", "</mark>", "").Replace(it.Title)] = g.System + ":" + it.Href
			}
		}
	}
	return out
}

func newUsearchFx(t *testing.T) (*deskFx, *docs.Service, *channels.Service, *emberops.Client) {
	f := newDeskFx(t)
	ds := docs.New(f.pool, f.az)
	ch := channels.New(f.pool, f.az)
	u, _ := url.Parse(f.ops.URL)
	f.ops.Tokens["tok-"+f.member] = "mia@example.com"
	f.ops.Tokens["tok-"+f.other] = "omar@example.com"
	client := emberops.New(emberops.Config{BaseURL: u, Service: emberops.StaticToken("svc")})
	f.srv.search = search.New(nil, search.NewPostgres(f.pool))
	f.srv.kbBase = f.ops.URL
	f.srv.docs, f.srv.channels = ds, ch
	f.srv.az = f.az
	f.srv.usearch = newUnifiedSearch(f.srv, Deps{Search: f.srv.search, Channels: ch, Docs: ds, OpsSearch: client})
	f.mux.HandleFunc("GET /search/unified", f.srv.getUnifiedSearch)
	return f, ds, ch, client
}

// ask runs the search as a person. token is their EmberOps sign-in, empty for a session without one.
func (f *deskFx) ask(as, token, query string, restricted bool) uResult {
	f.t.Helper()
	r := httptest.NewRequest("GET", "/search/unified?q="+url.QueryEscape(query), nil)
	ctx := auth.WithIdentity(r.Context(), &auth.Identity{PrincipalID: as, OrgID: f.org, Subjects: f.subj(as), Contractor: restricted})
	if token != "" {
		ctx = emberops.WithUser(ctx, emberops.StaticToken(token))
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r.WithContext(ctx))
	if w.Code != http.StatusOK {
		f.t.Fatalf("search = %d %s", w.Code, w.Body.String())
	}
	var res uResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		f.t.Fatal(err)
	}
	return res
}

func TestAPersonNeverSeesWhatTheyHoldNoRightsTo(t *testing.T) {
	f, ds, ch, _ := newUsearchFx(t)
	ctx := context.Background()
	mia, omar := f.subj(f.member), f.subj(f.other)

	if _, err := ds.Create(ctx, f.org, mia, docs.CreateParams{Kind: docs.KindDoc, Title: "Tarpaulin rates", Body: "private to mia"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Create(ctx, f.org, omar, docs.CreateParams{Kind: docs.KindDoc, Title: "Tarpaulin cutting notes", Body: "omar's own"}); err != nil {
		t.Fatal(err)
	}
	private, err := ch.Create(ctx, f.org, f.member, "mia-private", "", channels.Private)
	if err != nil {
		t.Fatal(err)
	}
	public, err := ch.Create(ctx, f.org, f.member, "town-square", "", channels.Public)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, body string }{{private.ID, "tarpaulin secret in private"}, {public.ID, "tarpaulin open in public"}} {
		if _, err := ch.Post(ctx, f.org, mia, channels.PostParams{ChannelID: c.id, Body: c.body}); err != nil {
			t.Fatal(err)
		}
	}
	// EmberOps: Mia may read the purchase order and the customer; Omar may read neither, only the asset. The service account reads all.
	f.ops.Put("Purchase Order", map[string]any{"name": "PO-0001", "title": "Tarpaulin purchase"})
	f.ops.Put("Customer", map[string]any{"name": "Tarpaulin Co", "title": "Tarpaulin Co"})
	f.ops.Put("Asset", map[string]any{"name": "AST-1", "title": "Tarpaulin press"})
	f.ops.CanRead = func(user, dt, name string) bool {
		if user == "hearth-service" {
			return true
		}
		if user == "omar@example.com" {
			return dt == "Asset"
		}
		return true
	}

	m := f.ask(f.member, "tok-"+f.member, "tarpaulin", false).titles()
	for _, want := range []string{"Tarpaulin rates", "#mia-private", "#town-square", "Tarpaulin purchase", "Tarpaulin Co", "Tarpaulin press"} {
		if _, ok := m[want]; !ok {
			t.Errorf("Mia did not find %q (found %v)", want, m)
		}
	}
	if m["Tarpaulin purchase"] != "ops:"+f.ops.URL+"/app/purchase-order/PO-0001" {
		t.Errorf("an EmberOps result is an external address on the EmberOps site: %q", m["Tarpaulin purchase"])
	}
	if !strings.HasPrefix(m["Tarpaulin rates"], "hearth:/documents/") {
		t.Errorf("a Hearth result opens in place: %q", m["Tarpaulin rates"])
	}

	o := f.ask(f.other, "tok-"+f.other, "tarpaulin", false).titles()
	if _, ok := o["Tarpaulin cutting notes"]; !ok {
		t.Errorf("Omar cannot find his own document: %v", o)
	}
	for _, never := range []string{"Tarpaulin rates", "#mia-private", "Tarpaulin purchase", "Tarpaulin Co"} {
		if _, ok := o[never]; ok {
			t.Errorf("Omar saw %q, which he holds no rights to: %v", never, o)
		}
	}
	if _, ok := o["#town-square"]; !ok {
		t.Errorf("a public channel's message is for everyone: %v", o)
	}
	if _, ok := o["Tarpaulin press"]; !ok {
		t.Errorf("the one EmberOps record Omar may read is missing: %v", o)
	}

	for i, u := range f.ops.Users {
		if u == "hearth-service" {
			t.Fatalf("EmberOps call %d (%s) was made as the service account", i, f.ops.Calls[i])
		}
	}
}

func TestASessionWithNoEmberOpsSignInNeverReachesEmberOps(t *testing.T) {
	f, ds, _, _ := newUsearchFx(t)
	ctx := context.Background()
	if _, err := ds.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindDoc, Title: "Gasket order"}); err != nil {
		t.Fatal(err)
	}
	f.ops.Put("Asset", map[string]any{"name": "AST-9", "title": "Gasket press"})
	before := len(f.ops.Calls)
	res := f.ask(f.member, "", "gasket", false)
	if len(f.ops.Calls) != before {
		t.Fatalf("EmberOps was called with no person signed in: %v", f.ops.Calls[before:])
	}
	titles := res.titles()
	if _, ok := titles["Gasket order"]; !ok {
		t.Errorf("Hearth results still come: %v", titles)
	}
	var note string
	for _, e := range res.Events {
		if e.Source == "ops" {
			note = e.Unavailable
		}
	}
	if note == "" {
		t.Error("the answer does not say why EmberOps is missing")
	}
}

func TestAContractorGetsDocumentsAndNothingElse(t *testing.T) {
	f, ds, ch, _ := newUsearchFx(t)
	ctx := context.Background()
	if _, err := ds.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindDoc, Title: "Shared flange doc"}); err != nil {
		t.Fatal(err)
	}
	public, _ := ch.Create(ctx, f.org, f.member, "flange-talk", "", channels.Public)
	if _, err := ch.Post(ctx, f.org, f.subj(f.member), channels.PostParams{ChannelID: public.ID, Body: "flange chatter"}); err != nil {
		t.Fatal(err)
	}
	f.ops.Put("Asset", map[string]any{"name": "AST-2", "title": "Flange press"})
	before := len(f.ops.Calls)
	got := f.ask(f.other, "tok-"+f.other, "flange", true).titles()
	for title, where := range got {
		if !strings.HasPrefix(where, "hearth:/documents/") {
			t.Errorf("a contractor reached %q at %s", title, where)
		}
	}
	if len(f.ops.Calls) != before {
		t.Error("a contractor's search reached EmberOps")
	}
}

// GET /api/search for a contractor: 200, and only the documents they were granted. Nothing from chat or EmberOps, and a document
// they were not granted stays out.
func TestAContractorGetsOnlyGrantedDocumentsFromTheCrossAppSearch(t *testing.T) {
	f, ds, ch, _ := newUsearchFx(t)
	f.mux.HandleFunc("GET /api/search", f.srv.getSearchAPI)
	ctx := context.Background()
	if _, err := ds.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindDoc, Title: "Grommet private doc"}); err != nil {
		t.Fatal(err)
	}
	public, _ := ch.Create(ctx, f.org, f.member, "grommet-talk", "", channels.Public)
	if _, err := ch.Post(ctx, f.org, f.subj(f.member), channels.PostParams{ChannelID: public.ID, Body: "grommet chatter"}); err != nil {
		t.Fatal(err)
	}
	f.ops.Put("Asset", map[string]any{"name": "AST-3", "title": "Grommet press"})
	before := len(f.ops.Calls)
	r := httptest.NewRequest("GET", "/api/search?q=grommet", nil)
	c := auth.WithIdentity(r.Context(), &auth.Identity{PrincipalID: f.other, OrgID: f.org, Subjects: f.subj(f.other), Contractor: true})
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r.WithContext(c))
	if w.Code != http.StatusOK {
		t.Fatalf("contractor GET /api/search = %d %s", w.Code, w.Body.String())
	}
	var res struct {
		Hits []struct{ App, Type, Title, URL string } `json:"hits"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	for _, h := range res.Hits {
		if h.App != "hearth" || !strings.HasPrefix(h.URL, "/documents/") {
			t.Errorf("a contractor was shown %+v", h)
		}
		if strings.Contains(h.Title, "Grommet private") {
			t.Errorf("a contractor found a document they were never granted: %+v", h)
		}
	}
	if len(f.ops.Calls) != before {
		t.Error("a contractor's cross-app search reached EmberOps")
	}
}

// A super admin's search is asked of the permission check hit by hit, and still finds ordinary work.
func TestASuperAdminStillFindsOrdinaryWork(t *testing.T) {
	f, ds, _, _ := newUsearchFx(t)
	if _, err := ds.Create(context.Background(), f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindDoc, Title: "Valve schedule"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.ask(f.admin, "", "valve", false).titles()["Valve schedule"]; !ok {
		t.Fatal("a super admin cannot find ordinary work")
	}
}

package web

import (
	"github.com/Embernet-ai/hearth/internal/usearch"
	"net/http/httptest"
	"testing"
)

func hit(app, typ, owner, place, status, updated string) searchHitOut {
	h := searchHitOut{App: app, Type: typ, Status: status, Updated: updated, Tags: []string{}}
	if owner != "" {
		h.Owner = &searchPerson{ID: owner, Name: owner}
	}
	if place != "" {
		h.Place = &searchPerson{ID: place, Name: place}
	}
	return h
}

func TestFacetCountsKeepEveryOtherFilterButNotTheirOwn(t *testing.T) {
	all := []searchHitOut{
		hit("hearth", "document", "Ann", "", "", "2026-12-01T00:00:00Z"),
		hit("hearth", "task", "Bob", "", "open", "2026-12-02T00:00:00Z"),
		hit("thoth", "ticket", "Ann", "Acme", "new", "2026-12-03T00:00:00Z"),
		hit("ops", "work_order", "", "", "Open", "2026-12-04T00:00:00Z"),
	}
	f := searchFilter{apps: map[string]bool{"hearth": true}, person: "Ann"}
	fc := facets(all, f)
	// app facet: person Ann applies, app filter does not, so hearth 1 and thoth 1 are both there.
	counts := map[string]int{}
	for _, x := range fc["app"] {
		counts[x.Key] = x.N
	}
	if counts["hearth"] != 1 || counts["thoth"] != 1 || counts["ops"] != 0 {
		t.Fatalf("app facet %v", counts)
	}
	// person facet: the app filter applies, the person filter does not, so Ann 1 and Bob 1.
	pc := map[string]int{}
	for _, x := range fc["person"] {
		pc[x.Key] = x.N
	}
	if pc["Ann"] != 1 || pc["Bob"] != 1 || len(pc) != 2 {
		t.Fatalf("person facet %v", pc)
	}
	if fc["tag"] == nil {
		t.Fatal("the tag facet is present, empty")
	}
}

func TestDateFilterIsInclusiveOfTheLastDay(t *testing.T) {
	f := searchFilter{from: searchDay("2026-12-02"), to: searchDay("2026-12-03")}
	if f.match(hit("hearth", "x", "", "", "", "2026-12-01T23:00:00Z"), "") || !f.match(hit("hearth", "x", "", "", "", "2026-12-03T23:00:00Z"), "") ||
		f.match(hit("hearth", "x", "", "", "", ""), "") {
		t.Fatal("date range")
	}
}

func TestOnlyNamedSitesGetCORS(t *testing.T) {
	s := &Server{searchOrigins: []string{"https://help.fireballz.ai"}}
	for origin, want := range map[string]string{"https://help.fireballz.ai": "https://help.fireballz.ai", "https://evil.example": "", "": ""} {
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/api/search", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		s.allowSearchOrigin(w, r)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
			t.Fatalf("origin %q got %q", origin, got)
		}
		if want != "" && w.Header().Get("Access-Control-Allow-Credentials") != "true" {
			t.Fatal("credentials")
		}
	}
}

func TestSourcesForTheAppFilter(t *testing.T) {
	if sourcesFor(nil) != nil {
		t.Fatal("none chosen is all")
	}
	if got := sourcesFor([]string{"thoth"}); len(got) != 1 || got[0] != "thoth" {
		t.Fatalf("%v", got)
	}
	if got := sourcesFor([]string{"university"}); len(got) != 1 || got[0] != "ops" {
		t.Fatalf("%v", got)
	}
}

func TestFacetKeysAreIdsAndLabelsAreNames(t *testing.T) {
	h := hitOut(usearch.Group{Key: "document", System: "hearth"}, usearch.Item{Owner: "Ann", OwnerID: "p1", Place: "Ops", PlaceID: "s1"})
	if h.Owner.ID != "p1" || h.Owner.Name != "Ann" || h.Place.ID != "s1" || h.Place.Name != "Ops" {
		t.Fatalf("%+v %+v", h.Owner, h.Place)
	}
	fc := facets([]searchHitOut{h}, searchFilter{})
	if fc["person"][0].Key != "p1" || fc["person"][0].Label != "Ann" || fc["place"][0].Key != "s1" {
		t.Fatalf("%+v", fc)
	}
	// A filter by id matches, and by the older name too.
	if !(searchFilter{person: "p1"}).match(h, "") || !(searchFilter{place: "Ops"}).match(h, "") {
		t.Fatal("filters")
	}
}

package social

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHasSiteLink(t *testing.T) {
	yes := []string{
		"Read it https://embernet.ai/pricing.html today",
		"https://hotloop.io/cascade/",
		"see www.fireballindustries.com/blog/ now",
		"Our site is stablewerx.com.",
		"(https://embernet.ai)",
		"HTTPS://EMBERNET.AI/Hearth.html",
		"link\nhotloop.io",
	}
	no := []string{
		"",
		"Just words about EmberNet",
		"https://example.com/embernet.ai",
		"https://docs.embernet.ai/start",
		"mail eric@embernet.ai",
		"https://notembernet.ai/x",
		"embernet.ai.evil.com/x",
		"https://embernet.airline.com",
		"image only ![](https://cdn.example.com/a.png)",
	}
	for _, s := range yes {
		if !HasSiteLink(s) {
			t.Errorf("%q should carry a site link", s)
		}
	}
	for _, s := range no {
		if HasSiteLink(s) {
			t.Errorf("%q should not carry a site link", s)
		}
	}
}

func TestEveryOfferedPageIsOnOneOfTheFourSites(t *testing.T) {
	for _, p := range SitePages() {
		if !HasSiteLink(p.URL) {
			t.Errorf("%s is not a link to one of the four sites", p.URL)
		}
		if !strings.HasPrefix(p.URL, "https://"+p.Site+"/") {
			t.Errorf("%s does not belong to %s", p.URL, p.Site)
		}
	}
	got := SuggestPages("our Cascade release")
	if got[0].URL != "https://hotloop.io/cascade/" {
		t.Errorf("the matching page is not first: %s", got[0].URL)
	}
	if len(got) != len(SitePages()) {
		t.Errorf("suggesting dropped pages")
	}
}

func TestCreateRefusesAPostWithNoSiteLinkAndSendsNothing(t *testing.T) {
	var posted int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			atomic.AddInt32(&posted, 1)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	chans := []Channel{{ID: "c1", Kind: "x"}}
	for _, d := range []Draft{
		{Content: "Words only", Channels: chans, Now: true},
		{Content: "Words only", Channels: chans, Save: true},
		{Content: "Words only", Channels: chans, When: "2026-12-31T10:00:00.000Z", Images: []Image{{ID: "i1", Path: "/a.png"}}},
	} {
		err := c.Create(context.Background(), d)
		if !errors.Is(err, ErrNoSiteLink) {
			t.Fatalf("want ErrNoSiteLink, got %v", err)
		}
	}
	if atomic.LoadInt32(&posted) != 0 {
		t.Fatalf("a refused post reached the publishing app")
	}
}

func TestSetStatusRefusesToScheduleADraftWithNoLink(t *testing.T) {
	var puts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"posts":[{"id":"nolink","content":"No page here","state":"DRAFT"},{"id":"linked","content":"Read https://embernet.ai/","state":"DRAFT"}]}`))
		case r.Method == http.MethodPut:
			atomic.AddInt32(&puts, 1)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	if err := c.SetStatus(context.Background(), "nolink", "schedule"); !errors.Is(err, ErrNoSiteLink) {
		t.Fatalf("want ErrNoSiteLink, got %v", err)
	}
	if err := c.SetStatus(context.Background(), "linked", "schedule"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetStatus(context.Background(), "nolink", "draft"); err != nil {
		t.Fatalf("making a draft needs no link: %v", err)
	}
	if atomic.LoadInt32(&puts) != 2 {
		t.Fatalf("puts = %d, want 2", puts)
	}
}

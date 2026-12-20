package web

// The workspace suite on screen, against a real Postgres: who may open the compliance pages, the public booking page from the
// first look to the guest's cancel link, and that a published wiki page is public and an unpublished or archived one is not.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/workspace"
)

func newWorkspaceFx(t *testing.T) *deskFx {
	f := newDeskFx(t)
	f.srv.auth = auth.New(f.pool, f.az, false)
	f.srv.ws = workspace.New(f.pool, f.srv.auth, nil)
	f.srv.baseURL = "https://hearth.example"
	// The owner is whoever signed up first, so the member is made the last person in the organisation.
	if _, err := f.pool.Exec(context.Background(), `UPDATE principals SET created_at = now() + interval '1 hour' WHERE id=$1`, f.member); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		pat string
		h   http.HandlerFunc
	}{
		{"GET /settings/retention", f.srv.getRetention}, {"POST /settings/retention/policy", f.srv.postRetentionPolicy},
		{"GET /settings/matters", f.srv.getMatters}, {"POST /settings/matters", f.srv.postMatter}, {"POST /settings/matters/{id}", f.srv.postMatter},
		{"POST /settings/matters/{id}/{verb}", f.srv.postMatterClose}, {"GET /settings/matters/{id}/search.csv", f.srv.getMatterCSV},
		{"GET /settings/ediscovery", f.srv.getDiscovery}, {"GET /settings/ediscovery.csv", f.srv.getDiscoveryCSV},
		{"GET /settings/usage", f.srv.getUsage}, {"GET /settings/usage.csv", f.srv.getUsageCSV},
		{"GET /settings/devices", f.srv.getDevices}, {"GET /chat/booking", f.srv.getChatBooking}, {"POST /rooms", f.srv.postRoomAdd},
		{"GET /wiki", f.srv.getWiki}, {"POST /wiki", f.srv.postWikiCreate}, {"GET /wiki/{slug}", f.srv.getWikiSlug},
		{"POST /wiki/{slug}/{verb}", f.srv.postWikiArchive},
		{"GET /book/cancel/{token}", f.srv.getBookCancel}, {"POST /book/cancel/{token}", f.srv.postBookCancel},
		{"GET /book/{slug}", f.srv.getBook}, {"POST /book/{slug}", f.srv.postBook}, {"GET /w/{id}", f.srv.getPublicWiki},
	} {
		f.mux.HandleFunc(r.pat, r.h)
	}
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM bookings WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`, `DELETE FROM booking_pages WHERE org_id=$1`,
			`DELETE FROM booking_resources WHERE org_id=$1`, `DELETE FROM wiki_pages WHERE org_id=$1`, `DELETE FROM matters WHERE org_id=$1`, `DELETE FROM retention_policies WHERE org_id=$1`} {
			_, _ = f.pool.Exec(c, q, f.org)
		}
	})
	return f
}

// anon asks with no session at all, the way a guest does.
func (f *deskFx) anon(method, path string, form url.Values) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	r := httptest.NewRequest(method, path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w
}

func TestComplianceAndUsagePagesAreForAdminsOnly(t *testing.T) {
	f := newWorkspaceFx(t)
	// A person who is not an admin: the owner is whoever signed up first, so give the member a later account.
	for _, p := range []string{"/settings/retention", "/settings/ediscovery?term=x", "/settings/ediscovery.csv?term=x", "/settings/usage", "/settings/usage.csv"} {
		if w := f.do(f.member, "GET", p, nil); w.Code != http.StatusForbidden {
			t.Errorf("GET %s as a member = %d, want 403", p, w.Code)
		}
		if w := f.do(f.admin, "GET", p, nil); w.Code != http.StatusOK {
			t.Errorf("GET %s as an admin = %d: %s", p, w.Code, w.Body.String())
		}
	}
	if w := f.do(f.member, "POST", "/settings/retention/policy", url.Values{"scope": {"messages"}, "days": {"30"}}); w.Code != http.StatusForbidden {
		t.Errorf("a member set a retention policy: %d", w.Code)
	}
	if w := f.do(f.admin, "POST", "/settings/retention/policy", url.Values{"scope": {"messages"}, "days": {"30"}, "enabled": {"1"}}); w.Code != http.StatusSeeOther {
		t.Errorf("an admin's policy = %d", w.Code)
	}
	// Devices and rooms are for everybody signed in.
	for _, p := range []string{"/settings/devices", "/chat/booking", "/wiki"} {
		if w := f.do(f.member, "GET", p, nil); w.Code != http.StatusOK {
			t.Errorf("GET %s as a member = %d", p, w.Code)
		}
	}
	if w := f.do(f.member, "POST", "/rooms", url.Values{"name": {"Mine"}}); w.Code != http.StatusForbidden {
		t.Errorf("a member added a room: %d", w.Code)
	}
}

func TestAGuestBooksAPublicPageAndCancels(t *testing.T) {
	f := newWorkspaceFx(t)
	ctx := context.Background()
	slug := "mia-" + f.org[:6]
	if _, err := f.srv.ws.CreatePage(ctx, f.org, f.member, workspace.BookingPage{Slug: slug, Title: "Talk to Mia", TZ: "UTC",
		Weekdays: []int32{0, 1, 2, 3, 4, 5, 6}, StartMin: 0, EndMin: 1440}); err != nil {
		t.Fatal(err)
	}
	w := f.anon("GET", "/book/"+slug, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Talk to Mia") {
		t.Fatalf("the public page = %d %s", w.Code, w.Body.String())
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the public page's headers = %q", csp)
	}
	m := regexp.MustCompile(`href="\?at=([^"]+)"`).FindStringSubmatch(w.Body.String())
	if m == nil {
		t.Fatalf("no time offered: %s", w.Body.String())
	}
	at, _ := url.QueryUnescape(strings.ReplaceAll(m[1], "&#43;", "+"))
	if _, err := time.Parse(time.RFC3339, at); err != nil {
		t.Fatalf("the offered time %q: %v", at, err)
	}
	// Nobody has to be signed in, and a blank name is refused.
	if w := f.anon("POST", "/book/"+slug, url.Values{"at": {at}, "name": {""}, "email": {"g@guest.example"}}); !strings.Contains(w.Body.String(), "give your name") {
		t.Errorf("a blank name: %s", w.Body.String())
	}
	w = f.anon("POST", "/book/"+slug, url.Values{"at": {at}, "name": {"Gus Guest"}, "email": {"gus@guest.example"}})
	if !strings.Contains(w.Body.String(), "You are booked") {
		t.Fatalf("the booking: %s", w.Body.String())
	}
	cancel := regexp.MustCompile(`/book/cancel/([0-9a-f]+)`).FindStringSubmatch(w.Body.String())
	if cancel == nil {
		t.Fatalf("no cancel link: %s", w.Body.String())
	}
	if w := f.anon("POST", "/book/"+slug, url.Values{"at": {at}, "name": {"Second"}, "email": {"two@guest.example"}}); strings.Contains(w.Body.String(), "You are booked") {
		t.Errorf("the same time was booked twice")
	}
	if w := f.anon("POST", "/book/cancel/"+cancel[1], nil); !strings.Contains(w.Body.String(), "is cancelled") {
		t.Errorf("cancel: %s", w.Body.String())
	}
	if w := f.anon("POST", "/book/cancel/"+cancel[1], nil); !strings.Contains(w.Body.String(), "already cancelled") {
		t.Errorf("cancel twice: %s", w.Body.String())
	}
	if w := f.anon("GET", "/book/no-such-page", nil); w.Code != http.StatusNotFound {
		t.Errorf("an unknown page = %d", w.Code)
	}
}

func TestThePublicWikiShowsOnlyWhatWasPublished(t *testing.T) {
	f := newWorkspaceFx(t)
	ctx := context.Background()
	open, err := f.srv.ws.CreateWikiPage(ctx, f.org, f.member, workspace.WikiInput{Title: "About us", Body: "We fix **machines**.\n\n<script>alert(1)</script>", Published: true})
	if err != nil {
		t.Fatal(err)
	}
	closed, _ := f.srv.ws.CreateWikiPage(ctx, f.org, f.member, workspace.WikiInput{Title: "Salaries", Body: "private"})
	w := f.anon("GET", "/w/"+open.ID, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<strong>machines</strong>") {
		t.Fatalf("the published page = %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "<script>alert") {
		t.Errorf("the public page ran the page's own HTML: %s", w.Body.String())
	}
	if w := f.anon("GET", "/w/"+closed.ID, nil); w.Code != http.StatusNotFound {
		t.Errorf("an unpublished page = %d", w.Code)
	}
	if w := f.do(f.member, "POST", "/wiki/about-us/archive", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("archive = %d", w.Code)
	}
	if w := f.anon("GET", "/w/"+open.ID, nil); w.Code != http.StatusNotFound {
		t.Errorf("an archived page stayed public: %d", w.Code)
	}
	if w := f.do(f.member, "POST", "/wiki/about-us/restore", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("restore = %d", w.Code)
	}
	if w := f.anon("GET", "/w/"+open.ID, nil); w.Code != http.StatusOK {
		t.Errorf("a restored page is not public again: %d", w.Code)
	}
	if w := f.do(f.member, "POST", "/wiki/about-us/explode", nil); w.Code != http.StatusNotFound {
		t.Errorf("an unknown verb = %d", w.Code)
	}
}

func TestMattersAreForAdminsAndSearchesComeBackAsCSV(t *testing.T) {
	f := newWorkspaceFx(t)
	form := url.Values{"name": {"Doe v Acme"}, "client": {"Acme"}, "terms": {"Doe v Acme\nfiling"}, "retention_days": {"365"}}
	if w := f.do(f.member, "POST", "/settings/matters", form); w.Code != http.StatusForbidden {
		t.Fatalf("a member opened a matter: %d", w.Code)
	}
	if w := f.do(f.member, "GET", "/settings/matters", nil); w.Code != http.StatusForbidden {
		t.Fatalf("a member read the matters: %d", w.Code)
	}
	w := f.do(f.admin, "POST", "/settings/matters", form)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/settings/matters?matter=") {
		t.Fatalf("opening a matter: %d %s", w.Code, w.Header().Get("Location"))
	}
	loc := w.Header().Get("Location")
	id := strings.TrimSuffix(strings.TrimPrefix(loc, "/settings/matters?matter="), "&done=Saved")
	if w := f.do(f.admin, "POST", "/settings/matters", url.Values{"name": {"No reach"}}); w.Code != http.StatusBadRequest {
		t.Fatalf("a matter that gathers nothing = %d", w.Code)
	}
	if w := f.do(f.admin, "POST", "/settings/matters", form); w.Code != http.StatusConflict {
		t.Fatalf("a second matter with the same name = %d", w.Code)
	}
	g := f.do(f.admin, "GET", "/settings/matters?matter="+id+"&search=1&term=x", nil)
	if g.Code != http.StatusOK || !strings.Contains(g.Body.String(), "Doe v Acme") {
		t.Fatalf("the matter page: %d %s", g.Code, g.Body.String()[:200])
	}
	c := f.do(f.admin, "GET", "/settings/matters/"+id+"/search.csv?term=x", nil)
	if c.Code != http.StatusOK || !strings.HasPrefix(c.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("the matter csv: %d %s", c.Code, c.Header().Get("Content-Type"))
	}
	if w := f.do(f.member, "GET", "/settings/matters/"+id+"/search.csv", nil); w.Code != http.StatusForbidden {
		t.Fatalf("a member downloaded a matter's csv: %d", w.Code)
	}
	if w := f.do(f.admin, "POST", "/settings/matters/"+id+"/close", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("close: %d", w.Code)
	}
	if w := f.do(f.admin, "POST", "/settings/matters/"+id+"/archive", nil); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown verb: %d", w.Code)
	}
}

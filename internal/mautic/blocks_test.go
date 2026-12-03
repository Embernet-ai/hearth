package mautic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/blocklist"
)

// mautic is the part of Mautic's API the block list leans on, kept in memory: contacts with a do-not-contact mark, a search
// that takes the same email:*@domain pattern, and the one rule that matters here, which is that a send to a segment
// reaches every contact without a do-not-contact and a send to one contact is made as asked.
type fakeMautic struct {
	mu       sync.Mutex
	contacts map[int64]map[string]string
	dnc      map[int64]string
	sent     []string // "email 9 -> a@b.c"
	next     int64
}

func newFakeMautic() *fakeMautic {
	return &fakeMautic{contacts: map[int64]map[string]string{}, dnc: map[int64]string{}, next: 100}
}

func (f *fakeMautic) add(email, first, company string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.contacts[f.next] = map[string]string{"email": email, "firstname": first, "company": company}
	return f.next
}

func (f *fakeMautic) contactJSON(id int64) map[string]any {
	c := f.contacts[id]
	dnc := []map[string]string{}
	if _, ok := f.dnc[id]; ok {
		dnc = append(dnc, map[string]string{"channel": "email"})
	}
	return map[string]any{"id": id, "fields": map[string]any{"all": map[string]any{"email": c["email"], "firstname": c["firstname"], "company": c["company"]}}, "doNotContact": dnc}
}

func glob(pat, s string) bool {
	re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(strings.ToLower(pat)), `\*`, ".*") + "$")
	return re.MatchString(strings.ToLower(s))
}

func (f *fakeMautic) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	p := strings.TrimPrefix(r.URL.Path, "/api")
	parts := strings.Split(strings.Trim(p, "/"), "/")
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.URL.Path == "/oauth/v2/token":
		out(map[string]any{"access_token": "t", "expires_in": 3600})
	case p == "/contacts" && r.Method == http.MethodGet:
		q := r.URL.Query().Get("search")
		field, pat, _ := strings.Cut(q, ":")
		res := map[string]any{}
		var ids []int64
		for id := range f.contacts {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			if q == "" || glob(pat, f.contacts[id][field]) {
				res[strconv.FormatInt(id, 10)] = f.contactJSON(id)
			}
		}
		out(map[string]any{"total": strconv.Itoa(len(res)), "contacts": res})
	case p == "/contacts/new" && r.Method == http.MethodPost:
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		f.next++
		f.contacts[f.next] = map[string]string{"email": fmt.Sprint(in["email"]), "firstname": fmt.Sprint(in["firstname"]), "company": fmt.Sprint(in["company"])}
		out(map[string]any{"contact": f.contactJSON(f.next)})
	case len(parts) == 2 && parts[0] == "contacts" && r.Method == http.MethodGet:
		id, _ := strconv.ParseInt(parts[1], 10, 64)
		if _, ok := f.contacts[id]; !ok {
			http.NotFound(w, r)
			return
		}
		out(map[string]any{"contact": f.contactJSON(id)})
	case len(parts) == 5 && parts[0] == "contacts" && parts[2] == "dnc" && parts[4] == "add":
		id, _ := strconv.ParseInt(parts[1], 10, 64)
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		f.dnc[id] = fmt.Sprint(in["comments"])
		out(map[string]any{"contact": f.contactJSON(id)})
	case len(parts) == 5 && parts[0] == "contacts" && parts[2] == "dnc" && parts[4] == "remove":
		id, _ := strconv.ParseInt(parts[1], 10, 64)
		delete(f.dnc, id)
		out(map[string]any{"contact": f.contactJSON(id)})
	case len(parts) == 3 && parts[0] == "emails" && parts[2] == "send":
		// A send to the segments: everybody the email goes to who is not do not contact.
		var ids []int64
		for id := range f.contacts {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			if _, held := f.dnc[id]; !held {
				f.sent = append(f.sent, "email "+parts[1]+" -> "+f.contacts[id]["email"])
			}
		}
		out(map[string]any{"success": 1})
	case len(parts) == 5 && parts[0] == "emails" && parts[2] == "contact" && parts[4] == "send":
		id, _ := strconv.ParseInt(parts[3], 10, 64)
		f.sent = append(f.sent, "email "+parts[1]+" -> "+f.contacts[id]["email"])
		out(map[string]any{"success": 1})
	case p == "/campaigns/new" && r.Method == http.MethodPost:
		out(map[string]any{"campaign": map[string]any{"id": 9}})
	default:
		http.NotFound(w, r)
	}
}

type fixedBlocks []blocklist.Entry

func (b fixedBlocks) ActiveAll(context.Context) ([]blocklist.Entry, error) { return b, nil }

var blocked = fixedBlocks{
	{ID: "c", Kind: blocklist.Company, Name: "TS Controls", Domain: "ts-controls.com", AddedByName: "Eric", AddedAt: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Reason: "per Eric 2026-12-03"},
	{ID: "p", Kind: blocklist.Person, Name: "Pat Direct", Email: "pat@gmail.com", AddedByName: "Eric", AddedAt: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)},
}

func setupMautic(t *testing.T, withList bool) (*Client, *fakeMautic) {
	t.Helper()
	f := newFakeMautic()
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	c := New(srv.URL, "id", "secret")
	if withList {
		c.SetBlocks(blocked)
	}
	return c, f
}

// A send to one blocked contact is refused with the message, the contact is marked do not contact, and nothing leaves. The same
// call with the list reverted sends it, which is what the refusal is for.
func TestASendToOneBlockedContactIsRefused(t *testing.T) {
	ctx := context.Background()
	for _, withList := range []bool{true, false} {
		c, f := setupMautic(t, withList)
		tom := f.add("tom@ts-controls.com", "Tom", "TS Controls")
		err := c.SendEmailTo(ctx, 7, tom)
		if withList {
			if !blocklist.IsBlocked(err) || !strings.Contains(err.Error(), "tom@ts-controls.com") || !strings.Contains(err.Error(), "Eric") {
				t.Fatalf("err = %v, want the block message naming the address and who blocked it", err)
			}
			if len(f.sent) != 0 {
				t.Errorf("sent %v to a blocked contact", f.sent)
			}
			if _, held := f.dnc[tom]; !held || !strings.HasPrefix(f.dnc[tom], BlockComment) {
				t.Errorf("dnc = %q, want the block's mark on the contact", f.dnc[tom])
			}
		} else if err != nil || len(f.sent) != 1 {
			t.Errorf("with no list the send should go: %v %v (this is the failure the block prevents)", err, f.sent)
		}
	}
}

// A send to the segments reaches nobody the list covers, the ones made after the entry included, found by domain, subdomain and
// address, and everybody else still gets it.
func TestASendToSegmentsLeavesOutEveryoneBlocked(t *testing.T) {
	ctx := context.Background()
	for _, withList := range []bool{true, false} {
		c, f := setupMautic(t, withList)
		f.add("tom@ts-controls.com", "Tom", "TS Controls")
		f.add("sam@mail.ts-controls.com", "Sam", "")
		f.add("pat@gmail.com", "Pat", "")
		f.add("lee@other.example", "Lee", "TS Controls Inc")
		f.add("fine@example.org", "Fine", "Acme")
		if err := c.SendEmail(ctx, 4); err != nil {
			t.Fatal(err)
		}
		got := strings.Join(f.sent, ";")
		if withList {
			if len(f.sent) != 1 || !strings.Contains(got, "fine@example.org") {
				t.Errorf("sent = %v, want only fine@example.org", f.sent)
			}
		} else if len(f.sent) != 5 {
			t.Errorf("with no list all five get it, sent = %v", f.sent)
		}
	}
}

// A contact made in Hearth's Marketing page at a blocked address is kept and never mailed.
func TestAContactMadeAtABlockedAddressIsMarkedDoNotContact(t *testing.T) {
	ctx := context.Background()
	c, f := setupMautic(t, true)
	id, err := c.SaveContact(ctx, 0, ContactInput{First: "New", Email: "new@ts-controls.com"})
	if err != nil {
		t.Fatalf("a blocked contact is kept, not dropped: %v", err)
	}
	if _, held := f.dnc[id]; !held {
		t.Error("the new contact is not marked do not contact")
	}
	// Taking the mark off by hand is refused while the entry is on.
	if err := c.SetDoNotEmail(ctx, id, false, ""); !blocklist.IsBlocked(err) {
		t.Errorf("lifting do not contact on a blocked person: %v", err)
	}
	if _, held := f.dnc[id]; !held {
		t.Error("the mark was lifted")
	}
	// Somebody not on the list is lifted as before.
	ok := f.add("ok@example.org", "Ok", "")
	f.dnc[ok] = "x"
	if err := c.SetDoNotEmail(ctx, ok, false, ""); err != nil {
		t.Errorf("lifting an ordinary contact: %v", err)
	}
}

// Publishing a campaign marks everyone the list covers first, so the campaign's own sends skip them, and the test send to an
// address is refused up front.
func TestPublishingACampaignAndTestSendsAreCovered(t *testing.T) {
	ctx := context.Background()
	c, f := setupMautic(t, true)
	tom := f.add("tom@ts-controls.com", "Tom", "")
	if _, err := c.SaveCampaign(ctx, 0, CampaignInput{Name: "Onboarding", EmailID: 1, Segments: []int64{3}, Published: true}); err != nil {
		t.Fatal(err)
	}
	if _, held := f.dnc[tom]; !held {
		t.Error("publishing a campaign left a blocked contact unmarked")
	}
	if err := c.RefuseAddress(ctx, "Pat <PAT@gmail.com>"); !blocklist.IsBlocked(err) {
		t.Errorf("test send to a blocked address: %v", err)
	}
	if err := c.RefuseAddress(ctx, "fine@example.org"); err != nil {
		t.Errorf("test send to an ordinary address: %v", err)
	}
}

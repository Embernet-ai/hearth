package web

// The block list on screen: the banner on a contact, a company and a deal, who may change the list, and the refusal text a
// send comes back with.

import (
	"context"
	"encoding/json"
	"github.com/Embernet-ai/hearth/internal/jobs"
	"github.com/Embernet-ai/hearth/internal/mailint"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/crm"
)

func TestTheBlockListPageAndTheBannersOnContactCompanyAndDeal(t *testing.T) {
	f := newDeskFx(t)
	f.srv.auth = auth.New(f.pool, f.az, false)
	f.srv.blocks = blocklist.New(f.pool, f.srv.auth)
	f.mux.HandleFunc("GET /companies/{id}", f.srv.getCompany)
	f.mux.HandleFunc("GET /settings/blocklist", f.srv.getBlocklist)
	f.mux.HandleFunc("POST /settings/blocklist", f.srv.postBlocklistAdd)
	f.mux.HandleFunc("POST /settings/blocklist/{id}/remove", f.srv.postBlocklistRemove)
	ctx := t.Context()
	sub := f.subj(f.member)
	// The owner is whoever signed up first, so the one who is not an admin is made last.
	plain := uuid.NewString()
	if _, err := f.pool.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1,$2,'user','Plain', now() + interval '1 hour')`, plain, f.org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.pool.Exec(context.Background(), `DELETE FROM principals WHERE id=$1`, plain) })

	co, err := f.srv.crm.CreateCompany(ctx, f.org, sub, crm.Company{Name: "TS Controls", Domain: "ts-controls.com"})
	if err != nil {
		t.Fatal(err)
	}
	tom, err := f.srv.crm.CreateContact(ctx, f.org, sub, crm.Contact{Name: "Tom Sisk", Email: "tom@ts-controls.com", CompanyID: &co.ID})
	if err != nil {
		t.Fatal(err)
	}
	fine, _ := f.srv.crm.CreateContact(ctx, f.org, sub, crm.Contact{Name: "Fine Person", Email: "fine@example.org"})
	deal, err := f.srv.sales.CreateDeal(ctx, f.org, sub, crm.Deal{Name: "Retrofit", CompanyID: &co.ID})
	if err != nil {
		t.Fatal(err)
	}
	blockedOf := func(path string) map[string]any {
		t.Helper()
		w := f.do(f.admin, "GET", path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, w.Code, w.Body.String())
		}
		var env struct {
			Data map[string]any `json:"data"`
		}
		var raw map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		_ = env
		return raw
	}
	banner := func(path string) string {
		raw := blockedOf(path)
		var look func(v any) string
		look = func(v any) string {
			switch x := v.(type) {
			case map[string]any:
				if b, ok := x["Blocked"].(map[string]any); ok {
					s, _ := b["Message"].(string)
					return s
				}
				for _, y := range x {
					if s := look(y); s != "" {
						return s
					}
				}
			}
			return ""
		}
		return look(raw)
	}

	for _, p := range []string{"/contacts/" + tom.ID, "/companies/" + co.ID, "/deals/" + deal.ID} {
		if m := banner(p); m != "" {
			t.Errorf("%s shows a banner before anybody is blocked: %q", p, m)
		}
	}

	// A person who is not an admin may read the list and may not change it.
	if w := f.do(plain, "POST", "/settings/blocklist", url.Values{"kind": {"company"}, "name": {"TS Controls"}, "domain": {"ts-controls.com"}}); w.Code != http.StatusForbidden {
		t.Fatalf("a non-admin blocking somebody = %d, want 403", w.Code)
	}
	if w := f.do(plain, "GET", "/settings/blocklist", nil); w.Code != http.StatusOK {
		t.Fatalf("a member reading the list = %d", w.Code)
	}
	w := f.do(f.admin, "POST", "/settings/blocklist", url.Values{"kind": {"company"}, "name": {"TS Controls"}, "domain": {"ts-controls.com"}, "reason": {"per Eric 2026-12-03"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("an admin blocking a company = %d: %s", w.Code, w.Body.String())
	}
	if w := f.do(f.admin, "POST", "/settings/blocklist", url.Values{"kind": {"company"}, "name": {"TS Controls"}, "domain": {"ts-controls.com"}}); w.Code != http.StatusConflict {
		t.Errorf("blocking the same company twice = %d, want 409", w.Code)
	}
	if w := f.do(f.admin, "POST", "/settings/blocklist", url.Values{"kind": {"person"}, "name": {"No Address"}}); w.Code != http.StatusBadRequest {
		t.Errorf("a person with no address = %d, want 400", w.Code)
	}

	for _, p := range []string{"/contacts/" + tom.ID, "/companies/" + co.ID, "/deals/" + deal.ID} {
		m := banner(p)
		for _, want := range []string{"Blocked", "TS Controls", "Ada", "per Eric 2026-12-03", "Nobody contacts them"} {
			if !strings.Contains(m, want) {
				t.Errorf("%s banner %q is missing %q", p, m, want)
			}
		}
	}
	if m := banner("/contacts/" + fine.ID); m != "" {
		t.Errorf("an unrelated contact has a banner: %q", m)
	}

	// The page lists it, with the audit rows written, and taking it off clears the banners.
	page := f.do(f.admin, "GET", "/settings/blocklist", nil).Body.String()
	if !strings.Contains(page, "ts-controls.com") || !strings.Contains(page, `"CanManageBlocklist":true`) {
		t.Errorf("the block list page does not list the entry or the admin's controls: %s", page)
	}
	entries, _ := f.srv.blocks.Active(ctx, f.org)
	if len(entries) != 1 {
		t.Fatalf("active entries = %d", len(entries))
	}
	if w := f.do(f.admin, "POST", "/settings/blocklist/"+entries[0].ID+"/remove", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("remove = %d", w.Code)
	}
	if m := banner("/contacts/" + tom.ID); m != "" {
		t.Errorf("the banner stayed after the entry came off: %q", m)
	}
	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action IN ('blocklist.add','blocklist.remove')`, f.org).Scan(&n); err != nil || n != 2 {
		t.Errorf("audit rows = %d (%v), want 2", n, err)
	}
	_, _ = f.pool.Exec(ctx, `DELETE FROM blocklist_entries WHERE org_id=$1`, f.org)
}

// A send that comes back blocked is a 403 with the block's own sentence, not a provider error.
func TestABlockedSendAnswersWithTheBlocksOwnSentence(t *testing.T) {
	f := newDeskFx(t)
	err := &blocklist.BlockedError{Who: "tom@ts-controls.com", Entry: blocklist.Entry{Kind: blocklist.Company, Name: "TS Controls", AddedByName: "Eric"}}
	r := httptest.NewRequest("POST", "/crm/email", nil)
	r.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	f.srv.connectFail(w, r, err, "sending mail")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "tom@ts-controls.com is on the block list") || !strings.Contains(w.Body.String(), "Eric") {
		t.Errorf("answer = %d %s", w.Code, w.Body.String())
	}
}

type recordingRelay struct{ to []string }

func (r *recordingRelay) Configured() bool { return true }
func (r *recordingRelay) SendWithHeaders(_ context.Context, to, _, _ string, _ map[string]string) error {
	r.to = append(r.to, to)
	return nil
}

// A reply to somebody who wrote in is checked when it is queued and again when it leaves the queue, so one queued before the
// block does not go out after it.
func TestAQueuedReplyToABlockedSenderIsNotSent(t *testing.T) {
	f := newDeskFx(t)
	ctx := t.Context()
	bl := blocklist.New(f.pool, auth.New(f.pool, f.az, false))
	if _, err := f.pool.Exec(ctx, `INSERT INTO blocklist_entries (id, org_id, kind, name, domain, added_by) VALUES ($1,$2,'company','TS Controls','ts-controls.com',$3)`,
		uuid.NewString(), f.org, f.admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DELETE FROM blocklist_entries WHERE org_id=$1`, f.org)
	})

	job := func(to string) *jobs.Job {
		b, _ := json.Marshal(mailint.SendPayload{DocumentID: "d", To: to, Subject: "Re: quote", Body: "on our way"})
		return &jobs.Job{OrgID: f.org, Kind: mailint.SendKind, Payload: b}
	}
	relay := &recordingRelay{}
	h := SendHandler(relay, bl)
	if err := h(ctx, job("Tom <tom@ts-controls.com>")); err != nil || len(relay.to) != 0 {
		t.Fatalf("a queued reply to a blocked sender: %v, relay saw %v", err, relay.to)
	}
	if err := h(ctx, job("fine@example.org")); err != nil || len(relay.to) != 1 {
		t.Fatalf("an ordinary reply: %v, relay saw %v", err, relay.to)
	}
	// With no list wired the old behaviour is untouched.
	if err := SendHandler(relay, nil)(ctx, job("tom@ts-controls.com")); err != nil || len(relay.to) != 2 {
		t.Fatalf("no list: %v %v", err, relay.to)
	}
}

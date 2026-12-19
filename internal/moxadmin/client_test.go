package moxadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fake speaks Mox's admin API as the v0.0.17 api.json describes it: POST /admin/api/<Function>, {"params":[...]}, {"result":...}.
type fake struct {
	logins  int
	calls   []string
	params  map[string][]any
	expire  bool
	aliases map[string][]string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fn := strings.TrimPrefix(r.URL.Path, "/admin/api/")
	var in struct{ Params []any }
	_ = json.NewDecoder(r.Body).Decode(&in)
	reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"result": v}) }
	switch fn {
	case "LoginPrep":
		reply("tok1")
		return
	case "Login":
		if in.Params[0] != "tok1" || in.Params[1] != "s3cret-admin-pass" {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"Code": "user:badLogin", "Message": "bad"}})
			return
		}
		f.logins++
		f.expire = false
		reply("csrf-1")
		return
	}
	if r.Header.Get("x-mox-csrf") != "csrf-1" || f.expire {
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"Code": "user:noAuth", "Message": "no session"}})
		return
	}
	f.calls = append(f.calls, fn)
	f.params[fn] = in.Params
	switch fn {
	case "DomainLocalparts":
		reply([]any{map[string]any{"admin": nil}, map[string]any{"sales": map[string]any{"Addresses": f.aliases["sales"], "PostPublic": true, "LocalpartStr": "sales"}}})
	case "Account":
		reply([]any{map[string]any{"Destinations": map[string]any{"pat@x.example": map[string]any{}, "billing@x.example": map[string]any{}}}, 1})
	case "DomainRecords":
		reply([]string{"x.example. MX 10 mail.x.example.", "x.example. TXT \"v=spf1 mx -all\""})
	default:
		reply(nil)
	}
}

func newFake(t *testing.T) (*Client, *fake) {
	f := &fake{params: map[string][]any{}, aliases: map[string][]string{"sales": {"a@x.example", "b@x.example"}}}
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	return New(ts.URL, "s3cret-admin-pass"), f
}

func TestNoAppNoCalls(t *testing.T) {
	if err := New("", "").Call(context.Background(), "Domains", nil); err != ErrOff {
		t.Fatalf("want ErrOff, got %v", err)
	}
}

func TestSignsInOnceAndSendsTheCSRFHeader(t *testing.T) {
	c, f := newFake(t)
	ctx := context.Background()
	if _, err := c.Records(ctx, "x.example"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Records(ctx, "x.example"); err != nil {
		t.Fatal(err)
	}
	if f.logins != 1 {
		t.Fatalf("logins = %d, want one session reused", f.logins)
	}
}

func TestSignsInAgainWhenTheSessionLapses(t *testing.T) {
	c, f := newFake(t)
	ctx := context.Background()
	_, _ = c.Records(ctx, "x.example")
	f.expire = true
	if _, err := c.Records(ctx, "x.example"); err != nil {
		t.Fatalf("a lapsed session is signed in again: %v", err)
	}
	if f.logins != 2 {
		t.Fatalf("logins = %d", f.logins)
	}
}

func TestListsReadAndMembersAreDiffed(t *testing.T) {
	c, f := newFake(t)
	ctx := context.Background()
	ls, err := c.Lists(ctx, "x.example")
	if err != nil || len(ls) != 1 || ls[0].Address() != "sales@x.example" || !ls[0].PostPublic || len(ls[0].Members) != 2 {
		t.Fatalf("lists = %+v, %v", ls, err)
	}
	if err := c.SetMembers(ctx, "sales@x.example", []string{"b@x.example", "c@x.example", "C@x.example"}); err != nil {
		t.Fatal(err)
	}
	add, _ := f.params["AliasAddressesAdd"][2].([]any)
	rem, _ := f.params["AliasAddressesRemove"][2].([]any)
	if len(add) != 1 || add[0] != "c@x.example" || len(rem) != 1 || rem[0] != "a@x.example" {
		t.Fatalf("add %v remove %v", add, rem)
	}
	if err := c.SetMembers(ctx, "sales@x.example", nil); err == nil {
		t.Fatal("a group address cannot be emptied")
	}
}

func TestAddListAliasAndMailbox(t *testing.T) {
	c, f := newFake(t)
	ctx := context.Background()
	if err := c.AddList(ctx, "Team@X.example", []string{"a@x.example", "a@x.example"}, false); err != nil {
		t.Fatal(err)
	}
	if p := f.params["AliasAdd"]; p[0] != "team" || p[1] != "x.example" {
		t.Fatalf("alias add params %v", p)
	}
	if err := c.AddAlias(ctx, "info@x.example", "pat"); err != nil || f.params["AddressAdd"][1] != "pat" {
		t.Fatalf("alias: %v %v", err, f.params["AddressAdd"])
	}
	as, err := c.Aliases(ctx, "pat")
	if err != nil || len(as) != 2 {
		t.Fatalf("aliases %v %v", as, err)
	}
	if err := c.AddMailbox(ctx, "eric", "eric@x.example", "short"); err == nil {
		t.Fatal("a short password is refused")
	}
	if err := c.AddMailbox(ctx, "eric", "eric@x.example", "a-long-enough-password"); err != nil {
		t.Fatal(err)
	}
	if f.params["AccountAdd"][0] != "eric" || f.params["SetPassword"][1] != "a-long-enough-password" {
		t.Fatalf("mailbox params %v", f.params)
	}
}

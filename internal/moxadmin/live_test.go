package moxadmin

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Against a real Mox (the mox Store app): HEARTH_TEST_MOX_ADMIN is its admin address, HEARTH_TEST_MOX_PASSWORD the admin password and
// HEARTH_TEST_MOX_DOMAIN the mail domain. It makes a mailbox with a password, a group address, an alias, reads them back and removes
// what it made.
func TestARealMoxTakesOurAdminCalls(t *testing.T) {
	base, pw, dom := os.Getenv("HEARTH_TEST_MOX_ADMIN"), os.Getenv("HEARTH_TEST_MOX_PASSWORD"), os.Getenv("HEARTH_TEST_MOX_DOMAIN")
	if base == "" {
		t.Skip("HEARTH_TEST_MOX_ADMIN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := New(base, pw)

	recs, err := c.Records(ctx, dom)
	if err != nil || len(recs) == 0 {
		t.Fatalf("records: %v %v", recs, err)
	}
	var mx, dkim bool
	for _, r := range recs {
		mx = mx || strings.Contains(r, " MX ")
		dkim = dkim || strings.Contains(r, "_domainkey")
	}
	if !mx || !dkim {
		t.Fatalf("the domain's records lack MX or DKIM: %v", recs)
	}
	if err := c.AddMailbox(ctx, "proofone", "proofone@"+dom, "a-proof-password-1"); err != nil {
		t.Fatalf("mailbox: %v", err)
	}
	if err := c.AddMailbox(ctx, "prooftwo", "prooftwo@"+dom, "a-proof-password-2"); err != nil {
		t.Fatalf("mailbox: %v", err)
	}
	if err := c.AddAlias(ctx, "billing@"+dom, "proofone"); err != nil {
		t.Fatalf("alias: %v", err)
	}
	as, err := c.Aliases(ctx, "proofone")
	if err != nil || !strings.Contains(strings.Join(as, ","), "billing@"+dom) {
		t.Fatalf("aliases: %v %v", as, err)
	}
	if err := c.AddList(ctx, "team@"+dom, []string{"proofone@" + dom}, false); err != nil {
		t.Fatalf("list: %v", err)
	}
	if err := c.SetMembers(ctx, "team@"+dom, []string{"proofone@" + dom, "prooftwo@" + dom}); err != nil {
		t.Fatalf("members: %v", err)
	}
	ls, err := c.Lists(ctx, dom)
	if err != nil || len(ls) != 1 || ls[0].Address() != "team@"+dom || len(ls[0].Members) != 2 {
		t.Fatalf("lists: %+v %v", ls, err)
	}
	if err := c.RemoveList(ctx, "team@"+dom); err != nil {
		t.Fatalf("remove list: %v", err)
	}
	if err := c.RemoveAlias(ctx, "billing@"+dom); err != nil {
		t.Fatalf("remove alias: %v", err)
	}
	if ls, _ := c.Lists(ctx, dom); len(ls) != 0 {
		t.Fatalf("the list is gone: %+v", ls)
	}
}

package api_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/mautic"
)

type onlyAlice struct{ alice string }

func (o onlyAlice) IsAdmin(_ context.Context, _, who string) (bool, error) {
	return who == o.alice, nil
}

func TestTheBlockListToolsAddListCheckAndRemoveAndOnlyAnAdminChangesIt(t *testing.T) {
	f := toolSetup(t)
	svc := blocklist.New(f.pools.Web, onlyAlice{f.alice})
	f.svc.WithBlocklist(svc)
	f.svc.WithMarketingApp(&appMkt{emails: map[int64]mautic.EmailInput{}})
	f.tools = f.svc.AppTools()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM blocklist_entries WHERE org_id=$1`, f.org)
	})

	// A reader sees the list and the check, and is not offered the changes.
	offered := map[string]bool{}
	for _, x := range f.tools.Tools(alice, false) {
		offered[x.Name] = true
	}
	if !offered["blocklist_list"] || !offered["blocklist_check"] || offered["blocklist_add"] || offered["blocklist_remove"] {
		t.Errorf("tools offered to a reader: %v", offered)
	}

	if out := f.refused(bob, "blocklist_add", map[string]any{"kind": "company", "name": "TS Controls", "domain": "ts-controls.com"}); !strings.Contains(out, "only an admin") {
		t.Errorf("a non-admin adding: %s", out)
	}
	out := f.ok(alice, "blocklist_add", map[string]any{"kind": "company", "name": "TS Controls", "domain": "ts-controls.com", "reason": "per Eric 2026-12-03"})
	if !strings.Contains(out, "Blocked.") || !strings.Contains(out, "ts-controls.com") {
		t.Errorf("add: %s", out)
	}
	f.ok(alice, "blocklist_add", map[string]any{"kind": "person", "name": "Tom Sisk", "email": "tom@gmail.example", "reason": "per Eric 2026-12-03"})
	if out := f.refused(alice, "blocklist_add", map[string]any{"kind": "company", "name": "TS Controls", "domain": "ts-controls.com"}); !strings.Contains(out, "already") {
		t.Errorf("the same company twice: %s", out)
	}

	list := f.ok(bob, "blocklist_list", map[string]any{})
	if !strings.Contains(list, "TS Controls") || !strings.Contains(list, "Tom Sisk") || !strings.Contains(list, "per Eric 2026-12-03") {
		t.Errorf("list: %s", list)
	}
	if got := f.ok(bob, "blocklist_check", map[string]any{"email": "Anyone@Mail.TS-Controls.com"}); !strings.Contains(got, "is on the block list") {
		t.Errorf("check of a blocked domain: %s", got)
	}
	if got := f.ok(bob, "blocklist_check", map[string]any{"email": "fine@example.org"}); !strings.Contains(got, "is not on the block list") {
		t.Errorf("check of an ordinary address: %s", got)
	}
	// Saving a marketing person at a blocked address says so.
	if got := f.ok(alice, "marketing_contact_save", map[string]any{"first": "New", "email": "new@ts-controls.com"}); !strings.Contains(got, "Blocked:") || !strings.Contains(got, "do not contact") {
		t.Errorf("marketing_contact_save for a blocked address: %s", got)
	}

	id := ""
	for _, line := range strings.Split(list, "\n") {
		if strings.Contains(line, "TS Controls") {
			id = line[strings.LastIndex(line, "id=")+3:]
		}
	}
	f.refused(bob, "blocklist_remove", map[string]any{"id": id})
	if got := f.ok(alice, "blocklist_remove", map[string]any{"id": id}); !strings.Contains(got, "off the block list") {
		t.Errorf("remove: %s", got)
	}
	if got := f.ok(bob, "blocklist_check", map[string]any{"email": "anyone@ts-controls.com"}); !strings.Contains(got, "is not on the block list") {
		t.Errorf("after the removal: %s", got)
	}
	var n int
	if err := f.pools.Web.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action IN ('blocklist.add','blocklist.remove')`, f.org).Scan(&n); err != nil || n != 3 {
		t.Errorf("audit rows = %d (%v), want 3 (two adds, one remove)", n, err)
	}
}

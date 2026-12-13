package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/workspace"
)

func TestTheWorkspaceToolsRetentionRoomsAndWiki(t *testing.T) {
	f := toolSetup(t)
	svc := workspace.New(f.pools.Web, onlyAlice{f.alice}, nil)
	f.svc.WithWorkspace(svc)
	f.tools = f.svc.AppTools()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM bookings WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`, `DELETE FROM booking_resources WHERE org_id=$1`,
			`DELETE FROM wiki_pages WHERE org_id=$1`, `DELETE FROM retention_archived WHERE org_id=$1`, `DELETE FROM retention_policies WHERE org_id=$1`, `DELETE FROM legal_holds WHERE org_id=$1`, `DELETE FROM matters WHERE org_id=$1`} {
			_, _ = f.pools.Web.Exec(context.Background(), q, f.org)
		}
	})

	// Retention and holds are an admin's, and a reader is not even offered the changes.
	offered := map[string]bool{}
	for _, x := range f.tools.Tools(bob, false) {
		offered[x.Name] = true
	}
	if !offered["retention_status"] || !offered["wiki_list"] || offered["retention_set"] || offered["room_book"] || offered["wiki_write"] {
		t.Errorf("tools offered to a reader: %v", offered)
	}
	for _, name := range []string{"retention_set", "legalhold_place", "retention_run", "room_add"} {
		if out := f.refused(bob, name, map[string]any{"scope": "messages", "days": 30, "name": "x"}); !strings.Contains(out, "only an admin") {
			t.Errorf("%s as a non-admin: %s", name, out)
		}
	}
	if out := f.refused(bob, "ediscovery_search", map[string]any{"term": "x"}); !strings.Contains(out, "only an admin") {
		t.Errorf("ediscovery as a non-admin: %s", out)
	}
	f.ok(alice, "retention_set", map[string]any{"scope": "messages", "days": 90})
	f.ok(alice, "legalhold_place", map[string]any{"name": "Matter 1"})
	if out := f.ok(bob, "retention_status", map[string]any{}); !strings.Contains(out, "archive after 90 days") || !strings.Contains(out, "Matter 1") {
		t.Errorf("status: %s", out)
	}
	if out := f.ok(alice, "usage_report", map[string]any{}); !strings.Contains(out, "people") {
		t.Errorf("usage: %s", out)
	}

	// Matters: an admin opens one, searches it and closes it; anybody else is refused, and a reader is not offered the changes.
	if offered["matter_save"] || offered["matter_close"] {
		t.Errorf("a reader was offered the matter changes: %v", offered)
	}
	for _, name := range []string{"matter_list", "matter_save", "matter_search"} {
		if out := f.refused(bob, name, map[string]any{"name": "x", "words": []any{"x"}, "id": "x"}); !strings.Contains(out, "only an admin") {
			t.Errorf("%s as a non-admin: %s", name, out)
		}
	}
	saved := f.ok(alice, "matter_save", map[string]any{"name": "Doe v Acme", "client": "Acme", "words": []any{"Doe v Acme"}, "retention_days": 365})
	if !strings.Contains(saved, "Saved. id=") {
		t.Fatalf("matter_save: %s", saved)
	}
	mid := strings.TrimPrefix(saved, "Saved. id=")
	if out := f.ok(alice, "matter_list", map[string]any{}); !strings.Contains(out, "Doe v Acme") || !strings.Contains(out, "retention=365 days") {
		t.Errorf("matter_list: %s", out)
	}
	if out := f.ok(alice, "matter_search", map[string]any{"id": mid}); !strings.Contains(out, "Nothing found") {
		t.Errorf("matter_search: %s", out)
	}
	if out := f.ok(alice, "matter_close", map[string]any{"id": mid}); !strings.Contains(out, "Done") {
		t.Errorf("matter_close: %s", out)
	}

	// A room, a booking that cannot be taken twice, and cancel.
	f.ok(alice, "room_add", map[string]any{"name": "Board room", "capacity": 12})
	list := f.ok(bob, "rooms_list", map[string]any{})
	i := strings.LastIndex(list, "id=")
	if !strings.Contains(list, "Board room") || i < 0 {
		t.Fatalf("rooms: %s", list)
	}
	room := strings.TrimSpace(list[i+3:])
	st := time.Now().Add(72 * time.Hour).Truncate(time.Hour)
	args := map[string]any{"room_id": room, "title": "Planning", "starts": st.Format("2006-01-02T15:04"), "ends": st.Add(time.Hour).Format("2006-01-02T15:04")}
	out := f.ok(bob, "room_book", args)
	if !strings.Contains(out, "Booked.") {
		t.Fatalf("book: %s", out)
	}
	if out := f.refused(alice, "room_book", args); !strings.Contains(out, "already booked") {
		t.Errorf("double book: %s", out)
	}
	if got := f.ok(bob, "room_cancel", map[string]any{"id": strings.TrimPrefix(out, "Booked. id=")}); !strings.Contains(got, "Cancelled") {
		t.Errorf("cancel: %s", got)
	}

	// The wiki: write, read, save a new version, a stale save is refused, archive and restore.
	if got := f.ok(bob, "wiki_write", map[string]any{"title": "Handbook", "body": "Welcome"}); !strings.Contains(got, "/wiki/handbook") {
		t.Errorf("create: %s", got)
	}
	if got := f.ok(bob, "wiki_write", map[string]any{"title": "Handbook", "body": "Welcome, again", "version": 1}); !strings.Contains(got, "version 2") {
		t.Errorf("save: %s", got)
	}
	if got := f.refused(bob, "wiki_write", map[string]any{"title": "Handbook", "body": "stale", "version": 1}); !strings.Contains(got, "somebody saved") {
		t.Errorf("stale save: %s", got)
	}
	if got := f.ok(bob, "wiki_read", map[string]any{"slug": "handbook"}); !strings.Contains(got, "Welcome, again") {
		t.Errorf("read: %s", got)
	}
	f.ok(bob, "wiki_archive", map[string]any{"slug": "handbook"})
	if got := f.ok(bob, "wiki_list", map[string]any{}); !strings.Contains(got, "no pages") {
		t.Errorf("after archive: %s", got)
	}
	f.ok(bob, "wiki_archive", map[string]any{"slug": "handbook", "restore": true})
	if got := f.ok(bob, "wiki_list", map[string]any{}); !strings.Contains(got, "Handbook") {
		t.Errorf("after restore: %s", got)
	}
}

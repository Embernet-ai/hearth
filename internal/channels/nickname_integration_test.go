package channels_test

// Chat nicknames against a real Postgres: a person sets their own, only an admin sets somebody else's, what chat shows is the nickname with
// the real name beside it, search and the mention list find both, every change is audited, and clearing puts the real name back.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/channels"
)

func TestNicknameOwnAdminAndShown(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	ch, err := f.svc.Create(ctx, f.org, f.alice, "nick", "", channels.Public)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: ch.ID, Body: "hydraulic pressure is low"}); err != nil {
		t.Fatal(err)
	}

	// Somebody who is not an admin cannot set another person's.
	if _, err := f.svc.SetNickname(ctx, f.org, f.bob, f.alice, false, "Boss"); !errors.Is(err, channels.ErrNicknameForbidden) {
		t.Fatalf("a non-admin setting somebody else's: err = %v, want forbidden", err)
	}
	// A person sets their own.
	if got, err := f.svc.SetNickname(ctx, f.org, f.alice, f.alice, false, "  Ally   Cat "); err != nil || got != "Ally Cat" {
		t.Fatalf("own nickname = %q, %v; want %q", got, err, "Ally Cat")
	}
	msgs, err := f.svc.ChannelPage(ctx, f.org, ch.ID, time.Time{}, 10)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("page: %v, %d", err, len(msgs))
	}
	if msgs[0].AuthorName != "Ally Cat" || msgs[0].AuthorReal != "Alice" {
		t.Fatalf("message shows %q (real %q), want the nickname with the real name beside it", msgs[0].AuthorName, msgs[0].AuthorReal)
	}

	// An admin sets somebody else's, and their own.
	if _, err := f.svc.SetNickname(ctx, f.org, f.alice, f.bob, true, "Bobby"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetNickname(ctx, f.org, f.bob, f.bob, true, "Bobbo"); err != nil {
		t.Fatal(err)
	}
	n, _ := f.svc.NamesOf(ctx, f.org, f.bob)
	if n.Shown != "Bobbo" || n.Real != "Bob" || n.Nickname != "Bobbo" {
		t.Fatalf("names = %+v", n)
	}

	// Search finds the message by the nickname and by the real name; the mention list carries both.
	for _, q := range []string{"Ally", "Alice"} {
		hits, err := f.svc.SearchMessages(ctx, f.org, f.bob, q, 10)
		if err != nil || len(hits) != 1 || hits[0].AuthorName != "Ally Cat" || hits[0].AuthorReal != "Alice" {
			t.Fatalf("search %q: %v %+v", q, err, hits)
		}
	}
	people, err := f.svc.People(ctx, f.org, f.subj(t, f.bob))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range people {
		if p.ID == f.alice {
			found = p.Name == "Ally Cat" && p.Real == "Alice" && p.Nickname == "Ally Cat"
		}
	}
	if !found {
		t.Fatalf("people list misses the nickname beside the real name: %+v", people)
	}

	// Every change is in the audit log with who did it and for whom.
	var cnt int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='chat.nickname' AND actor_id=$2 AND entity_id=$3`, f.org, f.alice, f.bob).Scan(&cnt); err != nil || cnt != 1 {
		t.Fatalf("audit rows for alice setting bob = %d, %v; want 1", cnt, err)
	}

	// Clearing puts the real name back.
	if got, err := f.svc.SetNickname(ctx, f.org, f.alice, f.alice, false, ""); err != nil || got != "" {
		t.Fatalf("clear = %q, %v", got, err)
	}
	n, _ = f.svc.NamesOf(ctx, f.org, f.alice)
	if n.Shown != "Alice" {
		t.Fatalf("after clear chat shows %q, want Alice", n.Shown)
	}
}

func TestNicknameIsValidated(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, bad := range []string{"@everyone", strings.Repeat("x", 41), "a<b>", "bell\x07"} {
		if _, err := f.svc.SetNickname(ctx, f.org, f.alice, f.alice, false, bad); err == nil {
			t.Errorf("nickname %q was accepted", bad)
		}
	}
	if _, err := f.svc.SetNickname(ctx, f.org, f.alice, "00000000-0000-0000-0000-000000000000", true, "Ghost"); !errors.Is(err, channels.ErrNotFound) {
		t.Errorf("nickname for nobody: err = %v, want not found", err)
	}
}

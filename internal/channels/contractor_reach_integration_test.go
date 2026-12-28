package channels_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/channels"
)

// A contractor account is outside the company. A public channel it was not put in does not exist for it, it cannot walk into one,
// and a company-wide channel (Announcements here) stays closed even when a row says it is in. A room somebody added it to is
// listed and read. Everybody else sees public channels as they always did.
func TestAContractorSeesOnlyTheChannelsItWasPutIn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	carol := uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name, handle, contractor) VALUES ($1,$2,'user','Carol',$3,true)`, carol, f.org, "carol-"+carol[:8])

	open, err := f.svc.Create(ctx, f.org, f.alice, "Customer floor", "", channels.Public)
	if err != nil {
		t.Fatal(err)
	}
	room, err := f.svc.Create(ctx, f.org, f.alice, "Review room", "", channels.Private)
	if err != nil {
		t.Fatal(err)
	}
	wide, err := f.svc.Create(ctx, f.org, f.alice, "Announcements", "", channels.Public)
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE channels SET auto_join = true WHERE id = $1`, wide.ID)
	if err := f.svc.Invite(ctx, f.org, f.alice, room.ID, carol); err != nil {
		t.Fatal(err)
	}
	// Announcements put her in, the way a new person's first page does for everybody else.
	exec(`INSERT INTO channel_members (channel_id, principal_id, role, last_read_at) VALUES ($1,$2,'member',now())`, wide.ID, carol)

	names := func(who string) map[string]bool {
		t.Helper()
		l, err := f.svc.List(ctx, f.org, who)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, c := range l {
			got[c.Name] = true
		}
		return got
	}
	got := names(carol)
	if !got["Review room"] {
		t.Errorf("the contractor lost the room it was put in: %v", got)
	}
	if got["Customer floor"] || got["Announcements"] {
		t.Errorf("the contractor sees a public or company-wide channel: %v", got)
	}
	if _, err := f.svc.Get(ctx, f.org, carol, open.ID); !errors.Is(err, channels.ErrNotFound) {
		t.Errorf("the contractor read a public channel it was not in: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.org, carol, wide.ID); !errors.Is(err, channels.ErrNotFound) {
		t.Errorf("the contractor read a company-wide channel: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.org, carol, room.ID); err != nil {
		t.Errorf("the contractor cannot open its own room: %v", err)
	}
	if err := f.svc.Join(ctx, f.org, carol, open.ID); !errors.Is(err, channels.ErrNotFound) {
		t.Errorf("the contractor joined a public channel by walking in: %v", err)
	}
	// Everybody else is untouched.
	got = names(f.bob)
	if !got["Customer floor"] || !got["Announcements"] {
		t.Errorf("an ordinary account stopped seeing public channels: %v", got)
	}
	if err := f.svc.Join(ctx, f.org, f.bob, open.ID); err != nil {
		t.Errorf("an ordinary account cannot join a public channel: %v", err)
	}
}

// EnsureEveryone puts a person in the company-wide channels, and leaves a contractor account out of them.
func TestEnsureEveryoneLeavesAContractorOut(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	carol := uuid.NewString()
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name, handle, contractor) VALUES ($1,$2,'user','Carol',$3,true)`,
		carol, f.org, "carol-"+carol[:8]); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{carol, f.bob} {
		if err := f.svc.EnsureEveryone(ctx, f.org, who); err != nil {
			t.Fatal(err)
		}
	}
	count := func(who string) int {
		var n int
		if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM channel_members WHERE principal_id = $1`, who).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(carol); n != 0 {
		t.Errorf("the contractor was put in %d company-wide channels", n)
	}
	if n := count(f.bob); n == 0 {
		t.Error("an ordinary account was not put in Everyone")
	}
}

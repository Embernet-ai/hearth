package channels_test

// The chat rework against a real Postgres: the timeline shows the newest messages, reactions toggle and respect who may read,
// an archived channel leaves the list and search but stays readable by direct address, and nothing can be posted to it.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/channels"
)

func TestChannelPageIsTheNewestMessagesInReadingOrder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	ch, err := f.svc.Create(ctx, f.org, f.alice, "big", "", channels.Public)
	if err != nil {
		t.Fatal(err)
	}
	a := f.subj(t, f.alice)
	for _, b := range []string{"one", "two", "three", "four", "five"} {
		if _, err := f.svc.Post(ctx, f.org, a, channels.PostParams{ChannelID: ch.ID, Body: b}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	got, err := f.svc.ChannelPage(ctx, f.org, ch.ID, time.Time{}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Body != "three" || got[2].Body != "five" {
		t.Fatalf("want the newest three in order, got %d starting %q", len(got), firstBody(got))
	}
	older, err := f.svc.ChannelPage(ctx, f.org, ch.ID, got[0].CreatedAt, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(older) != 2 || older[0].Body != "one" || older[1].Body != "two" {
		t.Fatalf("want the two before it, got %d", len(older))
	}
}

func firstBody(m []*channels.Message) string {
	if len(m) == 0 {
		return ""
	}
	return m[0].Body
}

func TestReactionsToggleAndFollowReadAccess(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	ch, _ := f.svc.Create(ctx, f.org, f.alice, "private-one", "", channels.Private)
	m, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: ch.ID, Body: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ToggleReaction(ctx, f.org, f.bob, m.ID, "👍"); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("bob is not in the channel and must not react: %v", err)
	}
	if _, err := f.svc.ToggleReaction(ctx, f.org, f.alice, m.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	list, _ := f.svc.ChannelPage(ctx, f.org, ch.ID, time.Time{}, 10)
	if len(list[0].Reactions) != 1 || list[0].Reactions[0].Count != 1 {
		t.Fatalf("one reaction expected, got %+v", list[0].Reactions)
	}
	if _, err := f.svc.ToggleReaction(ctx, f.org, f.alice, m.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	list, _ = f.svc.ChannelPage(ctx, f.org, ch.ID, time.Time{}, 10)
	if len(list[0].Reactions) != 0 {
		t.Fatalf("the second toggle takes it off, got %+v", list[0].Reactions)
	}
}

func TestArchivedChannelLeavesTheListAndSearchButStaysReadable(t *testing.T) {
	f := setup(t)
	// A plain channel is a room now, and rooms are archived by a room manager.
	if _, err := f.pools.Web.Exec(context.Background(), `INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'rooms',$2)`, f.org, f.alice); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ch, _ := f.svc.Create(ctx, f.org, f.alice, "old-chat", "", channels.Public)
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: ch.ID, Body: "the hydraulic cooler failed"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetArchived(ctx, f.org, f.alice, ch.ID, true); err != nil {
		t.Fatal(err)
	}
	list, _ := f.svc.List(ctx, f.org, f.bob)
	for _, c := range list {
		if c.ID == ch.ID {
			t.Fatal("an archived channel is out of the list")
		}
	}
	arch, _ := f.svc.ListArchived(ctx, f.org, f.bob)
	found := false
	for _, c := range arch {
		found = found || c.ID == ch.ID
	}
	if !found {
		t.Fatal("the archived list holds it")
	}
	if _, err := f.svc.Get(ctx, f.org, f.bob, ch.ID); err != nil {
		t.Fatalf("an archived public channel stays readable: %v", err)
	}
	hits, err := f.svc.SearchMessages(ctx, f.org, f.bob, "hydraulic", 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("search leaves out what was said in an archived channel: %v %+v", err, hits)
	}
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: ch.ID, Body: "more"}); !errors.Is(err, channels.ErrArchived) {
		t.Fatalf("nothing is posted to an archived channel: %v", err)
	}
	if err := f.svc.SetArchived(ctx, f.org, f.alice, ch.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: ch.ID, Body: "back"}); err != nil {
		t.Fatalf("restored, it takes posts again: %v", err)
	}
}

func TestSuspendedPeopleAreLeftOutOfEveryPeopleList(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	ch, _ := f.svc.Create(ctx, f.org, f.alice, "crew", "", channels.Public)
	if err := f.svc.Invite(ctx, f.org, f.alice, ch.ID, f.bob); err != nil {
		t.Fatal(err)
	}
	dm, _, err := f.svc.OpenDM(ctx, f.org, f.subj(t, f.alice), []string{f.bob})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pools.Web.Exec(ctx, `UPDATE principals SET status='suspended' WHERE id=$1`, f.bob); err != nil {
		t.Fatal(err)
	}
	mem, _ := f.svc.Members(ctx, ch.ID)
	for _, m := range mem {
		if m.PrincipalID == f.bob {
			t.Fatal("a suspended person is listed as a member")
		}
	}
	if people, _ := f.svc.People(ctx, f.org, f.subj(t, f.alice)); func() bool {
		for _, p := range people {
			if p.ID == f.bob {
				return true
			}
		}
		return false
	}() {
		t.Fatal("a suspended person is offered in the new message picker")
	}
	if _, _, err := f.svc.OpenDM(ctx, f.org, f.subj(t, f.alice), []string{f.bob}); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("a message cannot be started with a suspended person: %v", err)
	}
	got, _ := f.svc.Get(ctx, f.org, f.alice, dm.ID)
	if got != nil && len(got.Peers) != 0 {
		t.Fatalf("a suspended person is named among the peers: %v", got.Peers)
	}
}

func TestSettingsShipOnAtTheWidestRating(t *testing.T) {
	f := setup(t)
	st, err := f.svc.GetSettings(context.Background(), f.org)
	if err != nil || !st.GifEnabled || st.GifRating != "r" {
		t.Fatalf("defaults: %+v %v", st, err)
	}
	st.GifRating = "pg"
	if err := f.svc.SaveSettings(context.Background(), f.org, st); err != nil {
		t.Fatal(err)
	}
	st.GifRating = "x"
	if err := f.svc.SaveSettings(context.Background(), f.org, st); err == nil {
		t.Fatal("an unknown rating is refused")
	}
}

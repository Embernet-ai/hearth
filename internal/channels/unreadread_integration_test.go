package channels_test

import (
	"context"
	"testing"

	"github.com/Embernet-ai/hearth/internal/channels"
)

// "Mark all read" for a section moves the watermark in the channels the person is in and has something unread in, and leaves every other one alone.
func TestMarkChannelsReadMovesOnlyTheNamedChannelsTheyAreIn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice := f.subj(t, f.alice)
	a, _ := f.svc.Create(ctx, f.org, f.alice, "alpha", "", channels.Public)
	b, _ := f.svc.Create(ctx, f.org, f.alice, "beta", "", channels.Public)
	c, _ := f.svc.Create(ctx, f.org, f.alice, "gamma", "", channels.Public)
	for _, ch := range []string{a.ID, b.ID, c.ID} {
		if err := f.svc.Join(ctx, f.org, f.bob, ch); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Post(ctx, f.org, alice, channels.PostParams{ChannelID: ch, Body: "news"}); err != nil {
			t.Fatal(err)
		}
	}
	moved, err := f.svc.MarkChannelsRead(ctx, f.org, f.bob, []string{a.ID, b.ID})
	if err != nil || len(moved) != 2 {
		t.Fatalf("moved %v (err=%v), want the two named", moved, err)
	}
	for id, want := range map[string]int{a.ID: 0, b.ID: 0, c.ID: 1} {
		if n, _ := f.svc.Unread(ctx, id, f.bob); n != want {
			t.Errorf("channel %s: %d unread, want %d", id[:8], n, want)
		}
	}
	// Nothing new: nothing moves, so the caller sends no refresh.
	if moved, _ := f.svc.MarkChannelsRead(ctx, f.org, f.bob, []string{a.ID}); len(moved) != 0 {
		t.Errorf("a channel with nothing new was marked: %v", moved)
	}
	// A channel this person is not in is not theirs to mark, even when public.
	d, _ := f.svc.Create(ctx, f.org, f.alice, "delta", "", channels.Public)
	_, _ = f.svc.Post(ctx, f.org, alice, channels.PostParams{ChannelID: d.ID, Body: "news"})
	if moved, _ := f.svc.MarkChannelsRead(ctx, f.org, f.bob, []string{d.ID}); len(moved) != 0 {
		t.Errorf("marked a channel bob is not in: %v", moved)
	}
}

// The search inside a conversation finds what was said there and nothing said anywhere else.
func TestSearchInKeepsToOneConversation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice := f.subj(t, f.alice)
	a, _ := f.svc.Create(ctx, f.org, f.alice, "alpha", "", channels.Public)
	b, _ := f.svc.Create(ctx, f.org, f.alice, "beta", "", channels.Public)
	for _, ch := range []string{a.ID, b.ID} {
		if _, err := f.svc.Post(ctx, f.org, alice, channels.PostParams{ChannelID: ch, Body: "the grommet order shipped"}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := f.svc.SearchMessages(ctx, f.org, f.bob, "grommet", 10)
	if err != nil || len(all) != 2 {
		t.Fatalf("the unified search finds both: %d %v", len(all), err)
	}
	one, err := f.svc.SearchIn(ctx, f.org, f.bob, a.ID, "grommet", 10)
	if err != nil || len(one) != 1 || one[0].ChannelID != a.ID {
		t.Fatalf("the scoped search finds only alpha: %+v %v", one, err)
	}
}

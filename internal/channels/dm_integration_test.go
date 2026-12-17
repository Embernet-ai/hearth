package channels_test

// Direct messages: the same people always open the same conversation, and nobody outside it can list, read, search, react to or open
// the files of one.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/channels"
)

func TestDirectMessagesAreOnlyForTheirPeople(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	db := f.pools.Web
	carol := uuid.NewString()
	dave := uuid.NewString()
	for _, p := range [][2]string{{carol, "Carol"}, {dave, "Dave"}} {
		if _, err := db.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user',$3,$4)`,
			p[0], f.org, p[1], p[1]+"-"+p[0][:8]); err != nil {
			t.Fatal(err)
		}
	}
	a, b, c := f.subj(t, f.alice), f.subj(t, f.bob), f.subj(t, carol)

	dm, created, err := f.svc.OpenDM(ctx, f.org, a, []string{f.bob})
	if err != nil || !created || dm.Kind != "dm" {
		t.Fatalf("open: %v created=%v %+v", err, created, dm)
	}
	if dm.Visibility != channels.Private || len(dm.Peers) != 1 || dm.Peers[0] != "Bob" {
		t.Fatalf("a direct message is private and names the other person: %+v", dm)
	}
	again, created2, err := f.svc.OpenDM(ctx, f.org, b, []string{f.alice})
	if err != nil || created2 || again.ID != dm.ID {
		t.Fatalf("the same two people must open the same conversation: %v created=%v same=%v", err, created2, again != nil && again.ID == dm.ID)
	}
	// the message, with a file
	msg, err := f.svc.Post(ctx, f.org, a, channels.PostParams{ChannelID: dm.ID, Body: "the quarterly numbers are in the folder, secret-banana"})
	if err != nil {
		t.Fatal(err)
	}
	fileID := uuid.NewString()
	if _, err := db.Exec(ctx, `INSERT INTO files (id, org_id, storage_key, filename, content_type, size_bytes, sha256, status, uploaded_by)
		VALUES ($1,$2,$3,'numbers.pdf','application/pdf',3,decode(repeat('00',32),'hex'),'ready',$4)`, fileID, f.org, "k-"+fileID, f.alice); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(ctx, `DELETE FROM message_attachments WHERE message_id=$1`, msg.ID)
		_, _ = db.Exec(ctx, `DELETE FROM files WHERE id=$1`, fileID)
	})
	if err := f.svc.AttachMedia(ctx, f.org, f.alice, msg.ID, []channels.AttachParams{{FileID: fileID, Kind: "file"}}); err != nil {
		t.Fatal(err)
	}

	// a participant sees it everywhere
	if l, _ := f.svc.List(ctx, f.org, f.bob); !has(l, dm.ID) {
		t.Fatal("bob must see the conversation in his list")
	}
	if hits, _ := f.svc.SearchMessages(ctx, f.org, f.bob, "secret-banana", 10); len(hits) != 1 {
		t.Fatalf("bob finds it by search: %d", len(hits))
	}
	if ok, _ := f.svc.AttachmentReadable(ctx, f.org, f.bob, fileID); !ok {
		t.Fatal("bob opens the file")
	}

	// a person outside it cannot
	if l, _ := f.svc.List(ctx, f.org, carol); has(l, dm.ID) {
		t.Fatal("carol lists somebody else's direct message")
	}
	if l, _ := f.svc.ListArchived(ctx, f.org, carol); has(l, dm.ID) {
		t.Fatal("carol lists it among the archived")
	}
	if _, err := f.svc.Get(ctx, f.org, carol, dm.ID); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("carol reads it: %v", err)
	}
	if hits, _ := f.svc.SearchMessages(ctx, f.org, carol, "secret-banana", 10); len(hits) != 0 {
		t.Fatalf("carol finds it by search: %d", len(hits))
	}
	if ok, _ := f.svc.AttachmentReadable(ctx, f.org, carol, fileID); ok {
		t.Fatal("carol opens its file")
	}
	if _, err := f.svc.ToggleReaction(ctx, f.org, carol, msg.ID, "👍"); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("carol reacts to it: %v", err)
	}
	if _, err := f.svc.CanReadMessage(ctx, f.org, carol, msg.ID); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("carol opens its thread: %v", err)
	}
	if err := f.svc.Join(ctx, f.org, carol, dm.ID); err == nil {
		t.Fatal("carol joins it")
	}
	if err := f.svc.Invite(ctx, f.org, f.alice, dm.ID, carol); err == nil {
		t.Fatal("a direct message takes no invitations; start another one")
	}
	if _, err := f.svc.Post(ctx, f.org, c, channels.PostParams{ChannelID: dm.ID, Body: "hello"}); !errors.Is(err, channels.ErrNotMember) {
		t.Fatalf("carol posts in it: %v", err)
	}

	// a group of three is its own conversation, found again by the same three, and the order does not matter
	g1, made, err := f.svc.OpenDM(ctx, f.org, a, []string{f.bob, carol})
	if err != nil || !made || g1.ID == dm.ID {
		t.Fatalf("group: %v %v", err, made)
	}
	g2, made2, err := f.svc.OpenDM(ctx, f.org, c, []string{f.bob, f.alice})
	if err != nil || made2 || g2.ID != g1.ID {
		t.Fatalf("the same three people in another order open the same group: %v %v", err, made2)
	}
	if _, _, err := f.svc.OpenDM(ctx, f.org, a, nil); !errors.Is(err, channels.ErrDMPeople) {
		t.Fatalf("alone is not a conversation: %v", err)
	}
	nine := make([]string, 0, 8)
	for i := 0; i < 8; i++ {
		nine = append(nine, uuid.NewString())
	}
	if _, _, err := f.svc.OpenDM(ctx, f.org, a, nine); !errors.Is(err, channels.ErrDMPeople) {
		t.Fatalf("nine people is too many: %v", err)
	}
	if _, _, err := f.svc.OpenDM(ctx, f.org, a, []string{uuid.NewString()}); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("somebody who is not here: %v", err)
	}
	// carol is not in the first conversation after all of that, and the archive of ClickUp direct messages is private the same way
	for _, c := range func() []*channels.Channel { l, _ := f.svc.List(ctx, f.org, dave); return l }() {
		if c.Kind == "dm" {
			t.Fatalf("dave is in no conversation and sees none, saw %s", c.ID)
		}
	}
}

func has(l []*channels.Channel, id string) bool {
	for _, c := range l {
		if c.ID == id {
			return true
		}
	}
	return false
}

package channels_test

// Rooms against a real Postgres: anybody makes one and chooses its people, people are added and removed, it is renamed, left, archived and
// restored; a channel that existed before keeps its people and its whole history and counts as a room; and Announcements, the company
// channels and direct messages are not rooms.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/channels"
)

func (f *fx) person(t *testing.T, name string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := f.pools.Web.Exec(context.Background(), `INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user',$3,$4)`,
		id, f.org, name, name+"-"+id[:8]); err != nil {
		t.Fatal(err)
	}
	return id
}

// grant gives somebody a capability the way the People page does: a row in capability_grants.
func (f *fx) grant(t *testing.T, p, capability string) {
	t.Helper()
	if _, err := f.pools.Web.Exec(context.Background(), `INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,$3,$2)`, f.org, p, capability); err != nil {
		t.Fatal(err)
	}
}

func (f *fx) members(t *testing.T, ch string) map[string]bool {
	t.Helper()
	list, err := f.svc.Members(context.Background(), ch)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, m := range list {
		out[m.PrincipalID] = true
	}
	return out
}

func TestARoomManagerMakesARoomWithTheirPeopleAndItListsAsARoom(t *testing.T) {
	f := setup(t)
	f.grant(t, f.alice, "rooms")
	f.grant(t, f.bob, "rooms")
	ctx := context.Background()
	c, err := f.svc.CreateRoom(ctx, f.org, f.alice, "  Plant 3 shutdown  ", []string{f.bob, f.alice})
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Plant 3 shutdown" || !c.Room {
		t.Fatalf("room %+v", c)
	}
	m := f.members(t, c.ID)
	if len(m) != 2 || !m[f.alice] || !m[f.bob] {
		t.Fatalf("members %v", m)
	}
	list, _ := f.svc.List(ctx, f.org, f.bob)
	var found *channels.Channel
	for _, x := range list {
		if x.ID == c.ID {
			found = x
		}
	}
	if found == nil || !found.Room || found.Visibility != channels.Private || !found.Member {
		t.Fatalf("bob sees %+v", found)
	}
	// The same name again is a second room, not an error and not a hint that a private room of that name exists.
	d, err := f.svc.CreateRoom(ctx, f.org, f.bob, "Plant 3 shutdown", nil)
	if err != nil || d.ID == c.ID {
		t.Fatalf("second room: %v", err)
	}
	if _, err := f.svc.CreateRoom(ctx, f.org, f.bob, "   ", nil); !errors.Is(err, channels.ErrEmpty) {
		t.Fatalf("empty name: %v", err)
	}
}

func TestRoomPeopleAreAddedRemovedAndLeaveAndOutsidersCannot(t *testing.T) {
	f := setup(t)
	f.grant(t, f.alice, "rooms")
	f.grant(t, f.bob, "rooms")
	ctx := context.Background()
	carol := f.person(t, "Carol")
	c, _ := f.svc.CreateRoom(ctx, f.org, f.alice, "ops", nil)
	if err := f.svc.AddToRoom(ctx, f.org, f.bob, c.ID, []string{carol}); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("a person outside the room adds nobody: %v", err)
	}
	if err := f.svc.AddToRoom(ctx, f.org, f.alice, c.ID, []string{f.bob, carol}); err != nil {
		t.Fatal(err)
	}
	if m := f.members(t, c.ID); len(m) != 3 {
		t.Fatalf("members %v", m)
	}
	// A room manager in the room takes somebody out, and a person leaves by removing themselves.
	if err := f.svc.RemoveFromRoom(ctx, f.org, f.bob, c.ID, carol); err != nil {
		t.Fatal(err)
	}
	if m := f.members(t, c.ID); m[carol] || len(m) != 2 {
		t.Fatalf("members %v", m)
	}
	if err := f.svc.RemoveFromRoom(ctx, f.org, f.bob, c.ID, f.bob); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemoveFromRoom(ctx, f.org, f.bob, c.ID, f.alice); !errors.Is(err, channels.ErrNotFound) {
		t.Fatalf("somebody who left removes nobody: %v", err)
	}
}

func TestRenameKeepsTheAddressAndEveryMessage(t *testing.T) {
	f := setup(t)
	f.grant(t, f.alice, "rooms")
	f.grant(t, f.bob, "rooms")
	ctx := context.Background()
	c, _ := f.svc.CreateRoom(ctx, f.org, f.alice, "old name", []string{f.bob})
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: c.ID, Body: "still here"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RenameRoom(ctx, f.org, f.bob, c.ID, "new name"); err != nil {
		t.Fatal(err)
	}
	got, _ := f.svc.Get(ctx, f.org, f.alice, c.ID)
	if got.Name != "new name" || got.Slug != c.Slug || got.LastLine != "still here" {
		t.Fatalf("renamed %+v", got)
	}
	if err := f.svc.RenameRoom(ctx, f.org, f.alice, c.ID, ""); !errors.Is(err, channels.ErrEmpty) {
		t.Fatalf("empty rename: %v", err)
	}
}

func TestAnArchivedRoomIsRestorableByARoomManagerAndLosesNothing(t *testing.T) {
	f := setup(t)
	f.grant(t, f.alice, "rooms")
	f.grant(t, f.bob, "rooms")
	ctx := context.Background()
	c, _ := f.svc.CreateRoom(ctx, f.org, f.alice, "temp", []string{f.bob})
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.bob), channels.PostParams{ChannelID: c.ID, Body: "keep me"}); err != nil {
		t.Fatal(err)
	}
	// Bob is only a member, not the room's admin, and archives it as a room manager.
	if err := f.svc.SetArchived(ctx, f.org, f.bob, c.ID, true); err != nil {
		t.Fatal(err)
	}
	live, _ := f.svc.List(ctx, f.org, f.alice)
	for _, x := range live {
		if x.ID == c.ID {
			t.Fatal("an archived room is still in the list")
		}
	}
	gone, _ := f.svc.ListArchived(ctx, f.org, f.alice)
	if len(gone) != 1 || gone[0].ID != c.ID || !gone[0].Room {
		t.Fatalf("archived list %v", gone)
	}
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: c.ID, Body: "no"}); !errors.Is(err, channels.ErrArchived) {
		t.Fatalf("posting in an archived room: %v", err)
	}
	if err := f.svc.SetArchived(ctx, f.org, f.alice, c.ID, false); err != nil {
		t.Fatal(err)
	}
	page, _ := f.svc.ChannelPage(ctx, f.org, c.ID, time.Time{}, 10)
	if len(page) != 1 || page[0].Body != "keep me" {
		t.Fatalf("history after restore %v", page)
	}
}

func TestAChannelThatExistedBecomesARoomWithItsPeopleAndHistory(t *testing.T) {
	f := setup(t)
	f.grant(t, f.alice, "rooms")
	f.grant(t, f.bob, "rooms")
	ctx := context.Background()
	old, _ := f.svc.Create(ctx, f.org, f.alice, "old team channel", "", channels.Public)
	if err := f.svc.Invite(ctx, f.org, f.alice, old.ID, f.bob); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"one", "two", "three"} {
		if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.alice), channels.PostParams{ChannelID: old.ID, Body: b}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.svc.Get(ctx, f.org, f.bob, old.ID)
	if err != nil || !got.Room || got.Members != 2 {
		t.Fatalf("old channel %+v %v", got, err)
	}
	page, _ := f.svc.ChannelPage(ctx, f.org, old.ID, time.Time{}, 10)
	if len(page) != 3 {
		t.Fatalf("history %d", len(page))
	}
	// And the room actions work on it.
	if err := f.svc.RenameRoom(ctx, f.org, f.bob, old.ID, "Team room"); err != nil {
		t.Fatal(err)
	}
}

func TestAnnouncementsTheCompanyChannelsAndDirectMessagesAreNotRooms(t *testing.T) {
	f := setup(t)
	f.grant(t, f.alice, "rooms")
	ctx := context.Background()
	ann, _ := f.svc.Create(ctx, f.org, f.alice, "Announcements", "", channels.Public)
	if _, err := f.pools.Web.Exec(ctx, `UPDATE channels SET post_restricted = true, auto_join = true WHERE id = $1`, ann.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Invite(ctx, f.org, f.alice, ann.ID, f.bob); err != nil {
		t.Fatal(err)
	}
	// Bob reads it and reacts; he does not post, and nobody renames, empties or archives it as if it were a room.
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.bob), channels.PostParams{ChannelID: ann.ID, Body: "hi"}); !errors.Is(err, channels.ErrNotPoster) {
		t.Fatalf("a person off the posting list posts: %v", err)
	}
	if err := f.svc.RenameRoom(ctx, f.org, f.alice, ann.ID, "x"); !errors.Is(err, channels.ErrNotRoom) {
		t.Fatalf("rename announcements: %v", err)
	}
	if err := f.svc.RemoveFromRoom(ctx, f.org, f.alice, ann.ID, f.bob); !errors.Is(err, channels.ErrNotRoom) {
		t.Fatalf("remove from announcements: %v", err)
	}
	got, _ := f.svc.Get(ctx, f.org, f.bob, ann.ID)
	if got.Room || !got.Restricted || got.CanPost {
		t.Fatalf("announcements %+v", got)
	}
	dm, _, err := f.svc.OpenDM(ctx, f.org, f.subj(t, f.alice), []string{f.bob})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RenameRoom(ctx, f.org, f.alice, dm.ID, "x"); !errors.Is(err, channels.ErrNotRoom) {
		t.Fatalf("rename a dm: %v", err)
	}
}

func TestOnlyAdminsAndPeopleGrantedManageRoomsRunRooms(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	admin := f.person(t, "Ada")
	granted := f.person(t, "Gus")
	f.grant(t, admin, "super_admin")
	f.grant(t, granted, "rooms")

	// Somebody with neither makes nothing.
	if _, err := f.svc.CreateRoom(ctx, f.org, f.bob, "bob's room", nil); !errors.Is(err, channels.ErrNotRoomManager) {
		t.Fatalf("a person with no permission makes a room: %v", err)
	}
	// An admin does, and so does somebody granted Manage rooms.
	room, err := f.svc.CreateRoom(ctx, f.org, admin, "admins' room", []string{f.bob})
	if err != nil {
		t.Fatalf("admin create: %v", err)
	}
	if _, err := f.svc.CreateRoom(ctx, f.org, granted, "granted room", nil); err != nil {
		t.Fatalf("granted create: %v", err)
	}
	// Bob is in the room and reads and posts, but runs nothing in it.
	if _, err := f.svc.Post(ctx, f.org, f.subj(t, f.bob), channels.PostParams{ChannelID: room.ID, Body: "hello"}); err != nil {
		t.Fatalf("a member posts: %v", err)
	}
	if err := f.svc.RenameRoom(ctx, f.org, f.bob, room.ID, "mine now"); !errors.Is(err, channels.ErrNotRoomManager) {
		t.Fatalf("a member renames: %v", err)
	}
	if err := f.svc.AddToRoom(ctx, f.org, f.bob, room.ID, []string{f.alice}); !errors.Is(err, channels.ErrNotRoomManager) {
		t.Fatalf("a member adds: %v", err)
	}
	if err := f.svc.RemoveFromRoom(ctx, f.org, f.bob, room.ID, admin); !errors.Is(err, channels.ErrNotRoomManager) {
		t.Fatalf("a member removes somebody else: %v", err)
	}
	if err := f.svc.SetArchived(ctx, f.org, f.bob, room.ID, true); !errors.Is(err, channels.ErrNotRoomManager) {
		t.Fatalf("a member archives: %v", err)
	}
	// The admin and the granted person (once in the room) do all of it.
	if err := f.svc.RenameRoom(ctx, f.org, admin, room.ID, "renamed by an admin"); err != nil {
		t.Fatalf("admin rename: %v", err)
	}
	if err := f.svc.AddToRoom(ctx, f.org, admin, room.ID, []string{granted}); err != nil {
		t.Fatalf("admin add: %v", err)
	}
	if err := f.svc.RenameRoom(ctx, f.org, granted, room.ID, "renamed by the granted"); err != nil {
		t.Fatalf("granted rename: %v", err)
	}
	if err := f.svc.RemoveFromRoom(ctx, f.org, granted, room.ID, f.bob); err != nil {
		t.Fatalf("granted remove: %v", err)
	}
	if err := f.svc.SetArchived(ctx, f.org, granted, room.ID, true); err != nil {
		t.Fatalf("granted archive: %v", err)
	}
	if err := f.svc.SetArchived(ctx, f.org, granted, room.ID, false); err != nil {
		t.Fatalf("granted restore: %v", err)
	}
	// Everybody in a room may leave it, with no permission at all.
	if err := f.svc.AddToRoom(ctx, f.org, admin, room.ID, []string{f.bob}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemoveFromRoom(ctx, f.org, f.bob, room.ID, f.bob); err != nil {
		t.Fatalf("a member leaves: %v", err)
	}
	if ok, _ := f.svc.MayManageRooms(ctx, f.org, f.bob); ok {
		t.Fatal("bob holds Manage rooms")
	}
}

func TestTheOldMakeAChannelRouteTakesTheSameGate(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.CreateAs(ctx, f.org, f.bob, "side door", "", channels.Public); !errors.Is(err, channels.ErrNotRoomManager) {
		t.Fatalf("a person with no permission makes a channel through the old route: %v", err)
	}
	f.grant(t, f.alice, "rooms")
	c, err := f.svc.CreateAs(ctx, f.org, f.alice, "allowed", "", channels.Private)
	if err != nil || !c.Member {
		t.Fatalf("a granted person: %v", err)
	}
	// The code that makes channels on its own authority is not behind it.
	if _, err := f.svc.Create(ctx, f.org, f.bob, "import", "", channels.Private); err != nil {
		t.Fatalf("internal create: %v", err)
	}
}

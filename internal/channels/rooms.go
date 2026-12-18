package channels

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// A room is a custom channel: any person makes one, names it, and chooses who is in it. It is the old plain channel under its new name
// (Patrick, 2026-12-18: "channels can be custom rooms"), so every channel that existed keeps its people and its whole history and simply
// shows up under Rooms. The company channels (Everyone, Announcements, The Machine) and a department's channel are not rooms, and a direct
// message is its own thing; the room actions below refuse all of them.

// MaxRoomName is as long as a room's name may be.
const MaxRoomName = 80

// ErrNotRoom means the action is only for a custom room and this conversation is not one.
var ErrNotRoom = errors.New("channels: that is not a room")

// ErrNotRoomManager means the person is neither a Hearth admin nor holds Manage rooms. They still read, post in and leave their rooms.
var ErrNotRoomManager = errors.New("channels: only a Hearth admin, or somebody given Manage rooms, can do that")

// MayManageRooms is whether this person runs rooms: the Rooms capability, which a super admin holds through super_admin. It is Hearth's own
// permission system (internal/authz/capability.go, Held.Has), granted on the person's page, with nothing of its own on top.
func (s *Service) MayManageRooms(ctx context.Context, orgID, principalID string) (bool, error) {
	if s.authz == nil {
		return false, nil
	}
	return s.authz.HasCapability(ctx, orgID, principalID, "rooms")
}

func (s *Service) requireRoomManager(ctx context.Context, orgID, principalID string) error {
	ok, err := s.MayManageRooms(ctx, orgID, principalID)
	if err != nil {
		return fmt.Errorf("channels: rooms capability: %w", err)
	}
	if !ok {
		return ErrNotRoomManager
	}
	return nil
}

// isRoom is the rule for what a room is, in one place. It matches the SQL guard in roomOf.
func isRoom(kind, slug string, system, restricted bool) bool {
	return kind == "channel" && !system && !restricted && slug != "everyone" && slug != "announcements"
}

// roomOf loads the room the actor is in, or says why not: ErrNotFound when it does not exist or is not theirs to see, ErrNotRoom when it is
// a company or department channel or a direct message.
func (s *Service) roomOf(ctx context.Context, orgID, actorID, channelID string) (visibleSlug string, err error) {
	var kind, slug string
	var system, restricted, autoJoin, member bool
	err = s.db.QueryRow(ctx, `
		SELECT c.kind, c.slug::text, c.system, c.post_restricted, c.auto_join,
		       EXISTS (SELECT 1 FROM channel_members m WHERE m.channel_id = c.id AND m.principal_id = $3::uuid)
		  FROM channels c WHERE c.id = $1::uuid AND c.org_id = $2`, channelID, orgID, actorID).Scan(&kind, &slug, &system, &restricted, &autoJoin, &member)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !member) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("channels: room: %w", err)
	}
	if !isRoom(kind, slug, system, restricted) || autoJoin {
		return "", ErrNotRoom
	}
	return slug, nil
}

// CreateAs makes a channel for a person acting through the interface (the POST /channels route): a channel is a room now, so it takes the
// same Manage rooms or admin check as CreateRoom. Create itself stays ungated for the code that makes channels on its own authority (the
// ClickUp import, departments through their own paths).
func (s *Service) CreateAs(ctx context.Context, orgID, principalID, name, topic, visibility string) (*Channel, error) {
	if err := s.requireRoomManager(ctx, orgID, principalID); err != nil {
		return nil, err
	}
	return s.Create(ctx, orgID, principalID, name, topic, visibility)
}

// CreateRoom (room managers only) makes a private room named name, with the maker and the people chosen in it. A name somebody already used gets a number after
// it, so making a room never tells anybody that a private room of that name exists.
func (s *Service) CreateRoom(ctx context.Context, orgID, principalID, name string, people []string) (*Channel, error) {
	if err := s.requireRoomManager(ctx, orgID, principalID); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: a room needs a name", ErrEmpty)
	}
	if utf8.RuneCountInString(name) > MaxRoomName {
		return nil, fmt.Errorf("%w: a room's name is at most %d characters", ErrEmpty, MaxRoomName)
	}
	base := slugify(name)
	if base == "" {
		base = "room"
	}
	var c *Channel
	var err error
	for n := 1; n <= 50; n++ {
		slug := base
		if n > 1 {
			slug = base + "-" + strconv.Itoa(n)
		}
		if c, err = s.create(ctx, orgID, principalID, name, slug, "", Private); !errors.Is(err, ErrSlug) {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		if p != principalID {
			if err := s.Invite(ctx, orgID, principalID, c.ID, p); err != nil {
				return nil, err
			}
		}
	}
	c.Room = true
	return c, nil
}

// RenameRoom (room managers only) gives a room a new name. Its address and everything in it stay as they were.
func (s *Service) RenameRoom(ctx context.Context, orgID, actorID, channelID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("%w: a room needs a name", ErrEmpty)
	}
	if utf8.RuneCountInString(name) > MaxRoomName {
		return fmt.Errorf("%w: a room's name is at most %d characters", ErrEmpty, MaxRoomName)
	}
	if err := s.requireRoomManager(ctx, orgID, actorID); err != nil {
		return err
	}
	if _, err := s.roomOf(ctx, orgID, actorID, channelID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE channels SET name = $3, updated_at = now() WHERE id = $1::uuid AND org_id = $2`, channelID, orgID, name)
	if err != nil {
		return fmt.Errorf("channels: rename: %w", err)
	}
	return nil
}

// AddToRoom puts people in a room. Anybody in the room may.
func (s *Service) AddToRoom(ctx context.Context, orgID, actorID, channelID string, people []string) error {
	if err := s.requireRoomManager(ctx, orgID, actorID); err != nil {
		return err
	}
	if _, err := s.roomOf(ctx, orgID, actorID, channelID); err != nil {
		return err
	}
	for _, p := range people {
		if err := s.Invite(ctx, orgID, actorID, channelID, p); err != nil {
			return err
		}
	}
	return nil
}

// RemoveFromRoom takes somebody out of a room, and with them everything the room was granting them. A room manager may (a person may always leave), and the person
// removed keeps nothing of the room but no history is lost: what they wrote stays in it.
func (s *Service) RemoveFromRoom(ctx context.Context, orgID, actorID, channelID, principalID string) error {
	// Leaving is every member's right; taking somebody else out is the room managers'.
	if principalID != actorID {
		if err := s.requireRoomManager(ctx, orgID, actorID); err != nil {
			return err
		}
	}
	if _, err := s.roomOf(ctx, orgID, actorID, channelID); err != nil {
		return err
	}
	return s.Leave(ctx, channelID, principalID)
}

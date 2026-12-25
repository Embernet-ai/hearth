package channels

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// EventSource is a message read for making a calendar event from it: what it says, where, and who is in its thread.
type EventSource struct {
	ChannelID string
	Channel   string // the room's name; empty for a direct message
	Direct    bool
	Author    string
	AuthorID  string
	Body      string
	CreatedAt time.Time
	// People are the people in the thread, the person who wrote the message first: everybody who wrote the message or a reply to it,
	// and for a direct message both people in it. The person asking is left out, since they are the one making the event.
	People []Member
}

// EventSourceOf reads a message for an event, if this person may read it.
func (s *Service) EventSourceOf(ctx context.Context, orgID, principalID, messageID string) (*EventSource, error) {
	ch, err := s.canRead(ctx, orgID, principalID, messageID)
	if err != nil {
		return nil, err
	}
	e := &EventSource{ChannelID: ch}
	var kind string
	var parent *string
	err = s.db.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(p.display_name,''), m.author_id::text), m.author_id::text, m.body, m.created_at, m.parent_id::text,
		       COALESCE(c.name,''), c.kind
		  FROM messages m
		  JOIN principals p ON p.id = m.author_id
		  JOIN channels c ON c.id = m.channel_id
		 WHERE m.id = $1 AND m.org_id = $2`, messageID, orgID).
		Scan(&e.Author, &e.AuthorID, &e.Body, &e.CreatedAt, &parent, &e.Channel, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("channels: event source: %w", err)
	}
	e.Direct = kind == "dm"
	if e.Direct {
		e.Channel = ""
	}
	root := messageID
	if parent != nil {
		root = *parent
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, COALESCE(NULLIF(p.display_name,''), p.id::text)
		  FROM principals p
		 WHERE p.org_id = $2 AND p.status = 'active' AND p.kind = 'user' AND p.id <> $3
		   AND (p.id = $4::uuid
		        OR p.id IN (SELECT m.author_id FROM messages m WHERE m.org_id = $2 AND m.deleted_at IS NULL AND (m.id = $1::uuid OR m.parent_id = $1::uuid))
		        OR ($5 AND p.id IN (SELECT cm.principal_id FROM channel_members cm WHERE cm.channel_id = $6::uuid)))
		 ORDER BY (p.id = $4::uuid) DESC, lower(p.display_name)`,
		root, orgID, principalID, e.AuthorID, e.Direct, ch)
	if err != nil {
		return nil, fmt.Errorf("channels: event people: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.PrincipalID, &m.Name); err != nil {
			return nil, fmt.Errorf("channels: scan event person: %w", err)
		}
		e.People = append(e.People, m)
	}
	return e, rows.Err()
}

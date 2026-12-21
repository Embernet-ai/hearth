package channels

import (
	"context"
	"fmt"
)

// Notify modes: how loudly a person wants one conversation.
const (
	NotifyDefault  = "default"
	NotifyAll      = "all"
	NotifyMentions = "mentions"
	NotifyOff      = "off"
)

// effectiveNotify is the SQL that turns a member's stored choice into the mode that applies: a direct message and a room tell you about
// everything by default, and the company room (Everyone) only when you are named, because forty people talking would make people turn the
// whole thing off.
const effectiveNotify = `CASE WHEN cm.notify <> 'default' THEN cm.notify WHEN c.kind = 'dm' THEN 'all' WHEN c.slug::text = 'everyone' THEN 'mentions' ELSE 'all' END`

// Listener is one member of a conversation and how they want to hear about it.
type Listener struct {
	PrincipalID string
	Mode        string
}

// Listeners are the members of a conversation other than the author, each with the mode that applies to them.
func (s *Service) Listeners(ctx context.Context, channelID, authorID string) ([]Listener, error) {
	rows, err := s.db.Query(ctx, `
		SELECT cm.principal_id::text, `+effectiveNotify+`
		  FROM channel_members cm
		  JOIN channels c ON c.id = cm.channel_id
		  JOIN principals p ON p.id = cm.principal_id AND p.status = 'active' AND p.kind = 'user'
		 WHERE cm.channel_id = $1 AND cm.principal_id::text <> $2`, channelID, authorID)
	if err != nil {
		return nil, fmt.Errorf("channels: listeners: %w", err)
	}
	defer rows.Close()
	var out []Listener
	for rows.Next() {
		var l Listener
		if err := rows.Scan(&l.PrincipalID, &l.Mode); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// NotifyModes is the mode that applies to the person in each conversation they are in, by channel id.
func (s *Service) NotifyModes(ctx context.Context, principalID string) (map[string]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT cm.channel_id::text, `+effectiveNotify+`
		  FROM channel_members cm JOIN channels c ON c.id = cm.channel_id
		 WHERE cm.principal_id = $1`, principalID)
	if err != nil {
		return nil, fmt.Errorf("channels: notify modes: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, mode string
		if err := rows.Scan(&id, &mode); err != nil {
			return nil, err
		}
		out[id] = mode
	}
	return out, rows.Err()
}

// SetNotify saves how the person wants to hear about one conversation they are in.
func (s *Service) SetNotify(ctx context.Context, principalID, channelID, mode string) error {
	switch mode {
	case NotifyDefault, NotifyAll, NotifyMentions, NotifyOff:
	default:
		return fmt.Errorf("channels: %q is not a notification choice", mode)
	}
	ct, err := s.db.Exec(ctx, `UPDATE channel_members SET notify = $3 WHERE channel_id = $1 AND principal_id = $2`, channelID, principalID, mode)
	if err != nil {
		return fmt.Errorf("channels: set notify: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

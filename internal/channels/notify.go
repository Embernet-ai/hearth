package channels

import (
	"context"
	"fmt"
	"time"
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
const chosenNotify = `CASE WHEN cm.notify <> 'default' THEN cm.notify WHEN c.kind = 'dm' THEN 'all' WHEN c.slug::text = 'everyone' THEN 'mentions' ELSE 'all' END`

// EffectiveNotify is the mode that applies right now: a mute that has not run out wins over the person's own choice.
const effectiveNotify = `CASE WHEN cm.muted_until > now() THEN 'off' ELSE ` + chosenNotify + ` END`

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

// NotifyState is how one conversation reaches one person: their own choice, and the moment a mute runs out when one is running.
type NotifyState struct {
	Mode       string
	MutedUntil *time.Time
}

// NotifyStates is the choice that applies to the person in each conversation they are in, by channel id, with any mute still running.
func (s *Service) NotifyStates(ctx context.Context, principalID string) (map[string]NotifyState, error) {
	rows, err := s.db.Query(ctx, `
		SELECT cm.channel_id::text, `+chosenNotify+`, CASE WHEN cm.muted_until > now() THEN cm.muted_until END
		  FROM channel_members cm JOIN channels c ON c.id = cm.channel_id
		 WHERE cm.principal_id = $1`, principalID)
	if err != nil {
		return nil, fmt.Errorf("channels: notify states: %w", err)
	}
	defer rows.Close()
	out := map[string]NotifyState{}
	for rows.Next() {
		var id string
		var st NotifyState
		if err := rows.Scan(&id, &st.Mode, &st.MutedUntil); err != nil {
			return nil, err
		}
		out[id] = st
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
	ct, err := s.db.Exec(ctx, `UPDATE channel_members SET notify = $3, muted_until = NULL WHERE channel_id = $1 AND principal_id = $2`, channelID, principalID, mode)
	if err != nil {
		return fmt.Errorf("channels: set notify: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MuteUntil silences one conversation for the person until the moment given, then their own choice applies again.
func (s *Service) MuteUntil(ctx context.Context, principalID, channelID string, until time.Time) error {
	now := time.Now()
	if !until.After(now) || until.After(now.Add(60*24*time.Hour)) {
		return fmt.Errorf("channels: a mute runs from now to sixty days")
	}
	ct, err := s.db.Exec(ctx, `UPDATE channel_members SET muted_until = $3 WHERE channel_id = $1 AND principal_id = $2`, channelID, principalID, until)
	if err != nil {
		return fmt.Errorf("channels: mute: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

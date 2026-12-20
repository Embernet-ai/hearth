package push

// The phone app's own stream. No push company is involved: the app holds one connection to Hearth (a foreground service), and what
// would have been a Web Push is written here too, for a person who has the app signed in. The stream reads from a given id, so a phone
// that slept through a Doze window, a tunnel or a restart gets what it missed, once, in order.

import (
	"context"
	"fmt"
	"time"
)

// StreamEvent is one thing the phone is told.
type StreamEvent struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	Body string `json:"body"`
	URL  string `json:"url"`
	Tag  string `json:"tag"`
	At   string `json:"at"`
}

// appStreamKeep is how long a missed event stays readable.
const appStreamKeep = 48 * time.Hour

// publishApp records an event for the person's phones when they have one signed in. It is part of the same best-effort send as the
// Web Push, and never part of the change that caused it.
func (s *Service) publishApp(ctx context.Context, m Message) {
	var has bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM api_tokens WHERE principal_id = $1 AND kind = 'device' AND revoked_at IS NULL)`,
		m.PrincipalID).Scan(&has); err != nil || !has {
		return
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO app_stream_events (principal_id, kind, body, url, tag) VALUES ($1,$2,$3,$4,$5)`,
		m.PrincipalID, m.Kind, m.Body, m.URL, m.Tag); err != nil {
		s.log.Error("push: app stream", "error", err)
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM app_stream_events WHERE created_at < $1`, time.Now().Add(-appStreamKeep))
}

// StreamSince returns up to 100 events after id for a person, oldest first.
func (s *Service) StreamSince(ctx context.Context, principalID string, after int64) ([]StreamEvent, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, kind, body, url, tag, created_at FROM app_stream_events
		WHERE principal_id = $1 AND id > $2 ORDER BY id LIMIT 100`, principalID, after)
	if err != nil {
		return nil, fmt.Errorf("push: stream: %w", err)
	}
	defer rows.Close()
	var out []StreamEvent
	for rows.Next() {
		var e StreamEvent
		var at time.Time
		if err := rows.Scan(&e.ID, &e.Kind, &e.Body, &e.URL, &e.Tag, &at); err != nil {
			return nil, fmt.Errorf("push: stream: %w", err)
		}
		e.At = at.UTC().Format(time.RFC3339)
		out = append(out, e)
	}
	return out, rows.Err()
}

// StreamHead is the newest event id for a person, so a phone signing in starts from now and is not handed the past.
func (s *Service) StreamHead(ctx context.Context, principalID string) (int64, error) {
	var id int64
	err := s.db.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM app_stream_events WHERE principal_id = $1`, principalID).Scan(&id)
	return id, err
}

package channels

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Poster is somebody on a restricted channel's posting list.
type Poster struct {
	ID   string
	Name string
}

// Posters is who may post in a restricted channel (Announcements). A channel with no restriction returns an empty list and Restricted false.
func (s *Service) Posters(ctx context.Context, orgID, channelID string) (restricted bool, out []Poster, err error) {
	if err = s.db.QueryRow(ctx, `SELECT post_restricted FROM channels WHERE id = $1::uuid AND org_id = $2`, channelID, orgID).Scan(&restricted); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil, ErrNotFound
		}
		return false, nil, fmt.Errorf("channels: posters: %w", err)
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, COALESCE(NULLIF(p.display_name, ''), p.handle::text, '')
		  FROM channel_posters cp JOIN principals p ON p.id = cp.principal_id
		 WHERE cp.channel_id = $1::uuid AND p.status = 'active' ORDER BY 2`, channelID)
	if err != nil {
		return false, nil, fmt.Errorf("channels: posters: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p Poster
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return false, nil, err
		}
		out = append(out, p)
	}
	return restricted, out, rows.Err()
}

// SetPosters replaces the posting list of a restricted channel. Only active people in the organisation go on it, and they are made members
// so they can read what they write. The caller has already checked that the actor is a super admin.
func (s *Service) SetPosters(ctx context.Context, orgID, channelID string, people []string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("channels: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var restricted bool
	if err := tx.QueryRow(ctx, `SELECT post_restricted FROM channels WHERE id = $1::uuid AND org_id = $2 FOR UPDATE`, channelID, orgID).Scan(&restricted); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !restricted {
		return fmt.Errorf("%w: this channel has no posting list", ErrEmpty)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM channel_posters WHERE channel_id = $1::uuid`, channelID); err != nil {
		return fmt.Errorf("channels: clear posters: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO channel_posters (channel_id, principal_id)
		SELECT $1::uuid, p.id FROM principals p WHERE p.org_id = $2 AND p.kind = 'user' AND p.status = 'active' AND p.id::text = ANY($3)
		ON CONFLICT DO NOTHING`, channelID, orgID, people); err != nil {
		return fmt.Errorf("channels: set posters: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
		SELECT cp.channel_id, cp.principal_id, 'member', now() FROM channel_posters cp WHERE cp.channel_id = $1::uuid
		ON CONFLICT DO NOTHING`, channelID); err != nil {
		return fmt.Errorf("channels: poster members: %w", err)
	}
	return tx.Commit(ctx)
}

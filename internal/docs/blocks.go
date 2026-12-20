package docs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// Block is a saved piece of a document that anyone in the organization can put into a document of their own.
type Block struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Content json.RawMessage `json:"content"`
}

// maxBlock is the largest block a person can save, so one cannot fill the table.
const maxBlock = 256 << 10

// Blocks lists the organization's building blocks, by name.
func (s *Service) Blocks(ctx context.Context, orgID string) ([]Block, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, name, content FROM doc_blocks WHERE org_id = $1 AND archived_at IS NULL ORDER BY lower(name)`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Block{}
	for rows.Next() {
		var b Block
		if err := rows.Scan(&b.ID, &b.Name, &b.Content); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// SaveBlock keeps a block under a name; saving under a name that is taken replaces what was there.
func (s *Service) SaveBlock(ctx context.Context, orgID, principalID, name string, content json.RawMessage) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return "", errors.New("name the block in 80 characters or fewer")
	}
	var arr []json.RawMessage
	if len(content) > maxBlock || json.Unmarshal(content, &arr) != nil || len(arr) == 0 {
		return "", errors.New("the block is empty or too large")
	}
	id := uuid.NewString()
	err := s.db.QueryRow(ctx, `
		INSERT INTO doc_blocks (id, org_id, name, content, created_by) VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid)
		ON CONFLICT (org_id, lower(name)) WHERE archived_at IS NULL DO UPDATE SET content = EXCLUDED.content, created_by = EXCLUDED.created_by
		RETURNING id::text`, id, orgID, name, []byte(content), principalID).Scan(&id)
	return id, err
}

// ArchiveBlock takes a block out of the list. It stays in the table.
func (s *Service) ArchiveBlock(ctx context.Context, orgID, id string) error {
	_, err := s.db.Exec(ctx, `UPDATE doc_blocks SET archived_at = now() WHERE org_id = $1 AND id = $2 AND archived_at IS NULL`, orgID, id)
	return err
}

package notebook

import (
	"context"
	"encoding/json"
	"time"
)

const keepPerPerson = 50

// remember keeps an answer in the asker's own history. A failure to keep it never fails the answer.
func (s *Service) remember(ctx context.Context, orgID, personID string, a *Answer) {
	src, _ := json.Marshal(a.Sources)
	var id string
	if err := s.db.QueryRow(ctx, `INSERT INTO notebook_answers (org_id, principal_id, question, answer, sources, ranked, model)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`, orgID, personID, a.Question, a.Text, src, a.Ranked, a.Model).Scan(&id); err == nil {
		a.ID = id
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM notebook_answers WHERE principal_id=$1 AND id NOT IN
		(SELECT id FROM notebook_answers WHERE principal_id=$1 ORDER BY created_at DESC LIMIT $2)`, personID, keepPerPerson)
}

// History is the person's own recent answers, newest first.
func (s *Service) History(ctx context.Context, orgID, personID string, limit int) ([]Answer, error) {
	if limit <= 0 || limit > keepPerPerson {
		limit = keepPerPerson
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, question, answer, sources, ranked, model, created_at FROM notebook_answers
		WHERE org_id=$1 AND principal_id=$2 ORDER BY created_at DESC LIMIT $3`, orgID, personID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Answer
	for rows.Next() {
		var a Answer
		var src []byte
		var when time.Time
		if err := rows.Scan(&a.ID, &a.Question, &a.Text, &src, &a.Ranked, &a.Model, &when); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(src, &a.Sources)
		a.When = when
		out = append(out, a)
	}
	return out, rows.Err()
}

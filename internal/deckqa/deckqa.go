// Package deckqa keeps the audience questions of a presentation in the database, with the deck. Who may ask, vote or manage is decided by
// the web handlers from the deck's own access; this package only stores what they allow.
package deckqa

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits: a deck holds this many questions, each this long.
const (
	MaxQuestions = 200
	MaxText      = 300
)

var (
	ErrFull     = errors.New("that presentation has all the questions it can hold")
	ErrNotFound = errors.New("no such question")
)

// Question is one audience question as the page shows it.
type Question struct {
	ID       string    `json:"id"`
	Text     string    `json:"text"`
	Asker    string    `json:"asker"`
	Asked    time.Time `json:"asked"`
	Votes    int       `json:"votes"`
	Answered bool      `json:"answered"`
}

// Service reads and writes the questions.
type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// List is a deck's questions: unanswered first, then the most voted, then the oldest.
func (s *Service) List(ctx context.Context, org, doc string) ([]Question, error) {
	rows, err := s.db.Query(ctx, `SELECT q.id::text, q.body, q.asker_name, q.created_at,
		(SELECT count(*) FROM deck_question_votes v WHERE v.question_id = q.id), q.answered_at IS NOT NULL
		FROM deck_questions q WHERE q.document_id = $1 AND q.org_id = $2
		ORDER BY (q.answered_at IS NOT NULL), 5 DESC, q.created_at, q.id`, doc, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Question{}
	for rows.Next() {
		var q Question
		if err := rows.Scan(&q.ID, &q.Text, &q.Asker, &q.Asked, &q.Votes, &q.Answered); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// Ask adds a question. The caller has checked the text is 1 to MaxText characters.
func (s *Service) Ask(ctx context.Context, org, doc, principal, name, text string) error {
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM deck_questions WHERE document_id = $1 AND org_id = $2`, doc, org).Scan(&n); err != nil {
		return err
	}
	if n >= MaxQuestions {
		return ErrFull
	}
	if name == "" {
		name = "Someone"
	}
	var asker any
	if principal != "" {
		asker = principal
	}
	_, err := s.db.Exec(ctx, `INSERT INTO deck_questions (id, org_id, document_id, body, asker_id, asker_name) VALUES ($1,$2,$3,$4,$5,$6)`,
		uuid.NewString(), org, doc, text, asker, name)
	return err
}

func (s *Service) has(ctx context.Context, org, doc, q string) error {
	if _, err := uuid.Parse(q); err != nil {
		return ErrNotFound
	}
	var ok bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deck_questions WHERE id = $1 AND document_id = $2 AND org_id = $3)`, q, doc, org).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// Vote counts one person's vote once.
func (s *Service) Vote(ctx context.Context, org, doc, q, principal string) error {
	if err := s.has(ctx, org, doc, q); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `INSERT INTO deck_question_votes (question_id, principal_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, q, principal)
	return err
}

// Answer marks a question answered, or puts it back.
func (s *Service) Answer(ctx context.Context, org, doc, q string) error {
	if err := s.has(ctx, org, doc, q); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE deck_questions SET answered_at = CASE WHEN answered_at IS NULL THEN now() ELSE NULL END WHERE id = $1`, q)
	return err
}

// Clear removes every question of a deck.
func (s *Service) Clear(ctx context.Context, org, doc string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM deck_questions WHERE document_id = $1 AND org_id = $2`, doc, org)
	return err
}

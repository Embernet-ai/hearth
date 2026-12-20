package docs

// Storage for the Documents panels: last opened, a person's dictionary, and the link from an event to its meeting notes.

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ErrWord is a dictionary word that cannot be kept.
var ErrWord = errors.New("docs: a dictionary word is one to eighty characters with no spaces")

// MarkOpened records that the person opened the document now.
func (s *Service) MarkOpened(ctx context.Context, personID, docID string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO doc_opens (document_id, person_id, opened_at) VALUES ($1, $2, now())
		ON CONFLICT (document_id, person_id) DO UPDATE SET opened_at = now()`, docID, personID)
	return err
}

// OpenedAt answers, for each of the documents, when the person last opened it. A document never opened is absent from the map.
func (s *Service) OpenedAt(ctx context.Context, personID string, docIDs []string) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	if len(docIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `SELECT document_id::text, opened_at FROM doc_opens WHERE person_id = $1 AND document_id = ANY($2::uuid[])`, personID, docIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var t time.Time
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

// Words lists a person's own dictionary words, in order.
func (s *Service) Words(ctx context.Context, personID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT word FROM dictionary_words WHERE person_id = $1 ORDER BY word`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// AddWord keeps a word in the person's dictionary. Adding one that is there is not an error.
func (s *Service) AddWord(ctx context.Context, orgID, personID, word string) error {
	word = strings.TrimSpace(word)
	if word == "" || len([]rune(word)) > 80 || strings.ContainsAny(word, " \t\r\n") {
		return ErrWord
	}
	_, err := s.db.Exec(ctx, `INSERT INTO dictionary_words (org_id, person_id, word) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, orgID, personID, word)
	return err
}

// RemoveWord takes a word out of the person's dictionary.
func (s *Service) RemoveWord(ctx context.Context, personID, word string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM dictionary_words WHERE person_id = $1 AND word = $2`, personID, word)
	return err
}

// LinkEvent records that the document holds the notes of a calendar event.
func (s *Service) LinkEvent(ctx context.Context, orgID, docID, eventID, by string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO doc_event_links (document_id, org_id, event_id, created_by) VALUES ($1, $2, $3, NULLIF($4, '')::uuid)
		ON CONFLICT (document_id) DO UPDATE SET event_id = EXCLUDED.event_id`, docID, orgID, eventID, by)
	return err
}

// EventNotes maps each of the event ids to the meeting-notes document made for it, when there is one.
func (s *Service) EventNotes(ctx context.Context, orgID string, eventIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(eventIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON (event_id) event_id, document_id::text FROM doc_event_links WHERE org_id = $1 AND event_id = ANY($2) ORDER BY event_id, created_at DESC`, orgID, eventIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e, d string
		if err := rows.Scan(&e, &d); err != nil {
			return nil, err
		}
		out[e] = d
	}
	return out, rows.Err()
}

// EventOf says which event a meeting-notes document was made for.
func (s *Service) EventOf(ctx context.Context, orgID, docID string) (string, error) {
	var e string
	err := s.db.QueryRow(ctx, `SELECT event_id FROM doc_event_links WHERE org_id = $1 AND document_id = $2`, orgID, docID).Scan(&e)
	if err != nil {
		return "", nil
	}
	return e, nil
}

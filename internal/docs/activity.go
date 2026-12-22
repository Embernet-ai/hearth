package docs

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
)

// Event is one thing that happened to a document: who did it, what, and when. It is what the activity view lists.
type Event struct {
	At     time.Time `json:"at"`
	Who    string    `json:"who"`
	Kind   string    `json:"kind"` // edited, commented, shared, opened, downloaded, archived, restored, ...
	Detail string    `json:"detail,omitempty"`
}

// verbs say an audit action in the words of the activity list; anything not listed reads as the action itself.
var verbs = map[string]string{
	"document.read": "opened", "file.download": "downloaded", "document.delete": "archived", "document.restore": "restored", "document.purge": "removed",
	"task.bulk.status": "changed the status in a bulk change", "task.bulk.priority": "changed the priority in a bulk change", "task.bulk.assignees": "changed the assignees in a bulk change",
	"task.bulk.due": "changed the due date in a bulk change", "task.bulk.parent": "moved under another task in a bulk change", "task.bulk.space": "moved to another space in a bulk change",
	"task.bulk.fields": "changed custom fields in a bulk change", "task.bulk.watchers": "changed the watchers in a bulk change", "task.bulk.dependency": "set a dependency in a bulk change",
	"task.bulk.duplicate": "duplicated in a bulk change", "task.bulk.undo": "undid a bulk change",
}

// Activity is the story of one document for somebody who may view it: edits, comments, shares, and what the audit trail holds of it (opens, downloads,
// archiving), newest first. It answers the question Drive's activity view answers, "what happened to this and who did it".
func (s *Service) Activity(ctx context.Context, orgID string, actor core.Subjects, docID string, limit int) ([]Event, error) {
	if _, err := s.Get(ctx, orgID, actor, docID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var out []Event
	add := func(q string, kind func(a, b string) (string, string)) error {
		rows, err := s.db.Query(ctx, q, docID, orgID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e Event
			var a, b string
			if err := rows.Scan(&e.At, &e.Who, &a, &b); err != nil {
				return err
			}
			e.Kind, e.Detail = kind(a, b)
			if strings.TrimSpace(e.Who) == "" {
				e.Who = "Somebody"
			}
			out = append(out, e)
		}
		return rows.Err()
	}
	if err := add(`SELECT v.created_at, COALESCE(NULLIF(p.display_name,''), ''), CASE WHEN v.version = 1 THEN 'created' ELSE 'edited' END, COALESCE(NULLIF(v.name,''), '')
		FROM document_versions v JOIN documents d ON d.id = v.document_id LEFT JOIN principals p ON p.id = v.author_id
		WHERE v.document_id = $1 AND d.org_id = $2 ORDER BY v.created_at DESC LIMIT $3`, func(a, b string) (string, string) {
		if b != "" {
			return a, "named this version " + b
		}
		return a, ""
	}); err != nil {
		return nil, err
	}
	if err := add(`SELECT c.created_at, COALESCE(NULLIF(p.display_name,''), ''), CASE WHEN c.parent_id IS NULL THEN 'commented' ELSE 'replied' END, left(c.body, 120)
		FROM document_comments c LEFT JOIN principals p ON p.id = c.author_id WHERE c.document_id = $1 AND c.org_id = $2 AND c.deleted_at IS NULL ORDER BY c.created_at DESC LIMIT $3`,
		func(a, b string) (string, string) { return a, b }); err != nil {
		return nil, err
	}
	if err := add(`SELECT g.granted_at, COALESCE(NULLIF(p.display_name,''), ''), 'shared', g.subject_key || ' (' || g.level::text || ')'
		FROM grants g LEFT JOIN principals p ON p.id = g.granted_by WHERE g.entity_type = 'document' AND g.entity_id = $1 AND g.org_id = $2 ORDER BY g.granted_at DESC LIMIT $3`,
		func(a, b string) (string, string) { return a, b }); err != nil {
		return nil, err
	}
	if err := add(`SELECT l.at, COALESCE(NULLIF(p.display_name,''), ''), l.action, ''
		FROM audit_log l LEFT JOIN principals p ON p.id = l.actor_id WHERE l.entity_id = $1 AND l.org_id = $2 AND l.entity_type = 'document' ORDER BY l.at DESC LIMIT $3`,
		func(a, _ string) (string, string) {
			if v, ok := verbs[a]; ok {
				return v, ""
			}
			return a, ""
		}); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

package docs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
)

// AttachedFile is a stored file seen through the thing it hangs on, which is how the Files page lists every file Hearth keeps.
type AttachedFile struct {
	FileID      string
	Filename    string
	ContentType string
	Size        int64
	UploadedBy  string
	CreatedAt   time.Time
	// The parent: the task, work order, page or report the file is attached to, and the folder that parent is filed in.
	ParentID    string
	ParentTitle string
	ParentKind  string
	SpaceID     *string
	// StandIn is true for a web page stored where a file should be: the first ClickUp import saved ClickUp's sign-in page in place of
	// every attachment it could not fetch (about 434 KB of HTML, named like the file it replaced). It is not a mail body and not what
	// anybody attached, so the default view leaves it out and the Web pages filter brings it back.
	StandIn bool
}

// standInSQL is the test for StandIn, on the files row f: a web page that is not named as one, or is the size ClickUp's sign-in page is.
const standInSQL = `(f.content_type ILIKE 'text/html%' AND (f.filename !~* '\.html?$' OR f.size_bytes BETWEEN 433000 AND 438000))`

// AttachedFiles lists every live file attached to a document the caller may view, newest first.
//
// Access is the parent's, in the query itself: the same grants filter every document list carries, so a file can never be listed to
// somebody who could not open the document it hangs on, and a super admin sees what the document list shows them. A PDF document's own
// file is left out, because that document is already a row of the Files list. Nothing is copied or changed: this reads what exists.
func (s *Service) AttachedFiles(ctx context.Context, orgID string, actor core.Subjects) ([]AttachedFile, error) {
	args := []any{orgID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	var sb strings.Builder
	sb.WriteString(`
		SELECT f.id::text, f.filename, f.content_type, f.size_bytes, f.uploaded_by::text, f.created_at,
		       d.id::text, d.title, d.kind, d.space_id::text, ` + standInSQL + `
		  FROM entity_links l
		  JOIN files f ON f.id = l.to_id
		  JOIN documents d ON d.id = l.from_id
		 WHERE l.from_type = 'document' AND l.to_type = 'file' AND l.kind = 'attachment'
		   AND l.org_id = $1 AND f.org_id = $1 AND d.org_id = $1
		   AND f.deleted_at IS NULL AND d.deleted_at IS NULL
		   AND d.kind <> 'pdf'
		   AND ` + actor.GrantsExists(core.EntityDocument, "d.id", arg) + `
		 ORDER BY f.created_at DESC, f.id`)
	rows, err := s.db.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("docs: attached files: %w", err)
	}
	defer rows.Close()
	var out []AttachedFile
	for rows.Next() {
		var a AttachedFile
		if err := rows.Scan(&a.FileID, &a.Filename, &a.ContentType, &a.Size, &a.UploadedBy, &a.CreatedAt,
			&a.ParentID, &a.ParentTitle, &a.ParentKind, &a.SpaceID, &a.StandIn); err != nil {
			return nil, fmt.Errorf("docs: scan attached file: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// unfiledSQL picks the files nobody filed: not attached to a live document, and not used by anything else Hearth keeps (a chat
// message, a quick note, a call recording, a picture of somebody or of a site). Those belong to their owner, and an admin must not
// get a way to read them through Files. A file uploaded in the last day is left out too, so an upload that is not posted yet is not
// seen.
const unfiledSQL = `
	f.org_id = $1 AND f.deleted_at IS NULL
	AND f.created_at < now() - interval '1 day'
	AND f.filename NOT IN ('avatar', 'site-picture')
	AND NOT EXISTS (SELECT 1 FROM entity_links l JOIN documents d ON d.id = l.from_id AND l.from_type = 'document'
	                 WHERE l.to_type = 'file' AND l.to_id = f.id AND l.kind = 'attachment' AND d.deleted_at IS NULL)
	AND NOT EXISTS (SELECT 1 FROM entity_links l2 WHERE l2.to_type = 'file' AND l2.to_id = f.id AND l2.kind <> 'attachment')
	AND NOT EXISTS (SELECT 1 FROM message_attachments m WHERE m.file_id = f.id)
	AND NOT EXISTS (SELECT 1 FROM calls c WHERE c.recording_file_id = f.id)
	AND NOT EXISTS (SELECT 1 FROM quick_notes q WHERE q.org_id = f.org_id AND q.files::text LIKE '%' || f.id::text || '%')`

// UnfiledFiles lists the files with no parent. The caller (the web layer) offers this to administrators only.
func (s *Service) UnfiledFiles(ctx context.Context, orgID string) ([]AttachedFile, error) {
	rows, err := s.db.Query(ctx, `
		SELECT f.id::text, f.filename, f.content_type, f.size_bytes, f.uploaded_by::text, f.created_at, `+standInSQL+`
		  FROM files f WHERE `+unfiledSQL+` ORDER BY f.created_at DESC, f.id`, orgID)
	if err != nil {
		return nil, fmt.Errorf("docs: unfiled files: %w", err)
	}
	defer rows.Close()
	var out []AttachedFile
	for rows.Next() {
		var a AttachedFile
		if err := rows.Scan(&a.FileID, &a.Filename, &a.ContentType, &a.Size, &a.UploadedBy, &a.CreatedAt, &a.StandIn); err != nil {
			return nil, fmt.Errorf("docs: scan unfiled file: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// IsUnfiled reports whether a file is one of the unfiled ones, which is the only kind the admin route may serve.
func (s *Service) IsUnfiled(ctx context.Context, orgID, fileID string) (bool, error) {
	var n int
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM files f WHERE f.id = $2 AND `+unfiledSQL, orgID, fileID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("docs: unfiled check: %w", err)
	}
	return n > 0, nil
}

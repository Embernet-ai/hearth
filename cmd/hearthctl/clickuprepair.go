package main

// Putting the real files in place of the web pages the first attachment import stored.
//
//	hearthctl clickup-gap repair-files -snapshot-key KEY -dry-run     what would be repaired, writes nothing
//	hearthctl clickup-gap repair-files -snapshot-key KEY              repair
//
// The attachment import sent no key to ClickUp's file host, which answered every request with its sign-in page, and it
// stored that page, about 434 KB of HTML, as the file: 3,522 of 3,541. This finds every file that came from a ClickUp
// attachment, is stored as a web page, and is not named as one, downloads the real file with the key, attaches it to the
// same document, points the attachment's ClickUp reference at it, and removes the web-page copy (a soft removal, so it
// can be brought back). A file ClickUp does not serve is counted and left alone; nothing is lost by trying.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
)

// repairSource is the part of the ClickUp client the repair reads.
type repairSource interface {
	Download(ctx context.Context, url string) (io.ReadCloser, int64, string, error)
}

// repairRemover takes the web-page copy off its document, restorably.
type repairRemover interface {
	RemoveAttachment(ctx context.Context, orgID string, actor core.Subjects, docID, fileID string) error
}

type repairReport struct {
	Candidates, Repaired, NotServed, SkippedHTML, NotInSnapshot, Failed int
	Lines                                                               []string
}

func (r *repairReport) String() string {
	return strings.Join(r.Lines, "\n") + fmt.Sprintf("\n\nREPAIR: %d web-page files, %d replaced by the real file, %d not served by ClickUp (left alone), %d really html (left alone), %d not in the read, %d failed\n",
		r.Candidates, r.Repaired, r.NotServed, r.SkippedHTML, r.NotInSnapshot, r.Failed)
}

func repairFiles(ctx context.Context, db *pgxpool.Pool, org, uploader string, actor core.Subjects, snap *clickup.Snapshot,
	src repairSource, store docFileStore, rm repairRemover, dry bool, logf func(string, ...any)) (*repairReport, error) {

	rep := &repairReport{}
	byID := map[string]clickup.Attachment{}
	for _, al := range snap.Attachments {
		for _, a := range al {
			byID[a.ID] = a
		}
	}
	rows, err := db.Query(ctx, `
		SELECT f.id::text, l.from_id::text, e.external_id, f.size_bytes
		  FROM files f
		  JOIN external_refs e ON e.entity_id = f.id AND e.org_id = $1 AND e.source = 'clickup' AND e.external_id LIKE 'attachment:%'
		  JOIN entity_links l ON l.to_id = f.id AND l.to_type = 'file' AND l.from_type = 'document' AND l.kind = 'attachment'
		 WHERE f.org_id = $1 AND f.deleted_at IS NULL AND f.content_type ILIKE 'text/html%'
		 ORDER BY e.external_id`, org)
	if err != nil {
		return rep, err
	}
	type cand struct {
		file, doc, ext string
		size           int64
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.file, &c.doc, &c.ext, &c.size); err != nil {
			rows.Close()
			return rep, err
		}
		cands = append(cands, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return rep, err
	}
	for i, c := range cands {
		rep.Candidates++
		a, ok := byID[strings.TrimPrefix(c.ext, "attachment:")]
		if !ok {
			rep.NotInSnapshot++
			continue
		}
		name := a.Filename()
		if e := strings.ToLower(path.Ext(name)); e == ".html" || e == ".htm" {
			// A file that really is a page is stored at the size ClickUp recorded. ClickUp's sign-in page is 433 to 437 KB and
			// nothing else is: a stored copy of that size, or of any other size than the recorded one, is the sign-in page.
			if c.size == a.Size && (c.size < 433000 || c.size > 438000) {
				rep.SkippedHTML++
				continue
			}
		}
		rc, size, ctype, err := src.Download(ctx, a.URL)
		if err != nil {
			// The common case after the spaces were deleted: ClickUp answers with its web page again.
			rep.NotServed++
			if rep.NotServed <= 5 {
				rep.Lines = append(rep.Lines, fmt.Sprintf("NOT SERVED  %s  %q: %v", a.ID, name, err))
			}
			continue
		}
		if dry {
			rc.Close()
			rep.Repaired++
			continue
		}
		if size < 0 {
			var rerr error
			if rc, size, rerr = clickup.Spool(rc, files.MaxUploadBytes); rerr != nil {
				rep.Failed++
				rep.Lines = append(rep.Lines, fmt.Sprintf("FAILED  %s  %q: %v", a.ID, name, rerr))
				continue
			}
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(rc, head)
		head = head[:n]
		sniffed := http.DetectContentType(head)
		if ctype == "" || strings.HasPrefix(ctype, "application/octet-stream") {
			ctype = sniffed
		}
		rc = io.NopCloser(io.MultiReader(strings.NewReader(string(head)), rc))
		fid, err := store.AttachNew(ctx, org, uploader, c.doc, name, ctype, size, rc)
		rc.Close()
		if err != nil {
			rep.Failed++
			rep.Lines = append(rep.Lines, fmt.Sprintf("FAILED  %s  %q: %v", a.ID, name, err))
			continue
		}
		if _, err := db.Exec(ctx, `UPDATE external_refs SET entity_id = $4, updated_at = now()
			WHERE org_id = $1 AND source = 'clickup' AND external_id = $2 AND entity_id = $3`, org, c.ext, c.file, fid); err != nil {
			return rep, err
		}
		if err := rm.RemoveAttachment(ctx, org, actor, c.doc, c.file); err != nil {
			return rep, fmt.Errorf("remove the web-page copy %s: %w", c.file, err)
		}
		rep.Repaired++
		fmt.Printf("UNDO repaired old %s new %s doc %s %s\n", c.file, fid, c.doc, c.ext)
		if (i+1)%200 == 0 {
			logf("%d of %d", i+1, len(cands))
		}
	}
	return rep, nil
}

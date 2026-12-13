package main

// Bringing the pages the first import dropped into the docs Hearth already has.
//
//	hearthctl clickup-crm doc-pages -dry-run     compare every doc ClickUp still serves with its Hearth copy, write nothing
//	hearthctl clickup-crm doc-pages              replace a partial copy with the whole doc, its images attached
//
// The first import read only a doc's top-level pages, so a doc with sub-pages arrived as its first page (the 18-page PLC
// Programming Manual as 973 characters). This reads each doc again with every nested page and finds its Hearth copy by
// the ClickUp ref it already carries, so nothing is made twice. A copy is replaced only when it is a partial copy: its
// text is inside the full text. A copy somebody has edited since, which is no longer inside it, is left alone and
// listed. Each replacement goes through docs.Update, so the old text stays in the doc's history, and prints an UNDO line
// with the version to restore. ClickUp-hosted images in the text are downloaded, attached to the doc, and pointed at
// the attached file, once each however often this runs.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
)

// docSource is the part of the ClickUp client this reads: the docs with all their pages, and a file's bytes.
type docSource interface {
	TeamID(ctx context.Context) (string, error)
	Docs(ctx context.Context, teamID string) ([]clickup.Doc, error)
	Download(ctx context.Context, url string) (io.ReadCloser, int64, string, error)
}

// docFileStore stores a downloaded image and attaches it to its doc.
type docFileStore interface {
	AttachNew(ctx context.Context, orgID, uploaderID, docID, name, contentType string, size int64, r io.Reader) (string, error)
}

// fileRegexp finds every address of a file ClickUp hosts for this workspace, whatever markup it sits in: a markdown
// image or link, an HTML img or a link tag, or bare text. ClickUp's own sample docs point at files in other workspaces
// (their template library), which are not ours, cannot be fetched with this workspace's key, and stay as they are.
func fileRegexp(team string) *regexp.Regexp {
	return regexp.MustCompile(`https://t` + regexp.QuoteMeta(team) + `\.p\.clickup-attachments\.com/[^\s)"'<>\]]+`)
}

// docPagesReport is what a run found, doc by doc.
type docPagesReport struct {
	Lines []string
	// Done counts, so a run can be read at a glance.
	Complete, Replaced, Skipped, NotInHearth, Unreadable, Images, ImagesFailed int
	// Mismatch counts docs whose Hearth copy, after the run, does not hold every page.
	Mismatch int
}

func (r *docPagesReport) add(format string, a ...any) {
	r.Lines = append(r.Lines, fmt.Sprintf(format, a...))
}

func (r *docPagesReport) String() string {
	return strings.Join(r.Lines, "\n") + fmt.Sprintf("\n\nDOC PAGES: %d already whole, %d replaced, %d left alone (edited here), %d not in Hearth, %d unreadable in ClickUp, %d images attached, %d images that could not be fetched, %d still short after the run\n",
		r.Complete, r.Replaced, r.Skipped, r.NotInHearth, r.Unreadable, r.Images, r.ImagesFailed, r.Mismatch)
}

func docPagesPass(ctx context.Context, db *pgxpool.Pool, org, uploader string, actor core.Subjects, src docSource, store docFileStore, dry bool, logf func(string, ...any)) (*docPagesReport, error) {
	rep := &docPagesReport{}
	team, err := src.TeamID(ctx)
	if err != nil {
		return rep, err
	}
	all, err := src.Docs(ctx, team)
	if err != nil {
		return rep, fmt.Errorf("read the docs: %w", err)
	}
	svc := docs.New(db, authz.New(db))
	fileRe := fileRegexp(team)
	for _, d := range all {
		if d.PagesError != "" {
			rep.Unreadable++
			rep.add("UNREADABLE  %s  %q: ClickUp answered %s, so its pages cannot be compared", d.ID, d.Name, d.PagesError)
			continue
		}
		// A doc the first import made carries the plain ClickUp id under the source "clickup"; one the CRM import made
		// carries "doc:<id>" under "clickup-crm". Either finds it.
		var hid string
		err := db.QueryRow(ctx, `
			SELECT e.entity_id::text FROM external_refs e
			  JOIN documents x ON x.id = e.entity_id AND x.deleted_at IS NULL
			 WHERE e.org_id = $1 AND e.entity_type = 'document'
			   AND ((e.source = $2 AND e.external_id = $3) OR (e.source = $4 AND e.external_id = $5))
			 ORDER BY (e.source = $2) DESC LIMIT 1`,
			org, clickup.CRMSource, "doc:"+d.ID, clickup.Source, d.ID).Scan(&hid)
		if err != nil {
			rep.NotInHearth++
			rep.add("NOT IN HEARTH  %s  %q (%d pages in ClickUp): run clickup-crm apply first", d.ID, d.Name, d.Pages)
			continue
		}
		var cur string
		var version int64
		var savedAt time.Time
		if err := db.QueryRow(ctx, `SELECT body, version, updated_at FROM documents WHERE id = $1`, hid).Scan(&cur, &version, &savedAt); err != nil {
			return rep, err
		}
		// Images first, so the text that goes in already points at Hearth's files.
		body := d.Content
		var attached int
		for _, u := range uniq(fileRe.FindAllString(d.Content, -1)) {
			fid, made, err := docImage(ctx, db, org, uploader, hid, u, src, store, dry)
			if err != nil {
				// One image that cannot be fetched must not stop the rest. It is reported by name and its address stays
				// in the text, so nothing is lost silently.
				rep.ImagesFailed++
				rep.add("IMAGE NOT FETCHED  %s  %q: %s (%v)", d.ID, d.Name, u, err)
				continue
			}
			if made {
				attached++
			}
			if fid != "" {
				body = strings.ReplaceAll(body, u, "/documents/"+hid+"/files/"+fid)
			}
		}
		rep.Images += attached
		// Is this a copy to bring up to date? It is when it is ClickUp's text as it was read before any image was pointed at
		// Hearth, or a part of it (the first import kept only the first page), or when nobody has saved it here since the
		// first import finished (the same line clickup-gap draws): then its first page differs from ClickUp's only by how
		// the import wrote it, and the pages after it are what is missing. A copy saved after that is an edit and is left alone.
		plain := strings.TrimSpace(d.Content)
		have := strings.TrimSpace(cur)
		switch {
		case have == strings.TrimSpace(body) && !(dry && attached > 0):
			rep.Complete++
			rep.add("WHOLE       %s  %q: %d pages, %d chars, already the same in Hearth", d.ID, d.Name, d.Pages, len(body))
			continue
		case have != "" && have != plain && !strings.Contains(plain, have) && savedAt.After(gapEditedAfter):
			rep.Skipped++
			rep.add("LEFT ALONE  %s  %q: Hearth holds %d chars that are not part of ClickUp's %d (edited here, or a different text); not touched", d.ID, d.Name, len(cur), len(plain))
			continue
		}
		if dry {
			rep.add("WOULD REPLACE  %s  %q: Hearth %d chars, ClickUp %d pages %d chars, %d images", d.ID, d.Name, len(cur), d.Pages, len(body), attached)
			continue
		}
		if _, err := svc.Update(ctx, org, actor, hid, docs.UpdateParams{Body: &body, ExpectedVersion: version}); err != nil {
			return rep, fmt.Errorf("update %q: %w", d.Name, err)
		}
		rep.Replaced++
		rep.add("UNDO doc-body %s version %d (%q)", hid, version, d.Name)
		// Read back, page for page.
		var after string
		if err := db.QueryRow(ctx, `SELECT body FROM documents WHERE id = $1`, hid).Scan(&after); err != nil {
			return rep, err
		}
		// A doc with several pages has a heading per page; a one-page doc is its text with no heading, so its page counts
		// as found when its text is there.
		found := 0
		for _, ti := range d.PageTitles {
			if len(d.PageTitles) == 1 || ti == "" || strings.Contains(after, ti) {
				found++
			}
		}
		status := "OK"
		if found != len(d.PageTitles) || len(strings.TrimSpace(after)) != len(strings.TrimSpace(body)) {
			status = "SHORT"
			rep.Mismatch++
		}
		rep.add("REPLACED %s  %s  %q: pages %d in ClickUp, %d found in Hearth; chars %d in ClickUp, %d in Hearth; %d images", status, d.ID, d.Name, d.Pages, found, len(body), len(strings.TrimSpace(after)), attached)
	}
	return rep, nil
}

func uniq(urls []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, u := range urls {
		// An address at the end of a sentence carries the sentence's punctuation with it.
		u = strings.TrimRight(u, ".,;:!?")
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

// docImage makes sure one ClickUp-hosted image is a file on the doc, once. It returns the file's id and whether it
// stored one this time. A dry run stores nothing and returns no id.
func docImage(ctx context.Context, db *pgxpool.Pool, org, uploader, docID, url string, src docSource, store docFileStore, dry bool) (string, bool, error) {
	sum := sha256.Sum256([]byte(docID + "|" + url))
	ext := "docimg:" + hex.EncodeToString(sum[:8])
	var fid string
	err := db.QueryRow(ctx, `SELECT entity_id::text FROM external_refs WHERE org_id = $1 AND source = $2 AND external_id = $3`,
		org, clickup.CRMSource, ext).Scan(&fid)
	if err == nil {
		return fid, false, nil
	}
	if dry {
		return "", true, nil
	}
	rc, size, ctype, err := src.Download(ctx, url)
	if err != nil {
		return "", false, err
	}
	defer rc.Close()
	// ClickUp's file host often sends no length, and the file store wants one: read it in, as the attachment import does.
	if size < 0 {
		var rerr error
		if rc, size, rerr = clickup.Spool(rc, files.MaxUploadBytes); rerr != nil {
			return "", false, rerr
		}
		defer rc.Close()
	}
	name := url[strings.LastIndex(url, "/")+1:]
	if i := strings.IndexAny(name, "?#"); i >= 0 {
		name = name[:i]
	}
	if name == "" {
		name = "image"
	}
	// A page the file host sends in place of the file (an error page, a sign-in page) must never be stored as the file,
	// and a missing or generic type is read from the bytes.
	head := make([]byte, 512)
	n, _ := io.ReadFull(rc, head)
	head = head[:n]
	sniffed := http.DetectContentType(head)
	if strings.HasPrefix(sniffed, "text/html") && !strings.HasSuffix(strings.ToLower(name), ".html") {
		return "", false, fmt.Errorf("the file host sent a web page, not the file")
	}
	if ctype == "" || strings.HasPrefix(ctype, "application/octet-stream") || strings.HasPrefix(ctype, "binary/") {
		ctype = sniffed
	}
	rc = io.NopCloser(io.MultiReader(strings.NewReader(string(head)), rc))
	fid, err = store.AttachNew(ctx, org, uploader, docID, name, ctype, size, rc)
	if err != nil {
		return "", false, err
	}
	if _, err := db.Exec(ctx, `INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id, external_url)
		VALUES ($1,$2,$3,'file',$4,$5) ON CONFLICT DO NOTHING`, org, clickup.CRMSource, ext, fid, url); err != nil {
		return "", false, err
	}
	return fid, true, nil
}

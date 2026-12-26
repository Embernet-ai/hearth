package files

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"path"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// An uploaded Word, Excel or PowerPoint file is edited in place: a working copy in Hearth's store is linked to the file, and the working copy is
// written back to the file after it changes. Every earlier content of the file is kept, so a write-back never loses what was there.

// Link ties a file to the working copy that edits it.
type Link struct {
	FileID, OrgID, DocID string
	Dirty                bool
	Seq                  int64
	WrittenAt            *time.Time
}

// Version is an earlier content of a file.
type Version struct {
	ID       string
	Size     int64
	SavedAt  time.Time
	SavedBy  string
	StoreKey string
}

// LinkByFile finds the link of a file; ErrNotFound when the file has none.
func (s *Service) LinkByFile(ctx context.Context, orgID, fileID string) (*Link, error) {
	return s.link(ctx, `file_id = $1 AND org_id = $2`, fileID, orgID)
}

// LinkByDoc finds the link of a working copy; ErrNotFound when the document edits no file.
func (s *Service) LinkByDoc(ctx context.Context, orgID, docID string) (*Link, error) {
	return s.link(ctx, `doc_id = $1 AND org_id = $2`, docID, orgID)
}

func (s *Service) link(ctx context.Context, where string, a, b string) (*Link, error) {
	l := &Link{}
	err := s.db.QueryRow(ctx, `SELECT file_id::text, org_id::text, doc_id::text, dirty, seq, written_at FROM office_links WHERE `+where, a, b).
		Scan(&l.FileID, &l.OrgID, &l.DocID, &l.Dirty, &l.Seq, &l.WrittenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("files: link: %w", err)
	}
	return l, nil
}

// CreateLink records that docID is the working copy of fileID. A file has one working copy: a second call returns the first.
func (s *Service) CreateLink(ctx context.Context, orgID, fileID, docID, by string) (*Link, error) {
	if _, err := s.db.Exec(ctx, `INSERT INTO office_links (file_id, org_id, doc_id, created_by) VALUES ($1,$2,$3,$4) ON CONFLICT (file_id) DO NOTHING`,
		fileID, orgID, docID, by); err != nil {
		return nil, fmt.Errorf("files: create link: %w", err)
	}
	return s.LinkByFile(ctx, orgID, fileID)
}

// MarkEdited notes that a working copy changed: its file is behind until the next write-back. It does nothing for a document that edits no file.
func (s *Service) MarkEdited(ctx context.Context, orgID, docID, actorID string) error {
	_, err := s.db.Exec(ctx, `UPDATE office_links SET dirty = true, seq = seq + 1, dirty_since = COALESCE(dirty_since, now()), actor_id = $3
		WHERE doc_id = $1 AND org_id = $2`, docID, orgID, actorID)
	return err
}

// Claimed is a link a write-back has taken.
type Claimed struct {
	Link
	ActorID string
}

// Claim takes up to limit dirty links whose first unwritten change is at least minAge old (minAge 0 takes every dirty one), for a write-back. A claim
// held by a write-back that died is taken again after five minutes.
func (s *Service) Claim(ctx context.Context, minAge time.Duration, limit int) ([]Claimed, error) {
	rows, err := s.db.Query(ctx, `UPDATE office_links SET claimed_at = now()
		WHERE file_id IN (SELECT file_id FROM office_links WHERE dirty AND dirty_since <= now() - $1::interval
		                    AND (claimed_at IS NULL OR claimed_at < now() - interval '5 minutes') ORDER BY dirty_since LIMIT $2 FOR UPDATE SKIP LOCKED)
		RETURNING file_id::text, org_id::text, doc_id::text, dirty, seq, written_at, COALESCE(actor_id::text, created_by::text)`,
		fmt.Sprintf("%d seconds", int(minAge.Seconds())), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Claimed
	for rows.Next() {
		var c Claimed
		if err := rows.Scan(&c.FileID, &c.OrgID, &c.DocID, &c.Dirty, &c.Seq, &c.WrittenAt, &c.ActorID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ClaimFile takes one file's link now, whatever its age, for a write-back before a read. nil when the file is not behind.
func (s *Service) ClaimFile(ctx context.Context, orgID, fileID string) (*Claimed, error) {
	var c Claimed
	err := s.db.QueryRow(ctx, `UPDATE office_links SET claimed_at = now()
		WHERE file_id = $1 AND org_id = $2 AND dirty AND (claimed_at IS NULL OR claimed_at < now() - interval '5 minutes')
		RETURNING file_id::text, org_id::text, doc_id::text, dirty, seq, written_at, COALESCE(actor_id::text, created_by::text)`, fileID, orgID).
		Scan(&c.FileID, &c.OrgID, &c.DocID, &c.Dirty, &c.Seq, &c.WrittenAt, &c.ActorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

// Release gives a claim back without writing (the write-back failed), so the next sweep tries again.
func (s *Service) Release(ctx context.Context, fileID string) {
	_, _ = s.db.Exec(ctx, `UPDATE office_links SET claimed_at = NULL WHERE file_id = $1`, fileID)
}

// Replace puts new content into a file in place. The file keeps its id, its name and everything attached to it; what it held until now becomes a
// version. Like Upload, the bytes land first and the metadata second.
func (s *Service) Replace(ctx context.Context, orgID, fileID, by string, size int64, content io.Reader, seq int64) (*File, error) {
	old, err := s.Get(ctx, orgID, fileID)
	if err != nil {
		return nil, err
	}
	if err := checkSize(size); err != nil {
		return nil, err
	}
	key := path.Join("org", orgID, "file", fileID, "v", uuid.NewString())
	digest := sha256.New()
	written, err := s.store.Put(ctx, key, io.TeeReader(content, digest), size, old.ContentType)
	if err != nil {
		return nil, err
	}
	if written != size {
		_ = s.store.Remove(ctx, key)
		return nil, fmt.Errorf("files: declared %d bytes but stored %d", size, written)
	}
	sum := digest.Sum(nil)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		_ = s.store.Remove(ctx, key)
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO file_versions (file_id, org_id, storage_key, size_bytes, sha256, saved_by, saved_at)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7)`, fileID, orgID, old.StorageKey, old.Size, old.SHA256, by, old.CreatedAt); err != nil {
		_ = s.store.Remove(ctx, key)
		return nil, fmt.Errorf("files: keep version: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE files SET storage_key = $3, size_bytes = $4, sha256 = $5, created_at = now() WHERE id = $1 AND org_id = $2`,
		fileID, orgID, key, written, sum); err != nil {
		_ = s.store.Remove(ctx, key)
		return nil, fmt.Errorf("files: replace: %w", err)
	}
	if seq >= 0 {
		// finish the write-back in the same transaction: dirty stays only if a newer edit arrived while it ran
		if _, err := tx.Exec(ctx, `UPDATE office_links SET written_at = now(), claimed_at = NULL, dirty = (seq <> $2),
			dirty_since = CASE WHEN seq <> $2 THEN now() ELSE NULL END WHERE file_id = $1`, fileID, seq); err != nil {
			_ = s.store.Remove(ctx, key)
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		_ = s.store.Remove(ctx, key)
		return nil, err
	}
	f := *old
	f.StorageKey, f.Size, f.SHA256 = key, written, sum
	return &f, nil
}

// Versions lists the earlier contents of a file, newest first.
func (s *Service) Versions(ctx context.Context, orgID, fileID string) ([]Version, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, size_bytes, saved_at, COALESCE(saved_by::text,''), storage_key FROM file_versions
		WHERE file_id = $1 AND org_id = $2 ORDER BY saved_at DESC LIMIT 200`, fileID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Version
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.ID, &v.Size, &v.SavedAt, &v.SavedBy, &v.StoreKey); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// OpenVersion streams an earlier content of a file.
func (s *Service) OpenVersion(ctx context.Context, orgID, fileID, versionID string) (*File, io.ReadCloser, error) {
	f, err := s.Get(ctx, orgID, fileID)
	if err != nil {
		return nil, nil, err
	}
	var key string
	var sum []byte
	var size int64
	err = s.db.QueryRow(ctx, `SELECT storage_key, sha256, size_bytes FROM file_versions WHERE id = $1 AND file_id = $2 AND org_id = $3`, versionID, fileID, orgID).Scan(&key, &sum, &size)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	rc, err := s.store.Get(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	f.Size, f.SHA256 = size, sum
	return f, &verifyingReader{inner: rc, want: sum, digest: sha256.New()}, nil
}

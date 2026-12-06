package backup

// The object pool: the files of a backup, kept once.
//
// A self-contained archive holds every object in the bucket, so each night's archive is the size of the whole object store
// and fourteen of them are fourteen copies of files that never change. On 2026-12-04 the ClickUp import took the store
// from 3 GiB to 34 GiB, each archive became 35 GiB, and the nightly stopped for want of room: it would have needed 500 GB
// for fourteen. An object is immutable (a Hearth file is written once under a unique key, and the raw ClickUp pull never
// changes), so the pool keeps each distinct content once, under its SHA-256, and a nightly archive holds the database and a
// manifest that names the pool objects it needs. The archive stays a tar anyone can read; the objects it names are in
// <dir>/<aa>/<sha256>.
//
// Writing reads every object once and stores only the ones the pool lacks. An index of key, size, ETag and digest from the
// last run lets an unchanged object skip even the read, so a night with nothing new costs the database and a listing.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Embernet-ai/hearth/internal/platform/blob"
)

// Options turns the pool on. The zero value is the self-contained archive, byte for byte what Write has always produced.
type Options struct {
	// Pool is the directory of the object pool. Empty means no pool.
	Pool string
	// Deep makes Verify read and hash every pool object an archive names. Without it Verify checks that each is present at
	// the size the manifest says, because the objects it just wrote were hashed on the way in.
	Deep bool
}

// Pool is the pool directory.
type Pool struct{ dir string }

// OpenPool makes the directory if it is not there.
func OpenPool(dir string) (*Pool, error) {
	if err := os.MkdirAll(dir, 0o770); err != nil {
		return nil, fmt.Errorf("backup: open the object pool %s: %w", dir, err)
	}
	return &Pool{dir: dir}, nil
}

func (p *Pool) path(sha string) string { return filepath.Join(p.dir, sha[:2], sha) }

// Has reports whether the pool holds that digest at that size.
func (p *Pool) Has(sha string, size int64) bool {
	if len(sha) != 64 {
		return false
	}
	st, err := os.Stat(p.path(sha))
	return err == nil && st.Mode().IsRegular() && st.Size() == size
}

// Put reads r (exactly size bytes), keeps it under its digest unless the pool has it already, and returns the digest.
func (p *Pool) Put(r io.Reader, size int64) (string, error) {
	tmp, err := os.CreateTemp(p.dir, ".pool-*")
	if err != nil {
		return "", fmt.Errorf("backup: pool: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, sum), r)
	if err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("backup: pool: read object: %w", err)
	}
	if n != size {
		_ = tmp.Close()
		return "", fmt.Errorf("backup: pool: object changed while it was being read: %d bytes where %d were expected", n, size)
	}
	sha := hex.EncodeToString(sum.Sum(nil))
	if p.Has(sha, size) {
		return sha, tmp.Close()
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("backup: pool: flush: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("backup: pool: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(p.path(sha)), 0o770); err != nil {
		return "", fmt.Errorf("backup: pool: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o660); err != nil {
		return "", fmt.Errorf("backup: pool: %w", err)
	}
	if err := os.Rename(tmp.Name(), p.path(sha)); err != nil {
		return "", fmt.Errorf("backup: pool: keep object: %w", err)
	}
	return sha, nil
}

// Open reads one pool object back.
func (p *Pool) Open(sha string) (*os.File, error) { return os.Open(p.path(sha)) }

// hashFile is the SHA-256 of a pool object read back from disk.
func (p *Pool) hashFile(sha string) (string, int64, error) {
	f, err := p.Open(sha)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// Sweep removes every pool object whose digest is not in keep, and the empty folders, and returns how many and how many
// bytes. It never touches a name that is not a digest.
func (p *Pool) Sweep(keep map[string]bool) (int, int64, error) {
	var count int
	var freed int64
	subs, err := os.ReadDir(p.dir)
	if err != nil {
		return 0, 0, fmt.Errorf("backup: pool: %w", err)
	}
	for _, d := range subs {
		if !d.IsDir() || len(d.Name()) != 2 {
			continue
		}
		dir := filepath.Join(p.dir, d.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			return count, freed, fmt.Errorf("backup: pool: %w", err)
		}
		for _, f := range files {
			if len(f.Name()) != 64 || keep[f.Name()] {
				continue
			}
			info, err := f.Info()
			if err != nil {
				return count, freed, fmt.Errorf("backup: pool: %w", err)
			}
			if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
				return count, freed, fmt.Errorf("backup: pool: remove %s: %w", f.Name(), err)
			}
			count++
			freed += info.Size()
		}
		_ = os.Remove(dir) // only succeeds when empty
	}
	return count, freed, nil
}

// poolIndexName remembers, for the next run, which key was which content.
const poolIndexName = "index.json"

type indexEntry struct {
	Bytes  int64  `json:"bytes"`
	ETag   string `json:"etag"`
	SHA256 string `json:"sha256"`
}

func (p *Pool) loadIndex() map[string]indexEntry {
	idx := map[string]indexEntry{}
	b, err := os.ReadFile(filepath.Join(p.dir, poolIndexName))
	if err != nil {
		return idx
	}
	if json.Unmarshal(b, &idx) != nil {
		return map[string]indexEntry{}
	}
	return idx
}

func (p *Pool) saveIndex(idx map[string]indexEntry) error {
	b, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(p.dir, ".index-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(p.dir, poolIndexName))
}

// Referenced is the set of pool digests a manifest names.
func Referenced(m *Manifest, into map[string]bool) {
	for _, o := range m.Objects {
		if o.Pooled {
			into[o.SHA256] = true
		}
	}
}

// errPoolObject is returned for an object the pool does not hold.
var errPoolObject = errors.New("backup: the pool does not hold this object")

func poolMissing(o ObjectEntry) string {
	return fmt.Sprintf("the file %s is not in the object pool at %d bytes (%s)", o.Key, o.Bytes, strings.TrimSpace(o.SHA256[:12]))
}

// NewBytes is how many bytes of the store the pool does not hold yet, so how much room the next run's objects need. It lists
// the store and reads nothing else, and counts an object as held when the last run's index has its key, size and ETag and
// the pool still has the file.
func NewBytes(ctx context.Context, store *blob.Store, dir string) (int64, error) {
	p, err := OpenPool(dir)
	if err != nil {
		return 0, err
	}
	idx := p.loadIndex()
	var need int64
	err = store.List(ctx, func(o blob.Object) error {
		if e, ok := idx[o.Key]; ok && o.ETag != "" && e.ETag == o.ETag && e.Bytes == o.Size && p.Has(e.SHA256, o.Size) {
			return nil
		}
		need += o.Size
		return nil
	})
	return need, err
}

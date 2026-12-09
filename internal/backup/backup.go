// Package backup takes Postgres and the object store away together, and puts
// them back together.
//
// # Why both, in one archive
//
// Because restoring one without the other gives a database full of rows that
// point at files nobody has, or a bucket full of files nothing references.
// Neither of those is a restore, and both of them look like one until somebody
// clicks an attachment. Two separate backup jobs on two separate schedules are
// two things that can be out of step, and they will be, because the schedules
// drift and one of them fails quietly on a Tuesday.
//
// One archive, one moment, one manifest that says what is inside it.
//
// # What is in it
//
//	manifest.json          what this is, when, from which build and migration
//	postgres/<n>-<table>   every row of every table, CSV, in dependency order
//	objects/<key>          every object in the bucket, byte for byte
//
// A tar file, because an operator has to be able to look inside a backup with
// tools they already have. A backup nobody can inspect is a backup nobody
// trusts, and an unverifiable format is how people end up with three years of
// archives and no idea whether any of them work.
//
// # A backup that has never been restored is not a backup
//
// So this package can do three things, not one: write an archive, verify one
// against the deployment it came from, and restore one into an empty
// deployment. The drill is timed, because the number that matters on the day is
// how long the restore takes, and "we have backups" is not that number.
package backup

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/platform/blob"
)

// Format is the archive layout version.
//
// A number in the manifest, checked on restore. It exists so that a future
// change to the layout produces "this archive is version 2 and this build reads
// version 1" rather than a restore that half works.
const Format = 1

const (
	manifestName = "manifest.json"
	tablePrefix  = "postgres/"
	objectPrefix = "objects/"
)

// Manifest is what the archive says about itself.
type Manifest struct {
	Format int `json:"format"`
	// TakenAt is when the archive was written, in UTC.
	TakenAt time.Time `json:"taken_at"`
	// Revision is the build that wrote it, so a restore can say what version of
	// the application produced the rows it is putting back.
	Revision string `json:"revision"`
	// Migration is the schema version. A restore into a database at a different
	// version is refused: it is the difference between a restore and a mess.
	Migration int64  `json:"migration"`
	Database  string `json:"database"`
	Bucket    string `json:"bucket"`

	Tables  []TableEntry  `json:"tables"`
	Objects []ObjectEntry `json:"objects"`
	// Unreadable are the keys the store listed and then could not give back whole (Garage answered with a missing block).
	// A pooled archive carries on past one so a single dead object never costs the whole night's backup, says which they
	// were, and the nightly exits with an error after keeping the archive, so it is never quiet.
	Unreadable []UnreadableEntry `json:"unreadable,omitempty"`

	// Totals, so a person reading the manifest can see the shape of the thing
	// without adding up two hundred lines.
	TotalRows  int64 `json:"total_rows"`
	TotalBytes int64 `json:"total_bytes"`
}

// TableEntry is one table in the archive.
type TableEntry struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Rows    int64    `json:"rows"`
	Bytes   int64    `json:"bytes"`
	// SHA256 of the CSV as written. Verifying reads it back and recomputes,
	// which is the only way to know an archive on a disk is still the archive
	// that was written.
	SHA256    string     `json:"sha256"`
	Sequences []Sequence `json:"sequences,omitempty"`
}

// UnreadableEntry is one object the store could not read.
type UnreadableEntry struct {
	Key   string `json:"key"`
	Bytes int64  `json:"bytes"`
	Error string `json:"error"`
}

// ObjectEntry is one stored file.
type ObjectEntry struct {
	Key    string `json:"key"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
	// Pooled means the bytes are in the object pool under SHA256 and not in this archive.
	Pooled bool `json:"pooled,omitempty"`
}

// Result is what a run of any of the three operations reports.
type Result struct {
	Manifest Manifest
	Rows     int64
	Objects  int64
	Bytes    int64
	Took     time.Duration
	// Notes are things worth saying out loud that are not failures.
	Notes []string
}

// Write streams a whole backup into w.
//
// One repeatable read transaction for the whole of Postgres, so every table is
// read at the same instant. Without it, a document written between the
// documents table and the task_fields table produces an archive that will not
// restore because of a foreign key that was satisfied at neither moment.
//
// The objects are read after the snapshot, which means the bucket can gain a
// file the database does not mention yet. That direction is harmless: an
// unreferenced object is invisible. The other direction, a row pointing at a
// file that was not backed up, is the one that matters, and it cannot happen
// because every object that existed when the snapshot was taken is still there
// when the listing runs.
func Write(ctx context.Context, db *pgxpool.Pool, store *blob.Store, revision string, w io.Writer) (*Result, error) {
	return WriteWith(ctx, db, store, revision, w, Options{})
}

// WriteWith is Write with the object pool available: with Options.Pool set the archive holds the database and a manifest, and
// the objects go to the pool (once each, however many nights they live through).
func WriteWith(ctx context.Context, db *pgxpool.Pool, store *blob.Store, revision string, w io.Writer, opt Options) (*Result, error) {
	started := time.Now()
	var pool *Pool
	if opt.Pool != "" {
		p, err := OpenPool(opt.Pool)
		if err != nil {
			return nil, err
		}
		pool = p
	}

	tables, err := Discover(ctx, db)
	if err != nil {
		return nil, err
	}

	tw := tar.NewWriter(w)
	m := Manifest{
		Format: Format, TakenAt: started.UTC(), Revision: revision,
		Bucket: store.Bucket(),
	}
	if err := db.QueryRow(ctx, `SELECT current_database()`).Scan(&m.Database); err != nil {
		return nil, fmt.Errorf("backup: read database name: %w", err)
	}
	if err := db.QueryRow(ctx,
		`SELECT COALESCE(max(version_id), 0) FROM goose_db_version`).Scan(&m.Migration); err != nil {
		return nil, fmt.Errorf("backup: read migration version: %w", err)
	}

	conn, err := db.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("backup: acquire connection: %w", err)
	}
	defer conn.Release()

	// REPEATABLE READ rather than SERIALIZABLE: this only reads, so there is
	// nothing to serialise against, and repeatable read is exactly the promise
	// needed, which is that every statement sees the same instant.
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("backup: begin snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := NoStatementTimeout(ctx, tx); err != nil {
		return nil, err
	}

	for i, table := range tables {
		entry, err := writeTable(ctx, tx, tw, i, table)
		if err != nil {
			return nil, err
		}
		m.Tables = append(m.Tables, entry)
		m.TotalRows += entry.Rows
		m.TotalBytes += entry.Bytes
	}
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, context.Canceled) {
		// A read-only snapshot has nothing to commit, and rolling it back is
		// how it ends. Reported rather than ignored, because a rollback that
		// fails means the connection is in a state worth knowing about.
		if !strings.Contains(err.Error(), "closed") {
			return nil, fmt.Errorf("backup: end snapshot: %w", err)
		}
	}

	objects, unreadable, err := writeObjects(ctx, store, tw, pool)
	if err != nil {
		return nil, err
	}
	m.Objects = objects
	m.Unreadable = unreadable
	for _, o := range objects {
		m.TotalBytes += o.Bytes
	}

	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("backup: encode manifest: %w", err)
	}
	// Last, because it describes everything before it and cannot be written
	// until they are all counted. A reader has to reach the end of the archive
	// to verify it, which is the honest requirement anyway: a truncated backup
	// with a manifest at the front looks complete.
	if err := writeFile(tw, manifestName, int64(len(body)), strings.NewReader(string(body))); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("backup: close archive: %w", err)
	}

	return &Result{
		Manifest: m, Rows: m.TotalRows, Objects: int64(len(m.Objects)),
		Bytes: m.TotalBytes, Took: time.Since(started),
	}, nil
}

// NoStatementTimeout lifts the web pool's statement timeout for this transaction. A backup is one long read of every table
// on a connection from the web pool, which cuts any statement at fifteen seconds; the copy of the files table crossed that
// as attachments came in, and the nightly backup and every backup Job failed with "canceling statement due to statement
// timeout". The limit is meant for a web request, not for the one job whose work is to read everything.
func NoStatementTimeout(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
		return fmt.Errorf("backup: lift the statement timeout: %w", err)
	}
	return nil
}

// writeTable copies one table out as CSV.
//
// Through a temporary file rather than a buffer in memory, because tar needs
// the length of a member before its bytes and a documents table on a real site
// is not something to hold in a pod's memory to find out how long it is. The
// file is removed the moment it has been copied in.
func writeTable(ctx context.Context, tx pgx.Tx, tw *tar.Writer, index int, table Table) (TableEntry, error) {
	entry := TableEntry{
		Name: table.Name, Columns: table.Columns, Sequences: table.Sequences,
	}

	tmp, err := os.CreateTemp("", "hearth-backup-*.csv")
	if err != nil {
		return entry, fmt.Errorf("backup: temporary file: %w", err)
	}
	defer func() {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(name)
	}()

	sum := sha256.New()
	// COPY straight out of the server, which is orders of magnitude faster than
	// selecting rows and formatting them here, and produces the exact escaping
	// COPY FROM expects on the way back in.
	tag, err := tx.Conn().PgConn().CopyTo(ctx, io.MultiWriter(tmp, sum),
		fmt.Sprintf(`COPY (SELECT %s FROM %s) TO STDOUT WITH (FORMAT csv)`,
			columnList(table.Columns), quote(table.Name)))
	if err != nil {
		return entry, fmt.Errorf("backup: copy %s: %w", table.Name, err)
	}
	entry.Rows = tag.RowsAffected()
	entry.SHA256 = hex.EncodeToString(sum.Sum(nil))

	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return entry, fmt.Errorf("backup: size %s: %w", table.Name, err)
	}
	entry.Bytes = size
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return entry, fmt.Errorf("backup: rewind %s: %w", table.Name, err)
	}
	// The index keeps the members in dependency order inside the archive, so a
	// restore can stream through it in one pass and an operator listing it can
	// see the order at a glance.
	name := fmt.Sprintf("%s%03d-%s.csv", tablePrefix, index, table.Name)
	if err := writeFile(tw, name, size, tmp); err != nil {
		return entry, err
	}
	return entry, nil
}

func writeObjects(ctx context.Context, store *blob.Store, tw *tar.Writer, pool *Pool) ([]ObjectEntry, []UnreadableEntry, error) {
	var keys []blob.Object
	if err := store.List(ctx, func(o blob.Object) error {
		keys = append(keys, o)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	// Sorted, so two archives of the same bucket are the same archive.
	sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })

	out := make([]ObjectEntry, 0, len(keys))
	var oldIdx, newIdx map[string]indexEntry
	var unreadable []UnreadableEntry
	if pool != nil {
		oldIdx, newIdx = pool.loadIndex(), map[string]indexEntry{}
	}
	for _, o := range keys {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if pool != nil {
			// An object is immutable, so the same key at the same size and ETag is the same bytes and need not be read again.
			if e, ok := oldIdx[o.Key]; ok && o.ETag != "" && e.ETag == o.ETag && e.Bytes == o.Size && pool.Has(e.SHA256, o.Size) {
				newIdx[o.Key] = e
				out = append(out, ObjectEntry{Key: o.Key, Bytes: o.Size, SHA256: e.SHA256, Pooled: true})
				continue
			}
			cur, sha, gone, err := readIntoPool(ctx, store, pool, o)
			switch {
			case ctx.Err() != nil:
				return nil, nil, ctx.Err()
			case gone:
				// Taken away by its writer while the backup ran (a store's own cleanup, a delete): nothing to back up, and
				// not a failure. It was not in the database's view of the world at the instant the backup read it either.
				continue
			case err != nil:
				unreadable = append(unreadable, UnreadableEntry{Key: o.Key, Bytes: o.Size, Error: err.Error()})
				continue
			}
			newIdx[o.Key] = indexEntry{Bytes: cur.Size, ETag: cur.ETag, SHA256: sha}
			out = append(out, ObjectEntry{Key: o.Key, Bytes: cur.Size, SHA256: sha, Pooled: true})
			continue
		}
		rc, err := store.Get(ctx, o.Key)
		if err != nil {
			return nil, nil, fmt.Errorf("backup: read object %s: %w", o.Key, err)
		}
		sum := sha256.New()
		// Through the hash on the way past, so the digest is of the bytes that
		// actually went into the archive rather than of a second read that
		// could have found something different.
		err = writeFile(tw, objectPrefix+o.Key, o.Size, io.TeeReader(rc, sum))
		rc.Close()
		if err != nil {
			return nil, nil, err
		}
		out = append(out, ObjectEntry{
			Key: o.Key, Bytes: o.Size, SHA256: hex.EncodeToString(sum.Sum(nil)),
		})
	}
	if pool != nil {
		if err := pool.saveIndex(newIdx); err != nil {
			return nil, nil, fmt.Errorf("backup: pool index: %w", err)
		}
	}
	return out, unreadable, nil
}

// readTries and readBackoff are how a live writer is waited out. An object rewritten between the listing and the read has a new
// size and a new ETag, so each try asks the store what the object is now and reads that, which is how a rewrite never counts as
// a failure; a read cut short is tried again after a pause, because the store's own cleanup of an overwritten version can end a
// stream that began a moment before. A variable so tests do not sleep.
var (
	readTries   = 4
	readBackoff = 3 * time.Second
)

// readIntoPool keeps one object in the pool as the store holds it now. gone means the key no longer exists. The Object returned
// is the version that was read, whose size and ETag are what the manifest and the index record.
func readIntoPool(ctx context.Context, store *blob.Store, pool *Pool, listed blob.Object) (blob.Object, string, bool, error) {
	var last error
	for try := 0; try < readTries; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return listed, "", false, ctx.Err()
			case <-time.After(readBackoff * time.Duration(try)):
			}
		}
		cur, err := store.Stat(ctx, listed.Key)
		if errors.Is(err, blob.ErrNotFound) {
			return listed, "", true, nil
		}
		if err != nil {
			last = err
			continue
		}
		rc, err := store.Get(ctx, cur.Key)
		if errors.Is(err, blob.ErrNotFound) {
			return listed, "", true, nil
		}
		if err != nil {
			last = err
			continue
		}
		sha, err := pool.Put(rc, cur.Size)
		rc.Close()
		if err != nil {
			last = err
			continue
		}
		return cur, sha, false, nil
	}
	return listed, "", false, fmt.Errorf("unreadable after %d tries: %w", readTries, last)
}

func writeFile(tw *tar.Writer, name string, size int64, r io.Reader) error {
	if err := tw.WriteHeader(&tar.Header{
		Name: name, Mode: 0o600, Size: size, Format: tar.FormatPAX,
		ModTime: time.Unix(0, 0).UTC(),
	}); err != nil {
		return fmt.Errorf("backup: header for %s: %w", name, err)
	}
	written, err := io.Copy(tw, r)
	if err != nil {
		return fmt.Errorf("backup: write %s: %w", name, err)
	}
	if written != size {
		// tar would refuse this itself on the next header, with a message about
		// the archive rather than about the thing that changed underneath.
		return fmt.Errorf("backup: %s changed while it was being read: "+
			"%d bytes where %d were expected", name, written, size)
	}
	return nil
}

func columnList(columns []string) string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = quote(c)
	}
	return strings.Join(out, ", ")
}

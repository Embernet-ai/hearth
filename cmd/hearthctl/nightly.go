package main

// The scheduled backup, as one command.
//
// It could have been a shell script in the CronJob: stamp a filename, run
// backup, run verify, delete the oldest. It is not, because the runtime image
// is distroless and has no shell, no date, and no ls in it. That is a good
// property to keep: the smallest image that can run this application is the one
// with the least in it to be wrong about.
//
// So the loop lives here, where it is also testable and where a failure to
// prune is an error rather than a line of output nobody reads.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/backup"
	"github.com/Embernet-ai/hearth/internal/platform/buildinfo"
)

// archivePrefix and archiveSuffix are what makes a file in the backup directory
// one of ours. Anything else in there is left alone: a directory this deletes
// from is a directory that has to be careful.
const (
	archivePrefix = "hearth-"
	archiveSuffix = ".tar"
	// stampLayout sorts lexicographically in time order, which is what lets the
	// pruning be a sort rather than a stat of every file.
	stampLayout = "2006-01-02T150405Z"
)

func runNightly(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("nightly", flag.ExitOnError)
	dir := fs.String("dir", "", "the directory to write archives into")
	keep := fs.Int("keep", 14, "how many archives to keep")
	poolDir := fs.String("pool", "", "the object pool, default <dir>/pool: files are kept once there and an archive holds the database")
	second := fs.String("second", "", "a second location, on another volume: every verified archive is copied there too, and kept the same number of times")
	selfContained := fs.Bool("self-contained", false, "put every file in every archive, as before the pool (needs a volume of keep times the object store)")
	_ = fs.Parse(args)
	if *dir == "" {
		return errors.New("nightly needs -dir")
	}
	if *keep < 1 {
		return errors.New("keeping fewer than one archive is not a backup policy")
	}

	pools, store, err := open(ctx, "", "")
	if err != nil {
		return err
	}
	defer pools.Close()

	// Will the next archive fit? Found out now, in a second, and not after nine minutes of writing. When it will not,
	// the run fails with that said and every existing archive stays.
	pool := ""
	if !*selfContained {
		pool = *poolDir
		if pool == "" {
			pool = filepath.Join(*dir, "pool")
		}
	}
	var needed, have int64
	if pool != "" {
		newBytes, nerr := backup.NewBytes(ctx, store, pool)
		if nerr != nil {
			return nerr
		}
		needed, have, err = checkRoomPooled(*dir, newBytes, func() (int64, error) { return freeBytes(*dir) })
	} else {
		needed, have, err = checkRoom(*dir, func() (int64, error) { return freeBytes(*dir) })
	}
	if err != nil {
		return err
	}
	if needed > 0 {
		fmt.Printf("room for the next archive: %s free, about %s needed\n", humanBytes(have), humanBytes(needed))
	}

	name := filepath.Join(*dir,
		archivePrefix+time.Now().UTC().Format(stampLayout)+archiveSuffix)

	// Written under a temporary name and renamed at the end, so a pod killed
	// halfway leaves nothing that looks like a backup. A partial archive in the
	// backup directory is worse than a missing one: the missing one is noticed.
	tmp, err := os.CreateTemp(*dir, ".hearth-backup-*")
	if err != nil {
		return fmt.Errorf("create an archive in %s: %w", *dir, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	written, err := backup.WriteWith(ctx, batchPool(pools), store, buildinfo.Get().Revision, tmp, backup.Options{Pool: pool})
	if err != nil {
		return err
	}
	report("backed up", written)

	if _, err := tmp.Seek(0, 0); err != nil {
		return fmt.Errorf("rewind the archive: %w", err)
	}
	// Read straight back, in the same run. A backup nobody has read is a file,
	// and the cheapest moment to find out it is not an archive is now rather
	// than on the morning it is needed.
	checked, err := backup.VerifyWith(ctx, tmp, backup.Options{Pool: pool})
	if err != nil {
		return err
	}
	report("verified", checked)

	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("flush the archive: %w", err)
	}
	final := tmp.Name()
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close the archive: %w", err)
	}
	// The manifest goes beside a pooled archive first, so the archive is never in place without it: pruning reads these to know
	// which pool files are still wanted.
	if pool != "" {
		if err := writeSidecar(filepath.Join(*dir, sidecarName(filepath.Base(name))), &written.Manifest); err != nil {
			return err
		}
	}
	if err := os.Rename(final, name); err != nil {
		return fmt.Errorf("put the archive in place: %w", err)
	}
	fmt.Println("wrote " + name)

	removed, err := prune(*dir, *keep)
	if err != nil {
		return err
	}
	for _, gone := range removed {
		fmt.Println("removed " + gone)
	}
	if pool != "" {
		n, freed, err := sweepPool(*dir, pool)
		if err != nil {
			return err
		}
		if n > 0 {
			fmt.Printf("removed %d files from the pool that no kept archive needs (%s)\n", n, humanBytes(freed))
		}
	}
	fmt.Printf("%d archives kept in %s\n", *keep, *dir)
	if *second != "" {
		if err := mirrorSecond(*dir, *second, pool, *keep, filepath.Base(name)); err != nil {
			return err
		}
	}
	// An object the store listed and could not give back, even after the retries. The archive is kept either way. The run fails
	// when one of them is a file Hearth holds a row for, because that is user data this backup does not protect. One the database
	// does not name (the raw ClickUp pull's task and manifest files are the case that stopped the nightly three nights running)
	// cannot cost a restore anything: it is printed with its reason and written in the manifest, and the run goes on.
	if len(written.Manifest.Unreadable) > 0 {
		keys := make([]string, 0, len(written.Manifest.Unreadable))
		for _, u := range written.Manifest.Unreadable {
			keys = append(keys, u.Key)
		}
		held, err := filesHeld(ctx, batchPool(pools), keys)
		if err != nil {
			return err
		}
		lost := 0
		for _, u := range written.Manifest.Unreadable {
			tag := "WARNING unreadable, no Hearth record names it"
			if held[u.Key] {
				tag, lost = "UNREADABLE, a Hearth file", lost+1
			}
			fmt.Printf("%s %s (%d bytes): %s\n", tag, u.Key, u.Bytes, u.Error)
		}
		if lost > 0 {
			return fmt.Errorf("the archive is written and verified, but %d Hearth files could not be read and are not in it", lost)
		}
	}
	return nil
}

// prune keeps the newest n archives and removes the rest.
//
// By name, which is by time because the stamp is ISO 8601 with no separators.
// Only files this command would have written: a directory something deletes
// from is a directory to be careful in.
func prune(dir string, keep int) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var archives []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, archivePrefix) && strings.HasSuffix(name, archiveSuffix) {
			archives = append(archives, name)
		}
	}
	sort.Strings(archives)
	if len(archives) <= keep {
		return nil, nil
	}

	var removed []string
	for _, name := range archives[:len(archives)-keep] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return removed, fmt.Errorf("remove %s: %w", name, err)
		}
		_ = os.Remove(filepath.Join(dir, sidecarName(name)))
		removed = append(removed, name)
	}
	return removed, nil
}

// sidecarName is the manifest kept beside a pooled archive.
func sidecarName(archive string) string {
	return strings.TrimSuffix(archive, archiveSuffix) + ".manifest.json"
}

func writeSidecar(path string, m *backup.Manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o660)
	if err != nil {
		return fmt.Errorf("write the manifest beside the archive: %w", err)
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// sweepPool removes the pool files no kept archive names. An archive with no manifest beside it holds its own files and names
// none, so it protects nothing; an unreadable manifest stops the sweep, because a file wrongly removed is a restore that
// cannot finish.
func sweepPool(dir, poolDir string) (int, int64, error) {
	names, _, err := archiveSizes(dir)
	if err != nil {
		return 0, 0, err
	}
	keep := map[string]bool{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, sidecarName(n)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, 0, fmt.Errorf("read the manifest beside %s: %w", n, err)
		}
		var m backup.Manifest
		if err := json.Unmarshal(b, &m); err != nil {
			return 0, 0, fmt.Errorf("the manifest beside %s is unreadable, so the pool was not swept: %w", n, err)
		}
		backup.Referenced(&m, keep)
	}
	p, err := backup.OpenPool(poolDir)
	if err != nil {
		return 0, 0, err
	}
	return p.Sweep(keep)
}

// filesHeld is which of these object keys a live files row names.
func filesHeld(ctx context.Context, db *pgxpool.Pool, keys []string) (map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT storage_key FROM files WHERE storage_key = ANY($1) AND deleted_at IS NULL`, keys)
	if err != nil {
		return nil, fmt.Errorf("check which unreadable files Hearth holds: %w", err)
	}
	defer rows.Close()
	held := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		held[k] = true
	}
	return held, rows.Err()
}

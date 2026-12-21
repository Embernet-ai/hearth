package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// The second location. A backup on the volume next to the app survives a pod, a node and a bad deploy, and does not survive the volume
// itself. -second names another directory, which the chart mounts from a different volume (or an NFS share, or a disk on another node),
// and every night's verified archive is copied there as well: the archive, the manifest beside it, and any pool file the second copy
// does not hold yet. The same keep count applies there, and its pool is swept the same way. A copy that fails fails the run, so the
// job's own status says the second copy is stale.
func mirrorSecond(dir, second, pool string, keep int, archive string) error {
	if err := os.MkdirAll(second, 0o770); err != nil {
		return fmt.Errorf("the second location %s: %w", second, err)
	}
	secondPool := ""
	if pool != "" {
		secondPool = filepath.Join(second, "pool")
		if err := copyMissing(pool, secondPool); err != nil {
			return err
		}
		if err := copyOne(filepath.Join(dir, sidecarName(archive)), filepath.Join(second, sidecarName(archive))); err != nil {
			return err
		}
	}
	if err := copyOne(filepath.Join(dir, archive), filepath.Join(second, archive)); err != nil {
		return err
	}
	fmt.Println("copied " + archive + " to " + second)
	removed, err := prune(second, keep)
	if err != nil {
		return err
	}
	for _, gone := range removed {
		fmt.Println("removed from the second location " + gone)
	}
	if secondPool != "" {
		if _, _, err := sweepPool(second, secondPool); err != nil {
			return err
		}
	}
	return nil
}

// copyMissing copies every file under src that dst does not already hold with the same size.
func copyMissing(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o770)
		}
		si, err := d.Info()
		if err != nil {
			return err
		}
		if ti, err := os.Stat(target); err == nil && ti.Size() == si.Size() {
			return nil
		}
		return copyOne(p, target)
	})
}

// copyOne writes dst under a temporary name and renames it into place, so a copy cut off halfway leaves nothing that looks like a backup.
func copyOne(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o660)
	if err != nil {
		return fmt.Errorf("write the second copy of %s: %w", filepath.Base(src), err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("copy %s: %w", filepath.Base(src), err)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

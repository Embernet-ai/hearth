package main

// Making room for the next archive before writing it.
//
// The backup volume holds the last N archives, and an archive now carries the object store, so one is several
// gigabytes and fourteen of them do not fit in a volume that held fourteen small ones. On 2026-12-03 the volume was 97%
// full, the nightly wrote for almost nine minutes, ran out of space, and left no archive: that night's backup and the
// one taken before a bulk write were both lost, and nothing said why until somebody read the pod.
//
// So the run starts by asking whether the next archive will fit. If it will not, the oldest archives beyond a minimum
// are removed first, the way pruning would have done after the write, and if it still will not fit the run stops at
// once and says how much room it wanted.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// roomMargin is how much bigger than the newest archive the next one is allowed to be before the check says no.
const roomMargin = 1.15

// archiveSizes returns the archives in dir, oldest first, with their sizes.
func archiveSizes(dir string) (names []string, sizes map[string]int64, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", dir, err)
	}
	sizes = map[string]int64{}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, archivePrefix) || !strings.HasSuffix(n, archiveSuffix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, nil, err
		}
		names = append(names, n)
		sizes[n] = info.Size()
	}
	sort.Strings(names)
	return names, sizes, nil
}

// makeRoom removes the oldest archives, never going below minKeep, until free space covers the next archive, which is
// taken to be as big as the newest one plus a margin. free is read again after every removal. It returns what it
// removed. When even minKeep archives leave too little room it returns an error that says so, and removes nothing it
// did not have to.
func makeRoom(dir string, minKeep int, free func() (int64, error)) (removed []string, needed, have int64, err error) {
	names, sizes, err := archiveSizes(dir)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(names) == 0 {
		return nil, 0, 0, nil
	}
	needed = int64(float64(sizes[names[len(names)-1]]) * roomMargin)
	have, err = free()
	if err != nil {
		return nil, needed, 0, err
	}
	for have < needed && len(names) > minKeep {
		oldest := names[0]
		if err := os.Remove(filepath.Join(dir, oldest)); err != nil {
			return removed, needed, have, fmt.Errorf("remove %s to make room: %w", oldest, err)
		}
		removed = append(removed, oldest)
		names = names[1:]
		if have, err = free(); err != nil {
			return removed, needed, 0, err
		}
	}
	if have < needed {
		return removed, needed, have, fmt.Errorf("the backup volume has %s free and the next archive needs about %s "+
			"even with only the newest %d kept: grow backup.persistence.size",
			humanBytes(have), humanBytes(needed), minKeep)
	}
	return removed, needed, have, nil
}

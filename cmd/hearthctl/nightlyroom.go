package main

// Checking there is room for the next archive before writing it.
//
// The backup volume holds the last N archives, and an archive now carries the object store, so one is several
// gigabytes and fourteen of them do not fit in a volume that held fourteen small ones. On 2026-12-03 the volume was 97%
// full, the nightly wrote for almost nine minutes, ran out of space, and left no archive: that night's backup and the
// one taken before a bulk write were both lost, and nothing said why until somebody read the pod.
//
// So the run starts by asking whether the next archive will fit. If it will not, the run stops at once with an error
// that says how much room it wanted and what to raise. It never removes an archive to make room: a restore point goes
// when the retention policy says so, after a good new one is written, and not before.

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

// checkRoom reads free space and compares it with what the next archive is expected to take: the newest archive plus a
// margin. It returns what it expected and what is free, and an error when the archive will not fit. It removes nothing.
func checkRoom(dir string, free func() (int64, error)) (needed, have int64, err error) {
	names, sizes, err := archiveSizes(dir)
	if err != nil {
		return 0, 0, err
	}
	if len(names) == 0 {
		return 0, 0, nil
	}
	needed = int64(float64(sizes[names[len(names)-1]]) * roomMargin)
	have, err = free()
	if err != nil {
		return needed, 0, err
	}
	if have < needed {
		return needed, have, fmt.Errorf("the backup volume has %s free and the next archive needs about %s "+
			"(the newest is %s): no archive was removed, grow backup.persistence.size",
			humanBytes(have), humanBytes(needed), humanBytes(sizes[names[len(names)-1]]))
	}
	return needed, have, nil
}

// poolFloor is what a pooled archive is assumed to take when there is no pooled archive to measure yet: the database alone.
const poolFloor = 1 << 30

// checkRoomPooled is checkRoom for the pooled archive: the next archive is the database, about the size of the newest pooled
// one, and the objects the pool does not hold yet (newBytes). The files already in the pool cost nothing, which is the point
// of the pool. A pooled archive is one with a manifest beside it.
func checkRoomPooled(dir string, newBytes int64, free func() (int64, error)) (needed, have int64, err error) {
	names, sizes, err := archiveSizes(dir)
	if err != nil {
		return 0, 0, err
	}
	base := int64(poolFloor)
	for i := len(names) - 1; i >= 0; i-- {
		if _, serr := os.Stat(filepath.Join(dir, sidecarName(names[i]))); serr == nil {
			base = sizes[names[i]]
			break
		}
	}
	needed = int64(float64(base)*roomMargin) + newBytes
	have, err = free()
	if err != nil {
		return needed, 0, err
	}
	if have < needed {
		return needed, have, fmt.Errorf("the backup volume has %s free and the next archive needs about %s "+
			"(the database %s and %s of files the pool does not hold yet): no archive was removed, grow backup.persistence.size",
			humanBytes(have), humanBytes(needed), humanBytes(base), humanBytes(newBytes))
	}
	return needed, have, nil
}

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeVolume is a directory of archives whose free space is a number the test holds: every removal gives the size
// of the removed file back.
type fakeVolume struct {
	dir  string
	free int64
}

func (v *fakeVolume) put(t *testing.T, name string, size int64) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(v.dir, name), make([]byte, 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(v.dir, name), size); err != nil {
		t.Fatal(err)
	}
}

func (v *fakeVolume) freeFn(t *testing.T) func() (int64, error) {
	return func() (int64, error) {
		_, sizes, err := archiveSizes(v.dir)
		if err != nil {
			t.Fatal(err)
		}
		var used int64
		for _, s := range sizes {
			used += s
		}
		return v.free - used, nil
	}
}

// The 2026-12-03 case: a volume nearly full of big archives and a next archive that will not fit. The run fails with a
// message that says what to raise, and every archive is still there.
func TestCheckRoomFailsLoudlyAndKeepsEveryArchive(t *testing.T) {
	v := &fakeVolume{dir: t.TempDir(), free: 100}
	names := []string{"hearth-2026-12-01T000000Z.tar", "hearth-2026-12-02T000000Z.tar", "hearth-2026-12-03T000000Z.tar", "hearth-2026-12-04T000000Z.tar", "hearth-2026-12-05T000000Z.tar"}
	for _, n := range names {
		v.put(t, n, 18) // 90 used, 10 free, the next needs about 20.7
	}
	needed, have, err := checkRoom(v.dir, v.freeFn(t))
	if err == nil || !strings.Contains(err.Error(), "backup.persistence.size") || !strings.Contains(err.Error(), "no archive was removed") {
		t.Fatalf("err %v (needed %d, had %d)", err, needed, have)
	}
	left, _, _ := archiveSizes(v.dir)
	if len(left) != len(names) {
		t.Fatalf("an archive was removed: %v", left)
	}
}

// Room already: no error, nothing touched.
func TestCheckRoomPassesWhenThereIsRoom(t *testing.T) {
	v := &fakeVolume{dir: t.TempDir(), free: 1000}
	v.put(t, "hearth-2026-12-01T000000Z.tar", 18)
	v.put(t, "hearth-2026-12-02T000000Z.tar", 18)
	needed, have, err := checkRoom(v.dir, v.freeFn(t))
	if err != nil || needed == 0 || have < needed {
		t.Fatalf("needed %d have %d err %v", needed, have, err)
	}
}

// A directory with no archive yet has nothing to compare with, and passes.
func TestCheckRoomPassesWithNoArchivesYet(t *testing.T) {
	if _, _, err := checkRoom(t.TempDir(), func() (int64, error) { return 0, nil }); err != nil {
		t.Fatal(err)
	}
}

// Files that are not archives are never counted or touched.
func TestCheckRoomIgnoresFilesThatAreNotArchives(t *testing.T) {
	v := &fakeVolume{dir: t.TempDir(), free: 10000}
	v.put(t, "notes.txt", 5000)
	v.put(t, "hearth-2026-12-01T000000Z.tar", 18)
	if _, _, err := checkRoom(v.dir, func() (int64, error) { return 100, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(v.dir, "notes.txt")); err != nil {
		t.Fatal("a file that is not an archive was removed")
	}
}

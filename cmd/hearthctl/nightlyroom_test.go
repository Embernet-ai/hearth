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

// The 2026-12-03 case: a volume nearly full of big archives, a next archive that will not fit. The oldest go until it
// does, the newest are kept.
func TestMakeRoomRemovesTheOldestUntilTheNextArchiveFits(t *testing.T) {
	v := &fakeVolume{dir: t.TempDir(), free: 100}
	for i, n := range []string{"hearth-2026-12-01T000000Z.tar", "hearth-2026-12-02T000000Z.tar", "hearth-2026-12-03T000000Z.tar", "hearth-2026-12-04T000000Z.tar", "hearth-2026-12-05T000000Z.tar"} {
		_ = i
		v.put(t, n, 18) // 90 used, 10 free, the next needs about 20.7
	}
	removed, needed, have, err := makeRoom(v.dir, 3, v.freeFn(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != "hearth-2026-12-01T000000Z.tar" {
		t.Fatalf("removed %v (needed %d, had %d)", removed, needed, have)
	}
	names, _, _ := archiveSizes(v.dir)
	if len(names) != 4 || names[0] != "hearth-2026-12-02T000000Z.tar" {
		t.Fatalf("left %v", names)
	}
}

// Room already: nothing is removed.
func TestMakeRoomLeavesEverythingWhenThereIsRoom(t *testing.T) {
	v := &fakeVolume{dir: t.TempDir(), free: 1000}
	v.put(t, "hearth-2026-12-01T000000Z.tar", 18)
	v.put(t, "hearth-2026-12-02T000000Z.tar", 18)
	removed, _, _, err := makeRoom(v.dir, 3, v.freeFn(t))
	if err != nil || len(removed) != 0 {
		t.Fatalf("removed %v err %v", removed, err)
	}
}

// Never below the minimum, and an error that says what to do, at once.
func TestMakeRoomStopsAtTheMinimumAndSaysWhy(t *testing.T) {
	v := &fakeVolume{dir: t.TempDir(), free: 60}
	for _, n := range []string{"hearth-2026-12-01T000000Z.tar", "hearth-2026-12-02T000000Z.tar", "hearth-2026-12-03T000000Z.tar", "hearth-2026-12-04T000000Z.tar"} {
		v.put(t, n, 18) // 72 > 60: already over, nothing fits
	}
	removed, _, _, err := makeRoom(v.dir, 3, v.freeFn(t))
	if err == nil || !strings.Contains(err.Error(), "backup.persistence.size") {
		t.Fatalf("err %v", err)
	}
	names, _, _ := archiveSizes(v.dir)
	if len(names) != 3 || len(removed) != 1 {
		t.Fatalf("kept %v removed %v", names, removed)
	}
}

// Files that are not archives are never touched.
func TestMakeRoomIgnoresFilesThatAreNotArchives(t *testing.T) {
	v := &fakeVolume{dir: t.TempDir(), free: 40}
	v.put(t, "notes.txt", 100)
	v.put(t, "hearth-2026-12-01T000000Z.tar", 18)
	v.put(t, "hearth-2026-12-02T000000Z.tar", 18)
	_, _, _, _ = makeRoom(v.dir, 1, func() (int64, error) { return 5, nil })
	if _, err := os.Stat(filepath.Join(v.dir, "notes.txt")); err != nil {
		t.Fatal("a file that is not an archive was removed")
	}
}

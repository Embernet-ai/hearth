package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMirrorSecondCopiesArchivePoolAndKeepsTheSameNumber(t *testing.T) {
	dir, second := t.TempDir(), filepath.Join(t.TempDir(), "other")
	pool := filepath.Join(dir, "pool")
	if err := os.MkdirAll(filepath.Join(pool, "ab"), 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pool, "ab", "obj1"), []byte("file bytes"), 0o660); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, stamp := range []string{"20260101T000000Z", "20260102T000000Z", "20260103T000000Z"} {
		name := archivePrefix + stamp + archiveSuffix
		names = append(names, name)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("archive "+stamp), 0o660); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sidecarName(name)), []byte(`{}`), 0o660); err != nil {
			t.Fatal(err)
		}
		if err := mirrorSecond(dir, second, pool, 2, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for i, name := range names {
		_, err := os.Stat(filepath.Join(second, name))
		if i == 0 && err == nil {
			t.Errorf("the oldest archive should have been pruned from the second location")
		}
		if i > 0 && err != nil {
			t.Errorf("%s missing from the second location: %v", name, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(second, "pool", "ab", "obj1")); err != nil || string(b) != "file bytes" {
		t.Errorf("pool file not copied: %q %v", b, err)
	}
}

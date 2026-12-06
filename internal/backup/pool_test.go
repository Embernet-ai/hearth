package backup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestPoolKeepsAFileOnceAndSweepsWhatNoOneNames(t *testing.T) {
	p, err := OpenPool(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b := bytes.Repeat([]byte("a"), 1000), bytes.Repeat([]byte("b"), 2000)
	sa, err := p.Put(bytes.NewReader(a), int64(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(a)
	if sa != hex.EncodeToString(want[:]) {
		t.Fatalf("digest %s is not the SHA-256 of the bytes", sa)
	}
	if again, err := p.Put(bytes.NewReader(a), int64(len(a))); err != nil || again != sa {
		t.Fatalf("a second put gave %s, %v", again, err)
	}
	sb, _ := p.Put(bytes.NewReader(b), int64(len(b)))
	if !p.Has(sa, 1000) || p.Has(sa, 999) || !p.Has(sb, 2000) {
		t.Fatal("Has does not agree with what was put")
	}
	// A reader that gives fewer bytes than the listing said is an object that changed under the backup.
	if _, err := p.Put(bytes.NewReader(a[:10]), 1000); err == nil {
		t.Error("a short object was kept")
	}
	n, freed, err := p.Sweep(map[string]bool{sa: true})
	if err != nil || n != 1 || freed != 2000 {
		t.Fatalf("sweep removed %d files, %d bytes, %v; want the one unreferenced file", n, freed, err)
	}
	if !p.Has(sa, 1000) || p.Has(sb, 2000) {
		t.Error("the sweep kept the wrong file")
	}
	if got, n, err := p.hashFile(sa); err != nil || got != sa || n != 1000 {
		t.Errorf("hashFile = %s, %d, %v", got, n, err)
	}
}

func TestPoolIndexRoundTrips(t *testing.T) {
	p, _ := OpenPool(t.TempDir())
	idx := map[string]indexEntry{"org/x": {Bytes: 5, ETag: "e", SHA256: "s"}}
	if err := p.saveIndex(idx); err != nil {
		t.Fatal(err)
	}
	if got := p.loadIndex(); got["org/x"] != idx["org/x"] {
		t.Errorf("index came back as %v", got)
	}
}

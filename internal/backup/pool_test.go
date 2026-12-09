package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/platform/blob"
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

// fakeBackend is a store whose objects a writer can change under the reader: what a live clickup-pull does to the bucket a
// backup is reading, and what Garage's own cleanup does to a stream. stat and get can each be scripted per call.
type fakeBackend struct {
	stat        func(call int, key string) (blob.Object, error)
	get         func(call int, key string) (io.ReadCloser, error)
	nStat, nGet int
}

func (f *fakeBackend) Name() string { return "fake" }
func (f *fakeBackend) Put(context.Context, string, io.Reader, int64, string) (int64, error) {
	return 0, errors.New("not used")
}
func (f *fakeBackend) Get(_ context.Context, key string) (io.ReadCloser, error) {
	f.nGet++
	return f.get(f.nGet, key)
}
func (f *fakeBackend) Stat(_ context.Context, key string) (blob.Object, error) {
	f.nStat++
	return f.stat(f.nStat, key)
}
func (f *fakeBackend) Remove(context.Context, string) error { return nil }
func (f *fakeBackend) PresignGet(context.Context, string, string, time.Duration) (*url.URL, error) {
	return nil, blob.ErrPresignUnsupported
}
func (f *fakeBackend) PresignPut(context.Context, string, time.Duration) (*url.URL, error) {
	return nil, blob.ErrPresignUnsupported
}
func (f *fakeBackend) Probe(context.Context) error                         { return nil }
func (f *fakeBackend) List(context.Context, func(blob.Object) error) error { return nil }
func (f *fakeBackend) Bucket() string                                      { return "fake" }
func (f *fakeBackend) Endpoint() string                                    { return "fake" }

// body is a reader that gives n bytes of x and then, when cut is set, an unexpected EOF, which is what a stream the store's
// cleanup has pulled the blocks from looks like to the reader.
func body(x byte, n int, cut bool) io.ReadCloser {
	b := bytes.Repeat([]byte{x}, n)
	if cut {
		return io.NopCloser(io.MultiReader(bytes.NewReader(b[:n/2]), errReader{io.ErrUnexpectedEOF}))
	}
	return io.NopCloser(bytes.NewReader(b))
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func withFastRetries(t *testing.T) {
	t.Helper()
	was := readBackoff
	readBackoff = time.Millisecond
	t.Cleanup(func() { readBackoff = was })
}

// The run that failed the nightly three nights running: the listing said one size, the object was rewritten, and the read found
// another. The read takes the object as the store holds it now and the backup does not fail.
func TestAnObjectRewrittenAfterTheListingIsReadAsItIsNow(t *testing.T) {
	withFastRetries(t)
	p, _ := OpenPool(t.TempDir())
	f := &fakeBackend{
		stat: func(int, string) (blob.Object, error) { return blob.Object{Key: "k", Size: 484, ETag: "new"}, nil },
		get:  func(int, string) (io.ReadCloser, error) { return body('n', 484, false), nil },
	}
	cur, sha, gone, err := readIntoPool(context.Background(), blob.New(f), p, blob.Object{Key: "k", Size: 63, ETag: "old"})
	if err != nil || gone || cur.Size != 484 || cur.ETag != "new" || !p.Has(sha, 484) {
		t.Fatalf("got %+v, %q, gone=%v, err=%v: the rewritten object was not taken as it is now", cur, sha, gone, err)
	}
}

// A stream cut by the store's own cleanup of an overwritten version, then a clean read: one retry and no failure.
func TestACutStreamIsReadAgain(t *testing.T) {
	withFastRetries(t)
	p, _ := OpenPool(t.TempDir())
	f := &fakeBackend{
		stat: func(int, string) (blob.Object, error) { return blob.Object{Key: "k", Size: 100}, nil },
		get: func(call int, _ string) (io.ReadCloser, error) {
			return body('a', 100, call < 3), nil // the first two reads are cut
		},
	}
	if _, _, gone, err := readIntoPool(context.Background(), blob.New(f), p, blob.Object{Key: "k", Size: 100}); err != nil || gone {
		t.Fatalf("a stream cut twice and then clean failed the read: gone=%v err=%v", gone, err)
	}
	if f.nGet != 3 {
		t.Errorf("%d reads, want 3", f.nGet)
	}
}

// An object its writer removed between the listing and the read is not a failure and is not in the archive.
func TestAnObjectRemovedDuringTheBackupIsSkipped(t *testing.T) {
	withFastRetries(t)
	p, _ := OpenPool(t.TempDir())
	f := &fakeBackend{
		stat: func(int, string) (blob.Object, error) { return blob.Object{}, blob.ErrNotFound },
		get:  func(int, string) (io.ReadCloser, error) { return nil, blob.ErrNotFound },
	}
	_, _, gone, err := readIntoPool(context.Background(), blob.New(f), p, blob.Object{Key: "k", Size: 10})
	if err != nil || !gone {
		t.Fatalf("a removed object gave gone=%v err=%v, want gone and no error", gone, err)
	}
}

// An object that stays unreadable is reported, after the retries, and never as a pooled file.
func TestAnObjectThatStaysUnreadableIsReported(t *testing.T) {
	withFastRetries(t)
	p, _ := OpenPool(t.TempDir())
	f := &fakeBackend{
		stat: func(int, string) (blob.Object, error) { return blob.Object{Key: "k", Size: 100}, nil },
		get:  func(int, string) (io.ReadCloser, error) { return body('a', 100, true), nil },
	}
	_, _, gone, err := readIntoPool(context.Background(), blob.New(f), p, blob.Object{Key: "k", Size: 100})
	if err == nil || gone || f.nGet != readTries {
		t.Fatalf("err=%v gone=%v after %d reads, want an error after %d", err, gone, f.nGet, readTries)
	}
}

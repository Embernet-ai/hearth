package blob_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/platform/blob"
)

// A restart of the file store must cost files only. These tests run with no external service: one uses a fake backend, the other a small S3 server
// started and stopped inside the test, on the address the store was opened against.

// fakeBackend is a store that can be switched away and back.
type fakeBackend struct {
	mu   sync.Mutex
	away bool
	data map[string][]byte
	// calls counts the calls that reached the backend, to show the fast failure never gets there.
	calls int
}

func newFake() *fakeBackend { return &fakeBackend{data: map[string][]byte{}} }

func (f *fakeBackend) setAway(v bool) { f.mu.Lock(); f.away = v; f.mu.Unlock() }
func (f *fakeBackend) enter() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.away {
		return blob.Unavailable(errors.New("dial tcp: connection refused"))
	}
	return nil
}
func (f *fakeBackend) Name() string     { return "fake" }
func (f *fakeBackend) Bucket() string   { return "b" }
func (f *fakeBackend) Endpoint() string { return "fake:0" }
func (f *fakeBackend) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) (int64, error) {
	if err := f.enter(); err != nil {
		return 0, err
	}
	b, _ := io.ReadAll(r)
	f.mu.Lock()
	f.data[key] = b
	f.mu.Unlock()
	return int64(len(b)), nil
}
func (f *fakeBackend) Get(_ context.Context, key string) (io.ReadCloser, error) {
	if err := f.enter(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	b, ok := f.data[key]
	f.mu.Unlock()
	if !ok {
		return nil, blob.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(string(b))), nil
}
func (f *fakeBackend) Stat(ctx context.Context, key string) (blob.Object, error) {
	rc, err := f.Get(ctx, key)
	if err != nil {
		return blob.Object{}, err
	}
	rc.Close()
	return blob.Object{Key: key}, nil
}
func (f *fakeBackend) Remove(context.Context, string) error { return f.enter() }
func (f *fakeBackend) PresignGet(context.Context, string, string, time.Duration) (*url.URL, error) {
	return nil, blob.ErrPresignUnsupported
}
func (f *fakeBackend) PresignPut(context.Context, string, time.Duration) (*url.URL, error) {
	return nil, blob.ErrPresignUnsupported
}
func (f *fakeBackend) Probe(context.Context) error                         { return f.enter() }
func (f *fakeBackend) List(context.Context, func(blob.Object) error) error { return f.enter() }

func TestAwayStoreFailsFastAndComesBackWithNoRestart(t *testing.T) {
	fb := newFake()
	st := blob.New(fb)
	ctx := context.Background()

	if _, err := st.Put(ctx, "k", strings.NewReader("hello"), 5, "text/plain"); err != nil {
		t.Fatalf("put while the store is up: %v", err)
	}

	// The store goes away. The first call learns it from the backend and says so in plain words.
	fb.setAway(true)
	_, err := st.Get(ctx, "k")
	if !errors.Is(err, blob.ErrUnavailable) || err.Error() != blob.UnavailableMessage {
		t.Fatalf("get while away: want the plain unavailable message, got %v", err)
	}
	if st.Available() {
		t.Fatal("the store should read as away after a connection failure")
	}

	// Every call after that fails without reaching the backend at all, so no page waits on a dead address.
	before := fb.calls
	for _, call := range []func() error{
		func() error { _, e := st.Put(ctx, "x", strings.NewReader("data"), 4, "text/plain"); return e },
		func() error { _, e := st.Get(ctx, "k"); return e },
		func() error { _, e := st.Stat(ctx, "k"); return e },
		func() error { return st.Remove(ctx, "k") },
		func() error { return st.List(ctx, func(blob.Object) error { return nil }) },
	} {
		start := time.Now()
		if err := call(); !errors.Is(err, blob.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
		if time.Since(start) > 100*time.Millisecond {
			t.Fatal("a file call to an away store must fail at once")
		}
	}
	if fb.calls != before {
		t.Fatalf("calls reached an away backend: %d before, %d after", before, fb.calls)
	}

	// An upload is refused clearly and nothing was written.
	if len(fb.data) != 1 {
		t.Fatalf("a refused upload left data behind: %d objects", len(fb.data))
	}

	// The store comes back. The watcher reads it, and files work again with no restart and no new Store.
	fb.setAway(false)
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go st.Watch(wctx, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	deadline := time.Now().Add(3 * time.Second)
	for !st.Available() {
		if time.Now().After(deadline) {
			t.Fatal("the store did not come back after the backend answered again")
		}
		time.Sleep(10 * time.Millisecond)
	}
	rc, err := st.Get(ctx, "k")
	if err != nil {
		t.Fatalf("get after recovery: %v", err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "hello" {
		t.Fatalf("data after recovery: %q", b)
	}
}

func TestMissingObjectIsNotAnOutage(t *testing.T) {
	st := blob.New(newFake())
	if _, err := st.Get(context.Background(), "nope"); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if !st.Available() {
		t.Fatal("a missing key must not mark the store away")
	}
}

// s3Stub is the least of S3 the store needs: a bucket that is made on request, and objects.
type s3Stub struct {
	mu      sync.Mutex
	bucket  bool
	objects map[string][]byte
}

func (s *s3Stub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/")
	parts := strings.SplitN(path, "/", 2)
	if parts[0] != "files" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if len(parts) == 1 || parts[1] == "" {
		switch r.Method {
		case http.MethodHead, http.MethodGet:
			if s.bucket {
				w.WriteHeader(http.StatusOK)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		case http.MethodPut:
			s.bucket = true
			w.WriteHeader(http.StatusOK)
		}
		return
	}
	switch r.Method {
	case http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		s.objects[parts[1]] = b
		w.Header().Set("ETag", `"x"`)
		w.WriteHeader(http.StatusOK)
	case http.MethodGet, http.MethodHead:
		b, ok := s.objects[parts[1]]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", itoa(len(b)))
		w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		w.Header().Set("ETag", `"x"`)
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(b)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

func TestPodStartsWhileTheStoreIsDownAndRecovers(t *testing.T) {
	// Take a free address and leave nothing listening on it: the store is away when the pod starts.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	cfg := blob.Config{
		Backend: "garage", Bucket: "files", Endpoint: addr, PublicEndpoint: "public.example:443", AccessKey: "k", SecretKey: "s", Region: "garage",
	}

	// Without AllowDown the command line tools keep failing loudly, as they always did.
	short, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if _, err := blob.Open(short, cfg); err == nil {
		t.Fatal("Open must still fail for a store that is away when AllowDown is off")
	}

	// With it, the pod starts. Files are unavailable and say so, in no time.
	cfg.AllowDown = true
	st, err := blob.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("a pod must start while the store is down: %v", err)
	}
	if st.Available() {
		t.Fatal("a store that did not answer at start must read as away")
	}
	start := time.Now()
	_, err = st.Put(context.Background(), "a", strings.NewReader("hi"), 2, "text/plain")
	if !errors.Is(err, blob.ErrUnavailable) || time.Since(start) > 200*time.Millisecond {
		t.Fatalf("upload while away: want a quick ErrUnavailable, got %v after %s", err, time.Since(start))
	}

	// The store comes up on the same address, with no bucket yet. The watcher finds it, makes the bucket and files work, with no restart.
	stub := &s3Stub{objects: map[string][]byte{}}
	l2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("the address was taken in between: %v", err)
	}
	srv := &http.Server{Handler: stub}
	go srv.Serve(l2)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go st.Watch(ctx, 50*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	deadline := time.Now().Add(5 * time.Second)
	for !st.Available() {
		if time.Now().After(deadline) {
			t.Fatal("the store did not come back once the server answered")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stub.mu.Lock()
	made := stub.bucket
	stub.mu.Unlock()
	if !made {
		t.Fatal("the bucket should have been made when the store first answered")
	}
	if _, err := st.Put(context.Background(), "a", strings.NewReader("hi"), 2, "text/plain"); err != nil {
		t.Fatalf("upload after recovery: %v", err)
	}
	rc, err := st.Get(context.Background(), "a")
	if err != nil {
		t.Fatalf("get after recovery: %v", err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	// The stub keeps the body as the SDK framed it, so the read back is compared with what the stub holds.
	stub.mu.Lock()
	want := string(stub.objects["a"])
	stub.mu.Unlock()
	if want == "" || string(b) != want {
		t.Fatalf("read back %q, the server holds %q", b, want)
	}
}

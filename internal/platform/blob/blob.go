// Package blob is object storage, behind one interface with four backends.
//
//	garage  the default. Garage, our own S3-compatible store, on the same box or
//	        cluster as Hearth. Nobody needs a cloud subscription to keep their data.
//	s3      any other S3-compatible store: AWS, Wasabi, Backblaze, a MinIO you
//	        already run.
//	azure   Azure Blob Storage, through the official Azure SDK for Go.
//	gcs     Google Cloud Storage, through the official Google Cloud Go client.
//
// The backend is chosen by Config.Backend, and everything above this package
// (files, backups, the migration tool) sees a *Store and nothing else.
//
// # The two-endpoint rule for S3-protocol backends
//
// There are two addresses for the same S3 store and they are NOT
// interchangeable. See s3.go: a presigned URL goes to a browser, so it is
// signed against the public address, by a client that cannot reach the cluster
// address at all.
//
// Azure and Google Cloud Storage have one public address each, so the rule does
// not apply to them; their presigned URLs (a SAS token, a V4 signed URL) point
// at the service's own host.
package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Backend names, as written in HEARTH_STORAGE_BACKEND.
const (
	BackendGarage = "garage"
	BackendS3     = "s3"
	BackendAzure  = "azure"
	BackendGCS    = "gcs"
)

// ErrPresignUnsupported is returned by a backend that cannot make a presigned
// URL with the credentials it was given (a Google service account with no
// private key, for one). Callers stream through the app instead.
var ErrPresignUnsupported = errors.New("blob: this backend cannot presign with the credentials it has")

// ErrNotFound is returned by Get and Stat for a key that is not there.
var ErrNotFound = errors.New("blob: object not found")

// UnavailableMessage is what a person is told when file storage is away. It says what is affected, what is not, and what to do, in plain words.
const UnavailableMessage = "Files are unavailable for a moment while file storage restarts. Everything else is working. Try again shortly."

// ErrUnavailable is returned, without waiting, by every call that needs the object store while it cannot be reached. errors.Is finds it through any
// wrapping, and its text is UnavailableMessage, safe to show to a person.
var ErrUnavailable = errors.New(UnavailableMessage)

// unavailableError keeps the real cause for the log while the text a person sees stays plain.
type unavailableError struct{ cause error }

func (e *unavailableError) Error() string        { return UnavailableMessage }
func (e *unavailableError) Unwrap() error        { return e.cause }
func (e *unavailableError) Is(target error) bool { return target == ErrUnavailable }

// Unavailable wraps a connection-level failure (refused, timed out, reset, the store answering 5xx) so callers see ErrUnavailable and the log keeps the cause.
func Unavailable(cause error) error { return &unavailableError{cause: cause} }

// Config describes how to reach the object store. Backend picks which of the
// fields below apply.
type Config struct {
	// AllowDown lets Open succeed when an S3-protocol store cannot be reached at that moment (Garage restarting or moving). The store then starts
	// marked down, every file call fails fast with ErrUnavailable, and it comes back by itself once Watch or Probe reads the store answering, creating
	// the bucket then if it is missing. A store that answers with an error (bad credentials, say) still fails Open. The server sets it, so a pod
	// that starts while Garage is away still serves everything that is not a file; the command line tools leave it off and fail loudly as before.
	AllowDown bool

	// Backend is garage (the default when empty), s3, azure or gcs.
	Backend string

	// Bucket is the bucket, or for Azure the container.
	Bucket string

	// --- garage and s3 ---

	// Endpoint is the in-cluster address, host:port, no scheme.
	Endpoint string
	// PublicEndpoint is the browser-facing address, host:port, no scheme.
	// Required, and it must differ from Endpoint in any real deployment.
	PublicEndpoint string
	AccessKey      string
	SecretKey      string
	// UseSSL applies to the internal connection.
	UseSSL bool
	// PublicUseSSL applies to signed browser URLs. Almost always true in
	// production even when the internal hop is plaintext inside the cluster.
	PublicUseSSL bool

	// Region must be set, and the reason is not obvious.
	//
	// Without it, the SDK discovers a bucket's region by making a live
	// GET /<bucket>/?location= call before it can sign anything. The signing
	// client is configured for the PUBLIC hostname, which frequently does not
	// resolve from inside the cluster (split-horizon DNS is the normal case),
	// so signing fails with a DNS error that looks nothing like the actual
	// problem. Setting it explicitly makes the public client a pure offline
	// signer that never touches the network.
	//
	// Defaults to us-east-1, which is what MinIO reports unless configured.
	Region string

	// PathStyle forces /bucket/key addressing on both clients. Zero leaves the
	// SDK's own choice: virtual-host style for AWS, path style elsewhere.
	PathStyle bool

	// --- azure ---

	// AzureAccount is the storage account name.
	AzureAccount string
	// AzureKey is the account's shared key (base64), which is also what signs
	// SAS URLs.
	AzureKey string
	// AzureEndpoint is the blob service URL. Empty means
	// https://<account>.blob.core.windows.net. Set it for Azurite, a sovereign
	// cloud, or a private endpoint.
	AzureEndpoint string

	// --- gcs ---

	// GCSCredentialsJSON is a service account key, as JSON. Empty uses the
	// environment's application default credentials. Presigned URLs need a
	// service account key, so with application default credentials alone a
	// backend answers ErrPresignUnsupported and downloads stream through Hearth.
	GCSCredentialsJSON string
	// GCSEndpoint is a GCS emulator, as host:port or a URL (fake-gcs-server,
	// for one). Empty is Google. It sets STORAGE_EMULATOR_HOST for the process.
	GCSEndpoint string
}

// Object is what a backup or a migration needs to know about one stored blob.
type Object struct {
	Key  string
	Size int64
	// ETag is the store's own checksum when it has one. It is not trusted for
	// integrity: backups and the migration compute SHA-256 over the bytes they
	// actually read.
	ETag string
	// ContentType is what the store recorded for it, when it records one. The
	// migration carries it across.
	ContentType string
}

// Backend is one object store. A Store wraps exactly one.
type Backend interface {
	// Name is garage, s3, azure or gcs.
	Name() string
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (int64, error)
	// Get opens an object. A missing key is ErrNotFound.
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	// Stat reports an object without reading it. A missing key is ErrNotFound.
	Stat(ctx context.Context, key string) (Object, error)
	// Remove deletes an object. Removing one that is absent is not an error.
	Remove(ctx context.Context, key string) error
	// PresignGet and PresignPut may return ErrPresignUnsupported.
	PresignGet(ctx context.Context, key, downloadName string, ttl time.Duration) (*url.URL, error)
	PresignPut(ctx context.Context, key string, ttl time.Duration) (*url.URL, error)
	Probe(ctx context.Context) error
	List(ctx context.Context, fn func(Object) error) error
	Bucket() string
	// Endpoint is the address this process reaches the store at, for diagnostics.
	Endpoint() string
}

// Store is object storage with a bucket already selected.
type Store struct {
	b    Backend
	down atomic.Bool

	// confirm lets one probe at a time check the store when calls fail, so a burst of failures asks it once.
	confirmMu sync.Mutex
	confirm   chan struct{}
}

// statTimeout bounds the short calls (a stat or a delete), so a store that accepts a connection and then says nothing cannot hang a page.
const statTimeout = 15 * time.Second

// Available reports what the last call or probe saw: false while the store is away.
func (s *Store) Available() bool { return !s.down.Load() }

// gate fails at once while the store is known to be away, instead of letting every call wait out a connection.
func (s *Store) gate() error {
	if s.down.Load() {
		return Unavailable(errors.New("object store marked down by the last probe"))
	}
	return nil
}

// seen is called with a call's own context and the error it got. Only the store's own answer may turn files off for everybody, so a failure that
// looks like an outage is confirmed by a probe of the store on a fresh short context, never the caller's, and a caller whose own context has ended
// (a closed tab, an expired deadline) never counts. When the store answers, the failure was this caller's, and the cause comes back as itself.
func (s *Store) seen(ctx context.Context, err error) error {
	if err == nil || !errors.Is(err, ErrUnavailable) {
		return err
	}
	if ctx.Err() != nil || !s.confirmDown() {
		return causeOf(err)
	}
	return err
}

// causeOf is the error under an unavailable wrapper, for a failure that turned out not to be the store's.
func causeOf(err error) error {
	var u *unavailableError
	if errors.As(err, &u) && u.cause != nil {
		return u.cause
	}
	return err
}

// confirmDown probes the store once, however many calls ask at the same moment, and reports whether it is away. The probe sets the shared state.
func (s *Store) confirmDown() bool {
	s.confirmMu.Lock()
	if c := s.confirm; c != nil {
		s.confirmMu.Unlock()
		<-c
		return s.down.Load()
	}
	c := make(chan struct{})
	s.confirm = c
	s.confirmMu.Unlock()

	err := s.Probe(context.Background())

	s.confirmMu.Lock()
	s.confirm = nil
	s.confirmMu.Unlock()
	close(c)
	return err != nil
}

// trackedReader remembers a failure of the caller's own data, so an upload cut short by the person's side is reported as that and not as the store.
type trackedReader struct {
	r   io.Reader
	err error
}

func (t *trackedReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && err != io.EOF {
		t.err = err
	}
	return n, err
}

// Open connects to the backend Config names, verifies the bucket exists, and
// creates it if not.
func Open(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("blob: Bucket is required")
	}
	var (
		b   Backend
		err error
	)
	switch strings.ToLower(strings.TrimSpace(cfg.Backend)) {
	case "", BackendGarage:
		b, err = openS3(ctx, cfg, BackendGarage)
	case BackendS3:
		b, err = openS3(ctx, cfg, BackendS3)
	case BackendAzure:
		b, err = openAzure(ctx, cfg)
	case BackendGCS:
		b, err = openGCS(ctx, cfg)
	default:
		return nil, fmt.Errorf("blob: unknown backend %q (want garage, s3, azure or gcs)", cfg.Backend)
	}
	if err != nil {
		return nil, err
	}
	st := &Store{b: b}
	if cfg.AllowDown {
		// Sets the starting state: down when the store was not reachable at open.
		_ = st.Probe(ctx)
	}
	return st, nil
}

// New wraps a Backend. For tests that bring their own.
func New(b Backend) *Store { return &Store{b: b} }

// Backend reports which backend this store runs on: garage, s3, azure or gcs.
func (s *Store) Backend() string { return s.b.Name() }

// Put stores an object and returns the number of bytes written.
func (s *Store) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (int64, error) {
	if err := s.gate(); err != nil {
		return 0, err
	}
	tr := &trackedReader{r: r}
	n, err := s.b.Put(ctx, key, tr, size, contentType)
	if tr.err != nil {
		// The data the caller gave failed to read (a browser that dropped halfway). That is the caller's, not the store's, and whatever the SDK
		// made of the short data, nothing partial is kept.
		if err == nil {
			_ = s.b.Remove(context.WithoutCancel(ctx), key)
		}
		return 0, fmt.Errorf("blob: put %s: reading the upload: %w", key, tr.err)
	}
	if err != nil {
		return 0, s.seen(ctx, wrapOp("put", key, err))
	}
	return n, nil
}

// Get opens an object for reading. The caller closes it.
func (s *Store) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := s.gate(); err != nil {
		return nil, err
	}
	rc, err := s.b.Get(ctx, key)
	if err != nil {
		return nil, s.seen(ctx, wrapOp("get", key, err))
	}
	return rc, nil
}

// Stat reports one object's size and store checksum.
func (s *Store) Stat(ctx context.Context, key string) (Object, error) {
	if err := s.gate(); err != nil {
		return Object{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, statTimeout)
	defer cancel()
	o, err := s.b.Stat(ctx, key)
	if err != nil {
		return Object{}, s.seen(ctx, wrapOp("stat", key, err))
	}
	return o, nil
}

// Remove deletes an object. Removing one that is absent is not an error.
func (s *Store) Remove(ctx context.Context, key string) error {
	if err := s.gate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, statTimeout)
	defer cancel()
	if err := s.b.Remove(ctx, key); err != nil {
		return s.seen(ctx, wrapOp("remove", key, err))
	}
	return nil
}

// PresignGet returns a time-limited URL a BROWSER can fetch, or
// ErrPresignUnsupported when the backend has no way to make one.
func (s *Store) PresignGet(ctx context.Context, key, downloadName string, ttl time.Duration) (*url.URL, error) {
	if err := s.gate(); err != nil {
		return nil, err
	}
	u, err := s.b.PresignGet(ctx, key, downloadName, ttl)
	if err != nil {
		return nil, fmt.Errorf("blob: presign get %s: %w", key, err)
	}
	return u, nil
}

// PresignPut returns a time-limited URL a BROWSER can upload to directly, so
// large files never pass through this process. On Azure the upload must send
// the header x-ms-blob-type: BlockBlob.
func (s *Store) PresignPut(ctx context.Context, key string, ttl time.Duration) (*url.URL, error) {
	if err := s.gate(); err != nil {
		return nil, err
	}
	u, err := s.b.PresignPut(ctx, key, ttl)
	if err != nil {
		return nil, fmt.Errorf("blob: presign put %s: %w", key, err)
	}
	return u, nil
}

// Probe reports whether object storage is usable. It always asks the store itself (the fast failure of the other calls does not apply here), and
// what it reads becomes the state those calls go by, so a store that has come back is used again at once, with no restart.
func (s *Store) Probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.b.Probe(ctx); err != nil {
		s.down.Store(true)
		return fmt.Errorf("object store unreachable: %w", err)
	}
	s.down.Store(false)
	return nil
}

// Watch probes the store every interval until ctx ends, so an outage is noticed before the next file call and the end of one is noticed too. It logs
// each change of state once.
func (s *Store) Watch(ctx context.Context, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	was := s.Available()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		err := s.Probe(ctx)
		now := err == nil
		if now != was {
			if now {
				log.Info("object storage is back, files work again")
			} else {
				log.Warn("object storage is away, files are unavailable until it returns", "error", err)
			}
			was = now
		}
	}
}

// wrapOp names the operation and key on an error, leaving ErrUnavailable and ErrNotFound findable through it. An unavailable error is not wrapped
// with the key: its text is for a person.
func wrapOp(op, key string, err error) error {
	if errors.Is(err, ErrUnavailable) {
		return err
	}
	return fmt.Errorf("blob: %s %s: %w", op, key, err)
}

// InternalEndpoint reports the address this process reaches the store at, for
// diagnostics and for the test that asserts presigned URLs never contain it.
func (s *Store) InternalEndpoint() string { return s.b.Endpoint() }

// List walks every object in the bucket.
//
// A callback rather than a slice, because a bucket with two hundred thousand
// attachments in it is not a slice anybody wants in memory, and the callers
// stream each object as it is named.
func (s *Store) List(ctx context.Context, fn func(Object) error) error {
	if err := s.gate(); err != nil {
		return err
	}
	if err := s.b.List(ctx, fn); err != nil {
		err = s.seen(ctx, err)
		return fmt.Errorf("blob: list %s: %w", s.b.Bucket(), err)
	}
	return nil
}

// Bucket is which bucket this store writes to, for a backup manifest to record
// and a restore to warn about.
func (s *Store) Bucket() string { return s.b.Bucket() }

// sanitiseFilename strips characters that would break a Content-Disposition
// header or let a filename escape its directory when saved.
func sanitiseFilename(name string) string {
	name = strings.ReplaceAll(name, `"`, "")
	name = strings.ReplaceAll(name, "\\", "")
	name = strings.ReplaceAll(name, "\r", "")
	name = strings.ReplaceAll(name, "\n", "")
	if i := strings.LastIndexAny(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if name == "" || name == "." || name == ".." {
		return "download"
	}
	return name
}

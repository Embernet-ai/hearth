package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// s3Backend speaks the S3 protocol, for Garage and for any other S3-compatible
// store. Two clients, and the one that signs browser-facing URLs cannot reach
// the cluster address at all, so getting it wrong requires using the wrong
// client rather than forgetting a flag.
//
// This is how the predecessor shipped a build where every upload succeeded and
// every download was dead: a presigned URL signed against the in-cluster host
// is valid and useless, and nothing in any log says so.
type s3Backend struct {
	name     string
	internal *minio.Client
	public   *minio.Client
	bucket   string
	endpoint string
	region   string
	// ready is true once the bucket is known to exist. It is false only when the store was away at open (Config.AllowDown); Probe then finishes the job.
	ready atomic.Bool
}

// dialTimeout is how long a connection to the store may take. The store is in the same cluster, so a connection that takes longer is a store that is
// away, and a person waiting on a page should be told so quickly rather than after the system's default of minutes.
const dialTimeout = 3 * time.Second

func newTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
}

// s3Down turns a failure to reach the store (refused, timed out, reset, an answer of 5xx) into ErrUnavailable and leaves any other error as it is.
func s3Down(err error) error {
	if err == nil || errors.Is(err, ErrUnavailable) {
		return err
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	if r := minio.ToErrorResponse(err); r.Code != "" || r.StatusCode != 0 {
		if r.StatusCode >= 500 {
			return Unavailable(err)
		}
		return err
	}
	var ne net.Error
	// Only a failure to reach the store counts. A caller's own deadline or a body that failed to read is not the store's, and the Store confirms with
	// a probe of its own before it turns files off for everybody.
	if errors.As(err, &ne) {
		return Unavailable(err)
	}
	return err
}

func openS3(ctx context.Context, cfg Config, name string) (*s3Backend, error) {
	if cfg.Endpoint == "" {
		return nil, errors.New("blob: Endpoint is required")
	}
	if cfg.PublicEndpoint == "" {
		return nil, errors.New("blob: PublicEndpoint is required (presigned URLs are handed to browsers)")
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}

	creds := credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, "")
	lookup := minio.BucketLookupAuto
	// Garage answers path style only.
	if cfg.PathStyle || name == BackendGarage {
		lookup = minio.BucketLookupPath
	}

	internal, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds: creds, Secure: cfg.UseSSL, Region: cfg.Region, BucketLookup: lookup, Transport: newTransport(),
	})
	if err != nil {
		return nil, fmt.Errorf("blob: internal client: %w", err)
	}

	// Region is set so this client never makes a network call. The public
	// hostname routinely does not resolve from inside the cluster, and without
	// an explicit region the SDK would try to look the bucket's region up
	// before signing.
	public, err := minio.New(cfg.PublicEndpoint, &minio.Options{
		Creds: creds, Secure: cfg.PublicUseSSL, Region: cfg.Region, BucketLookup: lookup,
	})
	if err != nil {
		return nil, fmt.Errorf("blob: public client: %w", err)
	}

	s := &s3Backend{name: name, internal: internal, public: public, bucket: cfg.Bucket, endpoint: cfg.Endpoint, region: cfg.Region}

	// The SDK retries a refused connection for several seconds. A caller that accepts a store being away does not wait for that at start.
	ectx := ctx
	if cfg.AllowDown {
		var cancel context.CancelFunc
		ectx, cancel = context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
	}
	if err := s.ensureBucket(ectx); err != nil {
		// A store that is away is not a reason to refuse to start, when the caller said so: everything that is not a file can still be served.
		if cfg.AllowDown && errors.Is(err, ErrUnavailable) {
			return s, nil
		}
		return nil, err
	}
	return s, nil
}

// ensureBucket checks the bucket and makes it when it is missing. Once it has succeeded it does nothing again.
func (s *s3Backend) ensureBucket(ctx context.Context) error {
	if s.ready.Load() {
		return nil
	}
	exists, err := s.internal.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("blob: reach object store at %s: %w", s.endpoint, s3Down(err))
	}
	if !exists {
		if err := s.internal.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{Region: s.region}); err != nil {
			return fmt.Errorf("blob: create bucket %s: %w", s.bucket, s3Down(err))
		}
	}
	s.ready.Store(true)
	return nil
}

func (s *s3Backend) Name() string     { return s.name }
func (s *s3Backend) Bucket() string   { return s.bucket }
func (s *s3Backend) Endpoint() string { return s.endpoint }

func (s *s3Backend) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (int64, error) {
	info, err := s.internal.PutObject(ctx, s.bucket, key, r, size,
		minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return 0, s3Down(err)
	}
	return info.Size, nil
}

func (s *s3Backend) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	obj, err := s.internal.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, s3Down(err)
	}
	// GetObject is lazy and returns no error for a missing key until first
	// read, so stat here to fail at the point the caller can handle it.
	if _, err := obj.Stat(); err != nil {
		_ = obj.Close()
		return nil, s3Down(s3Err(err))
	}
	return obj, nil
}

func (s *s3Backend) Stat(ctx context.Context, key string) (Object, error) {
	info, err := s.internal.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		return Object{}, s3Down(s3Err(err))
	}
	return Object{Key: key, Size: info.Size, ETag: info.ETag, ContentType: info.ContentType}, nil
}

func s3Err(err error) error {
	if minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	return err
}

func (s *s3Backend) Remove(ctx context.Context, key string) error {
	return s3Down(s.internal.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}))
}

// PresignGet is always signed against the public endpoint.
func (s *s3Backend) PresignGet(ctx context.Context, key, downloadName string, ttl time.Duration) (*url.URL, error) {
	params := url.Values{}
	if downloadName != "" {
		// Quote the filename: an unquoted one containing a comma or a space
		// truncates the header, and the browser saves the file under a
		// mangled name.
		params.Set("response-content-disposition",
			fmt.Sprintf(`attachment; filename="%s"`, sanitiseFilename(downloadName)))
	}
	return s.public.PresignedGetObject(ctx, s.bucket, key, ttl, params)
}

func (s *s3Backend) PresignPut(ctx context.Context, key string, ttl time.Duration) (*url.URL, error) {
	return s.public.PresignedPutObject(ctx, s.bucket, key, ttl)
}

func (s *s3Backend) Probe(ctx context.Context) error {
	if err := s.ensureBucket(ctx); err != nil {
		return err
	}
	_, err := s.internal.BucketExists(ctx, s.bucket)
	return s3Down(err)
}

func (s *s3Backend) List(ctx context.Context, fn func(Object) error) error {
	for obj := range s.internal.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Recursive: true}) {
		if obj.Err != nil {
			return s3Down(obj.Err)
		}
		if err := fn(Object{Key: obj.Key, Size: obj.Size, ETag: obj.ETag}); err != nil {
			return err
		}
	}
	return nil
}

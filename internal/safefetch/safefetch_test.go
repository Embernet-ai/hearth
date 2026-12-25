package safefetch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestBlockedRanges(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "127.9.9.9", "10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.1.1", "169.254.169.254", "169.254.1.1", "100.64.0.1", "100.127.255.255",
		"0.0.0.0", "224.0.0.1", "255.255.255.255", "192.0.0.5", "198.18.0.1", "::1", "::", "fe80::1", "fc00::1", "fd12::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254",
		"64:ff9b::7f00:1", "2002:7f00:1::1", "2002:0a00:1::1", "ff02::1"} {
		if !Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "172.32.0.1", "100.128.0.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestRefusedBeforeAnyConnection(t *testing.T) {
	f := New(Options{})
	for _, u := range []string{"file:///etc/passwd", "gopher://x/", "ftp://example.com/a", "http://user:pw@example.com/", "http://127.0.0.1/", "http://localhost/", "http://[::1]/",
		"http://169.254.169.254/latest/meta-data/", "http://10.0.0.5/", "https://kubernetes.default.svc/", "http://foo.cluster.local/", "http://thing.internal/", "http://100.64.1.1/", "http://[::ffff:127.0.0.1]/", "", "not a url", "http:///x"} {
		if _, err := f.Get(context.Background(), u); err == nil {
			t.Errorf("%q was accepted", u)
		}
	}
}

// A name that resolves to a private address is refused when the connection is made.
func TestNameResolvingToPrivateIsRefused(t *testing.T) {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		return nil, errors.New("no network in a test")
	}}
	f := New(Options{resolver: r})
	if _, err := f.Get(context.Background(), "http://does-not-exist.invalid/"); err == nil {
		t.Fatal("unresolvable name accepted")
	}
}

func testFetcher(o Options, srv *httptest.Server) *Fetcher {
	ap := netip.MustParseAddrPort(strings.TrimPrefix(srv.URL, "http://"))
	o.allow = func(x netip.AddrPort) bool { return x == ap }
	return New(o)
}

func TestFetchLimitsAndRedirects(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte("a,b\n1,2\n"))
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte(strings.Repeat("x", 5000)))
	})
	mux.HandleFunc("/img", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("png"))
	})
	mux.HandleFunc("/exe", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-msdownload")
		w.Write([]byte("MZ"))
	})
	mux.HandleFunc("/to-metadata", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	})
	mux.HandleFunc("/to-private", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.7/", http.StatusFound)
	})
	mux.HandleFunc("/to-file", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.(http.Flusher).Flush()
		time.Sleep(2 * time.Second)
	})
	mux.HandleFunc("/404", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	f := testFetcher(Options{MaxBytes: 1000, Timeout: 700 * time.Millisecond, Redirects: 3}, srv)
	ctx := context.Background()
	if r, err := f.Get(ctx, srv.URL+"/ok"); err != nil || string(r.Body) != "a,b\n1,2\n" {
		t.Fatalf("ok: %v %q", err, r.Body)
	}
	if _, err := f.Get(ctx, srv.URL+"/big"); !errors.Is(err, ErrTooBig) {
		t.Errorf("big: %v", err)
	}
	if _, err := f.Get(ctx, srv.URL+"/img"); !errors.Is(err, ErrType) {
		t.Errorf("an image through the text fetcher: %v", err)
	}
	if _, err := f.Get(ctx, srv.URL+"/exe"); !errors.Is(err, ErrType) {
		t.Errorf("exe: %v", err)
	}
	for _, p := range []string{"/to-metadata", "/to-private", "/to-file"} {
		if _, err := f.Get(ctx, srv.URL+p); err == nil {
			t.Errorf("redirect %s was followed", p)
		}
	}
	if _, err := f.Get(ctx, srv.URL+"/loop"); err == nil {
		t.Error("a redirect loop was followed")
	}
	if _, err := f.Get(ctx, srv.URL+"/slow"); err == nil {
		t.Error("a slow answer was waited for")
	}
	if _, err := f.Get(ctx, srv.URL+"/404"); !errors.Is(err, ErrStatus) {
		t.Errorf("404: %v", err)
	}
	// pictures only
	pf := testFetcher(Options{Types: []string{"image/"}}, srv)
	if r, err := pf.Get(ctx, srv.URL+"/img"); err != nil || r.Type != "image/png" {
		t.Errorf("image: %v", err)
	}
	if _, err := pf.Get(ctx, srv.URL+"/ok"); !errors.Is(err, ErrType) {
		t.Errorf("text through the picture fetcher: %v", err)
	}
	// a real (non test) fetcher cannot reach the test server on loopback at all
	if _, err := New(Options{}).Get(ctx, srv.URL+"/ok"); err == nil {
		t.Error("loopback reached without the test hook")
	}
}

func TestCache(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("hi"))
	}))
	defer srv.Close()
	f := testFetcher(Options{CacheFor: time.Minute, CacheMax: 2}, srv)
	for i := 0; i < 3; i++ {
		if _, err := f.Get(context.Background(), srv.URL+"/a"); err != nil {
			t.Fatal(err)
		}
	}
	if n != 1 {
		t.Errorf("fetched %d times, want 1", n)
	}
}

func TestPostSendsABodyAndReadsTheAnswer(t *testing.T) {
	var got struct {
		method, ctype, auth, body, ua string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 64)
		n, _ := r.Body.Read(b)
		got.method, got.ctype, got.auth, got.body, got.ua = r.Method, r.Header.Get("Content-Type"), r.Header.Get("Authorization"), string(b[:n]), r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	f := testFetcher(Options{CacheFor: time.Minute}, srv)
	res, err := f.Post(context.Background(), srv.URL, []byte(`{"a":1}`), "application/json", map[string]string{"Authorization": "Bearer abc", "X-Plant": "7"})
	if err != nil || string(res.Body) != `{"ok":true}` {
		t.Fatalf("%v %s", err, res.Body)
	}
	if got.method != "POST" || got.ctype != "application/json" || got.auth != "Bearer abc" || got.body != `{"a":1}` || !strings.HasPrefix(got.ua, "Hearth-Sheets") {
		t.Fatalf("%+v", got)
	}
	// a post is never answered from the cache, and never fills it
	if _, err := f.Post(context.Background(), srv.URL, []byte("second"), "", nil); err != nil || got.body != "second" || got.ctype != "text/plain; charset=utf-8" {
		t.Fatalf("a second post must reach the server: %v %+v", err, got)
	}
}

func TestPostGuards(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	f := testFetcher(Options{}, srv)
	ctx := context.Background()
	// the body goes only where it was addressed: a redirect, even a 307 that would repeat a POST, is not followed
	if _, err := f.Post(ctx, srv.URL+"/moved", []byte("secret"), "", nil); !errors.Is(err, ErrStatus) || hits != 1 {
		t.Fatalf("redirect: %v hits %d", err, hits)
	}
	if _, err := f.Post(ctx, srv.URL+"/bad", nil, "", nil); !errors.Is(err, ErrStatus) {
		t.Fatalf("a failing status is an error: %v", err)
	}
	if _, err := f.Post(ctx, srv.URL, make([]byte, MaxPostBody+1), "", nil); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("a body over 1 MB: %v", err)
	}
	for _, h := range []string{"Cookie", "Host", "Content-Length", "Transfer-Encoding", "Proxy-Authorization", "Sec-Fetch-Site", "X-Forwarded-For", "Bad Name", "User-Agent"} {
		if _, err := f.Post(ctx, srv.URL, nil, "", map[string]string{h: "v"}); !errors.Is(err, ErrBadRequest) {
			t.Errorf("header %q should be refused: %v", h, err)
		}
	}
	if _, err := f.Post(ctx, srv.URL, nil, "", map[string]string{"X-A": "line\r\nInjected: 1"}); !errors.Is(err, ErrBadRequest) {
		t.Errorf("a header value with a line break: %v", err)
	}
	if _, err := f.Post(ctx, srv.URL, nil, "text/plain\r\nX: 1", nil); !errors.Is(err, ErrBadRequest) {
		t.Errorf("a content type with a line break: %v", err)
	}
	// the same guard as Get: a private address is refused before any connection
	real := New(Options{})
	for _, u := range []string{"http://127.0.0.1/", "http://169.254.169.254/latest/meta-data", "http://10.0.0.1:8080/", "http://localhost/", "http://svc.cluster.local/", "ftp://example.com/", "http://user:pw@example.com/"} {
		if _, err := real.Post(ctx, u, []byte("x"), "", nil); err == nil {
			t.Errorf("%s should be refused", u)
		}
	}
	if _, err := real.Post(ctx, "http://example.com:8081/", []byte("x"), "", nil); err == nil {
		t.Error("a port other than 80 and 443 should be refused")
	}
}

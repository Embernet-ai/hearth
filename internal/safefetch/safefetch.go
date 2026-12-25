// Package safefetch fetches an address a person typed into a sheet (IMAGE, and the IMPORT functions) from the server,
// without letting that person reach anything inside our network. The address is checked when the connection is made, not
// before: the check runs on the IP the socket is about to use, so a name that resolves to a private address, a name that
// changes its answer between the check and the connection, and a redirect to an internal address all end the same way.
package safefetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Errors a caller can tell apart.
var (
	ErrBlocked = errors.New("safefetch: that address is not allowed")
	ErrTooBig  = errors.New("safefetch: the answer is too large")
	ErrType    = errors.New("safefetch: that kind of file is not allowed")
	ErrBadURL  = errors.New("safefetch: not a web address")
	ErrTooMany = errors.New("safefetch: too many redirects")
	ErrStatus  = errors.New("safefetch: the site did not answer with a file")
)

var blockedNets = mustPrefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
	"192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "64:ff9b::/96", "100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
)

func mustPrefixes(s ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, p := range s {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// Blocked reports whether an address is one a sheet may never make the server connect to: loopback, private, link local
// (the cloud metadata address among them), the 100.64 Flux overlay, multicast, reserved and documentation ranges, and
// an IPv4 address written inside an IPv6 one.
func Blocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip.Is6() {
		// 6to4 and NAT64 forms carry an IPv4 address inside; judge that one
		b := ip.As16()
		if b[0] == 0x20 && b[1] == 0x02 {
			return Blocked(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
		}
		if ip.Is6() && netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
			return true
		}
	}
	for _, p := range blockedNets {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// Options set what a Fetcher accepts.
type Options struct {
	MaxBytes  int64         // largest answer; default 10 MB
	Timeout   time.Duration // the whole fetch, redirects included; default 15 s
	Types     []string      // allowed content types, "image/" style prefixes or full types; empty allows any text and data type
	Redirects int           // default 5
	CacheFor  time.Duration // how long an answer is kept; 0 keeps nothing
	CacheMax  int           // how many answers are kept; default 256
	// allow lets a test connect to its own loopback server; nothing outside tests sets it
	allow    func(netip.AddrPort) bool
	resolver *net.Resolver
}

// Result is a fetched file.
type Result struct {
	Body []byte
	Type string
	At   time.Time
}

// Fetcher fetches and remembers.
type Fetcher struct {
	o      Options
	client *http.Client
	mu     sync.Mutex
	cache  map[string]Result
	order  []string
}

// New makes a Fetcher.
func New(o Options) *Fetcher {
	if o.MaxBytes <= 0 {
		o.MaxBytes = 10 << 20
	}
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	if o.Redirects <= 0 {
		o.Redirects = 5
	}
	if o.CacheMax <= 0 {
		o.CacheMax = 256
	}
	f := &Fetcher{o: o, cache: map[string]Result{}}
	d := &net.Dialer{Timeout: 8 * time.Second, Resolver: o.resolver, Control: func(network, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return ErrBlocked
		}
		if o.allow != nil && o.allow(ap) {
			return nil
		}
		if Blocked(ap.Addr()) {
			return fmt.Errorf("%w: %s", ErrBlocked, ap.Addr())
		}
		if p := ap.Port(); p != 80 && p != 443 {
			return fmt.Errorf("%w: port %d", ErrBlocked, p)
		}
		return nil
	}}
	f.client = &http.Client{
		Transport: &http.Transport{Proxy: nil, DialContext: d.DialContext, TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 10 * time.Second, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > o.Redirects {
				return ErrTooMany
			}
			return f.check(r.URL)
		},
	}
	return f
}

func portOf(u *url.URL) uint16 {
	if p := u.Port(); p != "" {
		var n uint16
		for _, c := range p {
			n = n*10 + uint16(c-'0')
		}
		return n
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

// check refuses an address that is not a plain web address, before any connection: another scheme, a login in it, no host.
func (f *Fetcher) check(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.Hostname() == "" {
		return ErrBadURL
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && Blocked(ip) && !(f.o.allow != nil && f.o.allow(netip.AddrPortFrom(ip, portOf(u)))) {
		return fmt.Errorf("%w: %s", ErrBlocked, ip)
	}
	if f.o.allow != nil {
		return nil
	}
	if strings.EqualFold(u.Hostname(), "localhost") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".internal") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".local") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".svc") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".cluster.local") {
		return ErrBlocked
	}
	return nil
}

func (f *Fetcher) typeOK(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	if len(f.o.Types) == 0 {
		return strings.HasPrefix(ct, "text/") || ct == "application/json" || ct == "application/xml" || ct == "application/atom+xml" || ct == "application/rss+xml" || ct == "application/csv" || ct == "application/octet-stream" || ct == ""
	}
	for _, t := range f.o.Types {
		if ct == t || (strings.HasSuffix(t, "/") && strings.HasPrefix(ct, t)) {
			return true
		}
	}
	return false
}

// Get fetches an address.
func (f *Fetcher) Get(ctx context.Context, raw string) (Result, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Result{}, ErrBadURL
	}
	if err := f.check(u); err != nil {
		return Result{}, err
	}
	key := u.String()
	if f.o.CacheFor > 0 {
		f.mu.Lock()
		r, ok := f.cache[key]
		f.mu.Unlock()
		if ok && time.Since(r.At) < f.o.CacheFor {
			return r, nil
		}
	}
	req, err := http.NewRequest(http.MethodGet, key, nil)
	if err != nil {
		return Result{}, ErrBadURL
	}
	res, err := f.roundTrip(ctx, req, f.client)
	if err != nil {
		return Result{}, err
	}
	if f.o.CacheFor > 0 {
		f.mu.Lock()
		if _, ok := f.cache[key]; !ok {
			f.order = append(f.order, key)
			if len(f.order) > f.o.CacheMax {
				delete(f.cache, f.order[0])
				f.order = f.order[1:]
			}
		}
		f.cache[key] = res
		f.mu.Unlock()
	}
	return res, nil
}

// roundTrip sends a request through the guarded client and reads the answer under the same limits for every method: a success status, an allowed content
// type, the size cap and the time cap.
func (f *Fetcher) roundTrip(ctx context.Context, req *http.Request, client *http.Client) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, f.o.Timeout)
	defer cancel()
	req = req.WithContext(ctx)
	req.Header.Set("User-Agent", "Hearth-Sheets/1 (+fetch for a spreadsheet)")
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "*/*")
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && errors.Is(ue.Err, ErrBlocked) {
			return Result{}, ue.Err
		}
		if errors.Is(err, ErrBlocked) {
			return Result{}, ErrBlocked
		}
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 && client.CheckRedirect != nil && req.Method != http.MethodGet {
		return Result{}, fmt.Errorf("%w: %d redirect", ErrStatus, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Result{}, fmt.Errorf("%w: %d", ErrStatus, resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !f.typeOK(ct) {
		return Result{}, fmt.Errorf("%w: %s", ErrType, ct)
	}
	if resp.ContentLength > f.o.MaxBytes {
		return Result{}, ErrTooBig
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, f.o.MaxBytes+1))
	if err != nil {
		return Result{}, err
	}
	if int64(len(body)) > f.o.MaxBytes {
		return Result{}, ErrTooBig
	}
	return Result{Body: body, Type: ct, At: time.Now()}, nil
}

// MaxPostBody is the largest body a Post sends.
const MaxPostBody = 1 << 20

// ErrBadRequest is a Post the fetcher will not send: a body too large, a header that is not allowed.
var ErrBadRequest = errors.New("safefetch: that request is not allowed")

// headers a caller may not set: the ones that carry the person's session or change how the request is framed or routed.
var refusedHeaders = map[string]bool{"host": true, "cookie": true, "cookie2": true, "set-cookie": true, "content-length": true, "transfer-encoding": true, "connection": true, "upgrade": true,
	"te": true, "trailer": true, "expect": true, "user-agent": true, "x-forwarded-for": true, "x-forwarded-host": true, "x-real-ip": true, "forwarded": true}

var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)

// Post sends a body to an address and returns the answer, through the same guard as Get: no private addresses, only ports 80 and 443, the size and time
// caps. Nothing is cached, and a redirect is not followed, so the body goes only where it was addressed. The caller says which hosts a person allowed; this only
// keeps what is sent to the open web.
func (f *Fetcher) Post(ctx context.Context, raw string, body []byte, contentType string, headers map[string]string) (Result, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Result{}, ErrBadURL
	}
	if err := f.check(u); err != nil {
		return Result{}, err
	}
	if len(body) > MaxPostBody {
		return Result{}, fmt.Errorf("%w: a body is at most 1 MB", ErrBadRequest)
	}
	if len(headers) > 10 {
		return Result{}, fmt.Errorf("%w: at most 10 headers", ErrBadRequest)
	}
	req, err := http.NewRequest(http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return Result{}, ErrBadURL
	}
	for k, v := range headers {
		if !headerName.MatchString(k) || refusedHeaders[strings.ToLower(k)] || strings.HasPrefix(strings.ToLower(k), "proxy-") || strings.HasPrefix(strings.ToLower(k), "sec-") ||
			len(v) > 2048 || strings.ContainsAny(v, "\r\n\x00") {
			return Result{}, fmt.Errorf("%w: the header %q", ErrBadRequest, k)
		}
		req.Header.Set(k, v)
	}
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	if strings.ContainsAny(contentType, "\r\n\x00") || len(contentType) > 200 {
		return Result{}, fmt.Errorf("%w: the content type", ErrBadRequest)
	}
	req.Header.Set("Content-Type", contentType)
	nofollow := *f.client
	nofollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return f.roundTrip(ctx, req, &nofollow)
}

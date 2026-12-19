// Package fluxdial dials one Flux service with an enrolled Flux identity, so a call Hearth makes to a service that lives on another
// cluster (the private model in the house) rides the Flux overlay on TLS 443 and never needs a port opened anywhere. It is the same
// OpenZiti SDK dial the dashboard uses. With no identity file the caller keeps its plain network dial.
package fluxdial

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/openziti/sdk-golang/ziti"
)

// Dialer opens connections to a single named Flux service.
type Dialer struct {
	ztx     ziti.Context
	service string
}

// New loads the enrolled identity JSON at identityPath (what `ziti edge enroll` writes) and returns a dialer for service. An
// enrollment token (a JWT) in the file is refused with a plain message, because it has to be enrolled first.
func New(identityPath, service string) (*Dialer, error) {
	service = strings.TrimSpace(service)
	if service == "" {
		return nil, errors.New("fluxdial: the Flux service name is empty")
	}
	raw, err := os.ReadFile(identityPath)
	if err != nil {
		return nil, fmt.Errorf("fluxdial: read identity %s: %w", identityPath, err)
	}
	if err := checkIdentity(raw); err != nil {
		return nil, fmt.Errorf("fluxdial: %s: %w", identityPath, err)
	}
	cfg, err := ziti.NewConfigFromFile(identityPath)
	if err != nil {
		return nil, fmt.Errorf("fluxdial: load identity %s: %w", identityPath, err)
	}
	ztx, err := ziti.NewContext(cfg)
	if err != nil {
		return nil, fmt.Errorf("fluxdial: create context: %w", err)
	}
	return &Dialer{ztx: ztx, service: service}, nil
}

// checkIdentity says what a file is without printing any of it.
func checkIdentity(raw []byte) error {
	t := strings.TrimSpace(string(raw))
	switch {
	case t == "":
		return errors.New("the identity file is empty")
	case strings.HasPrefix(t, "{"):
		return nil
	case strings.Count(t, ".") == 2 && !strings.ContainsAny(t, " \n{}"):
		return errors.New("this is an enrollment token, not an enrolled identity: enroll it and store the identity JSON")
	default:
		return errors.New("this is not an enrolled identity JSON")
	}
}

// Service is the Flux service this dialer reaches.
func (d *Dialer) Service() string { return d.service }

// DialContext matches http.Transport.DialContext. The address the caller names is only the URL's host, which the service's own
// intercept answers to; the connection goes to the Flux service whatever the address says.
func (d *Dialer) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	opts := &ziti.DialOptions{ConnectTimeout: 15 * time.Second}
	conn, err := d.ztx.DialWithOptions(d.service, opts)
	if err != nil {
		return nil, fmt.Errorf("flux dial %s: %w", d.service, err)
	}
	return conn, nil
}

// Close releases the identity's sessions.
func (d *Dialer) Close() { d.ztx.Close() }

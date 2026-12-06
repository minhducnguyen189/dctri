// Package engine talks to the container engine (Docker or Podman) through
// its Docker-compatible API socket.
//
// Story 001 only checks reachability. Story 007 adds a Docker SDK client
// that also reports the engine type and version.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

// Status is whether the engine API answered.
type Status string

const (
	// Available means the socket exists and GET /_ping returned 200.
	Available Status = "available"
	// Unavailable means the socket is missing, unusable, or did not answer.
	Unavailable Status = "unavailable"
)

// DefaultTimeout bounds a single probe.
const DefaultTimeout = 2 * time.Second

// SocketProber pings a Docker-compatible API (Docker or Podman) over a unix socket.
type SocketProber struct {
	Path    string
	Timeout time.Duration
	client  *http.Client
}

// NewSocketProber returns a prober for the socket at path.
func NewSocketProber(path string) *SocketProber {
	p := &SocketProber{Path: path, Timeout: DefaultTimeout}
	p.client = &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", p.Path)
		},
		DisableKeepAlives: true,
	}}
	return p
}

// Probe stats the socket, then sends GET /_ping. When the status is
// Unavailable the error explains why. It never blocks past p.Timeout.
func (p *SocketProber) Probe(ctx context.Context) (Status, error) {
	fi, err := os.Stat(p.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Unavailable, fmt.Errorf("runtime socket not found at %s", p.Path)
	case err != nil:
		return Unavailable, fmt.Errorf("runtime socket %s: %w", p.Path, err)
	case fi.Mode()&os.ModeSocket == 0:
		return Unavailable, fmt.Errorf("runtime socket %s: not a socket", p.Path)
	}

	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/_ping", nil)
	if err != nil {
		return Unavailable, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return Unavailable, fmt.Errorf("runtime ping via %s: %w", p.Path, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode != http.StatusOK {
		return Unavailable, fmt.Errorf("runtime ping via %s: HTTP %d", p.Path, resp.StatusCode)
	}
	return Available, nil
}

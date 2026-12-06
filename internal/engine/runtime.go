// Package engine talks to the container engine (Docker or Podman) through
// its Docker-compatible API socket, using the Docker Engine Go SDK.
//
// Everything else in dctri uses the Runtime interface; SDK types and
// Podman-specific quirks stay inside this package.
package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
)

// Kind is the container engine behind the socket.
type Kind string

const (
	Docker Kind = "docker"
	Podman Kind = "podman"
)

// Info describes the connected engine.
type Info struct {
	Kind       Kind
	Version    string // engine version: Docker "27.3.1", Podman "5.2.0"
	APIVersion string // negotiated Docker API version, e.g. "1.47"
	Socket     string // socket path in use
}

// ErrUnavailable wraps every "can't reach the engine" failure.
var ErrUnavailable = errors.New("container runtime unavailable")

// Runtime is the engine API the rest of the app uses. Later stories add
// methods (list images and containers, pull, …) here.
type Runtime interface {
	Info(ctx context.Context) (Info, error)
}

// DefaultCandidates are tried in order when no socket is configured.
var DefaultCandidates = []string{"/var/run/docker.sock", "/run/podman/podman.sock", "/run/docker.sock"}

// DefaultTimeout bounds one connect/version round trip.
const DefaultTimeout = 2 * time.Second

// Client implements Runtime over a Docker-compatible unix socket.
type Client struct {
	sockets  []string // the configured socket, or DefaultCandidates
	explicit bool     // a socket was configured: never fall back
	timeout  time.Duration

	mu     sync.Mutex
	api    *client.Client // nil until connected, and reset to nil after a failure
	socket string

	statSocket func(path string) error // tests may replace it
}

// New returns a Client. socket == "" means auto-detect from DefaultCandidates.
func New(socket string) *Client {
	c := &Client{timeout: DefaultTimeout, statSocket: statSocket}
	if socket != "" {
		c.sockets, c.explicit = []string{socket}, true
	} else {
		c.sockets = append([]string(nil), DefaultCandidates...)
	}
	return c
}

// Info returns the connected engine. When nothing is connected it tries
// each socket in order. Any failure drops the connection, so the next call
// detects again: the engine can come back without restarting dctri.
func (c *Client) Info(ctx context.Context) (Info, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.api != nil {
		info, err := c.version(ctx, c.api, c.socket)
		if err == nil {
			return info, nil
		}
		c.drop()
		if c.explicit {
			return Info{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}

	var reasons []string
	for _, path := range c.sockets {
		if err := c.statSocket(path); err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		api, err := client.New(client.WithHost("unix://" + path))
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("runtime at %s: %v", path, err))
			continue
		}
		info, err := c.version(ctx, api, path)
		if err != nil {
			_ = api.Close()
			reasons = append(reasons, err.Error())
			continue
		}
		c.api, c.socket = api, path
		return info, nil
	}
	return Info{}, fmt.Errorf("%w: %s", ErrUnavailable, summarize(c.sockets, reasons))
}

// Close releases the SDK client.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drop()
	return nil
}

func (c *Client) drop() {
	if c.api != nil {
		_ = c.api.Close()
	}
	c.api, c.socket = nil, ""
}

func (c *Client) version(ctx context.Context, api *client.Client, path string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	v, err := api.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return Info{}, fmt.Errorf("runtime at %s: %w", path, err)
	}
	kind, version := detectKind(v.Components, v.Version)
	return Info{Kind: kind, Version: version, APIVersion: api.ClientVersion(), Socket: path}, nil
}

// detectKind tells Podman from Docker: Podman's Docker-compatible /version
// lists a component named "Podman Engine", whose version is the Podman
// release. Anything else is Docker, reported with the daemon version.
func detectKind(components []system.ComponentVersion, version string) (Kind, string) {
	for _, comp := range components {
		if strings.Contains(strings.ToLower(comp.Name), "podman") {
			v := comp.Version
			if v == "" {
				v = version
			}
			return Podman, v
		}
	}
	return Docker, version
}

func statSocket(path string) error {
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("runtime socket not found at %s", path)
	case err != nil:
		return fmt.Errorf("runtime socket %s: %w", path, err)
	case fi.Mode()&os.ModeSocket == 0:
		return fmt.Errorf("runtime socket %s: not a socket", path)
	}
	return nil
}

// summarize turns per-socket failures into one reason. With a single socket
// it is that socket's reason; when every candidate was simply missing it is
// one short line listing the paths tried.
func summarize(sockets, reasons []string) string {
	if len(reasons) == 1 {
		return reasons[0]
	}
	allMissing := true
	for _, r := range reasons {
		if !strings.HasPrefix(r, "runtime socket not found") {
			allMissing = false
			break
		}
	}
	if allMissing {
		return "no runtime socket found (tried " + strings.Join(sockets, ", ") + ")"
	}
	return strings.Join(reasons, "; ")
}

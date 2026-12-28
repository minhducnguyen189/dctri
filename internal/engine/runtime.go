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
	"net/url"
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
// methods here.
type Runtime interface {
	Info(ctx context.Context) (Info, error)
	ListImages(ctx context.Context) ([]Image, error)
	ListContainers(ctx context.Context) ([]Container, error)
	// ImageDetail takes the 64-character hex ID (no "sha256:") and returns
	// ErrImageNotFound when the engine has no such image.
	ImageDetail(ctx context.Context, id string) (ImageDetail, error)
	// RemoveImage takes the same ID form and never forces. Errors:
	// ErrImageNotFound, ErrImageInUse, *ActionError, ErrUnavailable.
	RemoveImage(ctx context.Context, id string) error
	// PruneImages removes every untagged image no container uses, as
	// `docker image prune` does. Errors: *ActionError, ErrUnavailable.
	PruneImages(ctx context.Context) (PruneResult, error)
	// PullImage pulls ref ("nginx:1.27.3"); failures the engine reports are
	// *PullError (story 017; story 020's Pull dialog runs it too).
	PullImage(ctx context.Context, ref string, progress func(PullProgress)) (PullResult, error)
	// LocalImageID returns the ID ("sha256:…") of the image ref names on the
	// host, or ok == false when the host has no such tag (story 020).
	LocalImageID(ctx context.Context, ref string) (id string, ok bool, err error)

	// Container actions (story 019; story 021 reuses them). id is the full
	// container ID. Each returns the container as inspected before the
	// action, also when the action fails, so callers can name it. Errors:
	// ErrContainerNotFound, ErrContainerRunning (remove only), *ActionError
	// for anything else the engine reports, ErrUnavailable when unreachable.
	StartContainer(ctx context.Context, id string) (ContainerRef, error)
	// StopContainer and RestartContainer use the container's own stop
	// timeout, or the engine's default (10 s).
	StopContainer(ctx context.Context, id string) (ContainerRef, error)
	RestartContainer(ctx context.Context, id string) (ContainerRef, error)
	// RemoveContainer refuses running, paused and restarting containers and
	// never removes volumes.
	RemoveContainer(ctx context.Context, id string) (ContainerRef, error)

	// Upgrades (story 021), used by internal/upgrade. Errors as above.
	UpgradeSource(ctx context.Context, id string) (UpgradeSource, error)
	PlanUpgrade(ctx context.Context, id, ref, imageID string) (*UpgradePlan, error)
	CreateFromPlan(ctx context.Context, p *UpgradePlan) (id string, err error)
	RenameContainer(ctx context.Context, id, name string) error
	ProbeContainer(ctx context.Context, idOrName string) (ContainerProbe, error)
	ContainerLogTail(ctx context.Context, id string, lines int) (string, error)
	ForceRemoveContainer(ctx context.Context, id string) error // never removes volumes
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
	// listTimeout overrides ListTimeout (tests); 0 means ListTimeout.
	listTimeout time.Duration
	// actionTimeout overrides ActionTimeout (tests); 0 means ActionTimeout.
	actionTimeout time.Duration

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
		if isCancelled(ctx) {
			return Info{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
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

// conn returns the connected SDK client, connecting (with detection) first
// when nothing is connected. fresh reports whether it just connected. c.mu is
// held only while connecting, never during the caller's request, so a slow
// list never blocks Info (and /api/health).
func (c *Client) conn(ctx context.Context) (api *client.Client, fresh bool, err error) {
	c.mu.Lock()
	api = c.api
	c.mu.Unlock()
	if api != nil {
		return api, false, nil
	}
	if _, err := c.Info(ctx); err != nil {
		return nil, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.api == nil { // dropped by a concurrent failure in between
		return nil, false, fmt.Errorf("%w: connection lost", ErrUnavailable)
	}
	return c.api, true, nil
}

// fail handles an error from a request made on api. A transport failure
// (dial, broken connection, timeout) drops api if it is still the current
// connection, so the next call detects again, and comes back wrapped in
// ErrUnavailable. An error the engine answered with (an HTTP error status or
// a body that doesn't decode) is returned unchanged and keeps the connection.
// So does a caller that went away (ctx): that says nothing about the engine.
func (c *Client) fail(ctx context.Context, api *client.Client, err error) error {
	if !isTransport(err) {
		return err
	}
	if !isCancelled(ctx) {
		c.mu.Lock()
		if c.api == api {
			c.drop()
		}
		c.mu.Unlock()
	}
	return fmt.Errorf("%w: %v", ErrUnavailable, err)
}

// isTransport reports whether err means the engine couldn't be reached, as
// opposed to the engine answering with an error.
func isTransport(err error) bool {
	var urlErr *url.Error
	return client.IsErrConnectionFailed(err) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &urlErr)
}

// isCancelled reports whether the caller gave up, as opposed to a timeout.
func isCancelled(ctx context.Context) bool { return errors.Is(ctx.Err(), context.Canceled) }

func isUnavailable(err error) bool { return errors.Is(err, ErrUnavailable) }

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

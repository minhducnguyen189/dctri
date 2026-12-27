package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/system"
)

const (
	dockerVersionJSON = `{"Platform":{"Name":"Docker Engine - Community"},"Components":[{"Name":"Engine","Version":"27.3.1"}],"Version":"27.3.1","ApiVersion":"1.47","MinAPIVersion":"1.24","Os":"linux","Arch":"amd64"}`
	podmanVersionJSON = `{"Platform":{"Name":"linux/amd64/fedora-41"},"Components":[{"Name":"Podman Engine","Version":"5.2.0"}],"Version":"5.2.0","ApiVersion":"1.41","MinAPIVersion":"1.24","Os":"linux","Arch":"amd64"}`
)

// shortTempDir returns a directory short enough for unix socket paths
// (about 108 bytes), which t.TempDir() can exceed.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "dctri")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// fakeEngine serves a Docker-compatible /_ping and /version on a unix socket.
type fakeEngine struct {
	srv  *httptest.Server
	path string
}

func startFakeEngine(t *testing.T, path, versionJSON, apiVersion string, delay time.Duration) *fakeEngine {
	t.Helper()
	return startFakeEngineRoutes(t, path, versionJSON, apiVersion, delay, nil)
}

// startFakeEngineRoutes is startFakeEngine with extra handlers, keyed by path
// suffix (e.g. "/images/json"). They're not delayed.
func startFakeEngineRoutes(t *testing.T, path, versionJSON, apiVersion string, delay time.Duration, routes map[string]http.HandlerFunc) *fakeEngine {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for suffix, route := range routes {
			if strings.HasSuffix(r.URL.Path, suffix) {
				w.Header().Set("API-Version", apiVersion)
				route(w, r)
				return
			}
		}
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("API-Version", apiVersion)
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			_, _ = w.Write([]byte("OK"))
		case strings.HasSuffix(r.URL.Path, "/version"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(versionJSON))
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewUnstartedServer(h)
	srv.Listener = ln
	srv.Start()
	f := &fakeEngine{srv: srv, path: path}
	t.Cleanup(f.Close)
	return f
}

func (f *fakeEngine) Close() {
	f.srv.Close()
	_ = os.Remove(f.path)
}

func newTestClient(socket string, candidates ...string) *Client {
	c := New(socket)
	if socket == "" {
		c.sockets = candidates
	}
	c.timeout = 500 * time.Millisecond
	return c
}

func TestInfo_Docker(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	startFakeEngine(t, path, dockerVersionJSON, "1.47", 0)
	c := newTestClient(path)
	defer c.Close()

	info, err := c.Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	want := Info{Kind: Docker, Version: "27.3.1", APIVersion: "1.47", Socket: path}
	if info != want {
		t.Errorf("Info = %+v, want %+v", info, want)
	}
}

func TestInfo_Podman(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "podman.sock")
	startFakeEngine(t, path, podmanVersionJSON, "1.41", 0)
	c := newTestClient(path)
	defer c.Close()

	info, err := c.Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.Kind != Podman || info.Version != "5.2.0" || info.APIVersion != "1.41" {
		t.Errorf("Info = %+v, want podman 5.2.0 over API 1.41", info)
	}
}

func TestInfo_ExplicitSocketNoFallback(t *testing.T) {
	dir := shortTempDir(t)
	live := filepath.Join(dir, "live.sock")
	startFakeEngine(t, live, dockerVersionJSON, "1.47", 0)
	missing := filepath.Join(dir, "missing.sock")

	c := newTestClient(missing)
	defer c.Close()
	_, err := c.Info(context.Background())
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if !strings.Contains(err.Error(), "runtime socket not found at "+missing) {
		t.Errorf("err = %q, want the missing path", err)
	}
}

func TestInfo_AutoDetectOrder(t *testing.T) {
	dir := shortTempDir(t)
	missing := filepath.Join(dir, "missing.sock")
	notSocket := filepath.Join(dir, "dir.sock")
	if err := os.Mkdir(notSocket, 0o755); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(dir, "live.sock")
	startFakeEngine(t, live, podmanVersionJSON, "1.41", 0)

	c := newTestClient("", missing, notSocket, live)
	defer c.Close()
	info, err := c.Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.Socket != live || info.Kind != Podman {
		t.Errorf("Info = %+v, want podman on %s", info, live)
	}
}

func TestInfo_AutoDetectNothingFound(t *testing.T) {
	dir := shortTempDir(t)
	a, b := filepath.Join(dir, "a.sock"), filepath.Join(dir, "b.sock")
	c := newTestClient("", a, b)
	defer c.Close()

	_, err := c.Info(context.Background())
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	want := "no runtime socket found (tried " + a + ", " + b + ")"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
}

func TestInfo_Reconnects(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	f := startFakeEngine(t, path, dockerVersionJSON, "1.47", 0)
	c := newTestClient(path)
	defer c.Close()

	if _, err := c.Info(context.Background()); err != nil {
		t.Fatalf("first Info: %v", err)
	}
	f.Close()
	if _, err := c.Info(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Info after stop: err = %v, want ErrUnavailable", err)
	}
	startFakeEngine(t, path, podmanVersionJSON, "1.41", 0)
	info, err := c.Info(context.Background())
	if err != nil {
		t.Fatalf("Info after restart: %v", err)
	}
	if info.Kind != Podman {
		t.Errorf("Kind = %s, want podman (detected again after reconnecting)", info.Kind)
	}
}

func TestInfo_Timeout(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "slow.sock")
	startFakeEngine(t, path, dockerVersionJSON, "1.47", 5*time.Second)
	c := newTestClient(path)
	c.timeout = 200 * time.Millisecond
	defer c.Close()

	start := time.Now()
	_, err := c.Info(context.Background())
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Info took %v, want about the 200ms timeout", d)
	}
}

func TestDetectKind(t *testing.T) {
	tests := []struct {
		name        string
		components  string
		version     string
		wantKind    Kind
		wantVersion string
	}{
		{"docker", `[{"Name":"Engine","Version":"27.3.1"},{"Name":"containerd","Version":"1.7.22"}]`, "27.3.1", Docker, "27.3.1"},
		{"podman", `[{"Name":"Podman Engine","Version":"5.2.0"}]`, "5.2.0", Podman, "5.2.0"},
		{"podman lowercase", `[{"Name":"podman engine","Version":"4.9.4"}]`, "4.9.4", Podman, "4.9.4"},
		{"podman without component version", `[{"Name":"Podman Engine"}]`, "5.0.0", Podman, "5.0.0"},
		{"no components", `[]`, "24.0.0", Docker, "24.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var comps []system.ComponentVersion
			if err := json.Unmarshal([]byte(tt.components), &comps); err != nil {
				t.Fatal(err)
			}
			kind, version := detectKind(comps, tt.version)
			if kind != tt.wantKind || version != tt.wantVersion {
				t.Errorf("detectKind = %s %s, want %s %s", kind, version, tt.wantKind, tt.wantVersion)
			}
		})
	}
}

// A caller that goes away says nothing about the engine: the connection other
// requests use must stay.
func TestCancelledCallerKeepsConnection(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	started := make(chan struct{}, 1)
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, map[string]http.HandlerFunc{
		"/images/json": func(_ http.ResponseWriter, r *http.Request) {
			started <- struct{}{}
			<-r.Context().Done()
		},
	})
	c := newTestClient(path)
	defer c.Close()
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := c.api

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Info(gone); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Info with a cancelled context = %v", err)
	}
	if c.api != before {
		t.Error("a cancelled Info dropped the connection")
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	if _, err := c.ListImages(ctx); err == nil {
		t.Error("cancelled ListImages succeeded")
	}
	if c.api == nil {
		t.Error("a cancelled ListImages dropped the connection")
	}
}

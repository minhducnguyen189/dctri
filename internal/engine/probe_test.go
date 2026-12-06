package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// serveUnix starts an HTTP server on a unix socket and returns its path.
func serveUnix(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	// Short dir: unix socket paths are limited to ~108 bytes.
	dir, err := os.MkdirTemp("", "dctri")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return path
}

func TestSocketProber_MissingPathIsUnavailable(t *testing.T) {
	p := NewSocketProber(filepath.Join(t.TempDir(), "nope.sock"))
	if s, err := p.Probe(context.Background()); s != Unavailable || err == nil {
		t.Fatalf("got %s, %v", s, err)
	}
}

func TestSocketProber_NonSocketIsUnavailable(t *testing.T) {
	// Docker creates a directory when a bind-mounted host socket is missing.
	p := NewSocketProber(t.TempDir())
	s, err := p.Probe(context.Background())
	if s != Unavailable || err == nil {
		t.Fatalf("got %s, %v", s, err)
	}
}

func TestSocketProber_PingOKIsAvailable(t *testing.T) {
	path := serveUnix(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_ping" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("OK"))
	})
	if s, err := NewSocketProber(path).Probe(context.Background()); s != Available || err != nil {
		t.Fatalf("got %s, %v", s, err)
	}
}

func TestSocketProber_PingNon200IsUnavailable(t *testing.T) {
	path := serveUnix(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	if s, err := NewSocketProber(path).Probe(context.Background()); s != Unavailable || err == nil {
		t.Fatalf("got %s, %v", s, err)
	}
}

func TestSocketProber_TimeoutIsUnavailable(t *testing.T) {
	release := make(chan struct{})
	path := serveUnix(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)

	p := NewSocketProber(path)
	p.Timeout = 50 * time.Millisecond
	start := time.Now()
	s, err := p.Probe(context.Background())
	if s != Unavailable || err == nil {
		t.Fatalf("got %s, %v", s, err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("probe took %s, timeout not honoured", d)
	}
}

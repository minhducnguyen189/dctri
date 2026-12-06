package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHealthcheck_ExitCodes(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer ok.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer down.Close()
	refused := httptest.NewServer(http.NotFoundHandler())
	refusedURL := refused.URL
	refused.Close()

	for name, tc := range map[string]struct {
		url  string
		want int
	}{
		"200 is healthy":       {ok.URL, 0},
		"503 is unhealthy":     {down.URL, 1},
		"refused is unhealthy": {refusedURL, 1},
	} {
		t.Run(name, func(t *testing.T) {
			if got := healthcheck(tc.url, time.Second, io.Discard); got != tc.want {
				t.Fatalf("exit = %d, want %d", got, tc.want)
			}
		})
	}
}

type countingCleaner struct{ sessions, prunes atomic.Int32 }

func (c *countingCleaner) DeleteExpired(context.Context) (int64, error) {
	c.sessions.Add(1)
	return 0, nil
}
func (c *countingCleaner) Prune(context.Context) (int64, error) { c.prunes.Add(1); return 0, nil }

func TestCleanupLoopRunsAtStartAndStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := &countingCleaner{}
	done := make(chan struct{})
	go func() {
		cleanupLoop(ctx, 10*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)), c, c)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for c.sessions.Load() < 2 || c.prunes.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("cleanup ran %d/%d times, want at least 2", c.sessions.Load(), c.prunes.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cleanupLoop did not stop after cancel")
	}
}

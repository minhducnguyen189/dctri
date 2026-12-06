package main

import (
	"io"
	"net/http"
	"net/http/httptest"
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

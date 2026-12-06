// Package httpapi wires the HTTP routes: the JSON API under /api and the
// embedded single-page app for everything else.
package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

// EngineProber reports whether the container engine API is reachable.
// *engine.SocketProber implements it; tests use a fake.
type EngineProber interface {
	Probe(ctx context.Context) (engine.Status, error)
}

// Deps are the collaborators the handlers need.
type Deps struct {
	DB           *sql.DB
	Engine       EngineProber
	Users        UserStore
	Sessions     SessionStore
	CookieSecure auth.CookieSecureMode
	Version      string
	SPA          http.Handler
	Logger       *slog.Logger
}

// NewServer returns the root handler.
func NewServer(d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/health", &healthHandler{deps: d})
	setup := &setupHandler{deps: d}
	mux.HandleFunc("GET /api/setup", setup.status)
	mux.HandleFunc("POST /api/setup", setup.create)
	// Unknown API paths get JSON 404, never the SPA's index.html.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	if d.SPA != nil {
		mux.Handle("/", d.SPA)
	}
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

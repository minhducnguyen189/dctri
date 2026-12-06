package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

type fakeProber struct {
	status engine.Status
	err    error
}

func (f fakeProber) Probe(context.Context) (engine.Status, error) { return f.status, f.err }

func newTestServer(t *testing.T, p EngineProber, closeDB bool) http.Handler {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "dctri.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if closeDB {
		conn.Close()
	}
	spa := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "spa") })
	return NewServer(Deps{
		DB: conn, Engine: p, Version: "1.2.3", SPA: spa,
		Users: &auth.UserStore{DB: conn}, Sessions: &auth.SessionStore{DB: conn}, CookieSecure: auth.SecureAuto,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func getHealth(t *testing.T, h http.Handler) (*httptest.ResponseRecorder, Health) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	var body Health
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return rec, body
}

func TestHealth_RuntimeUnavailableStill200(t *testing.T) {
	h := newTestServer(t, fakeProber{engine.Unavailable, errors.New("runtime socket not found")}, false)
	rec, body := getHealth(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	want := Health{Status: "ok", Version: "1.2.3", DB: "ok", Runtime: "unavailable"}
	if body != want {
		t.Fatalf("body = %+v, want %+v", body, want)
	}
}

func TestHealth_RuntimeAvailable(t *testing.T) {
	rec, body := getHealth(t, newTestServer(t, fakeProber{status: engine.Available}, false))
	if rec.Code != http.StatusOK || body.Runtime != "available" || body.DB != "ok" {
		t.Fatalf("code=%d body=%+v", rec.Code, body)
	}
}

func TestHealth_DBErrorReturns503(t *testing.T) {
	rec, body := getHealth(t, newTestServer(t, fakeProber{status: engine.Available}, true))
	if rec.Code != http.StatusServiceUnavailable || body.Status != "error" || body.DB != "error" {
		t.Fatalf("code=%d body=%+v", rec.Code, body)
	}
}

func TestHealth_NoStoreHeader(t *testing.T) {
	rec, _ := getHealth(t, newTestServer(t, fakeProber{status: engine.Available}, false))
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestAPI_UnknownPathIs404JSON(t *testing.T) {
	h := newTestServer(t, fakeProber{status: engine.Available}, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nope", nil))
	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("code=%d ct=%q body=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestNonAPIPathGoesToSPA(t *testing.T) {
	h := newTestServer(t, fakeProber{status: engine.Available}, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if rec.Body.String() != "spa" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

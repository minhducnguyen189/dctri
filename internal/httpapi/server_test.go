package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

type fakeRuntime struct {
	info    engine.Info
	err     error
	images  []engine.Image
	listErr error // ListImages error; falls back to err

	containers []engine.Container
	ctrErr     error // ListContainers error; falls back to err
	detail     engine.ImageDetail
	detailErr  error   // ImageDetail error; falls back to err
	detailID   *string // when set, records the id ImageDetail was called with

	removeErr  error // RemoveImage error
	pruned     engine.PruneResult
	pruneErr   error
	imageCalls *[]string // when set, records "remove <id>" and "prune"

	actRef   engine.ContainerRef // what the container actions return
	actErr   error               // container action error
	actCalls *[]string           // when set, records "start <id>", "remove <id>", …
}

func (f fakeRuntime) act(name, id string) (engine.ContainerRef, error) {
	if f.actCalls != nil {
		*f.actCalls = append(*f.actCalls, name+" "+id)
	}
	return f.actRef, f.actErr
}

func (f fakeRuntime) StartContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	return f.act("start", id)
}

func (f fakeRuntime) StopContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	return f.act("stop", id)
}

func (f fakeRuntime) RestartContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	return f.act("restart", id)
}

func (f fakeRuntime) RemoveContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	return f.act("remove", id)
}

func (f fakeRuntime) RemoveImage(_ context.Context, id string) error {
	if f.imageCalls != nil {
		*f.imageCalls = append(*f.imageCalls, "remove "+id)
	}
	return f.removeErr
}

func (f fakeRuntime) PruneImages(context.Context) (engine.PruneResult, error) {
	if f.imageCalls != nil {
		*f.imageCalls = append(*f.imageCalls, "prune")
	}
	return f.pruned, f.pruneErr
}

func (f fakeRuntime) Info(context.Context) (engine.Info, error) { return f.info, f.err }

func (f fakeRuntime) ListImages(context.Context) ([]engine.Image, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.images, nil
}

func (f fakeRuntime) ListContainers(context.Context) ([]engine.Container, error) {
	if f.ctrErr != nil {
		return nil, f.ctrErr
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.containers, nil
}

// PullImage isn't used by any handler; evaluations reach the engine through
// the evaluate service (story 017).
func (f fakeRuntime) PullImage(context.Context, string, func(engine.PullProgress)) (engine.PullResult, error) {
	return engine.PullResult{}, errors.New("fakeRuntime: no pulls")
}

func (f fakeRuntime) LocalImageID(context.Context, string) (string, bool, error) {
	return "", false, nil
}

// Upgrades reach the engine through the upgrade service (story 021), which
// the handler tests replace.
func (f fakeRuntime) UpgradeSource(context.Context, string) (engine.UpgradeSource, error) {
	return engine.UpgradeSource{}, errNoUpgrades
}

func (f fakeRuntime) PlanUpgrade(context.Context, string, string, string) (*engine.UpgradePlan, error) {
	return nil, errNoUpgrades
}

func (f fakeRuntime) CreateFromPlan(context.Context, *engine.UpgradePlan) (string, error) {
	return "", errNoUpgrades
}

func (f fakeRuntime) RenameContainer(context.Context, string, string) error { return errNoUpgrades }

func (f fakeRuntime) ProbeContainer(context.Context, string) (engine.ContainerProbe, error) {
	return engine.ContainerProbe{}, errNoUpgrades
}

func (f fakeRuntime) ContainerLogTail(context.Context, string, int) (string, error) {
	return "", errNoUpgrades
}

func (f fakeRuntime) ForceRemoveContainer(context.Context, string) error { return errNoUpgrades }

var errNoUpgrades = errors.New("fakeRuntime: no upgrades")

func (f fakeRuntime) ImageDetail(_ context.Context, id string) (engine.ImageDetail, error) {
	if f.detailID != nil {
		*f.detailID = id
	}
	if f.detailErr != nil {
		return engine.ImageDetail{}, f.detailErr
	}
	if f.err != nil {
		return engine.ImageDetail{}, f.err
	}
	return f.detail, nil
}

var (
	dockerInfo  = engine.Info{Kind: engine.Docker, Version: "27.3.1", APIVersion: "1.47", Socket: "/var/run/docker.sock"}
	podmanInfo  = engine.Info{Kind: engine.Podman, Version: "5.2.0", APIVersion: "1.41", Socket: "/run/podman/podman.sock"}
	noRuntime   = fakeRuntime{err: fmt.Errorf("%w: runtime socket not found at /var/run/docker.sock", engine.ErrUnavailable)}
	dockerReady = fakeRuntime{info: dockerInfo}
)

func newTestServer(t *testing.T, p engine.Runtime, closeDB bool) http.Handler {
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
		Users: &auth.UserStore{DB: conn}, Sessions: &auth.SessionStore{DB: conn}, Limiter: &auth.LoginLimiter{DB: conn},
		CookieSecure: auth.SecureAuto,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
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
	h := newTestServer(t, noRuntime, false)
	rec, body := getHealth(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	want := Health{Status: "ok", Version: "1.2.3", DB: "ok", Runtime: "unavailable", RuntimeVersion: ""}
	if body != want {
		t.Fatalf("body = %+v, want %+v", body, want)
	}
}

func TestHealth_RuntimeDocker(t *testing.T) {
	rec, body := getHealth(t, newTestServer(t, dockerReady, false))
	want := Health{Status: "ok", Version: "1.2.3", DB: "ok", Runtime: "docker", RuntimeVersion: "27.3.1"}
	if rec.Code != http.StatusOK || body != want {
		t.Fatalf("code=%d body=%+v, want %+v", rec.Code, body, want)
	}
}

func TestHealth_RuntimePodman(t *testing.T) {
	rec, body := getHealth(t, newTestServer(t, fakeRuntime{info: podmanInfo}, false))
	if rec.Code != http.StatusOK || body.Runtime != "podman" || body.RuntimeVersion != "5.2.0" {
		t.Fatalf("code=%d body=%+v", rec.Code, body)
	}
}

func TestHealth_RuntimeFieldsInJSON(t *testing.T) {
	h := newTestServer(t, noRuntime, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if v, ok := raw["runtimeVersion"]; !ok || v != "" {
		t.Errorf("runtimeVersion = %v (present %v), want \"\"", v, ok)
	}
}

func TestHealth_DBErrorReturns503(t *testing.T) {
	rec, body := getHealth(t, newTestServer(t, dockerReady, true))
	if rec.Code != http.StatusServiceUnavailable || body.Status != "error" || body.DB != "error" || body.Runtime != "docker" {
		t.Fatalf("code=%d body=%+v", rec.Code, body)
	}
}

func TestHealth_NoStoreHeader(t *testing.T) {
	rec, _ := getHealth(t, newTestServer(t, dockerReady, false))
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestNonAPIPathGoesToSPA(t *testing.T) {
	h := newTestServer(t, dockerReady, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if rec.Body.String() != "spa" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/selfupdate"
)

type fakeSelfUpdates struct {
	info selfupdate.Info
	err  error
	by   []string

	checks   int
	checkErr error
}

func (f *fakeSelfUpdates) Check(context.Context) error {
	f.checks++
	return f.checkErr
}

func (f *fakeSelfUpdates) Status(context.Context) selfupdate.Info { return f.info }

func (f *fakeSelfUpdates) Start(_ context.Context, _, username string) error {
	f.by = append(f.by, username)
	return f.err
}

func newSelfUpdateServer(t *testing.T, f *fakeSelfUpdates) (e *authEnv, admin, user string) {
	t.Helper()
	e = newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) { d.SelfUpdates = f })
	user = e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	return e, e.adminToken(t), user
}

func TestSelfUpdate_Get(t *testing.T) {
	f := &fakeSelfUpdates{info: selfupdate.Info{
		Current: "1.1.0", Latest: "1.2.0", Progress: engine.PullProgress{Current: 5, Total: 10},
		Update: &selfupdate.State{ID: "u1", To: "1.2.0", Status: selfupdate.StatusRolledBack, Step: selfupdate.StepWaiting, Error: "boom", LogTail: "secret"},
	}}
	e, admin, user := newSelfUpdateServer(t, f)

	rec := e.do(http.MethodGet, "/api/update", "", withCookie(admin))
	wantBody(t, rec.Body.String(), `"current":"1.1.0"`, `"latest":"1.2.0"`, `"releaseUrl":"https://github.com/minhducnguyen189/dctri/releases/tag/v1.2.0"`,
		`"canUpdate":true,"reason":""`, `"status":"rolled_back","step":"waiting","progress":{"current":5,"total":10}`, `"error":"boom"`, `"logTail":"secret"`)

	rec = e.do(http.MethodGet, "/api/update", "", withCookie(user))
	wantBody(t, rec.Body.String(), `"latest":"1.2.0"`, `"canUpdate":false,"reason":""`, `"error":"","rollbackError":"","logTail":""`)

	f.info = selfupdate.Info{Current: "1.2.0"}
	rec = e.do(http.MethodGet, "/api/update", "", withCookie(admin))
	if got := strings.TrimSpace(rec.Body.String()); got != `{"current":"1.2.0","currentReleaseUrl":"https://github.com/minhducnguyen189/dctri/releases/tag/v1.2.0","checkedAt":null,"latest":null,"releaseUrl":"","canUpdate":false,"reason":"","update":null}` {
		t.Errorf("body = %s", got)
	}
	f.info = selfupdate.Info{Current: "dev"}
	rec = e.do(http.MethodGet, "/api/update", "", withCookie(admin))
	wantBody(t, rec.Body.String(), `"current":"dev","currentReleaseUrl":""`)
	if rec := e.do(http.MethodGet, "/api/update", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", rec.Code)
	}
}

func TestSelfUpdate_Start(t *testing.T) {
	f := &fakeSelfUpdates{info: selfupdate.Info{Current: "1.1.0", Latest: "1.2.0"}}
	e, admin, user := newSelfUpdateServer(t, f)
	if rec := e.do(http.MethodPost, "/api/update", "", withCookie(user)); rec.Code != http.StatusForbidden || len(f.by) != 0 {
		t.Fatalf("other user: %d, started by %v", rec.Code, f.by)
	}
	if rec := e.do(http.MethodPost, "/api/update", "", withCookie(admin)); rec.Code != http.StatusAccepted || len(f.by) != 1 || f.by[0] != adminName {
		t.Fatalf("admin: %d, started by %v", rec.Code, f.by)
	}
	for want, tc := range map[string]struct {
		err  error
		code int
	}{
		`{"error":"no_update"}`:                       {selfupdate.ErrNoUpdate, 409},
		`{"error":"update_running"}`:                  {selfupdate.ErrRunning, 409},
		`{"error":"cannot_update","reason":"pinned"}`: {&selfupdate.CannotError{Reason: "pinned"}, 409},
		`{"error":"evaluation_running"}`:              {&selfupdate.BusyError{What: "evaluation"}, 409},
		`{"error":"internal"}`:                        {errors.New("disk"), 500},
	} {
		f.err = tc.err
		rec := e.do(http.MethodPost, "/api/update", "", withCookie(admin))
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != tc.code || got != want {
			t.Errorf("%v: %d %s, want %d %s", tc.err, rec.Code, got, tc.code, want)
		}
	}
}

func TestSelfUpdate_Check(t *testing.T) {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.FixedZone("", 3600))
	f := &fakeSelfUpdates{info: selfupdate.Info{Current: "1.1.0", Latest: "1.2.0", CheckedAt: at}}
	e, admin, user := newSelfUpdateServer(t, f)
	const path = "/api/update/check"
	if rec := e.do(http.MethodPost, path, "", withCookie(user)); rec.Code != http.StatusForbidden || f.checks != 0 {
		t.Fatalf("other user: %d, %d checks", rec.Code, f.checks)
	}
	rec := e.do(http.MethodPost, path, "", withCookie(admin))
	if rec.Code != http.StatusOK || f.checks != 1 {
		t.Fatalf("admin: %d, %d checks", rec.Code, f.checks)
	}
	wantBody(t, rec.Body.String(), `"latest":"1.2.0"`, `"checkedAt":"2026-12-30T09:00:00Z"`)

	for want, tc := range map[string]struct {
		err  error
		code int
	}{
		`{"error":"not_a_release"}`: {selfupdate.ErrNotRelease, 409},
		`{"error":"check_failed"}`:  {errors.New("offline"), 502},
	} {
		f.checkErr = tc.err
		rec := e.do(http.MethodPost, path, "", withCookie(admin))
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != tc.code || got != want {
			t.Errorf("%v: %d %s, want %d %s", tc.err, rec.Code, got, tc.code, want)
		}
	}
}

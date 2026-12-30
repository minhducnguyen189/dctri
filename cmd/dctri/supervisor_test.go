package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/backup"
	"github.com/minhducnguyen189/dctri/internal/config"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/httpapi"
)

// host is a running dctri on its own data directory.
type host struct {
	t      *testing.T
	sup    *supervisor
	cookie *http.Cookie
	cancel context.CancelFunc
}

func newHost(t *testing.T) *host {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	sup := newSupervisor(ctx, config.Config{
		DataDir: dir, TrivyCacheDir: filepath.Join(dir, "trivy"), RuntimeSocket: filepath.Join(dir, "no.sock"),
		CookieSecure: "auto", Timezone: time.UTC, ScanTimeout: time.Minute,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	sup.drainFor = 100 * time.Millisecond
	if err := sup.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = sup.shutdown(context.Background()) })
	return &host{t: t, sup: sup, cancel: cancel}
}

func (h *host) do(method, path, contentType string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	if h.cookie != nil {
		r.AddCookie(h.cookie)
	}
	rec := httptest.NewRecorder()
	h.sup.gate.ServeHTTP(rec, r)
	return rec
}

func (h *host) want(rec *httptest.ResponseRecorder, code int, contains string) {
	h.t.Helper()
	if rec.Code != code || !strings.Contains(rec.Body.String(), contains) {
		h.t.Fatalf("got %d %s, want %d %q", rec.Code, rec.Body, code, contains)
	}
}

const password = "twelve chars"

func credentials(user string) []byte {
	return []byte(`{"username":"` + user + `","password":"` + password + `"}`)
}

// setUp creates the admin and keeps the session.
func (h *host) setUp(admin string) *host {
	h.t.Helper()
	rec := h.do("POST", "/api/setup", "application/json",
		[]byte(`{"username":"`+admin+`","password":"`+password+`","passwordConfirm":"`+password+`"}`))
	h.want(rec, http.StatusCreated, admin)
	h.cookie = rec.Result().Cookies()[0]
	return h
}

func (h *host) exec(query string, args ...any) {
	h.t.Helper()
	if _, err := h.sup.app.conn.Exec(query, args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *host) backup() []byte {
	h.t.Helper()
	rec := h.do("POST", "/api/backup", "", nil)
	h.want(rec, http.StatusOK, "")
	return rec.Body.Bytes()
}

// stage uploads a backup to base and returns the path that applies it.
func (h *host) stage(base string, archive []byte) string {
	h.t.Helper()
	rec := h.do("POST", base, "application/gzip", archive)
	h.want(rec, http.StatusOK, `"appVersion"`)
	var s httpapi.StagedJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		h.t.Fatal(err)
	}
	return base + "/" + s.ID
}

// clean fails if a restore left files in the data directory.
func (h *host) clean() {
	h.t.Helper()
	for _, pattern := range []string{"tmp-*", "*" + db.PreviousSuffix} {
		if left, _ := filepath.Glob(filepath.Join(h.sup.cfg.DataDir, pattern)); len(left) != 0 {
			h.t.Errorf("left behind: %v", left)
		}
	}
}

// AC 1
func TestApply_ReplacesDataAndEndsSessions(t *testing.T) {
	archive := newHost(t).setUp("alice").backup()
	h := newHost(t).setUp("bob")

	rec := h.do("POST", h.stage("/api/restore", archive), "", nil)
	h.want(rec, http.StatusNoContent, "")
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Errorf("cookies = %v, want the session cookie cleared", c)
	}
	h.want(h.do("GET", "/api/session", "", nil), http.StatusUnauthorized, "")
	h.want(h.do("POST", "/api/login", "application/json", credentials("bob")), http.StatusUnauthorized, "")
	h.want(h.do("POST", "/api/login", "application/json", credentials("alice")), http.StatusOK, "alice")
	h.clean()
}

// AC 5
func TestApply_FreshInstall(t *testing.T) {
	archive := newHost(t).setUp("alice").backup()
	h := newHost(t)
	h.want(h.do("POST", h.stage("/api/setup/restore", archive), "", nil), http.StatusNoContent, "")
	h.want(h.do("GET", "/api/setup", "", nil), http.StatusOK, `"required":false`)
	h.want(h.do("POST", "/api/login", "application/json", credentials("alice")), http.StatusOK, "alice")
	h.want(h.do("POST", "/api/setup/restore", "application/gzip", archive), http.StatusConflict, "already_set_up")
	h.clean()
}

// AC 4: whatever step fails, the previous data and its sessions are back.
func TestApply_FailureKeepsPreviousData(t *testing.T) {
	boom := errors.New("boom")
	for name, sabotage := range map[string]func(*host){
		"stop": func(h *host) { h.sup.app.runtime = failingCloser{boom} },
		"database still in use": func(h *host) {
			// A second connection keeps the write-ahead log open.
			conn, err := db.Open(context.Background(), h.sup.cfg.DBPath())
			if err != nil {
				h.t.Fatal(err)
			}
			h.t.Cleanup(func() { conn.Close() })
			if _, err := conn.Exec(`UPDATE app_meta SET value = value`); err != nil {
				h.t.Fatal(err)
			}
		},
		"replace": func(h *host) {
			h.sup.replace = func(string, string) (*db.Replacement, error) { return nil, boom }
		},
		"start on the new data": func(h *host) {
			var calls atomic.Int32
			h.sup.startApp = func(ctx context.Context, cfg config.Config, l *slog.Logger, r controls) (*app, error) {
				if calls.Add(1) == 1 {
					return nil, boom
				}
				return startApp(ctx, cfg, l, r)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			archive := newHost(t).setUp("alice").backup()
			h := newHost(t).setUp("bob")
			path := h.stage("/api/restore", archive)
			sabotage(h)
			h.want(h.do("POST", path, "", nil), http.StatusInternalServerError, "restore_failed")
			h.want(h.do("GET", "/api/session", "", nil), http.StatusOK, "bob")
			h.clean()
		})
	}
}

type failingCloser struct{ err error }

func (c failingCloser) Close() error { return c.err }

func TestApply_NothingStartsAgain(t *testing.T) {
	h := newHost(t).setUp("bob")
	path := h.stage("/api/restore", h.backup())
	h.sup.startApp = func(context.Context, config.Config, *slog.Logger, controls) (*app, error) {
		return nil, errors.New("boom")
	}
	h.want(h.do("POST", path, "", nil), http.StatusInternalServerError, "restore_failed")
	select {
	case <-h.sup.fatal:
	default:
		t.Error("no fatal error: the process would stay up without an app")
	}
}

func TestApply_RefusedWhileUpgradeRuns(t *testing.T) {
	h := newHost(t).setUp("bob")
	path := h.stage("/api/restore", h.backup())
	h.exec(`INSERT INTO container_upgrades (id, container_name, old_container_id, old_image_ref, old_image_id,
		new_image_ref, new_image_id, status, step, ready_within_ms, started_at)
		VALUES ('01900000-0000-7000-8000-000000000001', 'web', 'c1', 'a:1', 'sha256:a', 'a:2', 'sha256:b', 'running', 'stopping', 1, '2026-12-01T10:00:00.000Z')`)
	before := h.sup.app
	h.want(h.do("POST", path, "", nil), http.StatusConflict, "upgrade_running")
	if h.sup.app != before {
		t.Error("the services were restarted")
	}
	// The upload is still there for "Try again".
	h.exec(`UPDATE container_upgrades SET status = 'succeeded'`)
	h.want(h.do("POST", path, "", nil), http.StatusNoContent, "")
}

func TestApply_FreshRefusedOnceAdminExists(t *testing.T) {
	archive := newHost(t).setUp("alice").backup()
	h := newHost(t)
	path := h.stage("/api/setup/restore", archive)
	h.setUp("bob")
	h.want(h.do("POST", path, "", nil), http.StatusConflict, "already_set_up")
	// Also when the account appears after the handler's own check.
	id := path[strings.LastIndex(path, "/")+1:]
	if _, err := h.sup.Apply(context.Background(), id, true); err == nil {
		t.Error("Apply replaced an install that has an account")
	}
	h.want(h.do("GET", "/api/session", "", nil), http.StatusOK, "bob")
}

func TestApply_UnknownUpload(t *testing.T) {
	h := newHost(t).setUp("bob")
	h.want(h.do("POST", "/api/restore/nope", "", nil), http.StatusNotFound, "restore_not_found")
	h.want(h.do("GET", "/api/session", "", nil), http.StatusOK, "bob")
}

func TestApply_UnfinishedJobsDontResume(t *testing.T) {
	h := newHost(t).setUp("bob")
	h.exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
		VALUES ('01900000-0000-7000-8000-000000000001', 'sha256:a', 'a:1', 'running', 'user', '2026-12-01T10:00:00.000Z')`)
	h.want(h.do("POST", h.stage("/api/restore", h.backup()), "", nil), http.StatusNoContent, "")
	var status, msg string
	if err := h.sup.app.conn.QueryRow(`SELECT status, error FROM scan_jobs`).Scan(&status, &msg); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || msg != "unfinished when the backup was made" {
		t.Errorf("scan = %s %q", status, msg)
	}
}

// The restore kills a running Trivy instead of waiting for it.
func TestApply_CancelsRunningScan(t *testing.T) {
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	script := "#!/bin/sh\n: > '" + started + "'\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "trivy"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	h := newHost(t).setUp("bob")
	path := h.stage("/api/restore", h.backup())
	// An engine that answers version requests, so that the worker gets to Trivy.
	ln, err := net.Listen("unix", h.sup.cfg.RuntimeSocket)
	if err != nil {
		t.Fatal(err)
	}
	engine := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", "1.47")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"Version":"27.3.1","ApiVersion":"1.47","MinAPIVersion":"1.24"}`)
	})}
	go engine.Serve(ln) //nolint:errcheck // ends with Close
	t.Cleanup(func() { engine.Close() })
	// The worker looks for queued jobs when it starts.
	h.exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
		VALUES ('01900000-0000-7000-8000-000000000001', 'sha256:a', 'a:1', 'queued', 'user', '2026-12-01T10:00:00.000Z')`)
	if err := errors.Join(h.sup.stop(context.Background()), h.sup.run()); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("the scan did not start")
		}
	}
	begin := time.Now()
	h.want(h.do("POST", path, "", nil), http.StatusNoContent, "")
	if took := time.Since(begin); took > 9*time.Second {
		t.Errorf("restore took %s: it waited for the scan", took)
	}
}

func TestApply_ClientGoneStillFinishes(t *testing.T) {
	archive := newHost(t).setUp("alice").backup()
	h := newHost(t).setUp("bob")
	path := h.stage("/api/restore", archive)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.sup.Apply(ctx, path[strings.LastIndex(path, "/")+1:], false); err != nil {
		t.Fatal(err)
	}
	h.want(h.do("POST", "/api/login", "application/json", credentials("alice")), http.StatusOK, "alice")
}

func TestApply_SecondGetsRestoring(t *testing.T) {
	h := newHost(t).setUp("bob")
	path := h.stage("/api/restore", h.backup())
	inSwap, goOn := make(chan struct{}), make(chan struct{})
	h.sup.replace = func(live, staged string) (*db.Replacement, error) {
		close(inSwap)
		<-goOn
		return db.Replace(live, staged)
	}
	first := make(chan *httptest.ResponseRecorder)
	go func() { first <- h.do("POST", path, "", nil) }()
	<-inSwap
	h.want(h.do("POST", path, "", nil), http.StatusServiceUnavailable, "restoring")
	h.want(h.do("GET", "/api/session", "", nil), http.StatusServiceUnavailable, "restoring")
	if _, err := h.sup.Apply(context.Background(), "x", false); !errors.Is(err, backup.ErrRestoring) {
		t.Errorf("second Apply = %v", err)
	}
	close(goOn)
	h.want(<-first, http.StatusNoContent, "")
}

func TestApply_ShutdownDuringSwap(t *testing.T) {
	archive := newHost(t).setUp("alice").backup()
	h := newHost(t).setUp("bob")
	path := h.stage("/api/restore", archive)
	h.sup.replace = func(live, staged string) (*db.Replacement, error) {
		h.cancel()
		return db.Replace(live, staged)
	}
	h.do("POST", path, "", nil)
	if err := h.sup.shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The next process runs on the restored data and tidies up.
	next := newSupervisor(context.Background(), h.sup.cfg, h.sup.logger)
	if err := next.start(); err != nil {
		t.Fatal(err)
	}
	defer next.shutdown(context.Background()) //nolint:errcheck // test
	h.sup = next
	h.want(h.do("POST", "/api/login", "application/json", credentials("alice")), http.StatusOK, "alice")
	h.clean()
}

func TestStart_KeepsPreviousWhenTheStartFails(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, Timezone: time.UTC}
	for _, name := range []string{"dctri.db", "dctri.db" + db.PreviousSuffix} {
		if err := os.WriteFile(filepath.Join(dir, name), bytes.Repeat([]byte("x"), 5000), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := newSupervisor(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.start(); err == nil {
		t.Fatal("started on a broken database")
	}
	if _, err := os.Stat(cfg.DBPath() + db.PreviousSuffix); err != nil {
		t.Error(err)
	}
}

func TestApp_HaltWaitsForServices(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &app{cancel: cancel, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var stopped atomic.Bool
	a.run("slow", func() { <-ctx.Done(); time.Sleep(20 * time.Millisecond); stopped.Store(true) })
	a.halt(context.Background())
	if !stopped.Load() {
		t.Error("halt returned before the service stopped")
	}
}

func TestGate_DrainsThenCancels(t *testing.T) {
	g := newGate()
	entered, ended := make(chan struct{}), make(chan struct{})
	g.open(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/restore" {
			<-entered
			g.close()
			g.drain(r.Context(), 20*time.Millisecond)
			if r.Context().Err() != nil {
				t.Error("drain cancelled its own request")
			}
			return
		}
		close(entered)
		<-r.Context().Done()
		close(ended)
	}))
	go g.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/slow", nil))
	g.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/restore", nil))
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the slow request was not cancelled")
	}
}

func TestGate_ServesStaticFilesWhileClosed(t *testing.T) {
	g := newGate()
	g.open(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	g.close()
	for path, want := range map[string]int{"/settings/backup": http.StatusTeapot, "/api/health": http.StatusServiceUnavailable} {
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestPause_RefusesRequestsAndRestores(t *testing.T) {
	h := newHost(t).setUp("alice")
	restore := h.stage("/api/restore", h.backup())
	resume, err := h.sup.Pause(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h.want(h.do("GET", "/api/session", "", nil), http.StatusServiceUnavailable, `"updating"`)
	h.want(h.do("POST", restore, "", nil), http.StatusServiceUnavailable, `"updating"`)
	if _, err := h.sup.Pause(context.Background()); err == nil {
		t.Error("paused twice")
	}
	resume()
	h.want(h.do("GET", "/api/session", "", nil), http.StatusOK, "alice")
}

func TestPause_EndsWithShutdown(t *testing.T) {
	h := newHost(t)
	resume, err := h.sup.Pause(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h.cancel() // SIGTERM from the update helper
	done := make(chan error, 1)
	go func() { done <- h.sup.shutdown(context.Background()) }()
	resume() // as selfupdate.Service does when its context ends
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown hangs")
	}
}

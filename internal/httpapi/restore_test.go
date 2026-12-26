package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/backup"
)

type fakeRestores struct {
	err   error
	fresh *bool // what Apply was called with
}

var stagedBackup = &backup.Staged{ID: "the-id", Manifest: backup.Manifest{AppVersion: "1.0.0", CreatedAt: "2026-12-08T10:15:00.000Z"}}

func (f *fakeRestores) Stage(context.Context, io.Reader) (*backup.Staged, error) {
	return stagedBackup, f.err
}

func (f *fakeRestores) Apply(_ context.Context, id string, fresh bool) (*backup.Staged, error) {
	f.fresh = &fresh
	if id != "the-id" {
		return nil, backup.ErrNoStaged
	}
	return stagedBackup, f.err
}

func newRestoreServer(t *testing.T, err error) (*authEnv, *fakeRestores) {
	t.Helper()
	f := &fakeRestores{err: err}
	return newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) { d.Restores = f }), f
}

func gzipBody(r *http.Request) { r.Header.Set("Content-Type", "application/gzip") }

func TestRestore_AdminOnly(t *testing.T) {
	e, _ := newRestoreServer(t, nil)
	alice := withCookie(e.createUser(t, "alice"))
	e.clearFlag(t, "alice")
	for _, path := range []string{"/api/restore", "/api/restore/the-id"} {
		if rec := e.do(http.MethodPost, path, "x", gzipBody); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s signed out = %d", path, rec.Code)
		}
		if rec := e.do(http.MethodPost, path, "x", gzipBody, alice); rec.Code != http.StatusForbidden || errorCode(t, rec) != "forbidden" {
			t.Errorf("%s as alice = %d", path, rec.Code)
		}
	}
}

func TestRestore_CrossOriginRefused(t *testing.T) {
	e, _ := newRestoreServer(t, nil)
	admin := withCookie(e.adminToken(t))
	for _, path := range []string{"/api/restore", "/api/restore/the-id", "/api/setup/restore", "/api/setup/restore/the-id"} {
		rec := e.do(http.MethodPost, path, "x", gzipBody, admin, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "cross_origin" {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}
}

func TestSetupRestore_RefusedOnceSetUp(t *testing.T) {
	e, f := newRestoreServer(t, nil)
	e.adminToken(t)
	for _, path := range []string{"/api/setup/restore", "/api/setup/restore/the-id"} {
		if rec := e.do(http.MethodPost, path, "x", gzipBody); rec.Code != http.StatusConflict || errorCode(t, rec) != "already_set_up" {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}
	if f.fresh != nil {
		t.Error("Apply was called")
	}
}

func TestRestore_Upload(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
		body string
	}{
		"ready":        {nil, 200, `{"id":"the-id","appVersion":"1.0.0","createdAt":"2026-12-08T10:15:00.000Z"}`},
		"not a backup": {fmt.Errorf("%w: x", backup.ErrNotABackup), 422, `{"error":"not_a_backup"}`},
		"corrupted":    {fmt.Errorf("%w: x", backup.ErrCorrupted), 422, `{"error":"corrupted"}`},
		"newer":        {&backup.NewerError{AppVersion: "1.3.0"}, 422, `{"appVersion":"1.3.0","currentVersion":"test","error":"newer_version"}`},
		"disk full":    {fmt.Errorf("%w: x", backup.ErrDiskFull), 507, `{"error":"disk_full"}`},
		"other":        {errors.New("disk on fire"), 500, `{"error":"internal"}`},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newRestoreServer(t, tc.err)
			rec := e.do(http.MethodPost, "/api/restore", "x", gzipBody, withCookie(e.adminToken(t)))
			if got := strings.TrimSpace(rec.Body.String()); rec.Code != tc.code || got != tc.body {
				t.Errorf("got %d %s", rec.Code, got)
			}
		})
	}
}

func TestRestore_UploadNeedsGzipType(t *testing.T) {
	e, _ := newRestoreServer(t, nil)
	rec := e.do(http.MethodPost, "/api/restore", "x", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("got %d", rec.Code)
	}
}

// AC 3: a big file refused at its first bytes must still get the reason.
func TestRestore_RefusalReachesAClientThatIsStillSending(t *testing.T) {
	e, _ := newRestoreServer(t, backup.ErrNotABackup)
	srv := httptest.NewServer(e.h)
	defer srv.Close()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/restore", io.MultiReader(bytes.NewReader(make([]byte, 16<<20))))
	if err != nil {
		t.Fatal(err)
	}
	gzipBody(req)
	withCookie(e.adminToken(t))(req)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	// Go's client may stop sending at an early answer; Close tells whether it did.
	if res.StatusCode != http.StatusUnprocessableEntity || res.Close {
		t.Errorf("got %d, connection closed = %v", res.StatusCode, res.Close)
	}
}

func TestRestore_Apply(t *testing.T) {
	for name, tc := range map[string]struct {
		id   string
		err  error
		code int
		want string
	}{
		"restored":        {"the-id", nil, 204, ""},
		"unknown":         {"other", nil, 404, "restore_not_found"},
		"busy":            {"the-id", backup.ErrRestoring, 503, "restoring"},
		"upgrade running": {"the-id", backup.ErrUpgradeRunning, 409, "upgrade_running"},
		"already set up":  {"the-id", auth.ErrAlreadySetUp, 409, "already_set_up"},
		"failed":          {"the-id", fmt.Errorf("%w: disk on fire", backup.ErrNotRestored), 500, "restore_failed"},
	} {
		t.Run(name, func(t *testing.T) {
			e, f := newRestoreServer(t, tc.err)
			rec := e.do(http.MethodPost, "/api/restore/"+tc.id, "", withCookie(e.adminToken(t)))
			if rec.Code != tc.code || (tc.want != "" && errorCode(t, rec) != tc.want) {
				t.Errorf("got %d %s", rec.Code, rec.Body)
			}
			if f.fresh == nil || *f.fresh {
				t.Error("the admin route applied as a fresh install")
			}
		})
	}
	e, f := newRestoreServer(t, nil)
	if _, err := e.conn.Exec(`DELETE FROM users`); err != nil { // a fresh install
		t.Fatal(err)
	}
	if rec := e.do(http.MethodPost, "/api/setup/restore/the-id", ""); rec.Code != http.StatusNoContent || f.fresh == nil || !*f.fresh {
		t.Errorf("setup route = %d, fresh = %v", rec.Code, f.fresh)
	}
}

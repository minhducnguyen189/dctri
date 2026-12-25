package httpapi

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/backup"
)

const backupPath = "/api/backup"

type backupFunc func(context.Context) (*backup.Backup, error)

func (f backupFunc) Create(ctx context.Context) (*backup.Backup, error) { return f(ctx) }

// newBackupServer backs up the server's own database, at 2026-12-25 13:30:05
// UTC. It returns the directory snapshots are made in.
func newBackupServer(t *testing.T) (*authEnv, string) {
	t.Helper()
	dir := t.TempDir()
	e := newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) {
		var path string
		if err := d.DB.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
			t.Fatal(err)
		}
		d.Backups = backup.New(path, dir, "test", time.UTC, func() time.Time { return time.Date(2026, 12, 25, 13, 30, 5, 0, time.UTC) })
	})
	return e, dir
}

func snapshots(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestBackup_AdminOnly(t *testing.T) {
	e, _ := newBackupServer(t)
	alice := withCookie(e.createUser(t, "alice"))
	e.clearFlag(t, "alice")
	if rec := e.do(http.MethodPost, backupPath, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, backupPath, "", alice); rec.Code != http.StatusForbidden || errorCode(t, rec) != "forbidden" {
		t.Errorf("as alice = %d", rec.Code)
	}
}

func TestBackup_CrossOriginRefused(t *testing.T) {
	e, _ := newBackupServer(t)
	rec := e.do(http.MethodPost, backupPath, "", withCookie(e.adminToken(t)), func(r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	})
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "cross_origin" {
		t.Errorf("cross-site = %d", rec.Code)
	}
}

// AC 1, AC 4
func TestBackup_HeadersAndBody(t *testing.T) {
	e, dir := newBackupServer(t)
	rec := e.do(http.MethodPost, backupPath, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("backup = %d %s", rec.Code, rec.Body)
	}
	for name, want := range map[string]string{
		"Content-Type":           "application/gzip",
		"Content-Disposition":    `attachment; filename="dctri-backup-20261225-133005.tar.gz"`,
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	gz, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
	if got := strings.Join(names, " "); got != "manifest.json dctri.db" {
		t.Errorf("entries = %q", got)
	}
	if left := snapshots(t, dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func backupFailing(t *testing.T, err error) *httptest.ResponseRecorder {
	t.Helper()
	e := newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) {
		d.Backups = backupFunc(func(context.Context) (*backup.Backup, error) { return nil, err })
	})
	return e.do(http.MethodPost, backupPath, "", withCookie(e.adminToken(t)))
}

func TestBackup_DiskFull(t *testing.T) {
	rec := backupFailing(t, fmt.Errorf("%w: database or disk is full", backup.ErrDiskFull))
	if rec.Code != http.StatusInsufficientStorage || errorCode(t, rec) != "disk_full" {
		t.Errorf("disk full = %d", rec.Code)
	}
}

func TestBackup_InternalErrorHidesTheCause(t *testing.T) {
	rec := backupFailing(t, errors.New("disk on fire"))
	if strings.Contains(rec.Body.String(), "fire") {
		t.Errorf("body = %s", rec.Body)
	}
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Errorf("internal error = %d", rec.Code)
	}
}

func TestBackup_WriteFailureAbortsTheResponse(t *testing.T) {
	e, dir := newBackupServer(t)
	admin := withCookie(e.adminToken(t))
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.h.ServeHTTP(&breakingWriter{ResponseWriter: w}, r)
	}))
	srv.Start()
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+backupPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	admin(req)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Error("the client read a truncated backup without an error")
	}
	srv.Close() // waits for the handler
	if left := snapshots(t, dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// breakingWriter sends the first write to the client, then fails.
type breakingWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *breakingWriter) Write(p []byte) (int, error) {
	if w.wrote {
		return 0, os.ErrClosed
	}
	w.wrote = true
	n, err := w.ResponseWriter.Write(p)
	if err == nil {
		err = http.NewResponseController(w.ResponseWriter).Flush()
	}
	return n, err
}

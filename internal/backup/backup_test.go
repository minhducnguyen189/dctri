package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/ids"
)

var at = time.Date(2026, 12, 25, 13, 30, 5, 0, time.UTC)

type env struct {
	svc  *Service
	conn *sql.DB
	dir  string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "dctri.db")
	conn, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		t.Fatal(err)
	}
	loc := time.FixedZone("CET", 3600)
	return &env{svc: New(path, dir, "1.2.3", loc, func() time.Time { return at }), conn: conn, dir: dir}
}

func (e *env) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := e.conn.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func (e *env) workDirs(t *testing.T) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(e.dir, workDirPattern))
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

type entry struct {
	header tar.Header
	body   []byte
}

// download makes a backup and unpacks its archive.
func (e *env) download(t *testing.T) (*Backup, []entry) {
	t.Helper()
	b, err := e.svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := errors.Join(b.Write(&buf), b.Close()); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	var entries []entry
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return b, entries
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry{*h, body})
	}
}

// openDatabase opens the database entry of an unpacked archive.
func openDatabase(t *testing.T, entries []entry) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(path, entries[1].body, 0o600); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func count(t *testing.T, conn *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// AC 4
func TestCreate_ArchiveHasOnlyManifestAndDatabase(t *testing.T) {
	e := newEnv(t)
	if err := os.WriteFile(filepath.Join(e.dir, "other-file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, entries := e.download(t)
	var names []string
	for _, en := range entries {
		names = append(names, en.header.Name)
		if en.header.Mode != 0o600 || !en.header.ModTime.Equal(at) {
			t.Errorf("%s: mode %o, modified %s", en.header.Name, en.header.Mode, en.header.ModTime)
		}
	}
	if !slices.Equal(names, []string{"manifest.json", "dctri.db"}) {
		t.Fatalf("entries = %v", names)
	}
}

// AC 2
func TestCreate_Manifest(t *testing.T) {
	e := newEnv(t)
	b, entries := e.download(t)
	schema, err := db.CurrentVersion(context.Background(), e.conn)
	if err != nil {
		t.Fatal(err)
	}
	want := Manifest{Format: 1, AppVersion: "1.2.3", SchemaVersion: schema, CreatedAt: "2026-12-25T13:30:05.000Z"}
	var got Manifest
	if err := json.Unmarshal(entries[0].body, &got); err != nil {
		t.Fatal(err)
	}
	if got != want || b.Manifest != want {
		t.Errorf("manifest = %+v, Backup.Manifest = %+v, want %+v", got, b.Manifest, want)
	}
}

// AC 1
func TestCreate_FilenameUsesServerTimezone(t *testing.T) {
	b, _ := newEnv(t).download(t)
	if b.Filename != "dctri-backup-20261225-143005.tar.gz" {
		t.Errorf("Filename = %q", b.Filename)
	}
}

// AC 2
func TestCreate_KeepsUsersScansSchedulesActivity(t *testing.T) {
	const (
		user  = "01900000-0000-7000-8000-000000000001"
		scan  = "01900000-0000-7000-8000-000000000002"
		sched = "01900000-0000-7000-8000-000000000003"
		act   = "01900000-0000-7000-8000-000000000004"
		ts    = "2026-12-01T10:00:00.000Z"
	)
	e := newEnv(t)
	e.exec(t, `INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (?, 'admin', 'the-hash', 1, ?)`, user, ts)
	e.exec(t, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) VALUES (x'00', ?, ?, ?, ?)`, user, ts, ts, ts)
	e.exec(t, `INSERT INTO login_failures (username_key, failed_at) VALUES ('admin', ?)`, ts)
	e.exec(t, `INSERT INTO login_lockouts (username_key, locked_until) VALUES ('admin', ?)`, ts)
	e.exec(t, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at) VALUES (?, 'sha256:a', 'nginx:1', 'succeeded', 'user', ?)`, scan, ts)
	e.exec(t, `INSERT INTO schedules (id, name, frequency, time_of_day, scope, created_at, updated_at) VALUES (?, 'nightly', 'daily', '02:00', 'all', ?, ?)`, sched, ts, ts)
	e.exec(t, `INSERT INTO activity (id, user_id, username, action, target_id, result, created_at) VALUES (?, ?, 'admin', 'container.stop', 'c1', 'ok', ?)`, act, user, ts)

	_, entries := e.download(t)
	c := openDatabase(t, entries)
	var hash string
	if err := c.QueryRow(`SELECT password_hash FROM users WHERE username = 'admin'`).Scan(&hash); err != nil || hash != "the-hash" {
		t.Errorf("password hash = %q (%v)", hash, err)
	}
	for table, want := range map[string]int{
		"users": 1, "scan_jobs": 1, "schedules": 1, "activity": 1, "app_meta": 1,
		"sessions": 0, "login_failures": 0, "login_lockouts": 0,
	} {
		if n := count(t, c, table); n != want {
			t.Errorf("%s rows = %d, want %d", table, n, want)
		}
	}
	if n := count(t, e.conn, "sessions"); n != 1 {
		t.Errorf("live sessions = %d, want 1", n)
	}
}

// AC 3
func TestCreate_WhileScansAreWritten(t *testing.T) {
	const perScan = 20
	e := newEnv(t)
	// addScan stores a finished scan and its vulnerabilities, as the worker does.
	addScan := func() error {
		tx, err := e.conn.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback() //nolint:errcheck // no-op after Commit
		scan, err := ids.New()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at) VALUES (?, 'sha256:a', 'nginx:1', 'succeeded', 'user', '')`, scan); err != nil {
			return err
		}
		for range perScan {
			id, err := ids.New()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name, installed_version, severity)
				VALUES (?, ?, 't', 'CVE-1', 'p', '1', 'HIGH')`, id, scan); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	if err := addScan(); err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				done <- nil
				return
			default:
				if err := addScan(); err != nil {
					done <- err
					return
				}
			}
		}
	}()

	for range 5 {
		_, entries := e.download(t)
		c := openDatabase(t, entries)
		var integrity string
		if err := c.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
			t.Errorf("integrity_check = %q (%v)", integrity, err)
		}
		if n := count(t, c, `pragma_foreign_key_check`); n != 0 {
			t.Errorf("foreign key violations = %d", n)
		}
		if scans, vulns := count(t, c, "scan_jobs"), count(t, c, "scan_vulnerabilities"); vulns != scans*perScan {
			t.Errorf("%d scans with %d vulnerabilities, want %d", scans, vulns, scans*perScan)
		}
	}
	close(stop)
	if err := <-done; err != nil {
		t.Errorf("writing scans during a backup: %v", err)
	}
}

func TestCreate_SecondWaitsForFirst(t *testing.T) {
	e := newEnv(t)
	first, err := e.svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := e.svc.Create(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Create while the first is open: err = %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil { // must not free the slot twice
		t.Fatal(err)
	}
	second, err := e.svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
}

func TestClose_RemovesWorkingDirectory(t *testing.T) {
	e := newEnv(t)
	b, err := e.svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dirs := e.workDirs(t)
	if len(dirs) != 1 {
		t.Fatalf("working directories = %v", dirs)
	}
	if info, err := os.Stat(dirs[0]); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("working directory mode = %v (%v), want 0700", info.Mode(), err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if dirs := e.workDirs(t); len(dirs) != 0 {
		t.Errorf("left behind: %v", dirs)
	}
}

func TestCreate_ErrorRemovesWorkingDirectory(t *testing.T) {
	e := newEnv(t)
	good := e.svc.dbPath
	e.svc.dbPath = filepath.Join(e.dir, "missing.db")
	if _, err := e.svc.Create(context.Background()); err == nil || errors.Is(err, ErrDiskFull) {
		t.Fatalf("err = %v", err)
	}
	if dirs := e.workDirs(t); len(dirs) != 0 {
		t.Errorf("left behind: %v", dirs)
	}
	e.svc.dbPath = good
	e.download(t) // the failed one freed its slot
}

func TestRemoveLeftovers(t *testing.T) {
	e := newEnv(t)
	left := filepath.Join(e.dir, "tmp-backup-123")
	if err := os.Mkdir(left, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, DatabaseName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveLeftovers(); err != nil {
		t.Fatal(err)
	}
	if dirs := e.workDirs(t); len(dirs) != 0 {
		t.Errorf("left behind: %v", dirs)
	}
	if n := count(t, e.conn, "app_meta"); n != 1 {
		t.Errorf("app_meta rows = %d", n)
	}
}

func TestDiskFull(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `PRAGMA max_page_count = 1`) // SQLite raises this to the current size
	_, full := e.conn.Exec(`CREATE TABLE filler AS SELECT randomblob(1000000) AS b`)
	if full == nil {
		t.Fatal("the database could still grow")
	}
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"SQLITE_FULL": {fmt.Errorf("copy database: %w", full), true},
		"ENOSPC":      {&os.PathError{Op: "mkdir", Path: "/data", Err: syscall.ENOSPC}, true},
		"other":       {errors.New("boom"), false},
	} {
		if got := isDiskFull(tc.err); got != tc.want {
			t.Errorf("%s: isDiskFull(%v) = %v", name, tc.err, got)
		}
	}
}

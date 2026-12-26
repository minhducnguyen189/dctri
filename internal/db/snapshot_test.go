package db

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func migrated(t *testing.T) (*sql.DB, string) {
	t.Helper()
	conn, path := openTemp(t)
	if err := Migrate(context.Background(), conn, Migrations); err != nil {
		t.Fatal(err)
	}
	return conn, path
}

func openCopy(t *testing.T, path string) *sql.DB {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func scanString(t *testing.T, conn *sql.DB, query string) string {
	t.Helper()
	var s string
	if err := conn.QueryRow(query).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s
}

const schemaDump = `SELECT group_concat(name || ':' || coalesce(sql, ''), char(10)) FROM (SELECT name, sql FROM sqlite_master ORDER BY name)`

func TestSnapshot_CopiesEveryTable(t *testing.T) {
	conn, src := migrated(t)
	mustExec(t, conn, `INSERT INTO login_failures (username_key, failed_at) VALUES ('alice', '2026-12-01T00:00:00.000Z')`)
	dst := filepath.Join(t.TempDir(), "copy.db")
	v, err := Snapshot(context.Background(), src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := CurrentVersion(context.Background(), conn); v != want {
		t.Errorf("schema version = %d, want %d", v, want)
	}
	c := openCopy(t, dst)
	if got, want := scanString(t, c, schemaDump), scanString(t, conn, schemaDump); got != want {
		t.Errorf("schema differs:\n%s\nwant\n%s", got, want)
	}
	const installed = `SELECT value FROM app_meta WHERE key = 'installed_at'`
	if got, want := scanString(t, c, installed), scanString(t, conn, installed); got != want {
		t.Errorf("installed_at = %q, want %q", got, want)
	}
	if got := scanString(t, c, `SELECT username_key FROM login_failures`); got != "alice" {
		t.Errorf("login_failures = %q", got)
	}
	if got := scanString(t, c, `PRAGMA integrity_check`); got != "ok" {
		t.Errorf("integrity_check = %q", got)
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(dst), "*")); len(files) != 1 {
		t.Errorf("files beside the copy: %v", files)
	}
}

func TestSnapshot_OmittedRowsLeaveNoTrace(t *testing.T) {
	conn, src := migrated(t)
	const marker = "secret-marker-in-an-omitted-row"
	mustExec(t, conn, `INSERT INTO login_failures (username_key, failed_at) VALUES (?, '2026-12-01T00:00:00.000Z')`, marker)
	dst := filepath.Join(t.TempDir(), "copy.db")
	if _, err := Snapshot(context.Background(), src, dst, "login_failures"); err != nil {
		t.Fatal(err)
	}
	if got := scanString(t, openCopy(t, dst), `SELECT count(*) FROM login_failures`); got != "0" {
		t.Errorf("login_failures rows = %s", got)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(marker)) {
		t.Error("the omitted row can still be read from the file")
	}
	if got := scanString(t, conn, `SELECT count(*) FROM login_failures`); got != "1" {
		t.Errorf("live login_failures rows = %s, want 1", got)
	}
}

func TestSnapshot_DuringOpenWriteTransaction(t *testing.T) {
	conn, src := migrated(t)
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck // the test never commits
	if _, err := tx.Exec(`INSERT INTO login_failures (username_key, failed_at) VALUES ('uncommitted', '')`); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "copy.db")
	if _, err := Snapshot(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	if got := scanString(t, openCopy(t, dst), `SELECT count(*) FROM login_failures`); got != "0" {
		t.Errorf("uncommitted rows in the copy = %s", got)
	}
}

func TestSnapshot_CancelledContext(t *testing.T) {
	_, src := migrated(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Snapshot(ctx, src, filepath.Join(t.TempDir(), "copy.db")); err == nil {
		t.Fatal("no error for a cancelled context")
	}
}

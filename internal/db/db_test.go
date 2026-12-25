package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func openTemp(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "dctri.db")
	conn, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn, path
}

func TestOpen_SetsWALAndForeignKeys(t *testing.T) {
	conn, _ := openTemp(t)
	var mode string
	var fk, busy int
	if err := conn.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || fk != 1 || busy != 5000 {
		t.Fatalf("journal_mode=%s foreign_keys=%d busy_timeout=%d", mode, fk, busy)
	}
}

func TestMigrate_FreshDBAppliesAll(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	var installed string
	if err := conn.QueryRow(`SELECT value FROM app_meta WHERE key = 'installed_at'`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed == "" {
		t.Fatal("installed_at is empty")
	}
	if v, _ := CurrentVersion(ctx, conn); v != 12 {
		t.Fatalf("CurrentVersion = %d, want 12", v)
	}
	for _, table := range []string{"users", "sessions", "login_failures", "login_lockouts", "scan_jobs", "scan_vulnerabilities", "candidate_evaluations"} {
		var n int
		conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n)
		if n != 1 {
			t.Fatalf("table %s missing", table)
		}
	}
}

func TestMigrate_IsIdempotentOnReopen(t *testing.T) {
	ctx := context.Background()
	conn, path := openTemp(t)
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	var first string
	conn.QueryRow(`SELECT value FROM app_meta WHERE key = 'installed_at'`).Scan(&first)
	conn.Close()

	again, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if err := Migrate(ctx, again, Migrations); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	var second string
	again.QueryRow(`SELECT value FROM app_meta WHERE key = 'installed_at'`).Scan(&second)
	if first != second {
		t.Fatalf("installed_at changed: %q -> %q", first, second)
	}
	if v, _ := CurrentVersion(ctx, again); v != 12 {
		t.Fatalf("CurrentVersion after reopen = %d, want 12", v)
	}
}

func TestMigrate_AppliesInNumericOrder(t *testing.T) {
	conn, _ := openTemp(t)
	src := fstest.MapFS{
		"10_second.sql": {Data: []byte(`INSERT INTO t (v) VALUES ('ten');`)},
		"2_first.sql":   {Data: []byte(`CREATE TABLE t (v TEXT);`)},
	}
	if err := Migrate(context.Background(), conn, src); err != nil {
		t.Fatal(err)
	}
	if v, _ := CurrentVersion(context.Background(), conn); v != 10 {
		t.Fatalf("CurrentVersion = %d, want 10", v)
	}
}

func TestMigrate_FailingMigrationRollsBackAndReturnsError(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	src := fstest.MapFS{
		"0001_ok.sql":  {Data: []byte(`CREATE TABLE a (x INTEGER);`)},
		"0002_bad.sql": {Data: []byte(`CREATE TABLE b (x INTEGER); THIS IS NOT SQL;`)},
	}
	err := Migrate(ctx, conn, src)
	if err == nil {
		t.Fatal("expected error")
	}
	if want := "migration 0002 0002_bad.sql"; !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not name %q", err, want)
	}
	if v, _ := CurrentVersion(ctx, conn); v != 1 {
		t.Fatalf("CurrentVersion = %d, want 1", v)
	}
	var n int
	conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'b'`).Scan(&n)
	if n != 0 {
		t.Fatal("table b exists: failed migration was not rolled back")
	}
}

func TestMigrate_RejectsBadNames(t *testing.T) {
	conn, _ := openTemp(t)
	for name, src := range map[string]fstest.MapFS{
		"no number":         {"init.sql": {Data: []byte(`SELECT 1;`)}},
		"duplicate version": {"1_a.sql": {Data: []byte(`SELECT 1;`)}, "0001_b.sql": {Data: []byte(`SELECT 1;`)}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := Migrate(context.Background(), conn, src); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestCurrentVersion(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}
	if v, err := CurrentVersion(ctx, conn); err != nil || v != 0 {
		t.Fatalf("empty CurrentVersion = %d, %v", v, err)
	}
}

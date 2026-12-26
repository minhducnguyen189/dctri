package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// writeDB makes a migrated, closed database whose app_meta 'who' is name.
func writeDB(t *testing.T, path, name string) {
	t.Helper()
	ctx := context.Background()
	conn, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO app_meta (key, value) VALUES ('who', ?)`, name); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}

func who(t *testing.T, path string) string {
	t.Helper()
	conn, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var v string
	if err := conn.QueryRow(`SELECT value FROM app_meta WHERE key = 'who'`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func replacePaths(t *testing.T) (live, staged string) {
	t.Helper()
	dir := t.TempDir()
	live, staged = filepath.Join(dir, "dctri.db"), filepath.Join(dir, "tmp", "dctri.db")
	writeDB(t, live, "old")
	writeDB(t, staged, "new")
	return live, staged
}

func TestReplace_CommitDeletesPrevious(t *testing.T) {
	live, staged := replacePaths(t)
	r, err := Replace(live, staged)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(live + PreviousSuffix) {
		t.Error("the previous file is gone before Commit")
	}
	if got := who(t, live); got != "new" {
		t.Errorf("live = %q", got)
	}
	if err := r.Commit(); err != nil {
		t.Fatal(err)
	}
	if exists(live + PreviousSuffix) {
		t.Error("Commit kept the previous file")
	}
}

func TestReplace_UndoRestoresPrevious(t *testing.T) {
	live, staged := replacePaths(t)
	r, err := Replace(live, staged)
	if err != nil {
		t.Fatal(err)
	}
	// A log the replacement left must not be applied to the old file.
	if err := os.WriteFile(live+"-wal", []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Undo(); err != nil {
		t.Fatal(err)
	}
	if exists(live+"-wal") || exists(live+PreviousSuffix) {
		t.Error("Undo left files behind")
	}
	if got := who(t, live); got != "old" {
		t.Errorf("live = %q", got)
	}
}

func TestReplace_FailedLinkChangesNothing(t *testing.T) {
	live, staged := replacePaths(t)
	// A non-empty directory in the way can be neither removed nor linked over.
	if err := os.MkdirAll(filepath.Join(live+PreviousSuffix, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Replace(live, staged); err == nil {
		t.Fatal("Replace succeeded")
	}
	if got := who(t, live); got != "old" {
		t.Errorf("live = %q", got)
	}
}

func TestReplace_FailedRenameChangesNothing(t *testing.T) {
	live, staged := replacePaths(t)
	if _, err := Replace(live, staged+".missing"); err == nil {
		t.Fatal("Replace succeeded")
	}
	if exists(live + PreviousSuffix) {
		t.Error("the link was left behind")
	}
	if got := who(t, live); got != "old" {
		t.Errorf("live = %q", got)
	}
}

func TestReplace_RefusesOpenDatabase(t *testing.T) {
	live, staged := replacePaths(t)
	conn, err := Open(context.Background(), live)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`UPDATE app_meta SET value = value`); err != nil {
		t.Fatal(err)
	}
	if _, err := Replace(live, staged); !errors.Is(err, ErrInUse) {
		t.Fatalf("err = %v, want ErrInUse", err)
	}
}

func TestLatestVersion(t *testing.T) {
	ctx := context.Background()
	conn, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	want, err := CurrentVersion(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := LatestVersion(Migrations); err != nil || got != want {
		t.Errorf("LatestVersion = %d, %v; want %d", got, err, want)
	}
}

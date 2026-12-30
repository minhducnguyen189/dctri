package db

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestCopyAndPutBack(t *testing.T) {
	ctx := context.Background()
	conn, live := migrated(t)
	mustExec(t, conn, `INSERT INTO app_meta (key, value) VALUES ('who', 'old')`)
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(t.TempDir(), "saved.db")
	if err := os.WriteFile(saved+".partial", []byte("cut short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Copy(ctx, live, saved); err != nil {
		t.Fatal(err)
	}

	// The newer version changes the data and dies with its log on disk.
	newer, err := Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, newer, `UPDATE app_meta SET value = 'new' WHERE key = 'who'`)
	mustExec(t, newer, `CREATE TABLE added_later (x TEXT)`)
	wal, err := os.ReadFile(live + "-wal")
	if err != nil || len(wal) == 0 {
		t.Fatalf("no write-ahead log to leave behind: %v", err)
	}
	if err := newer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(live+"-wal", wal, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := PutBack(live, saved); err != nil {
		t.Fatal(err)
	}
	back, err := Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	if got := scanString(t, back, `SELECT value FROM app_meta WHERE key = 'who'`); got != "old" {
		t.Errorf("who = %q, want old", got)
	}
	if got := scanString(t, back, `SELECT count(*) FROM sqlite_master WHERE name = 'added_later'`); got != "0" {
		t.Error("the newer version's table is still there")
	}
}

func TestPutBack_WithoutACopyChangesNothing(t *testing.T) {
	live := filepath.Join(t.TempDir(), "dctri.db")
	for _, path := range []string{live, live + "-wal"} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := PutBack(live, live+".missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	if _, err := os.Stat(live + "-wal"); err != nil {
		t.Errorf("the log of a database in use was removed: %v", err)
	}
}

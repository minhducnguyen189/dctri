package activity

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/ids"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Open(ctx, filepath.Join(t.TempDir(), "dctri.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestRecord_WritesEveryField(t *testing.T) {
	conn := openDB(t)
	at := time.Date(2026, 12, 20, 9, 30, 0, 123e6, time.FixedZone("x", 3600))
	s := &Store{DB: conn, Now: func() time.Time { return at }}
	err := s.Record(context.Background(), Entry{
		Username: "alice", Action: ContainerStart, TargetID: "abc123", TargetName: "web",
		Result: ResultError, Message: "port is already allocated",
	})
	if err != nil {
		t.Fatal(err)
	}
	var id, username, action, targetID, targetName, result, message, created string
	var userID sql.NullString
	if err := conn.QueryRow(`SELECT id, user_id, username, action, target_id, target_name, result, message, created_at FROM activity`).
		Scan(&id, &userID, &username, &action, &targetID, &targetName, &result, &message, &created); err != nil {
		t.Fatal(err)
	}
	if !ids.Valid(id) || id[14] != '7' {
		t.Errorf("id = %q, want a UUIDv7", id)
	}
	if userID.Valid {
		t.Errorf("user_id = %v, want NULL for an empty UserID", userID)
	}
	got := []string{username, action, targetID, targetName, result, message, created}
	want := []string{"alice", "container.start", "abc123", "web", "error", "port is already allocated", "2026-12-20T08:30:00.123Z"}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("column %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRecord_RejectsUnknownAction(t *testing.T) {
	s := &Store{DB: openDB(t)}
	err := s.Record(context.Background(), Entry{Username: "a", Action: "container.pause", TargetID: "x", Result: ResultOK})
	if err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("err = %v, want CHECK failure", err)
	}
}

package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

func TestMigrate_0008_Activity(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	userID := "01900000-0000-7000-8000-0000000000aa"
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, is_admin, created_at)
		VALUES (?, 'alice', 'h', 0, '2026-12-20T00:00:00.000Z')`, userID); err != nil {
		t.Fatal(err)
	}
	insert := func(id, action, result string) error {
		_, err := conn.ExecContext(ctx, `
			INSERT INTO activity (id, user_id, username, action, target_id, target_name, result, created_at)
			VALUES (?, ?, 'alice', ?, 'abc', 'web', ?, '2026-12-20T00:00:00.000Z')`, id, userID, action, result)
		return err
	}
	if err := insert("01900000-0000-7000-8000-000000000001", "container.stop", "ok"); err != nil {
		t.Fatalf("valid row: %v", err)
	}
	if err := insert("01900000-0000-7000-8000-000000000002", "container.pause", "ok"); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("bogus action: err = %v, want CHECK failure", err)
	}
	if err := insert("01900000-0000-7000-8000-000000000003", "container.stop", "maybe"); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("bogus result: err = %v, want CHECK failure", err)
	}

	// Deleting the user keeps the row and its username.
	if _, err := conn.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
		t.Fatal(err)
	}
	var uid sql.NullString
	var name string
	if err := conn.QueryRowContext(ctx, `SELECT user_id, username FROM activity`).Scan(&uid, &name); err != nil {
		t.Fatal(err)
	}
	if uid.Valid || name != "alice" {
		t.Fatalf("after user delete: user_id = %v, username = %q; want NULL, alice", uid, name)
	}
}

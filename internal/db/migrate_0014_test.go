package db

import (
	"context"
	"strings"
	"testing"
)

func TestMigrate_0014_ImageRemoval(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, upTo(t, 13)); err != nil {
		t.Fatal(err)
	}
	const at = "2026-12-28T00:00:00.000Z"
	insert := func(id, action string) error {
		_, err := conn.ExecContext(ctx, `INSERT INTO activity (id, username, action, target_id, result, created_at)
			VALUES (?, 'alice', ?, '', 'ok', ?)`, id, action, at)
		return err
	}
	if err := insert("01900000-0000-7000-8000-000000000001", "container.upgrade"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	var kept string
	if err := conn.QueryRowContext(ctx, `SELECT action FROM activity`).Scan(&kept); err != nil || kept != "container.upgrade" {
		t.Fatalf("kept = %q (%v), want the old row", kept, err)
	}
	for i, action := range []string{"image.remove", "image.prune"} {
		if err := insert("01900000-0000-7000-8000-00000000001"+string(rune('0'+i)), action); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if err := insert("01900000-0000-7000-8000-000000000020", "image.bogus"); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Errorf("bogus action: err = %v, want CHECK failure", err)
	}
}

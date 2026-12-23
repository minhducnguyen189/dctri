package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

func TestMigrate_0010_ContainerUpgrades(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, upTo(t, 9)); err != nil {
		t.Fatal(err)
	}
	const (
		userID = "01900000-0000-7000-8000-0000000000aa"
		scanID = "01900000-0000-7000-8000-000000000001"
		upID   = "01900000-0000-7000-8000-000000000010"
		at     = "2026-12-23T00:00:00.000Z"
	)
	mustExec(t, conn, `INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (?, 'alice', 'h', 0, ?)`, userID, at)
	mustExec(t, conn, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, triggered_by_user_id, queued_at)
		VALUES (?, 'sha256:0001', 'nginx:2', 'succeeded', 'upgrade', ?, ?)`, scanID, userID, at)
	mustExec(t, conn, `INSERT INTO activity (id, user_id, username, action, target_id, target_name, result, message, created_at)
		VALUES ('01900000-0000-7000-8000-000000000200', ?, 'alice', 'image.pull', 'sha256:0001', 'nginx:2', 'ok', 'up to date', ?)`, userID, at)

	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}

	var action, msg string
	if err := conn.QueryRowContext(ctx, `SELECT action, message FROM activity`).Scan(&action, &msg); err != nil || action != "image.pull" || msg != "up to date" {
		t.Fatalf("activity row = %q %q (%v), want it kept", action, msg, err)
	}
	insertActivity := func(id, action string) error {
		_, err := conn.ExecContext(ctx, `INSERT INTO activity (id, username, action, target_id, result, created_at)
			VALUES (?, 'alice', ?, 'abc', 'ok', ?)`, id, action, at)
		return err
	}
	if err := insertActivity("01900000-0000-7000-8000-000000000201", "container.upgrade"); err != nil {
		t.Fatalf("container.upgrade: %v", err)
	}
	if err := insertActivity("01900000-0000-7000-8000-000000000202", "container.pause"); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("bogus action: err = %v, want CHECK failure", err)
	}

	insert := func(id, status string) error {
		_, err := conn.ExecContext(ctx, `INSERT INTO container_upgrades (id, container_name, old_container_id, old_image_ref, old_image_id,
			new_image_ref, new_image_id, status, step, ready_within_ms, scan_id, triggered_by_user_id, started_at)
			VALUES (?, 'web', 'abc', 'nginx:1', 'sha256:0000', 'nginx:2', 'sha256:0001', ?, 'stopping', 60000, ?, ?, ?)`,
			id, status, scanID, userID, at)
		return err
	}
	if err := insert(upID, "running"); err != nil {
		t.Fatal(err)
	}
	if err := insert("01900000-0000-7000-8000-000000000011", "running"); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("second running upgrade: err = %v, want UNIQUE failure", err)
	}
	if err := insert("01900000-0000-7000-8000-000000000012", "rolled_back"); err != nil {
		t.Fatalf("a finished upgrade of the same container: %v", err)
	}

	// AC 7: the record stays when its user or scan goes.
	mustExec(t, conn, `DELETE FROM users WHERE id = ?`, userID)
	mustExec(t, conn, `DELETE FROM scan_jobs WHERE id = ?`, scanID)
	var uid, sid sql.NullString
	if err := conn.QueryRowContext(ctx, `SELECT triggered_by_user_id, scan_id FROM container_upgrades WHERE id = ?`, upID).Scan(&uid, &sid); err != nil {
		t.Fatal(err)
	}
	if uid.Valid || sid.Valid {
		t.Fatalf("user = %v, scan = %v; want NULL, NULL", uid, sid)
	}
}

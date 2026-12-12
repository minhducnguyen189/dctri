package db

import (
	"context"
	"strings"
	"testing"
)

func TestMigrate_0006_OneActiveScanPerImage(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	insert := func(id, status string) error {
		_, err := conn.ExecContext(ctx, `
			INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
			VALUES (?, 'sha256:aaaa', 'nginx:1.27', ?, 'schedule', '2026-12-12T00:00:00.000Z')`, id, status)
		return err
	}
	id := func(n string) string { return "01900000-0000-7000-8000-00000000000" + n }

	if err := insert(id("1"), "queued"); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"queued", "running"} {
		err := insert(id("2"), status)
		if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
			t.Fatalf("second %s job for the image: err = %v, want a UNIQUE violation", status, err)
		}
	}
	// Finished jobs don't count: history keeps any number of them.
	for i, status := range []string{"succeeded", "failed", "succeeded"} {
		if err := insert(id(string(rune('3'+i))), status); err != nil {
			t.Fatalf("finished %s job: %v", status, err)
		}
	}
	if err := insert(id("7"), "paused"); err == nil {
		t.Fatal("status 'paused' accepted, want CHECK failure")
	}
}

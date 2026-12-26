package upgrade

import (
	"context"
	"testing"
	"time"
)

func TestCloseUnfinished(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for i, status := range []string{"running", "succeeded"} {
		if _, err := e.conn.Exec(`INSERT INTO container_upgrades (id, container_name, old_container_id, old_image_ref, old_image_id,
			new_image_ref, new_image_id, status, step, ready_within_ms, started_at)
			VALUES (?, 'web', 'c1', 'nginx:1', 'sha256:a', 'nginx:2', 'sha256:b', ?, 'stopping', 1000, '2026-12-01T10:00:00.000Z')`,
			"01900000-0000-7000-8000-00000000000"+string(rune('0'+i)), status); err != nil {
			t.Fatal(err)
		}
	}
	if running, err := e.svc.AnyRunning(ctx); err != nil || !running {
		t.Fatalf("AnyRunning = %v, %v", running, err)
	}
	if err := CloseUnfinished(ctx, e.conn, time.Now()); err != nil {
		t.Fatal(err)
	}
	if running, err := e.svc.AnyRunning(ctx); err != nil || running {
		t.Errorf("AnyRunning afterwards = %v, %v", running, err)
	}
	// AC: a restore must never roll back containers.
	if n, err := e.svc.RecoverInterrupted(ctx); err != nil || n != 0 {
		t.Errorf("RecoverInterrupted = %d, %v; want nothing left", n, err)
	}
	list, err := e.svc.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if u := list[1]; u.Status != StatusRollbackFailed || u.Error != "Unfinished when the backup was made." || u.FinishedAt == nil {
		t.Errorf("closed upgrade = %+v", u)
	}
	if list[0].Status != StatusSucceeded {
		t.Errorf("finished upgrade = %+v", list[0])
	}
}

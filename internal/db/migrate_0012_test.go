package db

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestMigrate_0012_ScheduleRuns(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, upTo(t, 11)); err != nil {
		t.Fatal(err)
	}
	const (
		schedID = "01900000-0000-7000-8000-000000000030"
		scan1   = "01900000-0000-7000-8000-000000000001"
		scan2   = "01900000-0000-7000-8000-000000000002"
		at      = "2026-12-23T00:00:00.000Z"
	)
	mustExec(t, conn, `INSERT INTO schedules (id, name, frequency, time_of_day, scope, created_at, updated_at)
		VALUES (?, 'nightly', 'daily', '02:00', 'all', ?, ?)`, schedID, at, at)
	mustExec(t, conn, `INSERT INTO schedule_repositories (id, schedule_id, repository)
		VALUES ('01900000-0000-7000-8000-000000000040', ?, 'nginx')`, schedID)

	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}

	var name, runErr string
	var repos int
	if err := conn.QueryRowContext(ctx, `SELECT name, last_run_error, (SELECT count(*) FROM schedule_repositories) FROM schedules`).
		Scan(&name, &runErr, &repos); err != nil || name != "nightly" || runErr != "" || repos != 1 {
		t.Fatalf("schedule after migrating = %q %q, %d repositories (%v)", name, runErr, repos, err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE schedules SET last_run_error = 'oops'`); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Errorf("unknown error code: err = %v, want CHECK failure", err)
	}

	for i, id := range []string{scan1, scan2} {
		mustExec(t, conn, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at) VALUES (?, ?, 'nginx:1', 'succeeded', 'schedule', ?)`, id, fmt.Sprint("sha256:", i), at)
		mustExec(t, conn, `INSERT INTO schedule_run_scans (id, schedule_id, scan_id) VALUES (?, ?, ?)`, id, schedID, id)
	}
	links := func() (n int) {
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM schedule_run_scans`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	mustExec(t, conn, `DELETE FROM scan_jobs WHERE id = ?`, scan1)
	if n := links(); n != 1 {
		t.Fatalf("links after deleting a scan = %d, want 1", n)
	}
	mustExec(t, conn, `DELETE FROM schedules`)
	if n := links(); n != 0 {
		t.Fatalf("links after deleting the schedule = %d, want 0", n)
	}
}

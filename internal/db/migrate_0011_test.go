package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

func TestMigrate_0011_Schedules(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, upTo(t, 10)); err != nil {
		t.Fatal(err)
	}
	const (
		scanID  = "01900000-0000-7000-8000-000000000001"
		evalID  = "01900000-0000-7000-8000-000000000010"
		upID    = "01900000-0000-7000-8000-000000000020"
		schedID = "01900000-0000-7000-8000-000000000030"
		at      = "2026-12-23T00:00:00.000Z"
	)
	mustExec(t, conn, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
		VALUES (?, 'sha256:0001', 'nginx:1', 'succeeded', 'schedule', ?)`, scanID, at)
	mustExec(t, conn, `INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name, installed_version, severity)
		VALUES ('01900000-0000-7000-8000-000000000100', ?, 't', 'CVE-1', 'p', '1', 'HIGH')`, scanID)
	mustExec(t, conn, `INSERT INTO candidate_evaluations (id, image_id, repository, current_tag, candidate_tag, status, current_scan_id, queued_at)
		VALUES (?, 'sha256:0001', 'nginx', '1', '2', 'succeeded', ?, ?)`, evalID, scanID, at)
	mustExec(t, conn, `INSERT INTO container_upgrades (id, container_name, old_container_id, old_image_ref, old_image_id,
		new_image_ref, new_image_id, status, step, ready_within_ms, scan_id, started_at)
		VALUES (?, 'web', 'abc', 'nginx:1', 'sha256:0000', 'nginx:2', 'sha256:0001', 'succeeded', 'finishing', 60000, ?, ?)`, upID, scanID, at)

	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}

	var evalScan, upScan, schedRef sql.NullString
	var name string
	var vulns int
	if err := conn.QueryRowContext(ctx, `SELECT
		(SELECT current_scan_id FROM candidate_evaluations), (SELECT scan_id FROM container_upgrades),
		(SELECT schedule_id FROM scan_jobs), (SELECT schedule_name FROM scan_jobs),
		(SELECT count(*) FROM scan_vulnerabilities)`).Scan(&evalScan, &upScan, &schedRef, &name, &vulns); err != nil {
		t.Fatal(err)
	}
	if evalScan.String != scanID || upScan.String != scanID || schedRef.Valid || name != "" || vulns != 1 {
		t.Fatalf("after migrating: eval %v, upgrade %v, schedule %v %q, %d findings", evalScan, upScan, schedRef, name, vulns)
	}

	insert := func(id, name, frequency, tod string, weekday any, cron string) error {
		_, err := conn.ExecContext(ctx, `INSERT INTO schedules (id, name, frequency, time_of_day, weekday, cron_expr, scope, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 'all', ?, ?)`, id, name, frequency, tod, weekday, cron, at, at)
		return err
	}
	if err := insert(schedID, "nightly", "daily", "02:00", nil, ""); err != nil {
		t.Fatal(err)
	}
	for what, err := range map[string]error{
		"daily with a weekday": insert("01900000-0000-7000-8000-000000000031", "a", "daily", "02:00", 1, ""),
		"weekly without a day": insert("01900000-0000-7000-8000-000000000032", "b", "weekly", "02:00", nil, ""),
		"weekday 7":            insert("01900000-0000-7000-8000-000000000033", "c", "weekly", "02:00", 7, ""),
		"cron with a time":     insert("01900000-0000-7000-8000-000000000034", "d", "cron", "02:00", nil, "0 2 * * *"),
		"cron without cron":    insert("01900000-0000-7000-8000-000000000035", "e", "cron", "", nil, ""),
	} {
		if err == nil || !strings.Contains(err.Error(), "CHECK") {
			t.Errorf("%s: err = %v, want CHECK failure", what, err)
		}
	}
	if err := insert("01900000-0000-7000-8000-000000000036", "NIGHTLY", "daily", "03:00", nil, ""); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Errorf("same name in capitals: err = %v, want UNIQUE failure", err)
	}

	var broken int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken != 0 {
		t.Fatalf("foreign_key_check: %d rows (%v)", broken, err)
	}
}

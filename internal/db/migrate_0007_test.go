package db

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestMigrate_0007_CandidateTriggerAndEvaluations(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	// Up to 0006 first, with data, so the rebuild has rows to keep.
	if err := Migrate(ctx, conn, upTo(t, 6)); err != nil {
		t.Fatal(err)
	}
	scanID := "01900000-0000-7000-8000-000000000001"
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at, finished_at, db_version)
		VALUES (?, 'sha256:aaaa', 'nginx:1.25.3', 'succeeded', 'schedule', '2026-12-12T00:00:00.000Z', '2026-12-12T00:01:00.000Z', 2)`, scanID); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name, installed_version, severity)
			VALUES (?, ?, 't', ?, 'p', '1', 'HIGH')`,
			fmt.Sprintf("01900000-0000-7000-8000-10000000000%d", i), scanID, fmt.Sprintf("CVE-2024-%d", i)); err != nil {
			t.Fatal(err)
		}
	}

	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}

	var n, dbVersion int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM scan_vulnerabilities WHERE scan_id = ?`, scanID).Scan(&n); err != nil || n != 3 {
		t.Fatalf("vulnerabilities after rebuild = %d (%v), want 3", n, err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT db_version FROM scan_jobs WHERE id = ?`, scanID).Scan(&dbVersion); err != nil || dbVersion != 2 {
		t.Fatalf("db_version after rebuild = %d (%v), want 2", dbVersion, err)
	}

	insert := func(id, trigger string) error {
		_, err := conn.ExecContext(ctx, `
			INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
			VALUES (?, 'sha256:bbbb', 'nginx:1.27.3', 'succeeded', ?, '2026-12-12T00:00:00.000Z')`, id, trigger)
		return err
	}
	if err := insert("01900000-0000-7000-8000-000000000002", "candidate"); err != nil {
		t.Fatalf("candidate trigger: %v", err)
	}
	if err := insert("01900000-0000-7000-8000-000000000003", "bogus"); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("bogus trigger: err = %v, want CHECK failure", err)
	}

	// The cascade still points at the rebuilt scan_jobs.
	if _, err := conn.ExecContext(ctx, `DELETE FROM scan_jobs WHERE id = ?`, scanID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM scan_vulnerabilities`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("vulnerabilities after deleting their scan = %d (%v), want 0", n, err)
	}

	// One active evaluation per (image, candidate tag).
	eval := func(id, tag, status string) error {
		_, err := conn.ExecContext(ctx, `
			INSERT INTO candidate_evaluations (id, image_id, repository, current_tag, candidate_tag, status, queued_at)
			VALUES (?, 'sha256:aaaa', 'nginx', '1.25.3', ?, ?, '2026-12-12T00:00:00.000Z')`, id, tag, status)
		return err
	}
	if err := eval("01900000-0000-7000-8000-000000000010", "1.27.3", "queued"); err != nil {
		t.Fatal(err)
	}
	if err := eval("01900000-0000-7000-8000-000000000011", "1.27.3", "running"); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("second active evaluation: err = %v, want UNIQUE violation", err)
	}
	if err := eval("01900000-0000-7000-8000-000000000012", "1.25.5", "queued"); err != nil {
		t.Fatalf("other tag: %v", err)
	}
	if err := eval("01900000-0000-7000-8000-000000000013", "1.27.3", "succeeded"); err != nil {
		t.Fatalf("finished evaluation: %v", err)
	}
}

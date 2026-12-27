package db

import (
	"context"
	"fmt"
	"testing"
)

func TestMigrate_0013_ScanCounts(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, upTo(t, 12)); err != nil {
		t.Fatal(err)
	}
	const (
		full  = "01900000-0000-7000-8000-000000000001"
		clean = "01900000-0000-7000-8000-000000000002"
		at    = "2026-12-27T00:00:00.000Z"
	)
	for i, id := range []string{full, clean} {
		mustExec(t, conn, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at, finished_at)
			VALUES (?, ?, 'nginx:1', 'succeeded', 'schedule', ?, ?)`, id, fmt.Sprint("sha256:", i), at, at)
	}
	for i, v := range [][3]string{
		{"usr/a", "CVE-1", "CRITICAL"},
		{"usr/b", "CVE-1", "CRITICAL"}, // the same finding in another target counts once
		{"usr/a", "CVE-2", "HIGH"}, {"usr/a", "CVE-3", "HIGH"},
		{"usr/a", "CVE-4", "MEDIUM"}, {"usr/a", "CVE-5", "LOW"}, {"usr/a", "CVE-6", "UNKNOWN"},
	} {
		mustExec(t, conn, `INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name, installed_version, severity)
			VALUES (?, ?, ?, ?, 'openssl', '3.0', ?)`, fmt.Sprintf("01900000-0000-7000-8000-0000000001%02d", i), full, v[0], v[1], v[2])
	}

	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][5]int{full: {1, 2, 1, 1, 1}, clean: {}} {
		var got [5]int
		if err := conn.QueryRowContext(ctx, `SELECT critical_count, high_count, medium_count, low_count, unknown_count
			FROM scan_jobs WHERE id = ?`, id).Scan(&got[0], &got[1], &got[2], &got[3], &got[4]); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("counts of %s = %v, want %v", id, got, want)
		}
	}
}

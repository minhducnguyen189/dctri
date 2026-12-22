package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

func TestMigrate_0009_PullTriggerKeepsEvaluationLinks(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	// Up to 0008 first, with data, so the rebuild has rows to keep.
	if err := Migrate(ctx, conn, upTo(t, 8)); err != nil {
		t.Fatal(err)
	}
	const (
		userID = "01900000-0000-7000-8000-0000000000aa"
		cur    = "01900000-0000-7000-8000-000000000001"
		cand   = "01900000-0000-7000-8000-000000000002"
		evalID = "01900000-0000-7000-8000-000000000010"
	)
	mustExec(t, conn, `INSERT INTO users (id, username, password_hash, is_admin, created_at)
		VALUES (?, 'alice', 'h', 0, '2026-12-20T00:00:00.000Z')`, userID)
	for _, id := range []string{cur, cand} {
		mustExec(t, conn, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, triggered_by_user_id, queued_at)
			VALUES (?, 'sha256:`+id[len(id)-4:]+`', 'nginx:1', 'succeeded', 'candidate', ?, '2026-12-20T00:00:00.000Z')`, id, userID)
	}
	mustExec(t, conn, `INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name, installed_version, severity)
		VALUES ('01900000-0000-7000-8000-000000000100', ?, 't', 'CVE-1', 'p', '1', 'HIGH')`, cur)
	mustExec(t, conn, `INSERT INTO candidate_evaluations (id, image_id, repository, current_tag, candidate_tag, status,
		current_scan_id, candidate_scan_id, triggered_by_user_id, queued_at)
		VALUES (?, 'sha256:0001', 'nginx', '1', '2', 'succeeded', ?, ?, ?, '2026-12-20T00:00:00.000Z')`, evalID, cur, cand, userID)
	mustExec(t, conn, `INSERT INTO activity (id, user_id, username, action, target_id, target_name, result, created_at)
		VALUES ('01900000-0000-7000-8000-000000000200', ?, 'alice', 'container.stop', 'abc', 'web', 'ok', '2026-12-20T00:00:00.000Z')`, userID)

	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}

	// The evaluation keeps both scan links (the hazard this migration avoids).
	var gotCur, gotCand sql.NullString
	if err := conn.QueryRowContext(ctx, `SELECT current_scan_id, candidate_scan_id FROM candidate_evaluations WHERE id = ?`, evalID).
		Scan(&gotCur, &gotCand); err != nil {
		t.Fatal(err)
	}
	if gotCur.String != cur || gotCand.String != cand {
		t.Fatalf("evaluation scans = %v, %v; want %s, %s", gotCur, gotCand, cur, cand)
	}
	for table, want := range map[string]int{"scan_jobs": 2, "scan_vulnerabilities": 1, "candidate_evaluations": 1, "activity": 1} {
		var n int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != want {
			t.Fatalf("%s rows = %d (%v), want %d", table, n, err, want)
		}
	}

	// New values are accepted, unknown ones still rejected.
	if _, err := conn.ExecContext(ctx, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, triggered_by_user_id, queued_at)
		VALUES ('01900000-0000-7000-8000-000000000003', 'sha256:0003', 'nginx:2', 'queued', 'pull', ?, '2026-12-20T00:00:00.000Z')`, userID); err != nil {
		t.Fatalf("pull trigger: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
		VALUES ('01900000-0000-7000-8000-000000000004', 'sha256:0004', 'nginx:2', 'queued', 'bogus', '2026-12-20T00:00:00.000Z')`); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("bogus trigger: err = %v, want CHECK failure", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO activity (id, user_id, username, action, target_id, target_name, result, created_at)
		VALUES ('01900000-0000-7000-8000-000000000201', ?, 'alice', 'image.pull', 'sha256:0003', 'nginx:2', 'ok', '2026-12-20T00:00:00.000Z')`, userID); err != nil {
		t.Fatalf("image.pull action: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO activity (id, username, action, target_id, result, created_at)
		VALUES ('01900000-0000-7000-8000-000000000202', 'alice', 'image.push', '', 'ok', '2026-12-20T00:00:00.000Z')`); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("bogus action: err = %v, want CHECK failure", err)
	}

	// The partial unique indexes are back: a second active scan of one image fails.
	if _, err := conn.ExecContext(ctx, `INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
		VALUES ('01900000-0000-7000-8000-000000000005', 'sha256:0003', 'nginx:2', 'running', 'schedule', '2026-12-20T00:00:00.000Z')`); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("second active scan: err = %v, want UNIQUE failure", err)
	}
	insertEval := func(id string) error {
		_, err := conn.ExecContext(ctx, `INSERT INTO candidate_evaluations (id, image_id, repository, current_tag, candidate_tag, status, queued_at)
			VALUES (?, 'sha256:0001', 'nginx', '1', '3', 'queued', '2026-12-20T00:00:00.000Z')`, id)
		return err
	}
	if err := insertEval("01900000-0000-7000-8000-000000000301"); err != nil {
		t.Fatal(err)
	}
	if err := insertEval("01900000-0000-7000-8000-000000000302"); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("second active evaluation: err = %v, want UNIQUE failure", err)
	}

	// Foreign keys point at the rebuilt tables.
	rows, err := conn.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign_key_check reported a violation")
	}
	mustExec(t, conn, `DELETE FROM scan_jobs WHERE id = ?`, cand)
	if err := conn.QueryRowContext(ctx, `SELECT candidate_scan_id FROM candidate_evaluations WHERE id = ?`, evalID).Scan(&gotCand); err != nil || gotCand.Valid {
		t.Fatalf("after deleting the candidate scan: candidate_scan_id = %v (%v), want NULL", gotCand, err)
	}
}

func mustExec(t *testing.T, conn *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := conn.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

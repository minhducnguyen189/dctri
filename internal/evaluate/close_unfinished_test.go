package evaluate

import (
	"context"
	"testing"
)

func TestCloseUnfinished(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for i, status := range []string{"queued", "running", "succeeded", "failed"} {
		if _, err := e.db.Exec(`INSERT INTO candidate_evaluations
			(id, image_id, repository, current_tag, candidate_tag, status, error, queued_at)
			VALUES (?, ?, 'nginx', '1', '2' || ?, ?, 'before', '2026-12-01T10:00:00.000Z')`,
			"01900000-0000-7000-8000-00000000000"+string(rune('0'+i)), currentID, i, status); err != nil {
			t.Fatal(err)
		}
	}
	if err := CloseUnfinished(ctx, e.db, testNow); err != nil {
		t.Fatal(err)
	}
	var closed, kept int
	if err := e.db.QueryRow(`SELECT
		count(*) FILTER (WHERE status = 'failed' AND error_code = 'interrupted' AND error = 'unfinished when the backup was made' AND finished_at IS NOT NULL),
		count(*) FILTER (WHERE status IN ('succeeded', 'failed') AND error = 'before' AND finished_at IS NULL)
		FROM candidate_evaluations`).Scan(&closed, &kept); err != nil {
		t.Fatal(err)
	}
	if closed != 2 || kept != 2 {
		t.Errorf("closed %d, kept %d; want 2 and 2", closed, kept)
	}
}

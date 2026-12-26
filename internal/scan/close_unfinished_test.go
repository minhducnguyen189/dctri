package scan

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
)

func TestCloseUnfinished(t *testing.T) {
	ctx := context.Background()
	conn, err := db.Open(ctx, filepath.Join(t.TempDir(), "dctri.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{"queued", "running", "succeeded", "failed"} {
		if _, err := conn.Exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at, error)
			VALUES (?, 'sha256:' || ?, 'nginx:1', ?, 'user', '2026-12-01T10:00:00.000Z', 'before')`,
			"01900000-0000-7000-8000-00000000000"+string(rune('0'+i)), i, status); err != nil {
			t.Fatal(err)
		}
	}
	if err := CloseUnfinished(ctx, conn, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var closed, kept int
	if err := conn.QueryRow(`SELECT
		count(*) FILTER (WHERE status = 'failed' AND error = 'unfinished when the backup was made' AND finished_at = '2026-12-02T00:00:00.000Z'),
		count(*) FILTER (WHERE status IN ('succeeded', 'failed') AND error = 'before' AND finished_at IS NULL)
		FROM scan_jobs`).Scan(&closed, &kept); err != nil {
		t.Fatal(err)
	}
	if closed != 2 || kept != 2 {
		t.Errorf("closed %d, kept %d; want 2 and 2", closed, kept)
	}
	if n, err := NewQueue(&Store{DB: conn}, nil).RecoverInterrupted(ctx); err != nil || n != 0 {
		t.Errorf("RecoverInterrupted = %d, %v; want nothing left", n, err)
	}
}

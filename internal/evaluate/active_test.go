package evaluate

import (
	"context"
	"testing"
)

func TestActive(t *testing.T) {
	e := newEnv(t)
	for i, status := range []string{"queued", "running", "succeeded", "failed"} {
		if _, err := e.db.Exec(`INSERT INTO candidate_evaluations
			(id, image_id, repository, current_tag, candidate_tag, status, queued_at)
			VALUES (?, ?, 'nginx', '1', '2' || ?, ?, '2026-12-01T10:00:00.000Z')`,
			"01900000-0000-7000-8000-00000000000"+string(rune('0'+i)), currentID, i, status); err != nil {
			t.Fatal(err)
		}
	}
	got, err := (&store{db: e.db}).listActive(context.Background())
	if err != nil || len(got) != 2 || got[0].Status != StatusQueued || got[1].Status != StatusRunning {
		t.Fatalf("got %+v, %v; want the queued and running ones", got, err)
	}
}

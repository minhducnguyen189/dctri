package scan

import (
	"context"
	"errors"
	"testing"
)

// twoScans runs two succeeded scans, the second a minute after the first.
func twoScans(t *testing.T) (q *Queue, c *clock, first, second Job) {
	t.Helper()
	q, c, _ = newTestQueue(t)
	mustEnqueue(t, q, refReq(imageID("a"), "nginx:1.25.3"))
	first = runToEnd(t, q, c, true, []Vulnerability{
		vuln("os", "CVE-1", "openssl", "1", "2", SeverityHigh),
		vuln("os", "CVE-2", "zlib", "1", "", SeverityLow),
	})
	mustEnqueue(t, q, refReq(imageID("b"), "nginx:1.27.3"))
	second = runToEnd(t, q, c, true, []Vulnerability{
		vuln("os", "CVE-2", "zlib", "1.1", "", SeverityLow),
		vuln("os", "CVE-3", "libxml2", "2", "", SeverityMedium),
	})
	return q, c, first, second
}

func TestCompareOrdersByFinishedAt(t *testing.T) {
	q, _, first, second := twoScans(t)
	for _, args := range [][2]string{{first.ID, second.ID}, {second.ID, first.ID}} {
		older, newer, c, err := q.Compare(context.Background(), args[0], args[1])
		if err != nil {
			t.Fatal(err)
		}
		if older.ID != first.ID || newer.ID != second.ID {
			t.Fatalf("Compare(%v) older=%s newer=%s", args, older.ImageRef, newer.ImageRef)
		}
		if len(c.Fixed.Rows) != 1 || len(c.New.Rows) != 1 || len(c.Still.Rows) != 1 {
			t.Fatalf("comparison = %+v", c)
		}
		if older.Counts == nil || newer.Counts == nil {
			t.Fatal("views must carry counts")
		}
	}
}

func TestCompareTieBreaksOnID(t *testing.T) {
	q, _, first, second := twoScans(t)
	if _, err := q.store.DB.Exec(`UPDATE scan_jobs SET finished_at = (SELECT finished_at FROM scan_jobs WHERE id = ?) WHERE id = ?`,
		second.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][2]string{{first.ID, second.ID}, {second.ID, first.ID}} {
		older, newer, _, err := q.Compare(context.Background(), args[0], args[1])
		if err != nil {
			t.Fatal(err)
		}
		if older.ID != first.ID || newer.ID != second.ID {
			t.Fatalf("Compare(%v) older=%s newer=%s", args, older.ID, newer.ID)
		}
	}
}

func TestCompareNotFound(t *testing.T) {
	q, _, first, _ := twoScans(t)
	const missing = "01936b6e-0000-7000-8000-000000000000"
	for _, args := range [][2]string{{first.ID, missing}, {missing, first.ID}} {
		if _, _, _, err := q.Compare(context.Background(), args[0], args[1]); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Compare(%v) err = %v, want ErrNotFound", args, err)
		}
	}
}

func TestCompareNotSucceeded(t *testing.T) {
	q, c, first, _ := twoScans(t)
	ctx := context.Background()

	failed := mustEnqueue(t, q, refReq(imageID("c"), "nginx:1.28"))
	runToEnd(t, q, c, false, nil)
	queued := mustEnqueue(t, q, refReq(imageID("d"), "nginx:1.29"))
	running := mustEnqueue(t, q, refReq(imageID("e"), "nginx:1.30"))
	if _, _, err := q.store.claimNext(ctx, c.now()); err != nil { // claims queued (FIFO)
		t.Fatal(err)
	}

	for name, id := range map[string]string{"failed": failed.ID, "running": queued.ID, "queued": running.ID} {
		if _, _, _, err := q.Compare(ctx, first.ID, id); !errors.Is(err, ErrNotSucceeded) {
			t.Fatalf("%s: err = %v, want ErrNotSucceeded", name, err)
		}
	}
}

package scan

import (
	"context"
	"errors"
	"testing"
)

func TestDelete_Queued_NeverRuns(t *testing.T) {
	q, c, conn := newTestQueue(t)
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	if err := q.Delete(context.Background(), j.ID); err != nil {
		t.Fatal(err)
	}
	if n := countJobs(t, conn); n != 0 {
		t.Fatalf("jobs = %d, want 0", n)
	}
	if _, ok, err := q.store.claimNext(context.Background(), c.now()); ok || err != nil {
		t.Fatalf("claimNext = %v, %v; want nothing queued", ok, err)
	}
	mustEnqueue(t, q, scheduleReq(imageID("a"))) // the image can be queued again
}

func TestDelete_Finished_RemovesItsVulnerabilities(t *testing.T) {
	q, c, conn := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	keep := runToEnd(t, q, c, true, []Vulnerability{vuln("os", "CVE-1", "zlib", "1", "", SeverityHigh)})
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	gone := runToEnd(t, q, c, true, []Vulnerability{vuln("os", "CVE-2", "zlib", "1", "", SeverityHigh)})
	mustEnqueue(t, q, scheduleReq(imageID("b")))
	failed := runToEnd(t, q, c, false, nil)

	for _, id := range []string{gone.ID, failed.ID} {
		if err := q.Delete(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	var ids string
	if err := conn.QueryRow(`SELECT group_concat(scan_id) FROM scan_vulnerabilities`).Scan(&ids); err != nil || ids != keep.ID {
		t.Fatalf("vulnerabilities of %q, %v; want only %q", ids, err, keep.ID)
	}
	latest, err := q.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	eqIDs(t, latest, keep.ID) // the image falls back to its previous scan
}

func TestDelete_Running_Refused(t *testing.T) {
	q, c, _ := newTestQueue(t)
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	if _, ok, err := q.store.claimNext(context.Background(), c.now()); !ok || err != nil {
		t.Fatalf("claimNext = %v, %v", ok, err)
	}
	if err := q.Delete(context.Background(), j.ID); !errors.Is(err, ErrRunning) {
		t.Fatalf("Delete = %v, want ErrRunning", err)
	}
	if got, err := q.Get(context.Background(), j.ID); err != nil || got.Status != StatusRunning {
		t.Fatalf("Get = %+v, %v", got, err)
	}
}

func TestDelete_Unknown(t *testing.T) {
	q, _, _ := newTestQueue(t)
	if err := q.Delete(context.Background(), scheduleID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete = %v, want ErrNotFound", err)
	}
}

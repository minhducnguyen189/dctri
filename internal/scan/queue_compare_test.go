package scan

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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

func TestCompareOrderedKeepsDirection(t *testing.T) {
	q, _, first, second := twoScans(t)
	// second → first: CVE-3 is in "from" only, so it's Fixed; CVE-1 is New.
	from, to, c, err := q.CompareOrdered(context.Background(), second.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if from.ID != second.ID || to.ID != first.ID {
		t.Fatalf("CompareOrdered from=%s to=%s", from.ID, to.ID)
	}
	if len(c.Fixed.Rows) != 1 || c.Fixed.Rows[0].VulnerabilityID != "CVE-3" ||
		len(c.New.Rows) != 1 || c.New.Rows[0].VulnerabilityID != "CVE-1" {
		t.Fatalf("comparison = %+v", c)
	}
}

func TestLatestSucceededFor(t *testing.T) {
	q, c, first, _ := twoScans(t)
	ctx := context.Background()
	v, ok, err := q.LatestSucceededFor(ctx, imageID("a"))
	if err != nil || !ok || v.ID != first.ID || v.Counts == nil {
		t.Fatalf("LatestSucceededFor(a) = %+v, %v, %v", v, ok, err)
	}
	// A newer failed scan doesn't replace it.
	mustEnqueue(t, q, refReq(imageID("a"), "nginx:1.25.3"))
	runToEnd(t, q, c, false, nil)
	if v, ok, _ := q.LatestSucceededFor(ctx, imageID("a")); !ok || v.ID != first.ID {
		t.Fatalf("after a failed scan: %+v, %v", v, ok)
	}
	if _, ok, err := q.LatestSucceededFor(ctx, imageID("c")); ok || err != nil {
		t.Fatalf("never scanned: ok=%v err=%v", ok, err)
	}
}

func TestEnqueueCandidateTrigger(t *testing.T) {
	q, _, conn := newTestQueue(t)
	bob := createUser(t, conn, "bob")
	j := mustEnqueue(t, q, Request{ImageID: imageID("a"), ImageRef: "nginx:1.27.3", Trigger: TriggerCandidate, UserID: &bob})
	if j.Trigger != TriggerCandidate {
		t.Fatalf("trigger = %q", j.Trigger)
	}
}

func TestEnqueuePullTrigger(t *testing.T) {
	q, _, conn := newTestQueue(t)
	bob := createUser(t, conn, "bob")
	j := mustEnqueue(t, q, Request{ImageID: imageID("a"), ImageRef: "nginx:1.27.3", Trigger: TriggerPull, UserID: &bob})
	if j.Trigger != TriggerPull || j.TriggeredByUserID == nil || *j.TriggeredByUserID != bob {
		t.Fatalf("job = %+v, want trigger pull by bob", j)
	}
}

// Findings never change once stored, so polling must not load them each time.
func TestCompareIsRemembered(t *testing.T) {
	q, _, first, second := twoScans(t)
	ctx := context.Background()
	_, _, want, err := q.CompareOrdered(ctx, first.ID, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.store.DB.Exec(`DELETE FROM scan_vulnerabilities`); err != nil {
		t.Fatal(err)
	}
	if _, _, got, err := q.CompareOrdered(ctx, first.ID, second.ID); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("second comparison = %+v (%v), want the remembered one", got, err)
	}
	if _, _, got, _ := q.CompareOrdered(ctx, second.ID, first.ID); reflect.DeepEqual(got, want) {
		t.Error("the other direction got the same comparison")
	}
	if _, err := q.store.DB.Exec(`DELETE FROM scan_jobs WHERE id = ?`, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := q.CompareOrdered(ctx, first.ID, second.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v after the scan was deleted, want ErrNotFound", err)
	}
	for i := range maxComparisons + 5 {
		q.remember([2]string{fmt.Sprint(i)}, want)
	}
	if n := len(q.comparisons); n > maxComparisons {
		t.Errorf("%d comparisons kept, want at most %d", n, maxComparisons)
	}
}

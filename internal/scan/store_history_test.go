package scan

import (
	"context"
	"testing"
)

func refReq(id, ref string) Request {
	return Request{ImageID: id, ImageRef: ref, Trigger: TriggerSchedule, ScheduleID: scheduleID, ScheduleName: "nightly"}
}

func history(t *testing.T, q *Queue, repo string) []JobView {
	t.Helper()
	vs, err := q.History(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func TestListByRepository_AcrossTagsNewestFirst(t *testing.T) {
	q, c, _ := newTestQueue(t)
	a := mustEnqueue(t, q, refReq(imageID("a"), "nginx:1.25.3"))
	runToEnd(t, q, c, true, nil)
	b := mustEnqueue(t, q, refReq(imageID("a"), "nginx:1.25.3"))
	runToEnd(t, q, c, false, nil)
	cc := mustEnqueue(t, q, refReq(imageID("b"), "nginx:1.27.3"))
	mustEnqueue(t, q, refReq(imageID("c"), "redis:7"))

	eqIDs(t, history(t, q, "nginx"), cc.ID, b.ID, a.ID)
}

func TestListByRepository_ExcludesPrefixCollisions(t *testing.T) {
	q, _, _ := newTestQueue(t)
	nginx := mustEnqueue(t, q, refReq(imageID("a"), "nginx:1"))
	mustEnqueue(t, q, refReq(imageID("b"), "nginx-proxy:1"))
	nested := mustEnqueue(t, q, refReq(imageID("c"), "nginx/x:1"))
	app := mustEnqueue(t, q, refReq(imageID("d"), "localhost:5000/app:1"))
	mustEnqueue(t, q, refReq(imageID("e"), "")) // untagged

	eqIDs(t, history(t, q, "nginx"), nginx.ID)
	eqIDs(t, history(t, q, "nginx/x"), nested.ID)
	eqIDs(t, history(t, q, "localhost"))
	eqIDs(t, history(t, q, "localhost:5000/app"), app.ID)
}

func TestListByRepository_AllStatusesWithCountsOnlyWhenSucceeded(t *testing.T) {
	q, c, _ := newTestQueue(t)
	crit := []Vulnerability{{Target: "os", VulnerabilityID: "CVE-1", PkgName: "openssl", InstalledVersion: "1", Severity: SeverityCritical}}
	mustEnqueue(t, q, refReq(imageID("a"), "nginx:1"))
	runToEnd(t, q, c, true, crit)
	mustEnqueue(t, q, refReq(imageID("a"), "nginx:1"))
	runToEnd(t, q, c, false, nil)
	mustEnqueue(t, q, refReq(imageID("a"), "nginx:1")) // stays queued

	vs := history(t, q, "nginx")
	if len(vs) != 3 {
		t.Fatalf("got %d jobs, want 3", len(vs))
	}
	want := []Status{StatusQueued, StatusFailed, StatusSucceeded}
	for i, v := range vs {
		if v.Status != want[i] {
			t.Errorf("job %d status = %s, want %s", i, v.Status, want[i])
		}
		if (v.Counts != nil) != (v.Status == StatusSucceeded) {
			t.Errorf("job %d (%s) counts = %v", i, v.Status, v.Counts)
		}
	}
	if vs[2].Counts.Critical != 1 {
		t.Errorf("critical = %d, want 1", vs[2].Counts.Critical)
	}
}

func TestListByRepository_UnicodeRepo(t *testing.T) {
	q, _, _ := newTestQueue(t)
	j := mustEnqueue(t, q, refReq(imageID("a"), "réseau/app:1"))
	mustEnqueue(t, q, refReq(imageID("b"), "réseau/app2:1"))

	eqIDs(t, history(t, q, "réseau/app"), j.ID)
}

func TestListByRepository_UnknownIsEmpty(t *testing.T) {
	q, _, _ := newTestQueue(t)
	mustEnqueue(t, q, refReq(imageID("a"), "nginx:1"))

	if vs := history(t, q, "postgres"); vs == nil || len(vs) != 0 {
		t.Fatalf("history = %#v, want an empty, non-nil slice", vs)
	}
}

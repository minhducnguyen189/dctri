package scan

import (
	"context"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

// runToEnd claims the next job and finishes it; ok decides succeeded or failed.
func runToEnd(t *testing.T, q *Queue, c *clock, ok bool, vulns []Vulnerability) Job {
	t.Helper()
	ctx := context.Background()
	j, found, err := q.store.claimNext(ctx, c.now())
	if err != nil || !found {
		t.Fatalf("claimNext = %v, %v", found, err)
	}
	c.t = c.t.Add(time.Minute)
	if ok {
		err = q.store.finishSucceeded(ctx, j.ID, DBInfo{TrivyVersion: "0.77.0"}, vulns, c.now())
	} else {
		err = q.store.finishFailed(ctx, j.ID, "boom", c.now())
	}
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func viewIDs(vs []JobView) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.ID
	}
	return out
}

func eqIDs(t *testing.T, got []JobView, want ...string) {
	t.Helper()
	g := viewIDs(got)
	if len(g) != len(want) {
		t.Fatalf("ids = %v, want %v", g, want)
	}
	for i := range g {
		if g[i] != want[i] {
			t.Fatalf("ids = %v, want %v", g, want)
		}
	}
}

func TestListActive_RunningFirstThenFIFO(t *testing.T) {
	q, c, _ := newTestQueue(t)
	ctx := context.Background()
	a := mustEnqueue(t, q, scheduleReq(imageID("a")))
	b := mustEnqueue(t, q, scheduleReq(imageID("b")))
	cc := mustEnqueue(t, q, scheduleReq(imageID("c")))
	runToEnd(t, q, c, true, nil)                                  // a finishes
	if _, _, err := q.store.claimNext(ctx, c.now()); err != nil { // b running
		t.Fatal(err)
	}
	d := mustEnqueue(t, q, scheduleReq(imageID("d")))
	got, err := q.Active(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eqIDs(t, got, b.ID, cc.ID, d.ID)
	if got[0].Status != StatusRunning || got[1].Status != StatusQueued {
		t.Fatalf("statuses = %s, %s", got[0].Status, got[1].Status)
	}
	_ = a
}

func TestListRecent_NewestFirst_Limit(t *testing.T) {
	q, c, _ := newTestQueue(t)
	var last []string
	for i := 0; i < 55; i++ {
		mustEnqueue(t, q, scheduleReq(imageID("a")))
		j := runToEnd(t, q, c, i%2 == 0, nil)
		last = append([]string{j.ID}, last...)
	}
	mustEnqueue(t, q, scheduleReq(imageID("b"))) // queued: never in recent
	got, err := q.Recent(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	eqIDs(t, got, last[:50]...)
}

func TestLatestPerImage_ActiveWinsOverFinished(t *testing.T) {
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	runToEnd(t, q, c, true, nil)
	active := mustEnqueue(t, q, scheduleReq(imageID("a")))
	mustEnqueue(t, q, scheduleReq(imageID("b")))
	got, err := q.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != active.ID || got[0].Status != StatusQueued || got[1].ImageID != imageID("b") {
		t.Fatalf("latest = %+v", got)
	}
	if got[0].Counts != nil {
		t.Fatalf("queued job has counts %+v", got[0].Counts)
	}
}

func TestLatestPerImage_Counts_DistinctAcrossTargets(t *testing.T) {
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	v := func(target, id, pkg string, sev Severity) Vulnerability {
		return Vulnerability{Target: target, VulnerabilityID: id, PkgName: pkg, InstalledVersion: "1.0", Severity: sev}
	}
	runToEnd(t, q, c, true, []Vulnerability{
		v("app/a.lock", "CVE-1", "lodash", SeverityHigh),
		v("app/b.lock", "CVE-1", "lodash", SeverityHigh), // same finding, other target
		v("os", "CVE-2", "openssl", SeverityCritical),
		v("os", "CVE-3", "zlib", SeverityMedium),
		v("os", "CVE-4", "zlib", SeverityMedium),
		v("os", "CVE-5", "bash", SeverityUnknown),
	})
	got, err := q.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Counts{Critical: 1, High: 1, Medium: 2, Low: 0, Unknown: 1}
	if len(got) != 1 || got[0].Counts == nil || *got[0].Counts != want {
		t.Fatalf("counts = %+v, want %+v", got[0].Counts, want)
	}
}

func TestLatestPerImage_CountsOnlyForSucceeded(t *testing.T) {
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	runToEnd(t, q, c, true, nil)
	mustEnqueue(t, q, scheduleReq(imageID("b")))
	runToEnd(t, q, c, false, nil)
	got, err := q.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Counts == nil || *got[0].Counts != (Counts{}) {
		t.Fatalf("succeeded with no findings: counts = %+v, want zeros", got[0].Counts)
	}
	if got[1].Counts != nil || got[1].Error != "boom" {
		t.Fatalf("failed job = %+v", got[1])
	}
}

func TestLatestSucceededPerImage_SkipsNewerFailedAndActive(t *testing.T) {
	q, c, _ := newTestQueue(t)
	crit := []Vulnerability{{Target: "os", VulnerabilityID: "CVE-1", PkgName: "openssl", InstalledVersion: "1", Severity: SeverityCritical}}
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	okA := runToEnd(t, q, c, true, crit)
	mustEnqueue(t, q, scheduleReq(imageID("b")))
	okB := runToEnd(t, q, c, true, nil)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	runToEnd(t, q, c, false, nil)                // a: newer failed
	mustEnqueue(t, q, scheduleReq(imageID("b"))) // b: newer queued
	got, err := q.LatestSucceeded(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	eqIDs(t, got, okA.ID, okB.ID)
	if got[0].Status != StatusSucceeded || got[0].Counts == nil || got[0].Counts.Critical != 1 {
		t.Fatalf("a = %+v counts %+v", got[0].Job, got[0].Counts)
	}
}

func TestLatestSucceededPerImage_OmitsNeverSucceeded(t *testing.T) {
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	runToEnd(t, q, c, false, nil)
	mustEnqueue(t, q, scheduleReq(imageID("b")))
	got, err := q.LatestSucceeded(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("latest succeeded = %+v, want empty non-nil", got)
	}
}

func TestLatestSucceededPerImage_NewestOfSeveral(t *testing.T) {
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	runToEnd(t, q, c, true, nil)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	second := runToEnd(t, q, c, true, nil)
	got, err := q.LatestSucceeded(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	eqIDs(t, got, second.ID)
}

func TestList_DeletedUser_UsernameNull(t *testing.T) {
	q, c, conn := newTestQueue(t)
	ctx := context.Background()
	bob := createUser(t, conn, "bob")
	alice := createUser(t, conn, "alice")
	mustEnqueue(t, q, Request{ImageID: imageID("a"), ImageRef: "nginx:1.27", Trigger: TriggerUser, UserID: &bob})
	runToEnd(t, q, c, true, nil)
	mustEnqueue(t, q, Request{ImageID: imageID("b"), ImageRef: "redis:7", Trigger: TriggerUser, UserID: &alice})
	mustEnqueue(t, q, scheduleReq(imageID("c")))
	if _, err := (&auth.UserStore{DB: conn}).Delete(ctx, bob); err != nil {
		t.Fatal(err)
	}
	recent, err := q.Recent(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || recent[0].Username != nil || recent[0].Trigger != TriggerUser {
		t.Fatalf("recent = %+v, want bob's job with nil username", recent)
	}
	active, err := q.Active(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if active[0].Username == nil || *active[0].Username != "alice" {
		t.Fatalf("alice's job username = %v", active[0].Username)
	}
	if active[1].Username != nil || active[1].Trigger != TriggerSchedule || active[1].ScheduleName != nil {
		t.Fatalf("schedule job = %+v", active[1])
	}
}

// Story 022: the name stored with the scan outlives its schedule.
func TestView_ScheduleName(t *testing.T) {
	q, _, conn := newTestQueue(t)
	ctx := context.Background()
	const schedID = "01900000-0000-7000-8000-000000000030"
	at := testStart.UTC().Format(timeLayout)
	if _, err := conn.Exec(`INSERT INTO schedules (id, name, frequency, time_of_day, scope, created_at, updated_at)
		VALUES (?, 'nightly', 'daily', '02:00', 'all', ?, ?)`, schedID, at, at); err != nil {
		t.Fatal(err)
	}
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	if _, err := conn.Exec(`UPDATE scan_jobs SET schedule_id = ?, schedule_name = 'nightly' WHERE id = ?`, schedID, j.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`DELETE FROM schedules WHERE id = ?`, schedID); err != nil {
		t.Fatal(err)
	}
	v, err := q.View(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.ScheduleName == nil || *v.ScheduleName != "nightly" {
		t.Fatalf("ScheduleName = %v, want nightly", v.ScheduleName)
	}
}

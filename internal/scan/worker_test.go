package scan

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

type fakeEngine struct{ err error }

func (f fakeEngine) Info(context.Context) (engine.Info, error) {
	if f.err != nil {
		return engine.Info{}, f.err
	}
	return engine.Info{Kind: engine.Podman, Socket: "/var/run/docker.sock"}, nil
}

// fakeRunner answers like Trivy. db is the cached DB before an update;
// UpdateDB replaces it with updated. report is returned for any scan unless
// reports has an entry for the ref.
type fakeRunner struct {
	mu        sync.Mutex
	db        DBInfo
	updated   DBInfo
	updateErr error
	scanErr   error
	report    Report
	reports   map[string]Report
	block     bool // Scan waits for ctx to end
	calls     []string
	scanning  int
	maxActive int
	scanned   []string
}

func (f *fakeRunner) DBInfo(context.Context) (DBInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "dbinfo")
	return f.db, nil
}

func (f *fakeRunner) UpdateDB(_ context.Context, log io.Writer) error {
	io.WriteString(log, "downloading DB\n")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "update")
	if f.updateErr != nil {
		return f.updateErr
	}
	f.db = f.updated
	return nil
}

func (f *fakeRunner) Scan(ctx context.Context, socket, ref string, log io.Writer) (Report, error) {
	io.WriteString(log, "trivy says hi\n")
	f.mu.Lock()
	f.calls = append(f.calls, "scan "+ref)
	f.scanning++
	f.maxActive = max(f.maxActive, f.scanning)
	f.scanned = append(f.scanned, ref)
	block, report, err := f.block, f.report, f.scanErr
	if r, ok := f.reports[ref]; ok {
		report = r
	}
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.scanning--; f.mu.Unlock() }()
	if socket != "/var/run/docker.sock" {
		return Report{}, errors.New("wrong socket " + socket)
	}
	if block {
		<-ctx.Done()
		return Report{}, ctx.Err()
	}
	time.Sleep(time.Millisecond) // overlap would show in maxActive
	return report, err
}

func (f *fakeRunner) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func freshDB(c *clock) DBInfo {
	return DBInfo{TrivyVersion: "0.77.0", Present: true, Version: 2, UpdatedAt: c.now().Add(-23 * time.Hour)}
}

func reportFor(t *testing.T, imageID string) Report {
	t.Helper()
	r, err := parseReport(readFixture(t, "report-dctri.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.Metadata.ImageID = imageID
	return r
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// runOne enqueues a job for imageID("a"), claims it and runs it.
func runOne(t *testing.T, q *Queue, w *Worker) Job {
	t.Helper()
	ctx := context.Background()
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	claimed, ok, err := q.store.claimNext(ctx, q.now())
	if !ok || err != nil {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	w.runJob(ctx, claimed)
	got, err := q.Get(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func newWorker(q *Queue, r Runner) *Worker {
	return &Worker{Queue: q, Engine: fakeEngine{}, Runner: r, Logger: quiet()}
}

func TestRunJob_Success_SavesVulnerabilities(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c), report: reportFor(t, imageID("a"))}
	j := runOne(t, q, newWorker(q, r))

	if j.Status != StatusSucceeded || j.Error != "" || j.FinishedAt == nil || !j.FinishedAt.Equal(testStart) ||
		j.TrivyVersion != "0.77.0" || j.DBVersion != 2 || j.DBUpdatedAt == nil || !j.DBUpdatedAt.Equal(freshDB(c).UpdatedAt) {
		t.Fatalf("job = %+v", j)
	}
	vulns, err := q.Vulnerabilities(context.Background(), j.ID)
	if err != nil || len(vulns) != 6 {
		t.Fatalf("vulns = %d, %v; want 6", len(vulns), err)
	}
	v := vulns[2]
	if v.ScanID != j.ID || len(v.ID) != 36 || v.Target != "usr/local/bin/dctri" || v.VulnerabilityID != "CVE-2026-97044" ||
		v.PkgName != "stdlib" || v.InstalledVersion != "v1.27.4" || v.FixedVersion != "1.26.12, 1.27.5" ||
		v.Severity != SeverityCritical || v.Title == "" || v.PrimaryURL != "https://avd.aquasec.com/nvd/cve-2026-97044" {
		t.Fatalf("vulns[2] = %+v", v)
	}
	if got := r.callList(); strings.Join(got, ",") != "dbinfo,scan nginx:1.27" {
		t.Fatalf("calls = %v", got)
	}
}

func TestRunJob_UntaggedImage_ScansByHexID(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c), report: reportFor(t, imageID("a"))}
	w := newWorker(q, r)
	ctx := context.Background()
	mustEnqueue(t, q, refReq(imageID("a"), ""))
	claimed, _, _ := q.store.claimNext(ctx, c.now())
	w.runJob(ctx, claimed)
	if got := r.callList(); got[len(got)-1] != "scan "+strings.Repeat("a", 64) {
		t.Fatalf("calls = %v", got)
	}
}

func TestRunJob_FreshDB_NoUpdate(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c), report: reportFor(t, imageID("a"))}
	runOne(t, q, newWorker(q, r))
	for _, call := range r.callList() {
		if call == "update" {
			t.Fatal("DB 23 h old was updated")
		}
	}
}

func TestRunJob_StaleDB_UpdatesFirst(t *testing.T) {
	q, c, _ := newTestQueue(t)
	stale := freshDB(c)
	stale.UpdatedAt = c.now().Add(-25 * time.Hour)
	updated := freshDB(c)
	updated.UpdatedAt = c.now().Add(-time.Hour)
	r := &fakeRunner{db: stale, updated: updated, report: reportFor(t, imageID("a"))}
	j := runOne(t, q, newWorker(q, r))
	if got := strings.Join(r.callList(), ","); got != "dbinfo,update,dbinfo,scan nginx:1.27" {
		t.Fatalf("calls = %s", got)
	}
	if j.Status != StatusSucceeded || j.DBUpdatedAt == nil || !j.DBUpdatedAt.Equal(updated.UpdatedAt) {
		t.Fatalf("job = %+v; want the post-update DB date", j)
	}
}

func TestRunJob_NoDB_UpdatesFirst(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: DBInfo{TrivyVersion: "0.77.0"}, updated: freshDB(c), report: reportFor(t, imageID("a"))}
	j := runOne(t, q, newWorker(q, r))
	if got := strings.Join(r.callList(), ","); got != "dbinfo,update,dbinfo,scan nginx:1.27" || j.Status != StatusSucceeded {
		t.Fatalf("calls = %s, status %s", got, j.Status)
	}
}

func TestRunJob_DBUpdateFails(t *testing.T) {
	q, _, _ := newTestQueue(t)
	r := &fakeRunner{db: DBInfo{TrivyVersion: "0.77.0"}, updateErr: errors.New("init error: failed to download vulnerability DB")}
	j := runOne(t, q, newWorker(q, r))
	if j.Status != StatusFailed || j.Error != "vulnerability DB update failed: init error: failed to download vulnerability DB" {
		t.Fatalf("job = %s %q", j.Status, j.Error)
	}
	for _, call := range r.callList() {
		if strings.HasPrefix(call, "scan") {
			t.Fatal("scanned after a failed DB update")
		}
	}
}

func TestRunJob_DBStillMissingAfterUpdate(t *testing.T) {
	q, _, _ := newTestQueue(t)
	r := &fakeRunner{db: DBInfo{TrivyVersion: "0.77.0"}, updated: DBInfo{TrivyVersion: "0.77.0"}}
	j := runOne(t, q, newWorker(q, r))
	if j.Status != StatusFailed || j.Error != "vulnerability DB update failed: no DB after the download" {
		t.Fatalf("job = %s %q", j.Status, j.Error)
	}
}

func TestRunJob_ScanFails_StoresTrivyError(t *testing.T) {
	q, c, _ := newTestQueue(t)
	msg := `run error: image scan error: unable to find the specified image "nginx:1.27" in ["docker"]`
	r := &fakeRunner{db: freshDB(c), scanErr: errors.New(msg)}
	j := runOne(t, q, newWorker(q, r))
	if j.Status != StatusFailed || j.Error != msg || j.FinishedAt == nil {
		t.Fatalf("job = %+v", j)
	}
}

func TestRunJob_ImageIDMismatch(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c), report: reportFor(t, imageID("b"))}
	j := runOne(t, q, newWorker(q, r))
	if j.Status != StatusFailed || j.Error != "image changed since it was queued (now bbbbbbbbbbbb)" {
		t.Fatalf("job = %s %q", j.Status, j.Error)
	}
	if v, _ := q.Vulnerabilities(context.Background(), j.ID); len(v) != 0 {
		t.Fatalf("saved %d vulns for the wrong image", len(v))
	}
}

func TestRunJob_RuntimeUnavailable(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c)}
	w := newWorker(q, r)
	w.Engine = fakeEngine{err: errors.New("container runtime unavailable: no socket at /var/run/docker.sock")}
	j := runOne(t, q, w)
	if j.Status != StatusFailed || !strings.HasPrefix(j.Error, "container runtime unavailable: ") {
		t.Fatalf("job = %s %q", j.Status, j.Error)
	}
	if len(r.callList()) != 0 {
		t.Fatalf("ran trivy without a runtime: %v", r.callList())
	}
}

func TestRunJob_Timeout(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c), block: true}
	w := newWorker(q, r)
	w.Timeout = 50 * time.Millisecond
	j := runOne(t, q, w)
	if j.Status != StatusFailed || j.Error != "scan timed out after 50ms" {
		t.Fatalf("job = %s %q", j.Status, j.Error)
	}
}

func TestRunJob_Shutdown_LeavesRunning(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c), block: true}
	w := newWorker(q, r)
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	claimed, _, _ := q.store.claimNext(context.Background(), c.now())
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	w.runJob(ctx, claimed)
	got, _ := q.Get(context.Background(), j.ID)
	if got.Status != StatusRunning || got.Error != "" {
		t.Fatalf("job after shutdown = %s %q; want running for RecoverInterrupted", got.Status, got.Error)
	}
}

func TestRunJob_EmptyReport_SucceedsWithNoRows(t *testing.T) {
	q, c, _ := newTestQueue(t)
	empty, err := parseReport(readFixture(t, "report-empty.json"))
	if err != nil {
		t.Fatal(err)
	}
	empty.Metadata.ImageID = imageID("a")
	j := runOne(t, q, newWorker(q, &fakeRunner{db: freshDB(c), report: empty}))
	if v, _ := q.Vulnerabilities(context.Background(), j.ID); j.Status != StatusSucceeded || len(v) != 0 {
		t.Fatalf("job = %s, %d vulns", j.Status, len(v))
	}
}

func TestRunJob_UnknownSeverity_MapsToUnknown(t *testing.T) {
	q, c, _ := newTestQueue(t)
	rep := reportFor(t, imageID("a"))
	rep.Results[1].Vulnerabilities[0].Severity = "NEGLIGIBLE"
	j := runOne(t, q, newWorker(q, &fakeRunner{db: freshDB(c), report: rep}))
	v, _ := q.Vulnerabilities(context.Background(), j.ID)
	if j.Status != StatusSucceeded || len(v) != 6 || v[2].Severity != SeverityUnknown {
		t.Fatalf("job = %s, vulns %d, sev %s", j.Status, len(v), v[2].Severity)
	}
}

func TestWorker_RunsJobsOneAtATime(t *testing.T) {
	q, c, _ := newTestQueue(t)
	refs := []string{"app:3", "app:1", "app:2"}
	r := &fakeRunner{db: freshDB(c), reports: map[string]Report{}}
	var jobs []Job
	for i, ref := range refs {
		id := imageID(string(rune('a' + i)))
		r.reports[ref] = reportFor(t, id)
		jobs = append(jobs, mustEnqueue(t, q, refReq(id, ref)))
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { newWorker(q, r).Run(ctx); close(done) }()
	waitFor(t, func() bool {
		j, _ := q.Get(context.Background(), jobs[2].ID)
		return j.Status == StatusSucceeded
	})
	cancel()
	<-done

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.maxActive != 1 {
		t.Fatalf("max concurrent scans = %d, want 1", r.maxActive)
	}
	if strings.Join(r.scanned, ",") != strings.Join(refs, ",") {
		t.Fatalf("scan order = %v, want enqueue order %v", r.scanned, refs)
	}
	for _, j := range jobs {
		if got, _ := q.Get(context.Background(), j.ID); got.Status != StatusSucceeded {
			t.Fatalf("job %s = %s", j.ImageRef, got.Status)
		}
	}
}

func TestWorker_WakesOnEnqueue(t *testing.T) {
	q, c, _ := newTestQueue(t)
	r := &fakeRunner{db: freshDB(c), report: reportFor(t, imageID("a"))}
	w := newWorker(q, r)
	w.PollInterval = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.Run(ctx)
	time.Sleep(20 * time.Millisecond) // let the worker go idle first
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	waitFor(t, func() bool {
		got, _ := q.Get(context.Background(), j.ID)
		return got.Status == StatusSucceeded
	})
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 5s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A result that can't be saved (a full disk) must not leave the job running
// for ever: its image could never be scanned again without a restart.
func TestWorker_RecordsTheEndOnceTheDatabaseWorksAgain(t *testing.T) {
	q, c, conn := newTestQueue(t)
	if _, err := conn.Exec(`CREATE TRIGGER disk_full BEFORE UPDATE OF finished_at ON scan_jobs
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	w := newWorker(q, &fakeRunner{db: freshDB(c), report: reportFor(t, imageID("a"))})
	w.PollInterval = 5 * time.Millisecond
	j := runOne(t, q, w)
	if j.Status != StatusRunning {
		t.Fatalf("status = %s while nothing can be saved", j.Status)
	}
	if _, err := conn.Exec(`DROP TRIGGER disk_full`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, func() bool {
		got, err := q.Get(context.Background(), j.ID)
		return err == nil && got.Status == StatusFailed && strings.Contains(got.Error, "disk full")
	})
}

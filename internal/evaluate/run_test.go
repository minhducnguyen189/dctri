package evaluate

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// scheduleID is a stored schedule for scans nobody triggered.
const scheduleID = "01900000-0000-7000-8000-000000000030"

var testNow = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func imageID(d string) string { return "sha256:" + strings.Repeat(d, 64) }

var (
	currentID   = imageID("a")
	candidateID = imageID("b")
)

// scans is the real scan.Queue whose Enqueue finishes the job at once, as if
// the worker ran it: succeeded unless the image is in fail.
type scans struct {
	*scan.Queue
	db       *sql.DB
	fail     map[string]string // image id → scan error
	deleted  map[string]bool   // image id → its scan is deleted before the evaluation next reads it
	enqueued []scan.Request
}

func (s *scans) Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error) {
	s.enqueued = append(s.enqueued, r)
	j, created, err := s.Queue.Enqueue(ctx, r)
	if err != nil {
		return j, created, err
	}
	status, msg := "succeeded", ""
	if m, ok := s.fail[r.ImageID]; ok {
		status, msg = "failed", m
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE scan_jobs SET status = ?, error = ?, started_at = queued_at, finished_at = queued_at WHERE id = ?`,
		status, msg, j.ID); err != nil {
		return j, created, err
	}
	return j, created, nil
}

func (s *scans) Get(ctx context.Context, id string) (scan.Job, error) {
	j, err := s.Queue.Get(ctx, id)
	if err == nil && s.deleted[j.ImageID] {
		if err := s.Queue.Delete(ctx, id); err != nil {
			return scan.Job{}, err
		}
		return s.Queue.Get(ctx, id)
	}
	return j, err
}

type fakeEngine struct {
	tags     []engine.ImageTag
	result   engine.PullResult
	err      error
	pulled   []string
	progress []engine.PullProgress
	block    chan struct{} // when set, PullImage waits on it after reporting progress
	started  chan struct{}
}

func (f *fakeEngine) ImageDetail(_ context.Context, id string) (engine.ImageDetail, error) {
	if "sha256:"+id != currentID {
		return engine.ImageDetail{}, engine.ErrImageNotFound
	}
	return engine.ImageDetail{ID: currentID, Tags: f.tags}, nil
}

func (f *fakeEngine) PullImage(ctx context.Context, ref string, progress func(engine.PullProgress)) (engine.PullResult, error) {
	f.pulled = append(f.pulled, ref)
	for _, p := range f.progress {
		progress(p)
	}
	if f.block != nil {
		close(f.started)
		select {
		case <-f.block:
		case <-ctx.Done():
			return engine.PullResult{}, ctx.Err()
		}
	}
	return f.result, f.err
}

type env struct {
	svc    *Service
	scans  *scans
	engine *fakeEngine
	db     *sql.DB
	user   string
	now    time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Open(ctx, filepath.Join(t.TempDir(), "dctri.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		t.Fatal(err)
	}
	u, err := (&auth.UserStore{DB: conn}).Create(ctx, "bob", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO schedules (id, name, frequency, time_of_day, scope, created_at, updated_at)
		VALUES (?, 'nightly', 'daily', '02:00', 'all', ?, ?)`, scheduleID, testNow.Format(timeLayout), testNow.Format(timeLayout)); err != nil {
		t.Fatal(err)
	}
	e := &env{db: conn, user: u.ID, now: testNow}
	clock := func() time.Time { return e.now }
	e.scans = &scans{Queue: scan.NewQueue(&scan.Store{DB: conn}, clock), db: conn, fail: map[string]string{}}
	e.engine = &fakeEngine{
		tags:   []engine.ImageTag{{Repository: "nginx", Tag: "1.25.3"}},
		result: engine.PullResult{ImageID: candidateID, Size: 187_000_000, Downloaded: true},
	}
	e.svc = New(conn, e.scans, e.engine, clock)
	e.svc.WaitInterval = time.Millisecond
	return e
}

func (e *env) start(t *testing.T, tag string) Evaluation {
	t.Helper()
	ev, created, err := e.svc.Start(context.Background(), Request{ImageID: currentID, Ref: "nginx:1.25.3", Tag: tag, UserID: e.user})
	if err != nil || !created {
		t.Fatalf("Start = %v, created %v", err, created)
	}
	return ev
}

// runNext claims and runs one evaluation, then returns its view.
func (e *env) runNext(t *testing.T) View {
	t.Helper()
	ctx := context.Background()
	ev, ok, err := e.svc.store.claimNext(ctx, e.now)
	if err != nil || !ok {
		t.Fatalf("claimNext = %v, %v", ok, err)
	}
	e.svc.run(ctx, ev)
	v, err := e.svc.Get(ctx, ev.ID)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// seedScan stores a succeeded scan of the current image that finished at.
func (e *env) seedScan(t *testing.T, at time.Time) string {
	t.Helper()
	j, _, err := e.scans.Queue.Enqueue(context.Background(), scan.Request{ImageID: currentID, ImageRef: "nginx:1.25.3", Trigger: scan.TriggerSchedule,
		ScheduleID: scheduleID, ScheduleName: "nightly"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE scan_jobs SET status = 'succeeded', started_at = ?, finished_at = ? WHERE id = ?`,
		at.Format(timeLayout), at.Format(timeLayout), j.ID); err != nil {
		t.Fatal(err)
	}
	return j.ID
}

func TestReusesFreshCurrentScan(t *testing.T) {
	e := newEnv(t)
	cur := e.seedScan(t, testNow.Add(-3*time.Hour))
	e.start(t, "1.27.3")
	v := e.runNext(t)
	if v.Status != StatusSucceeded || v.CurrentScanID == nil || *v.CurrentScanID != cur || !v.CurrentScanReused ||
		v.CurrentScanFinishedAt == nil || !v.CurrentScanFinishedAt.Equal(testNow.Add(-3*time.Hour)) {
		t.Fatalf("view = %+v", v.Evaluation)
	}
	if len(e.scans.enqueued) != 1 || e.scans.enqueued[0].ImageID != candidateID ||
		e.scans.enqueued[0].Trigger != scan.TriggerCandidate || e.scans.enqueued[0].ImageRef != "nginx:1.27.3" {
		t.Fatalf("enqueued = %+v", e.scans.enqueued)
	}
	if v.Result == nil || v.Result.CurrentScan.ID != cur || v.Result.CandidateScan.ID != *v.CandidateScanID {
		t.Fatalf("result = %+v", v.Result)
	}
	if v.PulledSize != 187_000_000 || !v.Downloaded || v.CandidateImageID == nil || *v.CandidateImageID != candidateID {
		t.Fatalf("pull fields = %+v", v.Evaluation)
	}
	if got := e.engine.pulled; len(got) != 1 || got[0] != "nginx:1.27.3" {
		t.Fatalf("pulled %v", got)
	}
}

func TestRescansStaleCurrentScan(t *testing.T) {
	e := newEnv(t)
	old := e.seedScan(t, testNow.Add(-25*time.Hour))
	e.start(t, "1.27.3")
	v := e.runNext(t)
	if v.Status != StatusSucceeded || v.CurrentScanReused || *v.CurrentScanID == old {
		t.Fatalf("view = %+v", v.Evaluation)
	}
	if len(e.scans.enqueued) != 2 || e.scans.enqueued[0].ImageID != currentID {
		t.Fatalf("enqueued = %+v", e.scans.enqueued)
	}
}

// AC 3: never scanned → the current image is scanned first, then the candidate.
func TestScansNeverScannedCurrentFirst(t *testing.T) {
	e := newEnv(t)
	e.start(t, "1.27.3")
	v := e.runNext(t)
	if v.Status != StatusSucceeded {
		t.Fatalf("status %s (%s)", v.Status, v.Error)
	}
	got := e.scans.enqueued
	if len(got) != 2 || got[0].ImageID != currentID || got[0].ImageRef != "nginx:1.25.3" ||
		got[1].ImageID != candidateID || got[0].Trigger != scan.TriggerCandidate || *got[0].UserID != e.user {
		t.Fatalf("enqueued = %+v", got)
	}
}

// AC 4: a failed pull records the engine's error and creates no candidate scan.
func TestPullFailureCreatesNoScan(t *testing.T) {
	e := newEnv(t)
	e.seedScan(t, testNow.Add(-time.Hour))
	e.engine.err = &engine.PullError{Code: engine.PullNotFound, Message: "manifest unknown: manifest unknown"}
	e.start(t, "1.29.0")
	v := e.runNext(t)
	if v.Status != StatusFailed || v.Step != StepPull || v.ErrorCode != "not_found" || v.Error != "manifest unknown: manifest unknown" {
		t.Fatalf("view = %+v", v.Evaluation)
	}
	if v.CandidateScanID != nil || len(e.scans.enqueued) != 0 {
		t.Fatalf("candidate scan created: %v, enqueued %+v", v.CandidateScanID, e.scans.enqueued)
	}
	var n int
	e.db.QueryRow(`SELECT count(*) FROM scan_jobs WHERE image_id = ?`, candidateID).Scan(&n)
	if n != 0 {
		t.Fatalf("%d candidate scans in scan_jobs", n)
	}
}

func TestPullRuntimeDown(t *testing.T) {
	e := newEnv(t)
	e.seedScan(t, testNow.Add(-time.Hour))
	e.engine.err = errors.Join(engine.ErrUnavailable, errors.New("dial unix"))
	e.start(t, "1.27.3")
	if v := e.runNext(t); v.Status != StatusFailed || v.ErrorCode != "failed" || v.Error != "container runtime unavailable" {
		t.Fatalf("view = %+v", v.Evaluation)
	}
}

func TestCandidateScanFailure(t *testing.T) {
	e := newEnv(t)
	e.seedScan(t, testNow.Add(-time.Hour))
	e.scans.fail[candidateID] = "scan timed out after 15m0s"
	e.start(t, "1.27.3")
	v := e.runNext(t)
	if v.Status != StatusFailed || v.Step != StepCandidateScan || v.ErrorCode != CodeScanFailed ||
		v.Error != "scan timed out after 15m0s" || v.FailedScanID() == nil || *v.FailedScanID() != *v.CandidateScanID {
		t.Fatalf("view = %+v", v.Evaluation)
	}
}

func TestCurrentScanFailure(t *testing.T) {
	e := newEnv(t)
	e.scans.fail[currentID] = "image changed since it was queued"
	e.start(t, "1.27.3")
	v := e.runNext(t)
	if v.Status != StatusFailed || v.Step != StepCurrentScan || *v.FailedScanID() != *v.CurrentScanID || len(e.engine.pulled) != 0 {
		t.Fatalf("view = %+v, pulled %v", v.Evaluation, e.engine.pulled)
	}
}

func TestScanDeletedWhileWaiting(t *testing.T) {
	e := newEnv(t)
	e.scans.deleted = map[string]bool{currentID: true}
	e.start(t, "1.27.3")
	v := e.runNext(t)
	if v.Status != StatusFailed || v.Step != StepCurrentScan || v.ErrorCode != CodeScanFailed ||
		v.Error != "the scan was deleted" || v.FailedScanID() != nil {
		t.Fatalf("view = %+v", v.Evaluation)
	}
}

func TestSameDigestCandidate(t *testing.T) {
	e := newEnv(t)
	cur := e.seedScan(t, testNow.Add(-time.Hour))
	e.engine.result = engine.PullResult{ImageID: currentID, Size: 187_000_000}
	e.start(t, "1.25")
	v := e.runNext(t)
	if v.Status != StatusSucceeded || *v.CandidateScanID != cur || len(e.scans.enqueued) != 0 || v.Result == nil {
		t.Fatalf("view = %+v enqueued %+v", v.Evaluation, e.scans.enqueued)
	}
}

func TestProgressVisibleWhilePulling(t *testing.T) {
	e := newEnv(t)
	e.seedScan(t, testNow.Add(-time.Hour))
	e.engine.progress = []engine.PullProgress{{Current: 112, Total: 187, Layers: 3, LayersDone: 1}}
	e.engine.block, e.engine.started = make(chan struct{}), make(chan struct{})
	ev := e.start(t, "1.27.3")
	done := make(chan View)
	go func() { done <- e.runNext(t) }()
	<-e.engine.started
	v, err := e.svc.Get(context.Background(), ev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != StatusRunning || v.Step != StepPull || v.Progress == nil || v.Progress.Current != 112 {
		t.Fatalf("while pulling: %+v progress %+v", v.Evaluation, v.Progress)
	}
	close(e.engine.block)
	if v := <-done; v.Progress != nil || v.Status != StatusSucceeded {
		t.Fatalf("after: %+v progress %+v", v.Evaluation, v.Progress)
	}
}

func TestRecoverInterrupted(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.start(t, "1.27.3")
	e.start(t, "1.25.5")
	if _, _, err := e.svc.store.claimNext(ctx, e.now); err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.RecoverInterrupted(ctx)
	if err != nil || n != 1 {
		t.Fatalf("RecoverInterrupted = %d, %v", n, err)
	}
	list, _ := e.svc.List(ctx, currentID)
	byTag := map[string]View{}
	for _, v := range list {
		byTag[v.CandidateTag] = v
	}
	if v := byTag["1.27.3"]; v.Status != StatusFailed || v.ErrorCode != CodeInterrupted {
		t.Fatalf("interrupted = %+v", v.Evaluation)
	}
	if v := byTag["1.25.5"]; v.Status != StatusQueued {
		t.Fatalf("queued one = %+v", v.Evaluation)
	}
}

func TestOneActivePerTag(t *testing.T) {
	e := newEnv(t)
	first := e.start(t, "1.27.3")
	again, created, err := e.svc.Start(context.Background(), Request{ImageID: currentID, Ref: "nginx:1.25.3", Tag: "1.27.3", UserID: e.user})
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("second Start = %v created=%v id=%s", err, created, again.ID)
	}
}

func TestRunsInOrderWithBlockedBy(t *testing.T) {
	e := newEnv(t)
	e.seedScan(t, testNow.Add(-time.Hour))
	a := e.start(t, "1.25.5")
	b := e.start(t, "1.27.3")
	ctx := context.Background()
	if v, _ := e.svc.Get(ctx, b.ID); v.BlockedBy != "1.25.5" {
		t.Fatalf("BlockedBy = %q", v.BlockedBy)
	}
	if v, _ := e.svc.Get(ctx, a.ID); v.BlockedBy != "" {
		t.Fatalf("first BlockedBy = %q", v.BlockedBy)
	}
	if v := e.runNext(t); v.ID != a.ID {
		t.Fatalf("ran %s first", v.CandidateTag)
	}
	if v := e.runNext(t); v.ID != b.ID {
		t.Fatalf("ran %s second", v.CandidateTag)
	}
}

func TestStartValidation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		r     Request
		field string
	}{
		"bad image id":    {Request{ImageID: "sha256:abc", Ref: "nginx:1.25.3", Tag: "1", UserID: e.user}, "imageId"},
		"ref without tag": {Request{ImageID: currentID, Ref: "nginx", Tag: "1", UserID: e.user}, "ref"},
		"port is not tag": {Request{ImageID: currentID, Ref: "localhost:5000/app", Tag: "1", UserID: e.user}, "ref"},
		"bad tag":         {Request{ImageID: currentID, Ref: "nginx:1.25.3", Tag: "-x", UserID: e.user}, "tag"},
		"long tag":        {Request{ImageID: currentID, Ref: "nginx:1.25.3", Tag: strings.Repeat("a", 129), UserID: e.user}, "tag"},
		"not image's tag": {Request{ImageID: currentID, Ref: "nginx:1.27.3", Tag: "1", UserID: e.user}, "ref"},
	} {
		_, _, err := e.svc.Start(ctx, tc.r)
		var be *BadRequestError
		if !errors.As(err, &be) || be.Field != tc.field || !errors.Is(err, ErrBadRequest) {
			t.Errorf("%s: err = %v, want bad %s", name, err, tc.field)
		}
	}
	_, _, err := e.svc.Start(ctx, Request{ImageID: imageID("c"), Ref: "nginx:1.25.3", Tag: "1", UserID: e.user})
	if !errors.Is(err, engine.ErrImageNotFound) {
		t.Errorf("unknown image: err = %v", err)
	}
}

func TestListNewestPerTag(t *testing.T) {
	e := newEnv(t)
	e.seedScan(t, testNow.Add(-time.Hour))
	ctx := context.Background()
	e.start(t, "1.27.3")
	e.runNext(t)
	e.now = e.now.Add(time.Minute)
	second := e.start(t, "1.27.3")
	e.runNext(t)
	e.start(t, "1.25.5")
	list, err := e.svc.List(ctx, currentID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].CandidateTag != "1.25.5" || list[1].ID != second.ID || list[1].Result == nil {
		t.Fatalf("list = %+v", list)
	}
	if other, _ := e.svc.List(ctx, imageID("c")); len(other) != 0 {
		t.Fatalf("other image list = %+v", other)
	}
}

// A database that refuses the end (a full disk) must not leave the evaluation
// running until a restart.
func TestEndIsSavedOnceTheDatabaseWorksAgain(t *testing.T) {
	e := newEnv(t)
	e.seedScan(t, testNow.Add(-time.Hour))
	e.engine.err = &engine.PullError{Code: engine.PullNotFound, Message: "manifest unknown"}
	e.svc.PollInterval = time.Millisecond
	ev := e.start(t, "1.27.3")
	if _, err := e.db.Exec(`CREATE TRIGGER disk_full BEFORE UPDATE OF finished_at ON candidate_evaluations
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, func() { _, _ = e.db.Exec(`DROP TRIGGER disk_full`) })
	if v := e.runNext(t); v.ID != ev.ID || v.Status != StatusFailed {
		t.Errorf("status = %s, want failed", v.Status)
	}
}

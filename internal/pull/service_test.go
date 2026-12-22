package pull

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

const (
	oldID = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	newID = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	alice = "01900000-0000-7000-8000-0000000000aa"
)

// fakeEngine blocks each pull until release is closed (or receives), so
// tests can look at a running job.
type fakeEngine struct {
	mu       sync.Mutex
	local    map[string]string // ref → image id before the pull
	localErr error
	result   engine.PullResult
	err      error
	progress []engine.PullProgress
	release  chan struct{}
	started  chan string
	pulls    int
}

func (f *fakeEngine) LocalImageID(_ context.Context, ref string) (string, bool, error) {
	if f.localErr != nil {
		return "", false, f.localErr
	}
	id, ok := f.local[ref]
	return id, ok, nil
}

func (f *fakeEngine) PullImage(ctx context.Context, ref string, progress func(engine.PullProgress)) (engine.PullResult, error) {
	f.mu.Lock()
	f.pulls++
	f.mu.Unlock()
	for _, p := range f.progress {
		progress(p)
	}
	if f.started != nil {
		f.started <- ref
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return engine.PullResult{}, ctx.Err()
		}
	}
	return f.result, f.err
}

type fakeScans struct {
	mu   sync.Mutex
	reqs []scan.Request
	err  error
}

func (f *fakeScans) Enqueue(_ context.Context, r scan.Request) (scan.Job, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return scan.Job{}, false, f.err
	}
	f.reqs = append(f.reqs, r)
	return scan.Job{ID: fmt.Sprintf("scan-%d", len(f.reqs))}, true, nil
}

type fakeActivity struct {
	mu      sync.Mutex
	entries []activity.Entry
}

func (f *fakeActivity) Record(_ context.Context, e activity.Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries = append(f.entries, e)
	return nil
}

type env struct {
	svc   *Service
	eng   *fakeEngine
	scans *fakeScans
	act   *fakeActivity
	now   time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		eng:   &fakeEngine{local: map[string]string{}, result: engine.PullResult{ImageID: newID, Size: 187_000_000, Downloaded: true}},
		scans: &fakeScans{},
		act:   &fakeActivity{},
		now:   time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
	}
	e.svc = New(context.Background(), e.eng, e.scans, e.act, func() time.Time { return e.now })
	e.svc.Logger = slog.New(slog.DiscardHandler)
	return e
}

func (e *env) start(t *testing.T, ref string, scanAfter bool) Job {
	t.Helper()
	j, created, err := e.svc.Start(context.Background(), Request{Ref: ref, ScanAfter: scanAfter, UserID: alice, Username: "alice"})
	if err != nil || !created {
		t.Fatalf("Start(%s) = %v, created %v", ref, err, created)
	}
	return j
}

func (e *env) finished(t *testing.T, id string) Job {
	t.Helper()
	e.svc.Wait()
	j, err := e.svc.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if j.FinishedAt == nil {
		t.Fatalf("job %s not finished: %+v", id, j)
	}
	return j
}

func TestStart_InvalidRef(t *testing.T) {
	e := newEnv(t)
	for _, ref := range []string{"", "nginx", "nginx:", ":1.0", "nginx@sha256:abcd", "nginx:bad tag", "Nginx:1.0", "nginx:-x", "localhost:5000/app"} {
		_, _, err := e.svc.Start(context.Background(), Request{Ref: ref, UserID: alice})
		var bad *BadRequestError
		if !errors.As(err, &bad) || bad.Field != "ref" {
			t.Errorf("Start(%q) err = %v, want BadRequestError{ref}", ref, err)
		}
	}
	if _, _, err := e.svc.Start(context.Background(), Request{Ref: "nginx:1.0"}); !errors.Is(err, ErrBadRequest) {
		t.Errorf("no user: err = %v", err)
	}
}

func TestSplitRef_RegistryPort(t *testing.T) {
	repo, tag, ok := SplitRef("localhost:5000/team/app:1.2")
	if !ok || repo != "localhost:5000/team/app" || tag != "1.2" {
		t.Fatalf("SplitRef = %q %q %v", repo, tag, ok)
	}
}

func TestStart_DedupesRunningRef(t *testing.T) {
	e := newEnv(t)
	e.eng.release = make(chan struct{})
	e.eng.started = make(chan string, 1)
	first := e.start(t, "nginx:1.27.3", true)
	<-e.eng.started
	again, created, err := e.svc.Start(context.Background(), Request{Ref: "nginx:1.27.3", UserID: alice})
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("second Start = %s created %v %v; want %s, not created", again.ID, created, err, first.ID)
	}
	close(e.eng.release)
	e.finished(t, first.ID)
	if e.eng.pulls != 1 {
		t.Fatalf("pulls = %d, want 1", e.eng.pulls)
	}
}

func TestRun_ProgressVisibleWhileRunning(t *testing.T) {
	e := newEnv(t)
	e.eng.release = make(chan struct{})
	e.eng.started = make(chan string, 1)
	e.eng.progress = []engine.PullProgress{{Current: 112, Total: 187, Layers: 7, LayersDone: 4}}
	j := e.start(t, "nginx:1.27.3", false)
	<-e.eng.started
	got, err := e.svc.Get(j.ID)
	if err != nil || got.Status != StatusRunning || got.Progress != e.eng.progress[0] {
		t.Fatalf("running job = %+v, %v", got, err)
	}
	close(e.eng.release)
	if done := e.finished(t, j.ID); done.Progress != e.eng.progress[0] {
		t.Fatalf("progress after finish = %+v, want kept", done.Progress)
	}
}

func TestRun_SucceededQueuesPullScan(t *testing.T) {
	e := newEnv(t)
	j := e.finished(t, e.start(t, "nginx:1.27.3", true).ID)
	if j.Status != StatusSucceeded || j.ImageID != newID || j.Size != 187_000_000 || j.ScanID != "scan-1" {
		t.Fatalf("job = %+v", j)
	}
	if len(e.scans.reqs) != 1 {
		t.Fatalf("scans = %d, want 1", len(e.scans.reqs))
	}
	r := e.scans.reqs[0]
	if r.Trigger != scan.TriggerPull || r.ImageID != newID || r.ImageRef != "nginx:1.27.3" || r.UserID == nil || *r.UserID != alice {
		t.Fatalf("scan request = %+v", r)
	}
}

func TestRun_SucceededNoScanWhenUnchecked(t *testing.T) {
	e := newEnv(t)
	j := e.finished(t, e.start(t, "nginx:1.27.3", false).ID)
	if j.Status != StatusSucceeded || j.ScanID != "" || len(e.scans.reqs) != 0 {
		t.Fatalf("job = %+v, scans %d", j, len(e.scans.reqs))
	}
}

func TestRun_UpToDate_SameIDNoDownload_NoScan(t *testing.T) {
	e := newEnv(t)
	e.eng.local["nginx:1.25.3"] = oldID
	e.eng.result = engine.PullResult{ImageID: oldID, Size: 142, Downloaded: false}
	j := e.finished(t, e.start(t, "nginx:1.25.3", true).ID)
	if j.Status != StatusUpToDate || j.ImageID != oldID || len(e.scans.reqs) != 0 {
		t.Fatalf("job = %+v, scans %d", j, len(e.scans.reqs))
	}
}

func TestRun_TagMovedWithoutDownload_IsSucceeded(t *testing.T) {
	e := newEnv(t)
	e.eng.local["nginx:1.25"] = oldID
	e.eng.result = engine.PullResult{ImageID: newID, Downloaded: false}
	j := e.finished(t, e.start(t, "nginx:1.25", true).ID)
	if j.Status != StatusSucceeded || len(e.scans.reqs) != 1 {
		t.Fatalf("job = %+v, scans %d", j, len(e.scans.reqs))
	}
}

func TestRun_PullErrorKeepsCodeAndMessage(t *testing.T) {
	for _, code := range []engine.PullCode{engine.PullNotFound, engine.PullUnauthorized, engine.PullRateLimited,
		engine.PullUnreachable, engine.PullNoSpace, engine.PullFailed} {
		e := newEnv(t)
		e.eng.err = &engine.PullError{Code: code, Message: "registry said " + string(code)}
		j := e.finished(t, e.start(t, "nginx:9", true).ID)
		if j.Status != StatusFailed || j.ErrorCode != string(code) || j.Error != "registry said "+string(code) || len(e.scans.reqs) != 0 {
			t.Errorf("%s: job = %+v", code, j)
		}
	}
}

func TestRun_RuntimeUnavailable(t *testing.T) {
	e := newEnv(t)
	e.eng.localErr = fmt.Errorf("%w: dial unix", engine.ErrUnavailable)
	j := e.finished(t, e.start(t, "nginx:1.27.3", true).ID)
	if j.Status != StatusFailed || j.ErrorCode != CodeRuntimeUnavailable || e.eng.pulls != 0 {
		t.Fatalf("job = %+v, pulls %d", j, e.eng.pulls)
	}
}

func TestRun_ScanEnqueueFails_SucceededWithScanError(t *testing.T) {
	e := newEnv(t)
	e.scans.err = errors.New("FOREIGN KEY constraint failed")
	j := e.finished(t, e.start(t, "nginx:1.27.3", true).ID)
	if j.Status != StatusSucceeded || j.ScanID != "" || j.ScanError == "" {
		t.Fatalf("job = %+v", j)
	}
}

func TestRun_RecordsActivityOncePerJob(t *testing.T) {
	e := newEnv(t)
	e.eng.local["nginx:1.25.3"] = oldID
	ok := e.finished(t, e.start(t, "nginx:1.27.3", false).ID)
	e.eng.result = engine.PullResult{ImageID: oldID}
	e.finished(t, e.start(t, "nginx:1.25.3", false).ID)
	e.eng.err = &engine.PullError{Code: engine.PullNotFound, Message: "manifest unknown"}
	e.finished(t, e.start(t, "nginx:9", false).ID)

	want := []activity.Entry{
		{UserID: alice, Username: "alice", Action: activity.ImagePull, TargetID: ok.ImageID, TargetName: "nginx:1.27.3", Result: activity.ResultOK},
		{UserID: alice, Username: "alice", Action: activity.ImagePull, TargetID: oldID, TargetName: "nginx:1.25.3", Result: activity.ResultOK, Message: "up to date"},
		{UserID: alice, Username: "alice", Action: activity.ImagePull, TargetName: "nginx:9", Result: activity.ResultError, Message: "manifest unknown"},
	}
	if len(e.act.entries) != len(want) {
		t.Fatalf("entries = %+v", e.act.entries)
	}
	for i := range want {
		if e.act.entries[i] != want[i] {
			t.Errorf("entry %d = %+v\nwant %+v", i, e.act.entries[i], want[i])
		}
	}
}

func TestRun_NotCancelledByRequestContext(t *testing.T) {
	e := newEnv(t)
	e.eng.release = make(chan struct{})
	e.eng.started = make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	j, _, err := e.svc.Start(ctx, Request{Ref: "nginx:1.27.3", UserID: alice})
	if err != nil {
		t.Fatal(err)
	}
	<-e.eng.started
	cancel() // the request ends: the admin closed the dialog
	close(e.eng.release)
	if done := e.finished(t, j.ID); done.Status != StatusSucceeded {
		t.Fatalf("job = %+v, want succeeded", done)
	}
}

func TestPrune_FinishedAfterAnHour(t *testing.T) {
	e := newEnv(t)
	j := e.finished(t, e.start(t, "nginx:1.27.3", false).ID)
	e.now = e.now.Add(59 * time.Minute)
	if got := e.svc.List("nginx"); len(got) != 1 {
		t.Fatalf("after 59 min: %d jobs", len(got))
	}
	e.now = e.now.Add(2 * time.Minute)
	if got := e.svc.List("nginx"); len(got) != 0 {
		t.Fatalf("after 61 min: %d jobs", len(got))
	}
	if _, err := e.svc.Get(j.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get pruned = %v, want ErrNotFound", err)
	}
}

func TestPrune_CapKeepsRunning(t *testing.T) {
	e := newEnv(t)
	e.svc.MaxJobs = 2
	a := e.finished(t, e.start(t, "nginx:1", false).ID)
	e.finished(t, e.start(t, "nginx:2", false).ID)
	e.eng.release = make(chan struct{})
	e.eng.started = make(chan string, 1)
	running := e.start(t, "nginx:3", false)
	<-e.eng.started
	if _, err := e.svc.Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("oldest finished job kept: %v", err)
	}
	if j, err := e.svc.Get(running.ID); err != nil || !j.Active() {
		t.Fatalf("running job = %+v, %v", j, err)
	}
	close(e.eng.release)
	e.svc.Wait()
}

func TestList_NewestPerTagForRepository(t *testing.T) {
	e := newEnv(t)
	e.eng.err = &engine.PullError{Code: engine.PullFailed, Message: "x"}
	e.finished(t, e.start(t, "nginx:1.27.3", false).ID)
	e.eng.err = nil
	second := e.finished(t, e.start(t, "nginx:1.27.3", false).ID)
	other := e.finished(t, e.start(t, "nginx:1.26.2", false).ID)
	e.finished(t, e.start(t, "redis:7", false).ID)

	got := e.svc.List("nginx")
	if len(got) != 2 || got[0].ID != other.ID || got[1].ID != second.ID {
		t.Fatalf("List = %+v", got)
	}
}

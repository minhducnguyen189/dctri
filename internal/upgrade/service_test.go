package upgrade

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

const alice = "01900000-0000-7000-8000-0000000000aa"

var (
	oldID   = strings.Repeat("a", 64)
	newID   = strings.Repeat("b", 64)
	oldImg  = "sha256:" + strings.Repeat("1", 64)
	newImg  = "sha256:" + strings.Repeat("2", 64)
	errDown = fmt.Errorf("%w: socket gone", engine.ErrUnavailable)
)

// fakeEngine keeps containers in memory. fail makes a call ("stop", "create",
// "start new", …) return an error; hook runs before a call.
type fakeEngine struct {
	mu         sync.Mutex
	containers map[string]*engine.ContainerProbe
	calls      []string
	fail       map[string]error
	hook       func(call string)
	health     bool
	within     time.Duration
	started    func(p *engine.ContainerProbe) // the new container's state once started
	log        string
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		containers: map[string]*engine.ContainerProbe{oldID: {ID: oldID, Name: "web", ImageID: oldImg, State: "running"}},
		fail:       map[string]error{}, health: true, within: time.Minute,
		started: func(p *engine.ContainerProbe) { p.State, p.Health = "running", "healthy" },
		log:     "last words",
	}
}

func (f *fakeEngine) which(id string) string {
	if id == oldID {
		return "old"
	}
	return "new"
}

// call records name and returns its failure. f.mu is held afterwards.
func (f *fakeEngine) call(name string) error {
	if f.hook != nil {
		f.hook(name)
	}
	f.mu.Lock()
	if !strings.HasPrefix(name, "probe") {
		f.calls = append(f.calls, name)
	}
	return f.fail[name]
}

func (f *fakeEngine) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeEngine) setFail(name string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[name] = err
}

func (f *fakeEngine) find(idOrName string) *engine.ContainerProbe {
	for _, c := range f.containers {
		if c.ID == idOrName || c.Name == idOrName {
			return c
		}
	}
	return nil
}

func (f *fakeEngine) source() engine.UpgradeSource {
	return engine.UpgradeSource{
		Container: engine.ContainerRef{ID: oldID, Name: "web", State: "running"}, Label: "nginx:1.25.3", ImageID: oldImg, Repository: "nginx",
		Options: []engine.UpgradeOption{{Ref: "docker.io/library/nginx:1.27.3", Label: "nginx:1.27.3", ImageID: newImg, HasHealth: f.health, ReadyWithin: f.within}},
	}
}

func (f *fakeEngine) UpgradeSource(context.Context, string) (engine.UpgradeSource, error) {
	defer f.mu.Unlock()
	return f.source(), f.call("source")
}

func (f *fakeEngine) PlanUpgrade(context.Context, string, string, string) (*engine.UpgradePlan, error) {
	defer f.mu.Unlock()
	src := f.source()
	return &engine.UpgradePlan{Source: src, Target: src.Options[0], OldName: "web-dctri-old"}, f.call("plan")
}

func (f *fakeEngine) CreateFromPlan(_ context.Context, p *engine.UpgradePlan) (string, error) {
	defer f.mu.Unlock()
	if err := f.call("create"); err != nil {
		return "", err
	}
	f.containers[newID] = &engine.ContainerProbe{ID: newID, Name: p.Source.Container.Name, ImageID: p.Target.ImageID, State: "created"}
	return newID, f.fail["connect"]
}

func (f *fakeEngine) RenameContainer(_ context.Context, id, name string) error {
	defer f.mu.Unlock()
	if err := f.call("rename " + f.which(id) + " " + name); err != nil {
		return err
	}
	if f.find(name) != nil {
		return &engine.ActionError{Message: "name in use"}
	}
	f.containers[id].Name = name
	return nil
}

func (f *fakeEngine) ProbeContainer(_ context.Context, idOrName string) (engine.ContainerProbe, error) {
	defer f.mu.Unlock()
	if err := f.call("probe " + idOrName[:3]); err != nil {
		return engine.ContainerProbe{}, err
	}
	c := f.find(idOrName)
	if c == nil {
		return engine.ContainerProbe{}, engine.ErrContainerNotFound
	}
	return *c, nil
}

func (f *fakeEngine) ContainerLogTail(_ context.Context, id string, lines int) (string, error) {
	defer f.mu.Unlock()
	return f.log, f.call(fmt.Sprintf("logs %s %d", f.which(id), lines))
}

func (f *fakeEngine) remove(call, id string) error {
	defer f.mu.Unlock()
	if err := f.call(call); err != nil {
		return err
	}
	if f.containers[id] == nil {
		return engine.ErrContainerNotFound
	}
	delete(f.containers, id)
	return nil
}

func (f *fakeEngine) ForceRemoveContainer(_ context.Context, id string) error {
	return f.remove("force-remove "+f.which(id), id)
}

func (f *fakeEngine) RemoveContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	return engine.ContainerRef{ID: id}, f.remove("remove "+f.which(id), id)
}

func (f *fakeEngine) StartContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	defer f.mu.Unlock()
	if err := f.call("start " + f.which(id)); err != nil {
		return engine.ContainerRef{}, err
	}
	c := f.containers[id]
	if c.State = "running"; id == newID {
		f.started(c)
	}
	return engine.ContainerRef{ID: id}, nil
}

func (f *fakeEngine) StopContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	defer f.mu.Unlock()
	if err := f.call("stop " + f.which(id)); err != nil {
		return engine.ContainerRef{}, err
	}
	f.containers[id].State = "exited"
	return engine.ContainerRef{ID: id}, nil
}

type env struct {
	conn *sql.DB
	svc  *Service
	eng  *fakeEngine
	scan *scan.Queue
	stop context.CancelFunc
}

func newEnv(t *testing.T) *env {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "dctri.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn, db.Migrations); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO users (id, username, password_hash, is_admin, created_at)
		VALUES (?, 'alice', 'h', 0, '2026-12-20T00:00:00.000Z')`, alice); err != nil {
		t.Fatal(err)
	}
	e := &env{conn: conn, eng: newFakeEngine(), scan: scan.NewQueue(&scan.Store{DB: conn}, nil)}
	e.service(t)
	return e
}

// service replaces e.svc, as a restart of dctri does.
func (e *env) service(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	e.stop = stop
	e.svc = New(ctx, e.conn, e.eng, e.scan, &activity.Store{DB: e.conn}, nil)
	e.svc.ProbeInterval, e.svc.StayUp, e.svc.RetryInterval = time.Millisecond, 20*time.Millisecond, time.Millisecond
	e.svc.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := e.svc
	t.Cleanup(func() { stop(); svc.Wait() })
}

func (e *env) start(t *testing.T) Upgrade {
	t.Helper()
	u, err := e.svc.Start(context.Background(), Request{ContainerID: oldID, Ref: "docker.io/library/nginx:1.27.3", ImageID: newImg, UserID: alice, Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (e *env) result(t *testing.T, id string) Upgrade {
	t.Helper()
	e.svc.Wait()
	u, err := e.svc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (e *env) activity(t *testing.T) (out []activity.Entry) {
	t.Helper()
	rows, err := e.conn.Query(`SELECT coalesce(user_id, ''), username, action, target_id, target_name, result, message FROM activity ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var a activity.Entry
		if err := rows.Scan(&a.UserID, &a.Username, &a.Action, &a.TargetID, &a.TargetName, &a.Result, &a.Message); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// restored checks that the original container runs under its name and nothing else is left.
func (e *env) restored(t *testing.T) {
	t.Helper()
	e.eng.mu.Lock()
	defer e.eng.mu.Unlock()
	old := e.eng.containers[oldID]
	if len(e.eng.containers) != 1 || old == nil || old.Name != "web" || old.State != "running" {
		t.Errorf("containers = %+v, want only the original, running", e.eng.containers)
	}
}

func TestUpgrade_Succeeds(t *testing.T) {
	e := newEnv(t)
	u := e.start(t)
	if u.Status != StatusRunning || u.Step != StepStopping {
		t.Errorf("started = %+v", u)
	}
	got := e.result(t, u.ID)
	if got.Status != StatusSucceeded || got.OldKept || got.Error != "" || got.NewContainerID != newID || got.FinishedAt == nil || *got.Username != "alice" {
		t.Fatalf("upgrade = %+v", got)
	}
	want := []string{"plan", "stop old", "rename old web-dctri-old", "create", "start new", "remove old"}
	if calls := e.eng.seen(); !slices.Equal(calls, want) {
		t.Errorf("calls = %v\nwant    %v", calls, want)
	}
	job, err := e.scan.Get(context.Background(), *got.ScanID)
	if err != nil || job.Trigger != scan.TriggerUpgrade || job.ImageID != newImg || *job.TriggeredByUserID != alice {
		t.Errorf("scan = %+v (%v)", job, err)
	}
	wantAct := []activity.Entry{{UserID: alice, Username: "alice", Action: "container.upgrade", TargetID: oldID, TargetName: "web",
		Result: "ok", Message: "nginx:1.25.3 → nginx:1.27.3"}}
	if act := e.activity(t); !slices.Equal(act, wantAct) {
		t.Errorf("activity = %+v", act)
	}
}

func TestUpgrade_RollsBackWhen(t *testing.T) {
	refused := &engine.ActionError{Message: "port is already allocated"}
	for name, tc := range map[string]struct {
		change func(*fakeEngine)
		want   string
		log    bool
	}{
		"stop fails":    {func(f *fakeEngine) { f.fail["stop old"] = refused }, "The old container couldn’t be stopped: port is already allocated", false},
		"rename fails":  {func(f *fakeEngine) { f.fail["rename old web-dctri-old"] = refused }, "The old container couldn’t be renamed: port is already allocated", false},
		"create fails":  {func(f *fakeEngine) { f.fail["create"] = refused }, "The new container couldn’t be created: port is already allocated", false},
		"connect fails": {func(f *fakeEngine) { f.fail["connect"] = refused }, "The new container couldn’t be created: port is already allocated", true},
		"start fails":   {func(f *fakeEngine) { f.fail["start new"] = refused }, "The new container couldn’t be started: port is already allocated", true},
		"exits": {func(f *fakeEngine) {
			f.started = func(p *engine.ContainerProbe) { p.State, p.ExitCode = "exited", 1 }
		}, "The new container exited with code 1.", true},
		"restarts": {func(f *fakeEngine) {
			f.started = func(p *engine.ContainerProbe) { p.State, p.RestartCount = "running", 1 }
		}, "The new container kept restarting.", true},
		"unhealthy": {func(f *fakeEngine) {
			f.started = func(p *engine.ContainerProbe) { p.State, p.Health = "running", "unhealthy" }
		}, "The new container became unhealthy.", true},
		"times out": {func(f *fakeEngine) {
			f.within = 10 * time.Millisecond
			f.started = func(p *engine.ContainerProbe) { p.State, p.Health = "running", "starting" }
		}, "The new container wasn’t healthy within 0 seconds.", true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			tc.change(e.eng)
			got := e.result(t, e.start(t).ID)
			if got.Status != StatusRolledBack || got.Error != tc.want || got.ScanID != nil {
				t.Fatalf("status %s, error %q, want %q", got.Status, got.Error, tc.want)
			}
			if (got.LogTail == "last words") != tc.log || got.HasLog != tc.log {
				t.Errorf("log = %q, want one: %v", got.LogTail, tc.log)
			}
			if tc.log && !slices.Contains(e.eng.seen(), "logs new 50") {
				t.Errorf("calls = %v, want 50 log lines asked for", e.eng.seen())
			}
			e.restored(t)
			if act := e.activity(t); len(act) != 1 || act[0].Result != "error" || act[0].Message != tc.want {
				t.Errorf("activity = %+v", act)
			}
		})
	}
}

func TestUpgrade_NoHealthcheckNeedsTenSeconds(t *testing.T) {
	if DefaultStayUp != 10*time.Second {
		t.Errorf("DefaultStayUp = %s", DefaultStayUp)
	}
	e := newEnv(t)
	e.eng.health = false
	e.eng.started = func(p *engine.ContainerProbe) { p.State = "running" }
	begin := time.Now()
	if got := e.result(t, e.start(t).ID); got.Status != StatusSucceeded || time.Since(begin) < e.svc.StayUp {
		t.Fatalf("%s after %s, want success after %s", got.Status, time.Since(begin), e.svc.StayUp)
	}

	// Running at first, then it crashes.
	e = newEnv(t)
	e.eng.health = false
	e.eng.started = func(p *engine.ContainerProbe) { p.State = "running" }
	e.svc.StayUp = time.Minute
	probes := 0
	e.eng.hook = func(call string) {
		if call == "probe "+newID[:3] {
			if probes++; probes == 5 {
				e.eng.mu.Lock()
				e.eng.containers[newID].State, e.eng.containers[newID].ExitCode = "exited", 3
				e.eng.mu.Unlock()
			}
		}
	}
	if got := e.result(t, e.start(t).ID); got.Status != StatusRolledBack || got.Error != "The new container exited with code 3." {
		t.Fatalf("upgrade = %+v", got)
	}
}

func TestUpgrade_OldKept(t *testing.T) {
	e := newEnv(t)
	e.eng.fail["remove old"] = &engine.ActionError{Message: "container has dependent containers"}
	got := e.result(t, e.start(t).ID)
	if got.Status != StatusSucceeded || !got.OldKept || got.Error != "container has dependent containers" || got.ScanID == nil {
		t.Fatalf("upgrade = %+v", got)
	}
}

func TestUpgrade_ScanNotQueued(t *testing.T) {
	e := newEnv(t)
	u := e.start(t)
	// The user is deleted while it runs: the scan needs one, the record stays (AC 7).
	if _, err := e.conn.Exec(`DELETE FROM users`); err != nil {
		t.Fatal(err)
	}
	got := e.result(t, u.ID)
	if got.Status != StatusSucceeded || got.Username != nil {
		t.Fatalf("upgrade = %+v", got)
	}

	e = newEnv(t)
	e.svc.scans = brokenScans{e.scan}
	if got := e.result(t, e.start(t).ID); got.Status != StatusSucceeded || got.ScanID != nil || got.ScanError == "" {
		t.Fatalf("upgrade = %+v", got)
	}
}

type brokenScans struct{ *scan.Queue }

func (brokenScans) Enqueue(context.Context, scan.Request) (scan.Job, bool, error) {
	return scan.Job{}, false, errors.New("disk full")
}

func TestRollback_FailureRecorded(t *testing.T) {
	e := newEnv(t)
	e.eng.fail["create"] = &engine.ActionError{Message: "bad mount"}
	e.eng.fail["start old"] = &engine.ActionError{Message: "port is already allocated"}
	got := e.result(t, e.start(t).ID)
	if got.Status != StatusRollbackFailed || got.RollbackError != "port is already allocated" || got.Error != "The new container couldn’t be created: bad mount" || got.NewContainerLeft {
		t.Fatalf("upgrade = %+v", got)
	}

	// The new container can't be removed: List and Get say it is still there.
	e = newEnv(t)
	e.eng.started = func(p *engine.ContainerProbe) { p.State = "exited" }
	e.eng.fail["force-remove new"] = &engine.ActionError{Message: "device busy"}
	got = e.result(t, e.start(t).ID)
	list, err := e.svc.List(context.Background())
	if err != nil || got.Status != StatusRollbackFailed || !got.NewContainerLeft || len(list) != 1 || !list[0].NewContainerLeft || list[0].LogTail != "" || !list[0].HasLog {
		t.Fatalf("get = %+v\nlist = %+v (%v)", got, list, err)
	}
	e.eng.setFail("probe "+newID[:3], errDown)
	if got = e.result(t, got.ID); got.NewContainerLeft {
		t.Error("NewContainerLeft while the engine is down, want false")
	}
}

func TestRollback_RetriesWhileEngineDown(t *testing.T) {
	e := newEnv(t)
	e.eng.fail["start new"] = errDown
	e.eng.fail["probe "+oldID[:3]] = errDown
	u := e.start(t)
	time.Sleep(20 * time.Millisecond)
	if busy, err := e.svc.Busy(context.Background(), newID); err != nil || !busy {
		t.Errorf("busy = %v (%v), want the new container busy during the rollback", busy, err)
	}
	e.eng.setFail("probe "+oldID[:3], nil)
	if got := e.result(t, u.ID); got.Status != StatusRolledBack || got.Step != StepRollingBack || !strings.Contains(got.Error, "container runtime unavailable") {
		t.Fatalf("upgrade = %+v", got)
	}
	e.restored(t)
}

func TestRollback_LeavesForeignContainerAlone(t *testing.T) {
	e := newEnv(t)
	foreign := strings.Repeat("f", 64)
	e.eng.fail["create"] = &engine.ActionError{Message: "name in use"}
	e.eng.hook = func(call string) {
		if call == "create" {
			e.eng.mu.Lock()
			e.eng.containers[foreign] = &engine.ContainerProbe{ID: foreign, Name: "web", ImageID: oldImg, State: "running"}
			e.eng.mu.Unlock()
		}
	}
	got := e.result(t, e.start(t).ID)
	if got.Status != StatusRollbackFailed || got.RollbackError != "another container is now named “web”" {
		t.Fatalf("upgrade = %+v", got)
	}
	if e.eng.containers[foreign] == nil {
		t.Error("the foreign container was removed")
	}
}

// dctri stops during each step and comes back.
func TestRecover_FromEachStep(t *testing.T) {
	for name, tc := range map[string]struct {
		at   string // the call during which dctri stops
		skip bool   // the call itself still happens in the engine
		want Status
	}{
		"stopping":                  {"stop old", false, StatusRolledBack},
		"between stop and rename":   {"rename old web-dctri-old", false, StatusRolledBack},
		"creating":                  {"create", false, StatusRolledBack},
		"created but not saved":     {"create", true, StatusRolledBack},
		"starting":                  {"start new", false, StatusRolledBack},
		"waiting":                   {"probe " + newID[:3], false, StatusRolledBack},
		"finishing, old still here": {"remove old", false, StatusRolledBack},
		"finishing, old gone":       {"remove old", true, StatusSucceeded},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.eng.hook = func(call string) {
				if call != tc.at {
					return
				}
				e.stop()
				e.eng.mu.Lock()
				defer e.eng.mu.Unlock()
				if tc.skip { // the engine did it, but the answer never arrived
					switch call {
					case "create":
						e.eng.containers[newID] = &engine.ContainerProbe{ID: newID, Name: "web", ImageID: newImg, State: "created"}
					case "remove old":
						delete(e.eng.containers, oldID)
					}
				}
				e.eng.fail[call] = context.Canceled
			}
			u := e.start(t)
			if got := e.result(t, u.ID); got.Status != StatusRunning {
				t.Fatalf("after the stop: %+v, want still running", got)
			}

			e.eng.hook, e.eng.fail = nil, map[string]error{}
			e.service(t)
			if n, err := e.svc.RecoverInterrupted(context.Background()); n != 1 || err != nil {
				t.Fatalf("recovered %d (%v)", n, err)
			}
			got := e.result(t, u.ID)
			if got.Status != tc.want {
				t.Fatalf("upgrade = %+v, want %s", got, tc.want)
			}
			if tc.want == StatusSucceeded {
				if got.Error != "" || got.ScanID == nil {
					t.Errorf("upgrade = %+v, want a scan and no error", got)
				}
				return
			}
			if got.Error != "dctri restarted during the upgrade." {
				t.Errorf("error = %q", got.Error)
			}
			e.restored(t)
		})
	}
}

func TestStart_SecondIsRefused(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	e.eng.hook = func(call string) {
		if call == "stop old" {
			<-release
		}
	}
	u := e.start(t)
	for _, act := range []func() error{
		func() error { _, err := e.svc.Start(context.Background(), Request{ContainerID: oldID}); return err },
		func() error { _, err := e.svc.Options(context.Background(), oldID); return err },
		func() error { _, err := e.svc.store.insert(context.Background(), u); return err }, // lost the race
	} {
		if err := act(); !errors.Is(err, ErrBusy) {
			t.Errorf("err = %v, want ErrBusy", err)
		}
	}
	close(release)
	if got := e.result(t, u.ID); got.Status != StatusSucceeded {
		t.Fatalf("upgrade = %+v", got)
	}
	if busy, err := e.svc.Busy(context.Background(), oldID); busy || err != nil {
		t.Errorf("busy = %v (%v) after it ended", busy, err)
	}
}

func TestStart_RefusedNamesContainer(t *testing.T) {
	e := newEnv(t)
	e.eng.fail["plan"] = &engine.BlockedError{Code: engine.BlockedAutoRemove}
	u, err := e.svc.Start(context.Background(), Request{ContainerID: oldID, UserID: alice})
	var blocked *engine.BlockedError
	if !errors.As(err, &blocked) || u.ContainerName != "web" {
		t.Fatalf("upgrade = %+v, err = %v", u, err)
	}
	if list, _ := e.svc.List(context.Background()); len(list) != 0 {
		t.Errorf("a refused upgrade was stored: %+v", list)
	}
}

func TestOptions_Scans(t *testing.T) {
	e := newEnv(t)
	opts, err := e.svc.Options(context.Background(), oldID)
	if err != nil || len(opts.Scans) != 1 || opts.Scans[0] != nil {
		t.Fatalf("without scans: %+v (%v)", opts, err)
	}
	add := func(id, image, cve, severity string) {
		for _, q := range []string{
			`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at, finished_at)
			 VALUES ('` + id + `', '` + image + `', 'nginx:1', 'succeeded', 'schedule', '2026-12-20T00:00:00.000Z', '2026-12-20T00:01:00.000Z')`,
			`INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name, installed_version, severity)
			 VALUES ('` + id[:35] + `9', '` + id + `', 't', '` + cve + `', 'p', '1', '` + severity + `')`,
		} {
			if _, err := e.conn.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("01900000-0000-7000-8000-000000000011", oldImg, "CVE-1", "CRITICAL")
	add("01900000-0000-7000-8000-000000000021", newImg, "CVE-2", "HIGH")
	opts, err = e.svc.Options(context.Background(), oldID)
	if err != nil || opts.Scans[0] == nil || opts.Scans[0].Fixes.Critical != 1 || opts.Scans[0].Adds.High != 1 {
		t.Fatalf("scans = %+v (%v)", opts.Scans, err)
	}
}

func TestList_RunningFirstThenNewest(t *testing.T) {
	e := newEnv(t)
	for i := range 12 {
		u := Upgrade{ContainerName: fmt.Sprintf("c%d", i), OldContainerID: fmt.Sprint(i), Step: StepStopping, StartedAt: time.Now(), OldImageRef: "a", OldImageID: "a", NewImageRef: "b", NewImageID: "b"}
		id, err := e.svc.store.insert(context.Background(), u)
		if err != nil {
			t.Fatal(err)
		}
		if i != 0 { // the oldest one is still running
			u.ID, u.Status = id, StatusSucceeded
			if err := e.svc.store.finish(context.Background(), u, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	list, err := e.svc.List(context.Background())
	if err != nil || len(list) != 10 || list[0].ContainerName != "c0" || list[1].ContainerName != "c11" {
		t.Fatalf("list = %+v (%v)", list, err)
	}
	if _, err := e.svc.Get(context.Background(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestInWords(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Minute: "60 seconds", 130 * time.Second: "2 minutes 10 seconds", 5 * time.Minute: "5 minutes", 61 * time.Second: "1 minute 1 second",
	} {
		if got := inWords(d); got != want {
			t.Errorf("inWords(%s) = %q, want %q", d, got, want)
		}
	}
}

// Left running in the database, the container could not be upgraded again and
// no backup restored until a restart.
func TestUpgrade_EndIsSavedOnceTheDatabaseWorksAgain(t *testing.T) {
	e := newEnv(t)
	if _, err := e.conn.Exec(`CREATE TRIGGER disk_full BEFORE UPDATE OF finished_at ON container_upgrades
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	u := e.start(t)
	time.AfterFunc(100*time.Millisecond, func() { _, _ = e.conn.Exec(`DROP TRIGGER disk_full`) })
	if got := e.result(t, u.ID); got.Status != StatusSucceeded {
		t.Errorf("status = %s, want succeeded", got.Status)
	}
}

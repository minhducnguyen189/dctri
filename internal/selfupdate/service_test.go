package selfupdate

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

type fakeActivity struct {
	mu      sync.Mutex
	entries []activity.Entry
	noUser  bool // the user was deleted
}

func (f *fakeActivity) Record(_ context.Context, e activity.Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noUser && e.UserID != "" {
		return errors.New("FOREIGN KEY constraint failed")
	}
	f.entries = append(f.entries, e)
	return nil
}

type fakePauser struct {
	err             error
	paused, resumed bool
}

func (f *fakePauser) Pause(context.Context) (func(), error) {
	f.paused = f.err == nil
	return func() { f.resumed = true }, f.err
}

type serviceTest struct {
	*Service
	eng    *fakeEngine
	act    *fakeActivity
	pauser *fakePauser
	busy   string
	stop   context.CancelFunc
}

func newServiceTest(t *testing.T) *serviceTest {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e := &serviceTest{eng: newFakeEngine(), act: &fakeActivity{}, pauser: &fakePauser{}, stop: cancel}
	e.Service = New(ctx, Config{
		Engine: e.eng, Store: NewStore(t.TempDir()), Activity: e.act, Pauser: e.pauser, SelfID: oldID, Current: "1.1.0", Logger: quiet,
		Checker: &Checker{Current: "1.1.0", latest: "1.2.0", Logger: quiet},
		Busy:    func(context.Context) (string, error) { return e.busy, nil },
	})
	e.HandoverWithin, e.PollInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { cancel(); e.Wait() })
	return e
}

func (e *serviceTest) state(t *testing.T) State {
	t.Helper()
	st, err := e.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// ended starts an update and returns how it ended.
func (e *serviceTest) ended(t *testing.T) State {
	t.Helper()
	if err := e.Start(context.Background(), "user-1", "alice"); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	return e.state(t)
}

func TestStatus_Reasons(t *testing.T) {
	for want, change := range map[string]func(*serviceTest){
		"":                       func(*serviceTest) {},
		ReasonNotInContainer:     func(e *serviceTest) { e.SelfID = "" },
		ReasonRuntimeUnavailable: func(e *serviceTest) { e.eng.srcErr = engine.ErrUnavailable },
		ReasonContainerIDSet:     func(e *serviceTest) { e.ContainerIDSet = true },
		ReasonCustomImage:        func(e *serviceTest) { e.eng.src.Repository = "localhost/dctri" },
		ReasonPinned:             func(e *serviceTest) { e.eng.src.ConfigRef = Repository + ":1.1.0" },
		engine.BlockedSystemd:    func(e *serviceTest) { e.eng.src.Blocked = &engine.BlockedError{Code: engine.BlockedSystemd} },
	} {
		e := newServiceTest(t)
		change(e)
		if got := e.Status(context.Background()); got.Reason != want || got.Latest != "1.2.0" {
			t.Errorf("status = %+v, want reason %q", got, want)
		}
		err := e.Start(context.Background(), "user-1", "alice")
		var cannot *CannotError
		if want != "" && (!errors.As(err, &cannot) || cannot.Reason != want) {
			t.Errorf("Start: err = %v, want reason %q", err, want)
		}
	}
	for _, ref := range []string{Repository + ":1.1", Repository + "@sha256:" + strings.Repeat("1", 64), oldImg} {
		e := newServiceTest(t)
		e.eng.src.ConfigRef = ref
		if got := e.Status(context.Background()).Reason; got != ReasonPinned {
			t.Errorf("%s: reason = %q, want pinned", ref, got)
		}
	}
	e := newServiceTest(t)
	e.eng.srcErr = engine.ErrContainerNotFound // another engine's socket
	if got := e.Status(context.Background()).Reason; got != ReasonNotInContainer {
		t.Errorf("reason = %q", got)
	}
}

func TestStart_Refused(t *testing.T) {
	e := newServiceTest(t)
	e.busy = "scan"
	var busy *BusyError
	if err := e.Start(context.Background(), "", ""); !errors.As(err, &busy) || busy.What != "scan" {
		t.Errorf("err = %v, want busy", err)
	}
	e.Checker.latest = ""
	if err := e.Start(context.Background(), "", ""); !errors.Is(err, ErrNoUpdate) {
		t.Errorf("err = %v, want ErrNoUpdate", err)
	}
	if err := e.Store.Save(State{Status: StatusRunning}); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background(), "", ""); !errors.Is(err, ErrRunning) {
		t.Errorf("err = %v, want ErrRunning", err)
	}
}

func TestStart_HandsOverAndStaysPausedUntilStopped(t *testing.T) {
	e := newServiceTest(t)
	e.eng.version = "1.3.0" // released since the last check
	e.eng.onHelper = func() {
		st := e.state(t)
		st.Step = StepStopping
		if err := e.Store.Save(st); err != nil {
			t.Error(err)
		}
	}
	if err := e.Start(context.Background(), "user-1", "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the helper", func() bool { return e.state(t).Step == StepStopping })
	time.Sleep(2 * e.HandoverWithin)
	if e.pauser.resumed {
		t.Error("requests were let in again while the helper works")
	}
	e.stop() // the helper stops this dctri
	e.Wait()
	st := e.state(t)
	if st.Status != StatusRunning || st.To != "1.3.0" || st.NewImageID != newImg || st.OldContainerID != oldID || len(e.eng.helpers) != 1 {
		t.Errorf("state = %+v, helpers = %v", st, e.eng.helpers)
	}
	if !e.pauser.resumed || len(e.act.entries) != 0 {
		t.Errorf("resumed = %v, activity = %v", e.pauser.resumed, e.act.entries)
	}
}

func TestStart_FailsWithoutStoppingDctri(t *testing.T) {
	refuse := func(call string) func(*serviceTest) {
		return func(e *serviceTest) {
			e.eng.before = func(c string) error {
				if c == call {
					return errors.New("engine says no")
				}
				return nil
			}
		}
	}
	for name, tc := range map[string]struct {
		change func(*serviceTest)
		want   string
	}{
		"pull":            {refuse("pull"), "couldn’t be downloaded"},
		"not newer":       {func(e *serviceTest) { e.eng.version = "1.1.0" }, "isn’t newer"},
		"no label":        {func(e *serviceTest) { e.eng.version = "" }, "isn’t newer"},
		"restore running": {func(e *serviceTest) { e.pauser.err = ErrRestoring }, "A backup is being restored."},
		"scan meanwhile": {func(e *serviceTest) {
			e.eng.before = func(string) error { e.busy = "scan"; return nil }
		}, "A running scan has to finish first."},
		"helper refused": {refuse("start helper"), "couldn’t be started"},
		"helper silent":  {func(*serviceTest) {}, "didn’t start working"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newServiceTest(t)
			tc.change(e)
			st := e.ended(t)
			if st.Status != StatusFailed || !strings.Contains(st.Error, tc.want) || !st.Recorded {
				t.Errorf("state = %+v", st)
			}
			if e.pauser.paused != e.pauser.resumed || e.eng.tag != oldImg || len(e.eng.helpers) != 0 {
				t.Errorf("paused %v, resumed %v, tag %s, helpers %v", e.pauser.paused, e.pauser.resumed, e.eng.tag, e.eng.helpers)
			}
			if len(e.act.entries) != 1 || e.act.entries[0].Result != activity.ResultError {
				t.Errorf("activity = %+v", e.act.entries)
			}
			if got := e.Status(context.Background()).Update; got == nil || got.Status != StatusFailed {
				t.Errorf("the failure isn't shown: %+v", got)
			}
		})
	}
}

func TestRecover(t *testing.T) {
	left := func(status Status, step Step) State {
		return State{
			ID: "u1", From: "1.1.0", To: "1.2.0", Status: status, Step: step, ImageRef: ImageRef,
			ContainerName: "dctri", OldContainerID: oldID, OldImageID: oldImg, UserID: "gone", Username: "alice",
		}
	}
	for name, tc := range map[string]struct {
		current string
		st      State
		want    Status
	}{
		"stopped while pulling":       {"1.1.0", left(StatusRunning, StepPulling), StatusFailed},
		"ended while dctri was down":  {"1.1.0", left(StatusRolledBack, StepWaiting), StatusRolledBack},
		"new version, helper is gone": {"1.2.0", left(StatusRunning, StepWaiting), StatusSucceeded},
		"old version, helper is gone": {"1.1.0", left(StatusRunning, StepWaiting), StatusRolledBack},
	} {
		t.Run(name, func(t *testing.T) {
			e := newServiceTest(t)
			e.Current, e.act.noUser = tc.current, true
			if err := e.Store.Save(tc.st); err != nil {
				t.Fatal(err)
			}
			e.Recover()
			e.Wait()
			if st := e.state(t); st.Status != tc.want || !st.Recorded {
				t.Errorf("state = %+v, want %s", st, tc.want)
			}
			if len(e.act.entries) != 1 || e.act.entries[0].Username != "alice" {
				t.Errorf("activity = %+v", e.act.entries)
			}
			e.Recover() // the next start
			e.Wait()
			if len(e.act.entries) != 1 {
				t.Error("recorded twice")
			}
		})
	}
}

func TestRecover_FollowsTheHelper(t *testing.T) {
	e := newServiceTest(t)
	e.Current, e.eng.helpers = "1.2.0", []string{helperID}
	st := State{ID: "u1", From: "1.1.0", To: "1.2.0", Status: StatusRunning, Step: StepWaiting}
	if err := e.Store.Save(st); err != nil {
		t.Fatal(err)
	}
	e.Recover()
	time.Sleep(2 * e.HandoverWithin)
	if got := e.state(t); got.Status != StatusRunning {
		t.Fatalf("ended without the helper: %+v", got)
	}
	st.Status = StatusSucceeded
	if err := e.Store.Save(st); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if len(e.act.entries) != 1 || e.act.entries[0].Message != "1.1.0 → 1.2.0" || len(e.eng.helpers) != 0 {
		t.Errorf("activity = %+v, helpers = %v", e.act.entries, e.eng.helpers)
	}
}

func TestStatus_FailureIsOverOnceTheVersionRuns(t *testing.T) {
	e := newServiceTest(t)
	if err := e.Store.Save(State{To: "1.2.0", Status: StatusRolledBack}); err != nil {
		t.Fatal(err)
	}
	e.Current = "1.2.0" // updated by hand
	if got := e.Status(context.Background()).Update; got != nil {
		t.Errorf("update = %+v", got)
	}
}

// dctri has just restarted, so it hasn't looked for releases again.
func TestRetryBeforeTheNextCheck(t *testing.T) {
	e := newServiceTest(t)
	e.Checker.latest = ""
	if err := e.Store.Save(State{ID: "u1", To: "1.2.0", Status: StatusRolledBack, Recorded: true}); err != nil {
		t.Fatal(err)
	}
	if got := e.Status(context.Background()); got.Latest != "1.2.0" || got.Reason != "" {
		t.Errorf("status = %+v, want 1.2.0 to be offered again", got)
	}
	if st := e.ended(t); st.ID == "u1" || st.To != "1.2.0" {
		t.Errorf("state = %+v, want a new update to 1.2.0", st)
	}
}

func TestStatus_UnreadableStateIsNoUpdate(t *testing.T) {
	e := newServiceTest(t)
	e.Store.Dir = filepath.Join(e.Store.Dir, "\x00")
	if got := e.Status(context.Background()).Update; got != nil {
		t.Errorf("update = %+v", got)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestService_StatusSaysWhenItWasChecked(t *testing.T) {
	e := newServiceTest(t)
	e.Checker.Registry = &fakeTags{tags: []string{"1.3.0"}}
	if err := e.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if i := e.Status(context.Background()); i.Latest != "1.3.0" || i.CheckedAt.IsZero() {
		t.Errorf("latest = %q, checked at %v", i.Latest, i.CheckedAt)
	}
}

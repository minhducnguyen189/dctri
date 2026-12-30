package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// newHelperTest returns a helper that was just handed an update, on a
// database that the new version changes as soon as it starts.
func newHelperTest(t *testing.T) (*Helper, *fakeEngine) {
	t.Helper()
	f := newFakeEngine()
	f.helpers, f.tag = []string{helperID}, newImg
	h := NewHelper(f, NewStore(t.TempDir()), newDatabase(t), quiet)
	h.ReadyWithin, h.StayUp = 50*time.Millisecond, time.Millisecond
	h.ProbeInterval, h.RetryInterval = time.Millisecond, time.Millisecond
	healthy := f.started
	f.started = func(p *engine.ContainerProbe) { changeDatabase(t, h.DBPath); healthy(p) }
	if err := h.Store.Save(State{
		ID: "u1", From: "1.1.0", To: "1.2.0", Status: StatusRunning, Step: StepHandover, ImageRef: ImageRef,
		ContainerName: "dctri", OldContainerID: oldID, OldImageID: oldImg, NewImageID: newImg,
	}); err != nil {
		t.Fatal(err)
	}
	return h, f
}

func (h *Helper) mustLoad(t *testing.T) State {
	t.Helper()
	st, err := h.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func wantUpdated(t *testing.T, h *Helper, f *fakeEngine) {
	t.Helper()
	c := f.containers[newID]
	if len(f.containers) != 1 || c == nil || c.State != "running" || c.Name != "dctri" || f.tag != newImg {
		t.Errorf("containers = %v, tag = %s", f.containers, f.tag)
	}
	if who := whoIn(t, h.DBPath); who != "new" {
		t.Errorf("database = %s, want the new version's", who)
	}
}

func wantOldBack(t *testing.T, h *Helper, f *fakeEngine) {
	t.Helper()
	c := f.containers[oldID]
	if len(f.containers) != 1 || c == nil || c.State != "running" || c.Name != "dctri" || f.tag != oldImg {
		t.Errorf("containers = %v, tag = %s", f.containers, f.tag)
	}
	if who := whoIn(t, h.DBPath); who != "old" {
		t.Errorf("database = %s, want the one from before the update", who)
	}
}

func wantNoLeftovers(t *testing.T, h *Helper, f *fakeEngine) {
	t.Helper()
	if _, err := os.Stat(h.Store.DatabaseCopy()); err == nil {
		t.Error("the database copy is still there")
	}
	if len(f.helpers) != 0 {
		t.Error("the helper didn't remove itself")
	}
}

func TestHelper_Updates(t *testing.T) {
	h, f := newHelperTest(t)
	if err := h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := h.mustLoad(t); st.Status != StatusSucceeded || st.FinishedAt == nil || st.Error != "" {
		t.Errorf("state = %+v", st)
	}
	wantUpdated(t, h, f)
	wantNoLeftovers(t, h, f)
}

func TestHelper_NewVersionFails(t *testing.T) {
	for name, tc := range map[string]struct {
		state engine.ContainerProbe
		want  string
	}{
		"exits":           {engine.ContainerProbe{State: "exited", ExitCode: 3}, "exited with code 3"},
		"restarts":        {engine.ContainerProbe{State: "running", RestartCount: 1}, "kept restarting"},
		"stays unhealthy": {engine.ContainerProbe{State: "running", Health: "unhealthy"}, "wasn’t healthy within"},
	} {
		t.Run(name, func(t *testing.T) {
			h, f := newHelperTest(t)
			f.started = func(p *engine.ContainerProbe) {
				changeDatabase(t, h.DBPath)
				p.State, p.Health, p.ExitCode, p.RestartCount = tc.state.State, tc.state.Health, tc.state.ExitCode, tc.state.RestartCount
			}
			if err := h.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			st := h.mustLoad(t)
			if st.Status != StatusRolledBack || !strings.Contains(st.Error, tc.want) || st.LogTail != "last words" {
				t.Errorf("state = %+v", st)
			}
			wantOldBack(t, h, f)
			wantNoLeftovers(t, h, f)
		})
	}
}

// changes are the calls of a successful update that change something.
var changes = []string{"plan", "stop", "rename dctri-dctri-old", "create", "start b", "remove old"}

func TestHelper_EngineRefuses(t *testing.T) {
	for _, call := range changes {
		t.Run(call, func(t *testing.T) {
			h, f := newHelperTest(t)
			f.before = func(c string) error {
				if c == call {
					return &engine.ActionError{Message: "no"}
				}
				return nil
			}
			if err := h.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			st := h.mustLoad(t)
			switch call {
			case "plan":
				if st.Status != StatusFailed || f.containers[oldID].State != "running" || f.tag != oldImg {
					t.Errorf("state = %+v", st)
				}
			case "remove old": // the new version works; the old container stays
				if st.Status != StatusSucceeded || !strings.Contains(st.Error, "couldn’t be removed") || len(f.containers) != 2 {
					t.Errorf("state = %+v, containers = %v", st, f.containers)
				}
			default:
				if st.Status != StatusRolledBack || !strings.Contains(st.Error, "no") {
					t.Errorf("state = %+v", st)
				}
				wantOldBack(t, h, f)
			}
			wantNoLeftovers(t, h, f)
		})
	}
}

// interrupt runs h and ends it at the nth change, before or after that change
// took effect, as a reboot would. It reports whether there was an nth change.
func interrupt(t *testing.T, h *Helper, f *fakeEngine, n int, after bool) bool {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := 0
	f.before = func(string) error {
		if seen++; after && seen == n {
			cancel() // this change still happens
		}
		if ctx.Err() != nil && (!after || seen > n) || !after && seen == n {
			cancel()
			return context.Canceled
		}
		return nil
	}
	err := h.Run(ctx)
	f.before = nil
	if seen >= n && err == nil {
		t.Fatalf("interrupted at change %d, but Run returned nil", n)
	}
	return seen >= n
}

func TestHelper_InterruptedAnywhere(t *testing.T) {
	for _, good := range []bool{true, false} {
		for _, after := range []bool{false, true} {
			for n := 1; ; n++ {
				h, f := newHelperTest(t)
				if !good {
					f.started = func(p *engine.ContainerProbe) { changeDatabase(t, h.DBPath); p.State = "exited" }
				}
				if !interrupt(t, h, f, n, after) {
					break
				}
				t.Run(fmt.Sprintf("good=%v/after=%v/%d", good, after, n), func(t *testing.T) {
					at := h.mustLoad(t).Step
					if err := h.Run(context.Background()); err != nil {
						t.Fatal(err)
					}
					st := h.mustLoad(t)
					switch {
					case st.Status == StatusSucceeded && good && (at == StepFinishing || at == StepHandover):
						wantUpdated(t, h, f)
					case st.Status == StatusRolledBack:
						wantOldBack(t, h, f)
					default:
						t.Errorf("interrupted at %s, ended as %+v", at, st)
					}
					wantNoLeftovers(t, h, f)
				})
			}
		}
	}
}

func TestHelper_WaitsForTheEngine(t *testing.T) {
	h, f := newHelperTest(t)
	f.started = func(p *engine.ContainerProbe) { p.State = "exited" }
	down := 3
	f.before = func(c string) error {
		if c == "start a" && down > 0 {
			down--
			return fmt.Errorf("%w: gone", engine.ErrUnavailable)
		}
		return nil
	}
	if err := h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := h.mustLoad(t); st.Status != StatusRolledBack || down != 0 {
		t.Errorf("state = %+v", st)
	}
	wantOldBack(t, h, f)
}

func TestHelper_WithoutTheCopyRollbackFails(t *testing.T) {
	h, f := newHelperTest(t)
	f.started = func(p *engine.ContainerProbe) {
		p.State = "exited"
		if err := os.Remove(h.Store.DatabaseCopy()); err != nil {
			t.Error(err)
		}
	}
	if err := h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := h.mustLoad(t); st.Status != StatusRollbackFailed || st.RollbackError == "" {
		t.Errorf("state = %+v", st)
	}
	if f.containers[oldID].State == "running" {
		t.Error("the old version was started on the newer database")
	}
}

func TestHelper_NothingToDo(t *testing.T) {
	h, f := newHelperTest(t)
	st := h.mustLoad(t)
	st.Status = StatusSucceeded
	h.save(st)
	if err := h.Run(context.Background()); err != nil || len(f.calls) != 0 || len(f.helpers) != 0 {
		t.Errorf("err = %v, calls = %v, helpers = %v", err, f.calls, f.helpers)
	}
	if err := NewHelper(f, NewStore(t.TempDir()), h.DBPath, quiet).Run(context.Background()); !errors.Is(err, ErrNoState) {
		t.Errorf("without a state file: err = %v", err)
	}
}

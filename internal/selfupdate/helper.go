package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

const (
	readyWithin = 5 * time.Minute // a new version may have to migrate a large database
	logLines    = 50
)

// Engine is the part of engine.Client an update uses.
type Engine interface {
	upgrade.Engine
	PullImage(ctx context.Context, ref string, progress func(engine.PullProgress)) (engine.PullResult, error)
	ImageVersion(ctx context.Context, ref string) (string, error)
	TagImage(ctx context.Context, imageID, ref string) error
	StartHelper(ctx context.Context, self, updateID string, cmd []string) (string, error)
	Helpers(ctx context.Context) ([]string, error)
}

// Helper replaces the dctri container. It runs in its own container, on
// dctri's data volume. It can be stopped at any point and run again.
type Helper struct {
	Engine Engine
	Store  Store
	DBPath string
	Logger *slog.Logger
	Now    func() time.Time

	// Tests shorten these.
	ReadyWithin, StayUp, ProbeInterval, RetryInterval time.Duration
}

// NewHelper returns a Helper with production timings.
func NewHelper(eng Engine, store Store, dbPath string, logger *slog.Logger) *Helper {
	return &Helper{
		Engine: eng, Store: store, DBPath: dbPath, Logger: logger, Now: time.Now,
		ReadyWithin: readyWithin, StayUp: upgrade.DefaultStayUp,
		ProbeInterval: upgrade.DefaultProbeInterval, RetryInterval: upgrade.DefaultRetryInterval,
	}
}

// Run carries out the update in the state file, or finishes one that was
// interrupted, then removes its own container.
func (h *Helper) Run(ctx context.Context) error {
	st, err := h.Store.Load()
	if err != nil {
		return err
	}
	if st.Status == StatusRunning {
		switch {
		case st.Step == StepPulling:
			return errors.New("the update has not been handed over")
		case st.Step == StepFinishing:
			h.finish(ctx, st)
		case st.Step == StepHandover:
			h.update(ctx, st)
		default:
			h.rollBack(ctx, st, "The update was interrupted.")
		}
	}
	if ctx.Err() != nil {
		return ctx.Err() // continues when the container starts again
	}
	return removeHelpers(ctx, h.Engine)
}

func (h *Helper) update(ctx context.Context, st State) {
	// dctri still runs, and the plan needs it to.
	plan, err := h.Engine.PlanUpgrade(ctx, st.OldContainerID, st.ImageRef, st.NewImageID)
	if err != nil {
		if ctx.Err() == nil {
			st.Error = "The update couldn’t be prepared: " + err.Error()
			h.retag(ctx, st)
			h.end(ctx, st, StatusFailed)
		}
		return
	}
	if err := h.replace(ctx, &st, plan); err != nil {
		if ctx.Err() == nil {
			h.rollBack(ctx, st, err.Error())
		}
		return
	}
	h.finish(ctx, st)
}

// replace runs the steps up to a healthy new container.
func (h *Helper) replace(ctx context.Context, st *State, plan *engine.UpgradePlan) error {
	if err := h.step(st, StepStopping); err != nil {
		return err
	}
	if _, err := h.Engine.StopContainer(ctx, st.OldContainerID); err != nil {
		return failed("dctri couldn’t be stopped", err)
	}

	if err := h.step(st, StepCopying); err != nil {
		return err
	}
	if err := db.Copy(ctx, h.DBPath, h.Store.DatabaseCopy()); err != nil {
		return failed("The database couldn’t be copied", err)
	}

	if err := h.step(st, StepCreating); err != nil {
		return err
	}
	if err := h.Engine.RenameContainer(ctx, st.OldContainerID, plan.OldName); err != nil {
		return failed("The old container couldn’t be renamed", err)
	}
	id, err := h.Engine.CreateFromPlan(ctx, plan)
	st.NewContainerID = id // also set when a network couldn't be joined
	if err != nil {
		return failed("The new container couldn’t be created", err)
	}

	if err := h.step(st, StepStarting); err != nil {
		return err
	}
	if _, err := h.Engine.StartContainer(ctx, id); err != nil {
		return failed("The new container couldn’t be started", err)
	}

	if err := h.step(st, StepWaiting); err != nil {
		return err
	}
	return upgrade.WaitReady(ctx, h.Engine, id, upgrade.Readiness{
		HasHealth: plan.Target.HasHealth, Within: h.ReadyWithin, StayUp: h.StayUp, ProbeInterval: h.ProbeInterval, WaitOutUnhealthy: true,
	})
}

func (h *Helper) step(st *State, step Step) error {
	next := *st
	next.Step = step
	if err := h.Store.Save(next); err != nil {
		return failed("The update’s progress couldn’t be saved", err)
	}
	*st = next
	h.Logger.Info("updating dctri", "update", st.ID, "step", step)
	return nil
}

// finish removes the old container, which the new version no longer needs.
func (h *Helper) finish(ctx context.Context, st State) {
	if st.Step != StepFinishing {
		if err := h.step(&st, StepFinishing); err != nil {
			h.rollBack(ctx, st, err.Error())
			return
		}
	}
	err := h.persist(ctx, func() error {
		_, err := h.Engine.RemoveContainer(ctx, st.OldContainerID)
		return err
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil && !errors.Is(err, engine.ErrContainerNotFound) {
		h.Logger.Warn("the old container is still there", "container", st.OldContainerID, "err", err)
		st.Error = "The old container couldn’t be removed: " + err.Error()
	}
	h.dropCopy()
	h.end(ctx, st, StatusSucceeded)
}

// rollBack brings the old container and its database back. It repeats while
// the engine can't be reached.
func (h *Helper) rollBack(ctx context.Context, st State, why string) {
	if st.Error == "" { // else an interrupted rollback already knows why
		st.Error = why
		h.save(st)
	}
	h.Logger.Warn("rolling the update back", "update", st.ID, "step", st.Step, "reason", st.Error)
	err := h.persist(ctx, func() error { return h.restore(ctx, &st) })
	switch {
	case ctx.Err() != nil:
	case err != nil:
		st.RollbackError = err.Error()
		h.end(ctx, st, StatusRollbackFailed)
	default:
		h.end(ctx, st, StatusRolledBack)
	}
}

func (h *Helper) restore(ctx context.Context, st *State) error {
	old, err := h.Engine.ProbeContainer(ctx, st.OldContainerID)
	if errors.Is(err, engine.ErrContainerNotFound) {
		return errors.New("the original container no longer exists")
	}
	if err != nil {
		return err
	}

	fresh, err := h.findNew(ctx, *st)
	if err != nil {
		return err
	}
	if fresh != "" {
		if st.LogTail == "" {
			tail, err := h.Engine.ContainerLogTail(ctx, fresh, logLines)
			if err != nil {
				h.Logger.Warn("log lines of the new container not read", "err", err)
			}
			st.LogTail = strings.TrimSpace(tail)
			h.save(*st)
		}
		if err := h.Engine.ForceRemoveContainer(ctx, fresh); err != nil && !errors.Is(err, engine.ErrContainerNotFound) {
			return err
		}
	}

	// Only a new version that was started can have changed the database.
	if st.Step == StepStarting || st.Step == StepWaiting || st.Step == StepFinishing {
		if err := h.putDatabaseBack(st); err != nil {
			return err
		}
	} else {
		h.dropCopy()
	}

	h.retag(ctx, *st)
	if old.Name != st.ContainerName {
		if err := h.Engine.RenameContainer(ctx, old.ID, st.ContainerName); err != nil {
			return err
		}
	}
	if _, err := h.Engine.StartContainer(ctx, old.ID); err != nil {
		return err
	}
	if old, err = h.Engine.ProbeContainer(ctx, old.ID); err != nil {
		return err
	}
	if old.State != "running" {
		return fmt.Errorf("the original container started but is now %s (exit code %d)", old.State, old.ExitCode)
	}
	return nil
}

func (h *Helper) putDatabaseBack(st *State) error {
	before := st.RestoringDatabase
	if !before {
		st.RestoringDatabase = true
		if err := h.Store.Save(*st); err != nil {
			return err
		}
	}
	err := db.PutBack(h.DBPath, h.Store.DatabaseCopy())
	if before && errors.Is(err, fs.ErrNotExist) {
		return nil // done before the helper was interrupted
	}
	return err
}

// findNew returns the id of the container this update created, "" if there is
// none: the saved one, else (created but not saved) the one that has dctri's
// name and runs the new image.
func (h *Helper) findNew(ctx context.Context, st State) (string, error) {
	name := st.NewContainerID
	if name == "" {
		name = st.ContainerName
	}
	p, err := h.Engine.ProbeContainer(ctx, name)
	switch {
	case errors.Is(err, engine.ErrContainerNotFound):
		return "", nil
	case err != nil:
		return "", err
	case p.ID == st.NewContainerID:
		return p.ID, nil
	case p.ID == st.OldContainerID, p.Name != st.ContainerName:
		return "", nil
	case p.ImageID == st.NewImageID:
		return p.ID, nil
	}
	return "", fmt.Errorf("another container is now named “%s”", st.ContainerName)
}

// persist repeats fn while the engine can't be reached.
func (h *Helper) persist(ctx context.Context, fn func() error) error {
	for {
		err := fn()
		if !errors.Is(err, engine.ErrUnavailable) || ctx.Err() != nil {
			return err
		}
		h.Logger.Warn("waiting for the container runtime", "err", err)
		if !sleep(ctx, h.RetryInterval) {
			return err
		}
	}
}

// retag points the updated tag back at the old image: the next "compose up"
// would otherwise start the version that didn't work.
func (h *Helper) retag(ctx context.Context, st State) { retag(ctx, h.Engine, h.Logger, st) }

func retag(ctx context.Context, eng Engine, logger *slog.Logger, st State) {
	if st.NewImageID == "" {
		return
	}
	if err := eng.TagImage(ctx, st.OldImageID, st.ImageRef); err != nil {
		logger.Warn("the image tag still names the new version", "ref", st.ImageRef, "err", err)
	}
}

func (h *Helper) dropCopy() {
	if err := os.Remove(h.Store.DatabaseCopy()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		h.Logger.Warn("the database copy is still there", "err", err)
	}
}

func (h *Helper) save(st State) {
	if err := h.Store.Save(st); err != nil {
		h.Logger.Error("update state not saved", "err", err)
	}
}

// end stores how the update ended, trying again until the disk takes it.
func (h *Helper) end(ctx context.Context, st State, status Status) {
	now := h.Now().UTC()
	st.Status, st.FinishedAt = status, &now
	for {
		err := h.Store.Save(st)
		if err == nil {
			break
		}
		h.Logger.Error("update result not saved", "err", err)
		if !sleep(ctx, h.RetryInterval) {
			return
		}
	}
	h.Logger.Info("update finished", "update", st.ID, "status", status, "error", st.Error, "rollback_error", st.RollbackError)
}

// removeHelpers removes every helper container, the caller's own included.
func removeHelpers(ctx context.Context, eng Engine) error {
	ids, err := eng.Helpers(ctx)
	for _, id := range ids {
		if rerr := eng.ForceRemoveContainer(ctx, id); rerr != nil && !errors.Is(rerr, engine.ErrContainerNotFound) {
			err = errors.Join(err, rerr)
		}
	}
	return err
}

// sleep waits for d and returns false when ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// failure is why an update failed, as a sentence for the user.
type failure string

func (f failure) Error() string { return string(f) }

// failed joins what went wrong with the cause.
func failed(what string, err error) error { return failure(what + ": " + err.Error()) }

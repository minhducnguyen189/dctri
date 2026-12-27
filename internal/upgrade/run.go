package upgrade

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// logLines is how much of the new container's output a failed upgrade keeps.
const logLines = 50

// saveTimeout bounds writes that must happen even while dctri shuts down.
const saveTimeout = 10 * time.Second

// run takes u from stopping to its end. When ctx ends it stops at once and
// leaves the row running for RecoverInterrupted.
func (s *Service) run(ctx context.Context, u Upgrade, plan *engine.UpgradePlan) {
	s.logger().Info("upgrade started", "upgrade", u.ID, "container", u.ContainerName, "from", u.OldImageRef, "to", u.NewImageRef)
	if err := s.replace(ctx, &u, plan); err != nil {
		if ctx.Err() == nil {
			s.rollback(ctx, u, err.Error())
		}
		return
	}
	s.finishing(ctx, u)
}

// replace runs the steps up to a ready new container. Its errors are
// sentences for the user.
func (s *Service) replace(ctx context.Context, u *Upgrade, plan *engine.UpgradePlan) error {
	old := u.OldContainerID // its step is already stored
	if _, err := s.engine.StopContainer(ctx, old); err != nil {
		return sentence("The old container couldn’t be stopped", err)
	}
	if err := s.engine.RenameContainer(ctx, old, plan.OldName); err != nil {
		return sentence("The old container couldn’t be renamed", err)
	}

	if err := s.step(ctx, u, StepCreating); err != nil {
		return err
	}
	id, err := s.engine.CreateFromPlan(ctx, plan)
	if id != "" { // also set when a network couldn't be joined
		u.NewContainerID = id
		if serr := s.store.setNewContainer(ctx, u.ID, id); serr != nil && err == nil {
			err = serr
		}
	}
	if err != nil {
		return sentence("The new container couldn’t be created", err)
	}

	if err := s.step(ctx, u, StepStarting); err != nil {
		return err
	}
	if _, err := s.engine.StartContainer(ctx, id); err != nil {
		return sentence("The new container couldn’t be started", err)
	}

	if err := s.step(ctx, u, StepWaiting); err != nil {
		return err
	}
	return s.waitReady(ctx, *u)
}

func (s *Service) step(ctx context.Context, u *Upgrade, step Step) error {
	if err := s.store.setStep(ctx, u.ID, step); err != nil {
		return sentence("dctri couldn’t save the upgrade’s progress", err)
	}
	u.Step = step
	return nil
}

// reason is a failure in words for the user, stored as Upgrade.Error.
type reason string

func (r reason) Error() string { return string(r) }

func reasonf(format string, args ...any) error { return reason(fmt.Sprintf(format, args...)) }

// sentence joins what went wrong with the engine's own message.
func sentence(what string, err error) error { return reasonf("%s: %s", what, message(err)) }

func message(err error) string {
	switch {
	case errors.Is(err, engine.ErrUnavailable):
		return "container runtime unavailable"
	case errors.Is(err, engine.ErrContainerNotFound):
		return "container not found"
	}
	return err.Error()
}

// waitReady returns nil once the new container is ready: healthy, or, without
// a healthcheck, running for StayUp in a row.
func (s *Service) waitReady(ctx context.Context, u Upgrade) error {
	started := time.Now()
	var upSince time.Time // zero while not known to be running
	tick := time.NewTicker(s.ProbeInterval)
	defer tick.Stop()
	for {
		p, err := s.engine.ProbeContainer(ctx, u.NewContainerID)
		switch {
		case errors.Is(err, engine.ErrContainerNotFound):
			return reason("The new container was removed.")
		case err != nil:
			upSince = time.Time{} // engine trouble: keep asking until the limit
		case p.RestartCount > 0 || p.State == "restarting":
			return reason("The new container kept restarting.")
		case p.State == "exited" || p.State == "dead":
			return reasonf("The new container exited with code %d.", p.ExitCode)
		case p.State != "running":
			return reasonf("The new container is no longer running (%s).", p.State)
		case u.HasHealth && p.Health == "healthy":
			return nil
		case u.HasHealth && p.Health == "unhealthy":
			return reason("The new container became unhealthy.")
		case u.HasHealth:
		case upSince.IsZero():
			upSince = time.Now()
		case time.Since(upSince) >= s.StayUp:
			return nil
		}
		if time.Since(started) >= u.ReadyWithin {
			if u.HasHealth {
				return reasonf("The new container wasn’t healthy within %s.", inWords(u.ReadyWithin))
			}
			return reasonf("The new container wasn’t running within %s.", inWords(u.ReadyWithin))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// inWords is d as the dialog shows it: "60 seconds", "2 minutes 10 seconds".
func inWords(d time.Duration) string {
	secs := int(d.Round(time.Second).Seconds())
	if secs <= 60 {
		return plural(secs, "second")
	}
	out := plural(secs/60, "minute")
	if secs%60 > 0 {
		out += " " + plural(secs%60, "second")
	}
	return out
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// finishing removes the old container, keeping its volumes, and completes u.
func (s *Service) finishing(ctx context.Context, u Upgrade) {
	if err := s.step(ctx, &u, StepFinishing); err != nil {
		if ctx.Err() == nil {
			s.rollback(ctx, u, err.Error())
		}
		return
	}
	if _, err := s.engine.RemoveContainer(ctx, u.OldContainerID); err != nil && !errors.Is(err, engine.ErrContainerNotFound) {
		if ctx.Err() != nil {
			return
		}
		u.OldKept, u.Error = true, message(err)
	}
	s.complete(ctx, u)
}

// complete queues the scan of the new image and records u as succeeded.
func (s *Service) complete(ctx context.Context, u Upgrade) {
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	userID := u.UserID
	if cur, err := s.store.get(save, u.ID); err == nil {
		userID = cur.UserID // nil when deleted meanwhile
	}
	job, _, err := s.scans.Enqueue(save, scan.Request{
		ImageID: u.NewImageID, ImageRef: u.NewImageRef, Trigger: scan.TriggerUpgrade, UserID: userID,
	})
	if err != nil {
		s.logger().Error("scan after upgrade not queued", "upgrade", u.ID, "err", err)
		u.ScanError = "the scan couldn't be queued"
	} else {
		u.ScanID = &job.ID
	}
	u.Status = StatusSucceeded
	s.finish(ctx, u)
}

// rollback restores the old container after a failure or a restart of dctri.
// It can be repeated, and is, while the engine can't be reached.
func (s *Service) rollback(ctx context.Context, u Upgrade, why string) {
	log := s.logger().With("upgrade", u.ID, "container", u.ContainerName)
	if u.Error == "" { // else an interrupted rollback already knows why
		u.Error = why
		if err := s.store.setFailure(ctx, u.ID, why); err != nil {
			log.Error("upgrade failure not saved", "err", err)
		}
	}
	log.Warn("upgrade failed; rolling back", "step", u.Step, "reason", u.Error)
	for {
		done, err := s.restore(ctx, &u)
		if ctx.Err() != nil {
			return // RecoverInterrupted continues at the next start
		}
		if errors.Is(err, engine.ErrUnavailable) {
			log.Warn("rollback waits for the container runtime", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.RetryInterval):
			}
			continue
		}
		switch {
		case err != nil:
			u.Status, u.RollbackError = StatusRollbackFailed, message(err)
			s.finish(ctx, u)
		case done: // it had already succeeded
			u.Error = ""
			s.complete(ctx, u)
		default:
			u.Status = StatusRolledBack
			s.finish(ctx, u)
		}
		return
	}
}

// restore removes the new container and brings the old one back. done means
// there is nothing to restore: the old container was already removed after a
// successful upgrade.
func (s *Service) restore(ctx context.Context, u *Upgrade) (done bool, err error) {
	rollingBack := func() {
		if u.Step == StepRollingBack {
			return
		}
		if err := s.step(ctx, u, StepRollingBack); err != nil {
			s.logger().Error("upgrade step not saved", "upgrade", u.ID, "err", err)
		}
	}
	// At finishing the old container may be gone because the upgrade had
	// succeeded; that step must not be overwritten before this is known.
	if u.Step != StepFinishing {
		rollingBack()
	}
	old, err := s.engine.ProbeContainer(ctx, u.OldContainerID)
	if errors.Is(err, engine.ErrContainerNotFound) {
		if u.Step == StepFinishing {
			return true, nil
		}
		return false, errors.New("the original container no longer exists")
	}
	if err != nil {
		return false, err
	}
	rollingBack()

	fresh, err := s.findNew(ctx, *u)
	if err != nil {
		return false, err
	}
	if fresh != "" {
		if u.LogTail == "" {
			tail, err := s.engine.ContainerLogTail(ctx, fresh, logLines)
			if errors.Is(err, engine.ErrUnavailable) {
				return false, err
			}
			if err != nil {
				s.logger().Warn("log lines of the new container not read", "upgrade", u.ID, "err", err)
			}
			if tail = strings.TrimSpace(tail); tail != "" {
				u.LogTail = tail
				if err := s.store.setLogTail(ctx, u.ID, tail); err != nil {
					s.logger().Error("log lines not saved", "upgrade", u.ID, "err", err)
				}
			}
		}
		if err := s.engine.ForceRemoveContainer(ctx, fresh); err != nil && !errors.Is(err, engine.ErrContainerNotFound) {
			return false, err
		}
	}

	if old.Name != u.ContainerName {
		if err := s.engine.RenameContainer(ctx, old.ID, u.ContainerName); err != nil {
			return false, err
		}
	}
	if _, err := s.engine.StartContainer(ctx, old.ID); err != nil {
		return false, err
	}
	if old, err = s.engine.ProbeContainer(ctx, old.ID); err != nil {
		return false, err
	}
	if old.State != "running" {
		return false, fmt.Errorf("the original container started but is now %s (exit code %d)", old.State, old.ExitCode)
	}
	return false, nil
}

// findNew returns the id of the container this upgrade created, "" if there
// is none: the saved one, else (created but not saved) the one that has the
// original name and runs the new image. Another container holding the name is
// not touched, and is an error.
func (s *Service) findNew(ctx context.Context, u Upgrade) (string, error) {
	if u.NewContainerID != "" {
		p, err := s.engine.ProbeContainer(ctx, u.NewContainerID)
		if err == nil {
			return p.ID, nil
		}
		if !errors.Is(err, engine.ErrContainerNotFound) {
			return "", err
		}
	}
	p, err := s.engine.ProbeContainer(ctx, u.ContainerName)
	switch {
	case errors.Is(err, engine.ErrContainerNotFound):
		return "", nil
	case err != nil:
		return "", err
	case p.ID == u.OldContainerID, p.Name != u.ContainerName: // the latter: the name read as an ID prefix
		return "", nil
	case p.ImageID == u.NewImageID && u.NewContainerID == "":
		return p.ID, nil
	}
	return "", fmt.Errorf("another container is now named “%s”", u.ContainerName)
}

// saveEnd stores how u ended, trying again until the database takes it (it may
// be full) or ctx ends: left running, the row would block the container's next
// upgrade and every restore until a restart.
func (s *Service) saveEnd(ctx context.Context, log *slog.Logger, u Upgrade) {
	for {
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
		err := s.store.finish(save, u, s.clock())
		cancel()
		if err == nil {
			return
		}
		log.Error("upgrade result not saved", "err", err, "status", u.Status)
		if errors.Is(err, errNotRunning) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.RetryInterval):
		}
	}
}

// finish stores how u ended and records the activity.
func (s *Service) finish(ctx context.Context, u Upgrade) {
	log := s.logger().With("upgrade", u.ID, "container", u.ContainerName)
	s.saveEnd(ctx, log, u)
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	entry := activity.Entry{
		Action: activity.ContainerUpgrade, TargetID: u.OldContainerID, TargetName: u.ContainerName, Result: activity.ResultOK,
		Message: u.OldImageRef + " → " + engine.ShortRef(u.NewImageRef),
	}
	if u.Status != StatusSucceeded {
		entry.Result, entry.Message = activity.ResultError, u.Error
		if u.RollbackError != "" {
			entry.Message += " Not restored: " + u.RollbackError
		}
	}
	if u.Username != nil {
		entry.Username = *u.Username
	}
	if cur, err := s.store.get(save, u.ID); err == nil && cur.UserID != nil {
		entry.UserID = *cur.UserID // not when deleted meanwhile
	}
	if err := s.activity.Record(save, entry); err != nil {
		log.Error("activity not recorded", "err", err, "action", entry.Action, "user", entry.Username, "result", entry.Result)
	}
	log.Info("upgrade finished", "status", u.Status, "old_kept", u.OldKept, "error", u.Error, "rollback_error", u.RollbackError)
}

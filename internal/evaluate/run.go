package evaluate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// failure ends an evaluation at its current step.
type failure struct{ code, msg string }

func (f *failure) Error() string { return f.code + ": " + f.msg }

// run carries one claimed evaluation through its steps and records the end.
func (s *Service) run(parent context.Context, e Evaluation) {
	log := s.logger().With("evaluation", e.ID, "current", e.CurrentRef(), "candidate", e.CandidateRef())
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	defer func() {
		s.mu.Lock()
		delete(s.progress, e.ID)
		s.mu.Unlock()
	}()

	err := s.steps(ctx, e)
	if parent.Err() != nil {
		// Shutting down: leave it running; RecoverInterrupted marks it next start.
		return
	}
	if err == nil {
		s.save(parent, log, func(ctx context.Context) error { return s.store.finishSucceeded(ctx, e.ID, s.clock()) })
		log.Info("evaluation succeeded")
		return
	}
	var f *failure
	if !errors.As(err, &f) {
		f = &failure{string(engine.PullFailed), err.Error()}
		if errors.Is(err, context.DeadlineExceeded) {
			f = &failure{CodeTimedOut, fmt.Sprintf("the evaluation took longer than %s", timeout)}
		}
	}
	log.Warn("evaluation failed", "code", f.code, "err", f.msg)
	s.save(parent, log, func(ctx context.Context) error { return s.store.finishFailed(ctx, e.ID, f.code, f.msg, s.clock()) })
}

// save records an evaluation's end, trying again until the database takes it
// (it may be full) or parent ends: left running, the tag could not be
// evaluated again before a restart.
func (s *Service) save(parent context.Context, log *slog.Logger, finish func(context.Context) error) {
	for {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 10*time.Second)
		err := finish(ctx)
		cancel()
		if err == nil {
			return
		}
		log.Error("evaluator: finish", "err", err)
		if errors.Is(err, errNotRunning) {
			return
		}
		select {
		case <-parent.Done():
			return
		case <-time.After(s.pollInterval()):
		}
	}
}

func (s *Service) steps(ctx context.Context, e Evaluation) error {
	if e.TriggeredByUserID == nil {
		return &failure{CodeUserDeleted, "the user who started this evaluation was deleted"}
	}

	// 1. A successful scan of the current image from the last scan.DBMaxAge.
	if err := s.store.setStep(ctx, e.ID, StepCurrentScan); err != nil {
		return err
	}
	cur, ok, err := s.scans.LatestSucceededFor(ctx, e.ImageID)
	if err != nil {
		return err
	}
	var curScanID string
	if ok && cur.FinishedAt != nil && s.clock().Sub(*cur.FinishedAt) <= scan.DBMaxAge {
		curScanID = cur.ID
		if err := s.store.setCurrentScan(ctx, e.ID, cur.ID, true); err != nil {
			return err
		}
	} else {
		job, _, err := s.scans.Enqueue(ctx, scan.Request{
			ImageID: e.ImageID, ImageRef: e.CurrentRef(), Trigger: scan.TriggerCandidate, UserID: e.TriggeredByUserID,
		})
		if err != nil {
			return err
		}
		curScanID = job.ID
		if err := s.store.setCurrentScan(ctx, e.ID, job.ID, false); err != nil {
			return err
		}
		if err := s.waitScan(ctx, job.ID); err != nil {
			return err
		}
	}

	// 2. Pull the candidate. A failure here creates no candidate scan (AC 4).
	if err := s.store.setStep(ctx, e.ID, StepPull); err != nil {
		return err
	}
	s.setProgress(e.ID, engine.PullProgress{})
	res, err := s.engine.PullImage(ctx, e.CandidateRef(), func(p engine.PullProgress) { s.setProgress(e.ID, p) })
	if err != nil {
		var pe *engine.PullError
		switch {
		case errors.As(err, &pe):
			return &failure{string(pe.Code), pe.Message}
		case errors.Is(err, engine.ErrUnavailable):
			return &failure{string(engine.PullFailed), "container runtime unavailable"}
		}
		return err
	}
	if err := s.store.setPulled(ctx, e.ID, res.ImageID, res.Size, res.Downloaded); err != nil {
		return err
	}

	// 3. Scan the candidate: the same image (same digest) reuses the current scan.
	if err := s.store.setStep(ctx, e.ID, StepCandidateScan); err != nil {
		return err
	}
	if res.ImageID == e.ImageID {
		return s.store.setCandidateScan(ctx, e.ID, curScanID)
	}
	job, _, err := s.scans.Enqueue(ctx, scan.Request{
		ImageID: res.ImageID, ImageRef: e.CandidateRef(), Trigger: scan.TriggerCandidate, UserID: e.TriggeredByUserID,
	})
	if err != nil {
		return err
	}
	if err := s.store.setCandidateScan(ctx, e.ID, job.ID); err != nil {
		return err
	}
	return s.waitScan(ctx, job.ID)
}

func (s *Service) setProgress(id string, p engine.PullProgress) {
	s.mu.Lock()
	s.progress[id] = p
	s.mu.Unlock()
}

// waitScan polls a scan until it ends; a failed or deleted scan fails the step.
func (s *Service) waitScan(ctx context.Context, id string) error {
	every := s.WaitInterval
	if every <= 0 {
		every = DefaultWaitInterval
	}
	limit := s.ScanTimeout
	if limit <= 0 {
		limit = scan.DefaultTimeout
	}
	// The worker's own limit, plus room to wait in the queue behind another scan.
	ctx, cancel := context.WithTimeout(ctx, limit+5*time.Minute)
	defer cancel()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		j, err := s.scans.Get(ctx, id)
		if errors.Is(err, scan.ErrNotFound) {
			return &failure{CodeScanFailed, "the scan was deleted"}
		}
		if err != nil {
			return err
		}
		switch j.Status {
		case scan.StatusSucceeded:
			return nil
		case scan.StatusFailed:
			return &failure{CodeScanFailed, j.Error}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

// Reasons why dctri can't update itself. A refusal of the engine package
// (engine.BlockedError) adds its own codes.
const (
	ReasonRuntimeUnavailable = "runtime_unavailable"
	ReasonNotInContainer     = "not_in_container"
	ReasonContainerIDSet     = "container_id_set" // the new container would inherit the old id
	ReasonCustomImage        = "custom_image"
	ReasonPinned             = "pinned"
)

// Command is what the helper container runs.
const Command = "self-update"

var (
	// ErrNoUpdate means there is no newer release.
	ErrNoUpdate = errors.New("no newer version")
	// ErrRunning means an update is already running.
	ErrRunning = errors.New("an update is running")
	// ErrRestoring is what a Pauser returns during a restore.
	ErrRestoring error = failure("A backup is being restored.")
)

// CannotError is why dctri can't update itself: one of the reasons above.
type CannotError struct{ Reason string }

func (e *CannotError) Error() string { return "can't update: " + e.Reason }

// BusyError names what has to finish first: "scan", "evaluation", "pull" or
// "upgrade".
type BusyError struct{ What string }

func (e *BusyError) Error() string { return "A running " + e.What + " has to finish first." }

// Pauser holds dctri still before it is replaced: API requests are refused
// and no restore can start, until resume is called.
type Pauser interface {
	Pause(ctx context.Context) (resume func(), err error)
}

// Config is what a Service needs.
type Config struct {
	Engine         Engine
	Store          Store
	Checker        *Checker
	Activity       upgrade.Activity
	Pauser         Pauser
	Busy           func(ctx context.Context) (what string, err error) // "" when nothing is running
	SelfID         string                                             // selfid.Detect
	ContainerIDSet bool                                               // by DCTRI_CONTAINER_ID
	Current        string                                             // the running version
	Logger         *slog.Logger
}

// Service is dctri's side of an update: it pulls the image, starts the
// helper, and reports how the update ended.
type Service struct {
	Config
	root context.Context
	wg   sync.WaitGroup

	mu       sync.Mutex // one Start at a time; guards progress
	progress engine.PullProgress

	// Tests shorten these.
	HandoverWithin, PollInterval time.Duration
	Now                          func() time.Time
}

// New returns a Service whose work ends with root.
func New(root context.Context, cfg Config) *Service {
	return &Service{Config: cfg, root: root, HandoverWithin: time.Minute, PollInterval: time.Second, Now: time.Now}
}

// Info is what the UI shows.
type Info struct {
	Current, Latest string    // Latest is "" without a newer release
	CheckedAt       time.Time // of the last successful check; zero before the first
	Reason          string    // why one-click update isn't possible; "" when it is
	Update          *State    // the running or last update; nil when it no longer matters
	Progress        engine.PullProgress
}

// latest is the newest release after the running version, or "". Right after a
// rollback the checker hasn't looked yet, but the version just tried is one.
func (s *Service) latest() string {
	if v := s.Checker.Latest(); v != "" {
		return v
	}
	if st, ok := s.load(); ok && newer(st.To, s.Current) {
		return st.To
	}
	return ""
}

// Check looks for a newer release now; see Checker.Check.
func (s *Service) Check(ctx context.Context) error { return s.Checker.Check(ctx) }

// Status describes the available and the last update.
func (s *Service) Status(ctx context.Context) Info {
	info := Info{Current: s.Current, Latest: s.latest(), CheckedAt: s.Checker.CheckedAt()}
	if info.Latest != "" {
		_, info.Reason = s.source(ctx)
	}
	if st, ok := s.load(); ok {
		switch st.Status {
		case StatusRunning, StatusSucceeded:
			info.Update = &st
		default: // a failure matters until that version runs, however it got there
			if newer(st.To, s.Current) {
				info.Update = &st
			}
		}
	}
	s.mu.Lock()
	info.Progress = s.progress
	s.mu.Unlock()
	return info
}

func (s *Service) load() (State, bool) {
	st, err := s.Store.Load()
	if err != nil && !errors.Is(err, ErrNoState) {
		s.Logger.Warn("the last update is unknown", "err", err)
	}
	return st, err == nil
}

// source describes dctri's own container, and why it can't be updated.
func (s *Service) source(ctx context.Context) (engine.UpgradeSource, string) {
	if s.SelfID == "" {
		return engine.UpgradeSource{}, ReasonNotInContainer
	}
	src, err := s.Engine.UpgradeSource(ctx, s.SelfID)
	switch {
	case errors.Is(err, engine.ErrContainerNotFound):
		return src, ReasonNotInContainer
	case err != nil:
		s.Logger.Warn("dctri's own container could not be read", "err", err)
		return src, ReasonRuntimeUnavailable
	case s.ContainerIDSet:
		return src, ReasonContainerIDSet
	case src.Repository != Repository:
		return src, ReasonCustomImage
	case src.ConfigRef != ImageRef && src.ConfigRef != Repository:
		return src, ReasonPinned
	case src.Blocked != nil:
		return src, src.Blocked.Code
	}
	return src, ""
}

// Start begins the update in the background. Errors: ErrNoUpdate, ErrRunning,
// *CannotError and *BusyError.
func (s *Service) Start(ctx context.Context, userID, username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.load(); ok && st.Status == StatusRunning {
		return ErrRunning
	}
	latest := s.latest()
	if latest == "" {
		return ErrNoUpdate
	}
	src, reason := s.source(ctx)
	if reason != "" {
		return &CannotError{reason}
	}
	if err := s.idle(ctx); err != nil {
		return err
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	st := State{
		ID: id, From: s.Current, To: latest, Status: StatusRunning, Step: StepPulling, ImageRef: ImageRef,
		ContainerName: src.Container.Name, OldContainerID: src.Container.ID, OldImageID: src.ImageID,
		UserID: userID, Username: username, StartedAt: s.Now().UTC(),
	}
	if err := s.Store.Save(st); err != nil {
		return err
	}
	s.progress = engine.PullProgress{}
	s.Logger.Info("updating dctri", "update", id, "from", st.From, "to", st.To, "by", username)
	s.wg.Go(func() { s.run(st) })
	return nil
}

func (s *Service) idle(ctx context.Context) error {
	what, err := s.Busy(ctx)
	if err == nil && what != "" {
		err = &BusyError{what}
	}
	return err
}

func (s *Service) run(st State) {
	ctx := s.root
	if err := s.pull(ctx, &st); err != nil {
		s.fail(ctx, st, err)
		return
	}
	resume, err := s.Pauser.Pause(ctx)
	if err != nil {
		s.fail(ctx, st, err)
		return
	}
	defer resume()
	if err := s.handOver(ctx, &st); err != nil {
		s.fail(ctx, st, err)
		return
	}
	s.follow(ctx, st)
}

func (s *Service) pull(ctx context.Context, st *State) error {
	res, err := s.Engine.PullImage(ctx, st.ImageRef, func(p engine.PullProgress) {
		s.mu.Lock()
		s.progress = p
		s.mu.Unlock()
	})
	if err != nil {
		return failed("The new version couldn’t be downloaded", err)
	}
	st.NewImageID = res.ImageID
	version, err := s.Engine.ImageVersion(ctx, res.ImageID)
	if err != nil {
		return failed("The new version couldn’t be checked", err)
	}
	if !newer(version, s.Current) {
		return failure(fmt.Sprintf("The image tagged “latest” is version “%s”, which isn’t newer. Try again later.", version))
	}
	st.To = version
	return nil
}

// handOver starts the helper. Nothing has changed when it fails.
func (s *Service) handOver(ctx context.Context, st *State) error {
	if err := s.idle(ctx); err != nil { // again: the pull took a while
		return err
	}
	if err := removeHelpers(ctx, s.Engine); err != nil {
		return failed("An earlier update helper couldn’t be removed", err)
	}
	st.Step = StepHandover
	if err := s.Store.Save(*st); err != nil {
		return err
	}
	if _, err := s.Engine.StartHelper(ctx, st.OldContainerID, st.ID, []string{Command}); err != nil {
		return failed("The update helper couldn’t be started", err)
	}
	return nil
}

// follow watches the helper until the update ends or, usually, until the
// helper stops this dctri.
func (s *Service) follow(ctx context.Context, st State) {
	began := time.Now()
	gone := time.Time{} // when the helper was first missing
	for {
		if cur, ok := s.load(); ok && cur.ID == st.ID {
			st = cur
		}
		if st.Status != StatusRunning {
			s.report(ctx, st)
			return
		}
		helpers, err := s.Engine.Helpers(ctx)
		switch {
		case err != nil || len(helpers) > 0:
			gone = time.Time{}
		case gone.IsZero():
			gone = time.Now()
		}
		lost := !gone.IsZero() && time.Since(gone) >= s.HandoverWithin
		switch {
		case st.Step == StepHandover && (lost || time.Since(began) >= s.HandoverWithin):
			s.fail(ctx, st, failure("The update helper didn’t start working."))
			return
		case lost:
			s.settle(ctx, st)
			return
		}
		if !sleep(ctx, s.PollInterval) {
			return
		}
	}
}

// settle ends an update whose helper disappeared while this dctri runs.
func (s *Service) settle(ctx context.Context, st State) {
	now := s.Now().UTC()
	st.FinishedAt = &now
	if st.To == s.Current {
		st.Status = StatusSucceeded
	} else {
		st.Status = StatusRolledBack
		if st.Error == "" {
			st.Error = "The update helper disappeared."
		}
	}
	s.report(ctx, st)
}

// fail ends an update that never stopped dctri. When ctx has ended the state
// stays as it is, for Recover.
func (s *Service) fail(ctx context.Context, st State, why error) {
	if ctx.Err() != nil {
		return
	}
	now := s.Now().UTC()
	st.Status, st.Error, st.FinishedAt = StatusFailed, why.Error(), &now
	retag(ctx, s.Engine, s.Logger, st)
	s.report(ctx, st)
}

// report saves how the update ended, removes the helper and writes the
// activity entry, once.
func (s *Service) report(ctx context.Context, st State) {
	if err := removeHelpers(ctx, s.Engine); err != nil {
		s.Logger.Warn("the update helper is still there", "err", err)
	}
	if st.Recorded {
		return
	}
	e := activity.Entry{
		UserID: st.UserID, Username: st.Username, Action: activity.DctriUpdate,
		TargetID: st.OldContainerID, TargetName: st.ContainerName, Result: activity.ResultOK, Message: st.From + " → " + st.To,
	}
	if st.Status != StatusSucceeded {
		e.Result, e.Message = activity.ResultError, e.Message+": "+st.Error
	}
	err := s.Activity.Record(ctx, e)
	if err != nil && e.UserID != "" { // the user may be gone
		e.UserID = ""
		err = s.Activity.Record(ctx, e)
	}
	if err != nil {
		s.Logger.Error("activity not recorded", "err", err, "action", e.Action)
	}
	st.Recorded = err == nil
	if err := s.Store.Save(st); err != nil {
		s.Logger.Error("update state not saved", "err", err)
	}
	s.Logger.Info("update ended", "update", st.ID, "status", st.Status, "error", st.Error)
}

// Recover takes up the update that the last run of dctri left, in the
// background. Call it once at startup.
func (s *Service) Recover() {
	st, ok := s.load()
	if !ok || st.Status != StatusRunning && st.Recorded {
		return
	}
	s.wg.Go(func() {
		if st.Status == StatusRunning && st.Step == StepPulling {
			s.fail(s.root, st, failure("dctri restarted while it was downloading the new version."))
			return
		}
		s.follow(s.root, st)
	})
}

// Wait blocks until the background work has ended.
func (s *Service) Wait() { s.wg.Wait() }

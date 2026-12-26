package upgrade

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// Engine is the part of engine.Runtime an upgrade uses.
type Engine interface {
	UpgradeSource(ctx context.Context, id string) (engine.UpgradeSource, error)
	PlanUpgrade(ctx context.Context, id, ref, imageID string) (*engine.UpgradePlan, error)
	CreateFromPlan(ctx context.Context, p *engine.UpgradePlan) (string, error)
	RenameContainer(ctx context.Context, id, name string) error
	ProbeContainer(ctx context.Context, idOrName string) (engine.ContainerProbe, error)
	ContainerLogTail(ctx context.Context, id string, lines int) (string, error)
	ForceRemoveContainer(ctx context.Context, id string) error
	StartContainer(ctx context.Context, id string) (engine.ContainerRef, error)
	StopContainer(ctx context.Context, id string) (engine.ContainerRef, error)
	RemoveContainer(ctx context.Context, id string) (engine.ContainerRef, error)
}

// Scans is the part of scan.Queue an upgrade uses.
type Scans interface {
	Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error)
	LatestSucceededFor(ctx context.Context, imageID string) (scan.JobView, bool, error)
	CompareOrdered(ctx context.Context, from, to string) (scan.JobView, scan.JobView, scan.Comparison, error)
}

// Activity is activity.Store in production.
type Activity interface {
	Record(ctx context.Context, e activity.Entry) error
}

// Defaults for Service's tunables.
const (
	DefaultProbeInterval = time.Second      // between checks of the new container
	DefaultStayUp        = 10 * time.Second // how long one without a healthcheck must stay up
	DefaultRetryInterval = 5 * time.Second  // between rollback attempts while the engine is down
)

// Service runs and reads upgrades.
type Service struct {
	root     context.Context // upgrades run under it, not under their request
	store    *store
	engine   Engine
	scans    Scans
	activity Activity
	now      func() time.Time
	wg       sync.WaitGroup

	// Tests shorten these.
	ProbeInterval time.Duration
	StayUp        time.Duration
	RetryInterval time.Duration
	Logger        *slog.Logger
}

// New returns a Service whose upgrades run under root. When root ends (dctri
// shutting down) they stop where they are, and RecoverInterrupted rolls them
// back at the next start. now defaults to time.Now.
func New(root context.Context, db *sql.DB, eng Engine, scans Scans, act Activity, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{
		root: root, store: &store{db: db}, engine: eng, scans: scans, activity: act, now: now,
		ProbeInterval: DefaultProbeInterval, StayUp: DefaultStayUp, RetryInterval: DefaultRetryInterval,
	}
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// OptionScan is what the latest scans say about moving to an option.
type OptionScan struct{ Fixes, Adds scan.Counts }

// Options is a container's upgrade source, with one OptionScan per option
// (nil unless both images have a finished scan).
type Options struct {
	engine.UpgradeSource
	Scans []*OptionScan
}

// Options lists what a container can be upgraded to. It never starts a scan.
// Errors are engine.UpgradeSource's, plus ErrBusy.
func (s *Service) Options(ctx context.Context, containerID string) (Options, error) {
	if busy, err := s.store.busy(ctx, containerID); err != nil {
		return Options{}, err
	} else if busy {
		return Options{}, ErrBusy
	}
	src, err := s.engine.UpgradeSource(ctx, containerID)
	out := Options{UpgradeSource: src, Scans: make([]*OptionScan, len(src.Options))}
	if err != nil || len(src.Options) == 0 {
		return out, err
	}
	current, ok, err := s.scans.LatestSucceededFor(ctx, src.ImageID)
	if err != nil || !ok {
		return out, err
	}
	byImage := map[string]*OptionScan{}
	for i, o := range src.Options {
		if _, done := byImage[o.ImageID]; !done {
			if byImage[o.ImageID], err = s.compare(ctx, current.ID, o.ImageID); err != nil {
				return out, err
			}
		}
		out.Scans[i] = byImage[o.ImageID]
	}
	return out, nil
}

func (s *Service) compare(ctx context.Context, currentScan, imageID string) (*OptionScan, error) {
	target, ok, err := s.scans.LatestSucceededFor(ctx, imageID)
	if err != nil || !ok {
		return nil, err
	}
	_, _, c, err := s.scans.CompareOrdered(ctx, currentScan, target.ID)
	if errors.Is(err, scan.ErrNotFound) || errors.Is(err, scan.ErrNotSucceeded) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &OptionScan{Fixes: c.Fixed.Counts, Adds: c.New.Counts}, nil
}

// Start checks that the upgrade is possible, records it and runs it in the
// background. Nothing has been changed when it returns an error: ErrBusy or
// one of engine.PlanUpgrade's. The returned Upgrade then only names the
// container, when that is known.
func (s *Service) Start(ctx context.Context, r Request) (Upgrade, error) {
	if busy, err := s.store.busy(ctx, r.ContainerID); err != nil {
		return Upgrade{}, err
	} else if busy {
		return Upgrade{}, ErrBusy
	}
	plan, err := s.engine.PlanUpgrade(ctx, r.ContainerID, r.Ref, r.ImageID)
	if err != nil {
		var u Upgrade
		if plan != nil {
			u.ContainerName = plan.Source.Container.Name
		}
		return u, err
	}
	u := Upgrade{
		ContainerName: plan.Source.Container.Name, OldContainerID: plan.Source.Container.ID,
		OldImageRef: plan.Source.Label, OldImageID: plan.Source.ImageID,
		NewImageRef: plan.Target.Ref, NewImageID: plan.Target.ImageID,
		Status: StatusRunning, Step: StepStopping, HasHealth: plan.Target.HasHealth, ReadyWithin: plan.Target.ReadyWithin,
		UserID: &r.UserID, Username: &r.Username, StartedAt: s.clock(),
	}
	if u.ID, err = s.store.insert(ctx, u); err != nil {
		return u, err
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.run(s.root, u, plan)
	}()
	return u, nil
}

// RecoverInterrupted rolls back, in the background, the upgrades a stop or
// crash left running, and returns how many there are. Call it once at
// startup, before anything can call Start.
func (s *Service) RecoverInterrupted(ctx context.Context) (int, error) {
	left, err := s.store.running(ctx)
	if err != nil {
		return 0, err
	}
	for _, u := range left {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.rollback(s.root, u, "dctri restarted during the upgrade.")
		}()
	}
	return len(left), nil
}

// Wait blocks until every upgrade has ended or stopped with the root context.
func (s *Service) Wait() { s.wg.Wait() }

// Busy reports whether the container is part of a running upgrade, as the
// old or the new one.
func (s *Service) Busy(ctx context.Context, containerID string) (bool, error) {
	return s.store.busy(ctx, containerID)
}

// AnyRunning reports whether any upgrade is running.
func (s *Service) AnyRunning(ctx context.Context) (bool, error) { return s.store.anyRunning(ctx) }

// Get returns one upgrade with its log lines, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Upgrade, error) {
	u, err := s.store.get(ctx, id)
	if err != nil {
		return Upgrade{}, err
	}
	one := []Upgrade{u}
	s.markLeft(ctx, one)
	return one[0], nil
}

// List returns the running upgrades, then the newest others, 10 in all (more
// only if more are running), without log lines.
func (s *Service) List(ctx context.Context) ([]Upgrade, error) {
	out, err := s.store.list(ctx)
	if err != nil {
		return nil, err
	}
	s.markLeft(ctx, out)
	return out, nil
}

// markLeft sets NewContainerLeft. An engine that can't be reached leaves it false.
func (s *Service) markLeft(ctx context.Context, list []Upgrade) {
	for i := range list {
		u := &list[i]
		if u.Status != StatusRollbackFailed || u.NewContainerID == "" {
			continue
		}
		_, err := s.engine.ProbeContainer(ctx, u.NewContainerID)
		if errors.Is(err, engine.ErrUnavailable) {
			return
		}
		u.NewContainerLeft = err == nil
	}
}

package evaluate

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// Scans is the part of scan.Queue the evaluator uses.
type Scans interface {
	Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error)
	Get(ctx context.Context, id string) (scan.Job, error)
	LatestSucceededFor(ctx context.Context, imageID string) (scan.JobView, bool, error)
	CompareOrdered(ctx context.Context, from, to string) (scan.JobView, scan.JobView, scan.Comparison, error)
}

// Engine is the part of engine.Runtime the evaluator uses.
type Engine interface {
	ImageDetail(ctx context.Context, id string) (engine.ImageDetail, error)
	PullImage(ctx context.Context, ref string, progress func(engine.PullProgress)) (engine.PullResult, error)
}

// Defaults for Service's tunables.
const (
	DefaultPollInterval = 30 * time.Second // idle claim check, besides wake-ups
	DefaultWaitInterval = time.Second      // how often a step checks its scan
	DefaultTimeout      = time.Hour        // one whole evaluation
)

// Service starts, runs and reads evaluations.
type Service struct {
	store  *store
	scans  Scans
	engine Engine
	now    func() time.Time
	wake   chan struct{}

	// Tests shorten these.
	PollInterval time.Duration
	WaitInterval time.Duration
	Timeout      time.Duration
	ScanTimeout  time.Duration // the scan worker's per-job limit; 0 means scan.DefaultTimeout
	Logger       *slog.Logger

	mu       sync.Mutex
	progress map[string]engine.PullProgress // by evaluation id, while pulling
}

// New returns a Service over db. now defaults to time.Now.
func New(db *sql.DB, scans Scans, eng Engine, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{
		store: &store{db: db}, scans: scans, engine: eng, now: now,
		wake: make(chan struct{}, 1), progress: map[string]engine.PullProgress{},
	}
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// Start queues an evaluation of r.Tag against the image r.ImageID, whose tag
// r.Ref must be. It returns the active evaluation of the same image and tag
// with created == false. Validation errors are *BadRequestError; an image the
// engine doesn't have is engine.ErrImageNotFound; a down engine is
// engine.ErrUnavailable.
func (s *Service) Start(ctx context.Context, r Request) (Evaluation, bool, error) {
	if !validImageID(r.ImageID) {
		return Evaluation{}, false, &BadRequestError{"imageId", "not sha256:<64 hex>"}
	}
	repo, curTag, ok := splitRef(r.Ref)
	if !ok {
		return Evaluation{}, false, &BadRequestError{"ref", "not repository:tag"}
	}
	if !tagPattern.MatchString(r.Tag) {
		return Evaluation{}, false, &BadRequestError{"tag", "not a valid tag"}
	}
	if r.UserID == "" {
		return Evaluation{}, false, &BadRequestError{"user", "missing"}
	}
	detail, err := s.engine.ImageDetail(ctx, strings.TrimPrefix(r.ImageID, "sha256:"))
	if err != nil {
		return Evaluation{}, false, err
	}
	if !hasTag(detail.Tags, repo, curTag) {
		return Evaluation{}, false, &BadRequestError{"ref", "not a tag of this image"}
	}
	uid := r.UserID
	e, created, err := s.store.enqueue(ctx, Evaluation{
		ImageID: r.ImageID, Repository: repo, CurrentTag: curTag, CandidateTag: r.Tag,
		TriggeredByUserID: &uid, QueuedAt: s.clock(),
	})
	if err != nil {
		return Evaluation{}, false, err
	}
	if created {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return e, created, nil
}

func hasTag(tags []engine.ImageTag, repo, tag string) bool {
	for _, t := range tags {
		if t.Repository == repo && t.Tag == tag {
			return true
		}
	}
	return false
}

// RecoverInterrupted fails evaluations left running by a stop or crash. Call
// it once at startup, before Run.
func (s *Service) RecoverInterrupted(ctx context.Context) (int64, error) {
	return s.store.recoverRunning(ctx, s.clock())
}

// Get returns one evaluation as the API shows it, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (View, error) {
	e, user, err := s.store.get(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, e, user)
}

// List returns the newest evaluation per candidate tag of one current image,
// newest first (story 017 AC 5). Nothing is pulled or scanned.
func (s *Service) List(ctx context.Context, imageID string) ([]View, error) {
	evals, users, err := s.store.listForImage(ctx, imageID)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(evals))
	for i, e := range evals {
		v, err := s.view(ctx, e, users[i])
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Active returns every queued or running evaluation, oldest first.
func (s *Service) Active(ctx context.Context) ([]Evaluation, error) { return s.store.listActive(ctx) }

func (s *Service) pollInterval() time.Duration {
	if s.PollInterval > 0 {
		return s.PollInterval
	}
	return DefaultPollInterval
}

func (s *Service) view(ctx context.Context, e Evaluation, user *string) (View, error) {
	v := View{Evaluation: e, Username: user}
	if e.CurrentScanReused && e.CurrentScanID != nil {
		j, err := s.scans.Get(ctx, *e.CurrentScanID)
		switch {
		case errors.Is(err, scan.ErrNotFound):
		case err != nil:
			return View{}, err
		default:
			v.CurrentScanFinishedAt = j.FinishedAt
		}
	}
	switch e.Status {
	case StatusQueued:
		tag, err := s.store.blockedBy(ctx, e.ID)
		if err != nil {
			return View{}, err
		}
		v.BlockedBy = tag
	case StatusRunning:
		if e.Step == StepPull {
			s.mu.Lock()
			if p, ok := s.progress[e.ID]; ok {
				v.Progress = &p
			}
			s.mu.Unlock()
		}
	case StatusSucceeded:
		if e.CurrentScanID == nil || e.CandidateScanID == nil {
			break
		}
		cur, cand, c, err := s.scans.CompareOrdered(ctx, *e.CurrentScanID, *e.CandidateScanID)
		switch {
		case errors.Is(err, scan.ErrNotFound), errors.Is(err, scan.ErrNotSucceeded):
		case err != nil:
			return View{}, err
		default:
			v.Result = &Result{CurrentScan: cur, CandidateScan: cand, Comparison: c}
		}
	}
	return v, nil
}

// Run processes evaluations one at a time until ctx ends.
func (s *Service) Run(ctx context.Context) {
	poll := s.pollInterval()
	timer := time.NewTimer(poll)
	defer timer.Stop()
	for ctx.Err() == nil {
		e, ok, err := s.store.claimNext(ctx, s.clock())
		if err != nil && ctx.Err() == nil {
			s.logger().Error("evaluator: claim", "err", err)
		}
		if ok {
			s.run(ctx, e)
			continue
		}
		timer.Reset(poll)
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-timer.C:
		}
	}
}

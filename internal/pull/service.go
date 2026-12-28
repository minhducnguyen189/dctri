package pull

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// Engine is the part of engine.Runtime a pull uses.
type Engine interface {
	LocalImageID(ctx context.Context, ref string) (string, bool, error)
	PullImage(ctx context.Context, ref string, progress func(engine.PullProgress)) (engine.PullResult, error)
}

// Scans is the part of scan.Queue a pull uses.
type Scans interface {
	Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error)
}

// Activity is activity.Store in production.
type Activity interface {
	Record(ctx context.Context, e activity.Entry) error
}

// Defaults for Service's tunables.
const (
	DefaultKeep    = time.Hour // finished jobs stay readable this long
	DefaultMaxJobs = 200       // beyond this, the oldest finished jobs go first
)

// Service starts and tracks pulls.
type Service struct {
	root     context.Context // pulls run under it, not under their request
	engine   Engine
	scans    Scans
	activity Activity
	now      func() time.Time

	// Tests shorten these.
	Keep    time.Duration
	MaxJobs int
	Logger  *slog.Logger

	mu   sync.Mutex
	jobs map[string]*Job
	wg   sync.WaitGroup
}

// New returns a Service whose pulls run under root: cancelling it (dctri
// shutting down) stops them. now defaults to time.Now.
func New(root context.Context, eng Engine, scans Scans, act Activity, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{root: root, engine: eng, scans: scans, activity: act, now: now, jobs: map[string]*Job{}}
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// Start begins pulling r.Ref. When that ref is already being pulled it
// returns the running job with created == false. Validation errors are
// *BadRequestError. A down engine is not an error here: the job fails with
// CodeRuntimeUnavailable, as it would mid-pull.
func (s *Service) Start(_ context.Context, r Request) (Job, bool, error) {
	repo, tag, ok := SplitRef(r.Ref)
	if !ok {
		return Job{}, false, &BadRequestError{"ref", "not repository:tag"}
	}
	if r.UserID == "" {
		return Job{}, false, &BadRequestError{"user", "missing"}
	}
	id, err := ids.New()
	if err != nil {
		return Job{}, false, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.Ref == r.Ref && j.Active() {
			return *j, false, nil
		}
	}
	j := &Job{
		ID: id, Ref: r.Ref, Repository: repo, Tag: tag, Status: StatusRunning, ScanAfter: r.ScanAfter,
		UserID: r.UserID, Username: r.Username, StartedAt: s.clock(),
	}
	s.jobs[id] = j
	s.pruneLocked()
	s.wg.Add(1)
	go s.run(*j)
	return *j, true, nil
}

// Get returns one job, or ErrNotFound.
func (s *Service) Get(id string) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	if !ok {
		return Job{}, ErrNotFound
	}
	return *j, nil
}

// List returns the newest job per tag of repository, newest first.
func (s *Service) List(repository string) []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	newest := map[string]*Job{}
	for _, j := range s.jobs {
		if j.Repository != repository {
			continue
		}
		if cur, ok := newest[j.Tag]; !ok || j.ID > cur.ID {
			newest[j.Tag] = j
		}
	}
	out := make([]Job, 0, len(newest))
	for _, j := range newest {
		out = append(out, *j)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID > out[b].ID })
	return out
}

// ActiveRefs returns the refs being pulled now.
func (s *Service) ActiveRefs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, j := range s.jobs {
		if j.Active() {
			out = append(out, j.Ref)
		}
	}
	return out
}

// Wait blocks until every started pull has ended (tests, shutdown).
func (s *Service) Wait() { s.wg.Wait() }

// pruneLocked drops jobs finished more than Keep ago, then the oldest
// finished ones while there are more than MaxJobs. Running jobs stay.
func (s *Service) pruneLocked() {
	keep := s.Keep
	if keep <= 0 {
		keep = DefaultKeep
	}
	max := s.MaxJobs
	if max <= 0 {
		max = DefaultMaxJobs
	}
	cutoff := s.clock().Add(-keep)
	var finished []*Job
	for id, j := range s.jobs {
		if j.FinishedAt == nil {
			continue
		}
		if j.FinishedAt.Before(cutoff) {
			delete(s.jobs, id)
			continue
		}
		finished = append(finished, j)
	}
	if len(s.jobs) <= max {
		return
	}
	sort.Slice(finished, func(a, b int) bool { return finished[a].ID < finished[b].ID })
	for _, j := range finished {
		if len(s.jobs) <= max {
			return
		}
		delete(s.jobs, j.ID)
	}
}

// update applies fn to the stored job under the lock.
func (s *Service) update(id string, fn func(*Job)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.jobs[id]; ok {
		fn(j)
	}
}

// run pulls one job's ref and records how it ended.
func (s *Service) run(j Job) {
	defer s.wg.Done()
	ctx := s.root
	log := s.logger().With("pull", j.ID, "ref", j.Ref)

	end := s.pull(ctx, j, log)
	if s.root.Err() != nil && end.Status == StatusFailed {
		// Shutting down: the job dies with the process; no activity row.
		return
	}
	now := s.clock()
	end.FinishedAt = &now
	s.update(j.ID, func(stored *Job) {
		progress := stored.Progress
		*stored = end
		stored.Progress = progress
	})

	entry := activity.Entry{
		UserID: j.UserID, Username: j.Username, Action: activity.ImagePull,
		TargetID: end.ImageID, TargetName: j.Ref, Result: activity.ResultOK,
	}
	switch end.Status {
	case StatusUpToDate:
		entry.Message = "up to date"
	case StatusFailed:
		entry.Result, entry.Message = activity.ResultError, end.Error
	}
	rec, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.activity.Record(rec, entry); err != nil {
		log.Error("activity not recorded", "err", err, "action", entry.Action, "user", entry.Username, "result", entry.Result)
	}
	log.Info("pull finished", "status", end.Status, "image", end.ImageID, "code", end.ErrorCode)
}

// pull runs the engine side and returns the job as it ends (FinishedAt unset).
func (s *Service) pull(ctx context.Context, j Job, log *slog.Logger) Job {
	fail := func(code, msg string) Job {
		j.Status, j.ErrorCode, j.Error = StatusFailed, code, msg
		return j
	}
	engineFailure := func(err error) Job {
		var pe *engine.PullError
		switch {
		case errors.As(err, &pe):
			return fail(string(pe.Code), pe.Message)
		case errors.Is(err, engine.ErrUnavailable):
			return fail(CodeRuntimeUnavailable, "container runtime unavailable")
		case errors.Is(err, context.DeadlineExceeded):
			return fail(string(engine.PullFailed), fmt.Sprintf("the pull took longer than %s", engine.PullTimeout))
		}
		return fail(string(engine.PullFailed), err.Error())
	}

	prev, had, err := s.engine.LocalImageID(ctx, j.Ref)
	if err != nil {
		return engineFailure(err)
	}
	res, err := s.engine.PullImage(ctx, j.Ref, func(p engine.PullProgress) {
		s.update(j.ID, func(stored *Job) { stored.Progress = p })
	})
	if err != nil {
		return engineFailure(err)
	}
	j.ImageID, j.Size = res.ImageID, res.Size
	if had && prev == res.ImageID && !res.Downloaded {
		j.Status = StatusUpToDate
		return j
	}
	j.Status = StatusSucceeded
	if !j.ScanAfter {
		return j
	}
	uid := j.UserID
	job, _, err := s.scans.Enqueue(context.WithoutCancel(ctx), scan.Request{
		ImageID: res.ImageID, ImageRef: j.Ref, Trigger: scan.TriggerPull, UserID: &uid,
	})
	if err != nil {
		log.Error("scan after pull not queued", "err", err)
		j.ScanError = "the scan couldn't be queued"
		return j
	}
	j.ScanID = job.ID
	return j
}

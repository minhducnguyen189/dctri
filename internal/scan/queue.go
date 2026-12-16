package scan

import (
	"context"
	"time"
)

// Queue is the scan API the rest of dctri uses: enqueue, read, and recover
// after a restart. NewWorker runs the jobs it queues.
type Queue struct {
	store *Store
	wake  chan struct{} // buffered(1): "something was queued"
	now   func() time.Time
}

// NewQueue returns a Queue over store. now defaults to time.Now.
func NewQueue(store *Store, now func() time.Time) *Queue {
	if now == nil {
		now = time.Now
	}
	return &Queue{store: store, wake: make(chan struct{}, 1), now: now}
}

// Enqueue stores a queued job, or returns the image's queued or running job
// with created == false. Invalid requests wrap ErrBadRequest.
func (q *Queue) Enqueue(ctx context.Context, r Request) (job Job, created bool, err error) {
	if err := r.validate(); err != nil {
		return Job{}, false, err
	}
	job, created, err = q.store.enqueue(ctx, r, q.now().Truncate(time.Millisecond))
	if err != nil {
		return Job{}, false, err
	}
	if created {
		select {
		case q.wake <- struct{}{}:
		default: // the worker already has a wake-up pending
		}
	}
	return job, created, nil
}

// Get returns one job, or ErrNotFound.
func (q *Queue) Get(ctx context.Context, id string) (Job, error) {
	return q.store.Get(ctx, id)
}

// Vulnerabilities returns a scan's findings.
func (q *Queue) Vulnerabilities(ctx context.Context, scanID string) ([]Vulnerability, error) {
	return q.store.Vulnerabilities(ctx, scanID)
}

// View returns one job as the UI shows it, or ErrNotFound.
func (q *Queue) View(ctx context.Context, id string) (JobView, error) {
	return q.store.GetView(ctx, id)
}

// Findings returns a scan's vulnerabilities grouped and sorted for display.
func (q *Queue) Findings(ctx context.Context, scanID string) ([]Finding, error) {
	return q.store.Findings(ctx, scanID)
}

// RecoverInterrupted marks jobs left running by a stop or crash as failed
// ("interrupted by restart"). Call it once at startup, before the worker runs.
func (q *Queue) RecoverInterrupted(ctx context.Context) (int64, error) {
	return q.store.recoverRunning(ctx, q.now())
}

// Active returns every queued and running job, running first, then FIFO.
func (q *Queue) Active(ctx context.Context) ([]JobView, error) { return q.store.ListActive(ctx) }

// Recent returns the newest limit finished jobs.
func (q *Queue) Recent(ctx context.Context, limit int) ([]JobView, error) {
	return q.store.ListRecent(ctx, limit)
}

// Latest returns each image's newest job.
func (q *Queue) Latest(ctx context.Context) ([]JobView, error) { return q.store.LatestPerImage(ctx) }

// LatestSucceeded returns each image's newest succeeded job.
func (q *Queue) LatestSucceeded(ctx context.Context) ([]JobView, error) {
	return q.store.LatestSucceededPerImage(ctx)
}

// History returns every job of one image repository, newest first.
func (q *Queue) History(ctx context.Context, repo string) ([]JobView, error) {
	return q.store.ListByRepository(ctx, repo)
}

// Compare loads two succeeded scans, orders them by FinishedAt (then id, which
// is UUIDv7) and diffs their findings (story 015). It returns ErrNotFound if
// either scan is missing, and ErrNotSucceeded if either hasn't succeeded.
func (q *Queue) Compare(ctx context.Context, a, b string) (older, newer JobView, c Comparison, err error) {
	views := [2]JobView{}
	for i, id := range [2]string{a, b} {
		v, err := q.store.GetView(ctx, id)
		if err != nil {
			return JobView{}, JobView{}, Comparison{}, err
		}
		if v.Status != StatusSucceeded || v.FinishedAt == nil {
			return JobView{}, JobView{}, Comparison{}, ErrNotSucceeded
		}
		views[i] = v
	}
	older, newer = views[0], views[1]
	if newer.FinishedAt.Before(*older.FinishedAt) ||
		(newer.FinishedAt.Equal(*older.FinishedAt) && newer.ID < older.ID) {
		older, newer = newer, older
	}
	of, err := q.store.Findings(ctx, older.ID)
	if err != nil {
		return JobView{}, JobView{}, Comparison{}, err
	}
	nf, err := q.store.Findings(ctx, newer.ID)
	if err != nil {
		return JobView{}, JobView{}, Comparison{}, err
	}
	return older, newer, Diff(of, nf), nil
}

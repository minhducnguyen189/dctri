package scan

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Queue is the scan API the rest of dctri uses: enqueue, read, and recover
// after a restart. NewWorker runs the jobs it queues.
type Queue struct {
	store *Store
	wake  chan struct{} // buffered(1): "something was queued"
	now   func() time.Time

	live atomic.Pointer[liveLog] // the scan the worker ran last; nil before the first

	mu          sync.Mutex
	comparisons map[[2]string]Comparison // by the two scan ids
}

// maxComparisons bounds the comparisons kept in memory.
const maxComparisons = 32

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

// Delete removes a queued scan, which then never runs, or a finished scan with
// its vulnerabilities. It returns ErrNotFound, or ErrRunning for a running one.
func (q *Queue) Delete(ctx context.Context, id string) error {
	return q.store.delete(ctx, id)
}

// Log returns a scan's console log: live while it runs, stored afterwards. It
// is "" for a queued scan, and ErrNotFound when there is no such scan.
func (q *Queue) Log(ctx context.Context, id string) (string, error) {
	stored, err := q.store.log(ctx, id)
	if err != nil {
		return "", err
	}
	if l := q.live.Load(); l != nil && l.id == id {
		return l.String(), nil
	}
	return stored, nil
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

// LatestSucceededFor returns one image's newest succeeded job; ok is false
// when it has none.
func (q *Queue) LatestSucceededFor(ctx context.Context, imageID string) (JobView, bool, error) {
	return q.store.LatestSucceededFor(ctx, imageID)
}

// History returns every job of one image repository, newest first.
func (q *Queue) History(ctx context.Context, repo string) ([]JobView, error) {
	return q.store.ListByRepository(ctx, repo)
}

// Compare loads two succeeded scans, orders them by FinishedAt (then id, which
// is UUIDv7) and diffs their findings (story 015). It returns ErrNotFound if
// either scan is missing, and ErrNotSucceeded if either hasn't succeeded.
func (q *Queue) Compare(ctx context.Context, a, b string) (older, newer JobView, c Comparison, err error) {
	views, err := q.succeededPair(ctx, a, b)
	if err != nil {
		return JobView{}, JobView{}, Comparison{}, err
	}
	older, newer = views[0], views[1]
	if newer.FinishedAt.Before(*older.FinishedAt) ||
		(newer.FinishedAt.Equal(*older.FinishedAt) && newer.ID < older.ID) {
		older, newer = newer, older
	}
	return q.diff(ctx, older, newer)
}

// CompareOrdered diffs from → to as given, without reordering by time: an
// evaluation (story 017) always compares the current image's scan with the
// candidate's, whichever finished first. Errors as for Compare.
func (q *Queue) CompareOrdered(ctx context.Context, from, to string) (JobView, JobView, Comparison, error) {
	views, err := q.succeededPair(ctx, from, to)
	if err != nil {
		return JobView{}, JobView{}, Comparison{}, err
	}
	return q.diff(ctx, views[0], views[1])
}

func (q *Queue) succeededPair(ctx context.Context, a, b string) ([2]JobView, error) {
	views := [2]JobView{}
	for i, id := range [2]string{a, b} {
		v, err := q.store.GetView(ctx, id)
		if err != nil {
			return views, err
		}
		if v.Status != StatusSucceeded || v.FinishedAt == nil {
			return views, ErrNotSucceeded
		}
		views[i] = v
	}
	return views, nil
}

// diff compares two scans. The findings of a succeeded scan never change, so
// the result is remembered: the Upgrade tab polls the same few comparisons.
func (q *Queue) diff(ctx context.Context, older, newer JobView) (JobView, JobView, Comparison, error) {
	key := [2]string{older.ID, newer.ID}
	q.mu.Lock()
	known, ok := q.comparisons[key]
	q.mu.Unlock()
	if ok {
		return older, newer, known, nil
	}
	of, err := q.store.Findings(ctx, older.ID)
	if err != nil {
		return JobView{}, JobView{}, Comparison{}, err
	}
	nf, err := q.store.Findings(ctx, newer.ID)
	if err != nil {
		return JobView{}, JobView{}, Comparison{}, err
	}
	c := Diff(of, nf)
	q.remember(key, c)
	return older, newer, c, nil
}

func (q *Queue) remember(key [2]string, c Comparison) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.comparisons == nil {
		q.comparisons = map[[2]string]Comparison{}
	}
	if len(q.comparisons) >= maxComparisons {
		for k := range q.comparisons { // any one will do
			delete(q.comparisons, k)
			break
		}
	}
	q.comparisons[key] = c
}

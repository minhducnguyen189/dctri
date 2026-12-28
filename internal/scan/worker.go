package scan

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// DBMaxAge is how old the Trivy DB may be before a scan updates it first.
const DBMaxAge = 24 * time.Hour

// DefaultTimeout bounds one job: the DB check and update, and the scan.
const DefaultTimeout = 15 * time.Minute

// DefaultPollInterval is how often an idle worker looks for jobs even when
// nobody woke it, as a safety net.
const DefaultPollInterval = 30 * time.Second

// EngineInfo is the part of engine.Runtime the worker needs: the socket in use.
type EngineInfo interface {
	Info(ctx context.Context) (engine.Info, error)
}

// Worker runs queued jobs one at a time. Run is called once, in its own
// goroutine.
type Worker struct {
	Queue        *Queue
	Engine       EngineInfo
	Runner       Runner
	Timeout      time.Duration // 0 means DefaultTimeout
	PollInterval time.Duration // 0 means DefaultPollInterval
	Logger       *slog.Logger  // nil means slog.Default()

	unsaved *failure // a job whose end couldn't be stored yet
}

type failure struct{ id, msg string }

func (w *Worker) timeout() time.Duration {
	if w.Timeout > 0 {
		return w.Timeout
	}
	return DefaultTimeout
}

func (w *Worker) logger() *slog.Logger {
	if w.Logger != nil {
		return w.Logger
	}
	return slog.Default()
}

func (w *Worker) now() time.Time { return w.Queue.now().UTC() }

// Run claims and runs jobs until ctx is cancelled. A job running at that point
// has its Trivy killed and stays running, so the next start's
// RecoverInterrupted marks it like after a crash.
func (w *Worker) Run(ctx context.Context) {
	poll := w.PollInterval
	if poll <= 0 {
		poll = DefaultPollInterval
	}
	timer := time.NewTimer(poll)
	defer timer.Stop()
	for ctx.Err() == nil {
		if w.saveFailure(ctx) {
			job, ok, err := w.Queue.store.claimNext(ctx, w.now())
			if err != nil && ctx.Err() == nil {
				w.logger().Error("scan worker: claim", "err", err)
			}
			if ok {
				w.runJob(ctx, job)
				continue
			}
		}
		timer.Reset(poll)
		select {
		case <-ctx.Done():
		case <-w.Queue.wake:
		case <-timer.C:
		}
	}
}

// saveFailure tries again to end a job whose end the database refused, say
// because the disk was full. Left running, it would block every later scan of
// its image until a restart.
func (w *Worker) saveFailure(ctx context.Context) (saved bool) {
	if w.unsaved == nil {
		return true
	}
	err := w.Queue.store.finishFailed(ctx, w.unsaved.id, w.unsaved.msg, w.now())
	if err != nil && !errors.Is(err, errNotRunning) {
		return false
	}
	w.unsaved = nil
	w.saveLog(ctx)
	return true
}

// saveLog stores the log of the scan that just ended, also while shutting down.
func (w *Worker) saveLog(parent context.Context) {
	l := w.Queue.live.Load()
	if l == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	if err := w.Queue.store.saveLog(ctx, l.id, l.String()); err != nil {
		w.logger().Error("scan: save log", "err", err)
	}
}

// runJob runs one claimed job and records how it ended.
func (w *Worker) runJob(parent context.Context, job Job) {
	log := w.logger().With("scan", job.ID, "image", job.ImageID, "ref", job.ImageRef)
	log.Info("scan started")
	console := newLiveLog(job.ID)
	w.Queue.live.Store(console)
	step := func(level, format string, args ...any) { console.step(w.now(), level, fmt.Sprintf(format, args...)) }
	step("INFO", "Scan of %s started", scanRef(job))
	defer w.saveLog(parent)
	ctx, cancel := context.WithTimeout(parent, w.timeout())
	defer cancel()

	fail := func(msg string) {
		if parent.Err() != nil {
			step("WARN", "dctri stopped before the scan finished")
			return // shutting down: leave it running for RecoverInterrupted
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = fmt.Sprintf("scan timed out after %s", w.timeout())
		}
		step("ERROR", "Scan failed: %s", msg)
		if err := w.Queue.store.finishFailed(parent, job.ID, msg, w.now()); err != nil {
			log.Error("scan: record failure", "err", err)
			w.unsaved = &failure{job.ID, msg}
			return
		}
		log.Warn("scan failed", "error", msg)
	}

	info, err := w.Engine.Info(ctx)
	if err != nil {
		msg := err.Error()
		if !errors.Is(err, engine.ErrUnavailable) {
			msg = engine.ErrUnavailable.Error() + ": " + msg
		}
		fail(msg)
		return
	}

	db, err := w.Runner.DBInfo(ctx)
	if err != nil {
		fail(err.Error())
		return
	}
	if !db.Present || w.now().Sub(db.UpdatedAt) > DBMaxAge {
		log.Info("updating Trivy vulnerability DB", "present", db.Present, "updated_at", db.UpdatedAt)
		step("INFO", "Downloading the vulnerability DB: it is missing or more than %d hours old", int(DBMaxAge.Hours()))
		if err := w.Runner.UpdateDB(ctx, console); err != nil {
			fail("vulnerability DB update failed: " + err.Error())
			return
		}
		if db, err = w.Runner.DBInfo(ctx); err != nil {
			fail(err.Error())
			return
		}
		if !db.Present {
			fail("vulnerability DB update failed: no DB after the download")
			return
		}
	}

	step("INFO", "Scanning the image with Trivy %s", db.TrivyVersion)
	report, err := w.Runner.Scan(ctx, info.Socket, scanRef(job), console)
	if err != nil {
		fail(err.Error())
		return
	}
	if report.Metadata.ImageID != job.ImageID {
		fail(fmt.Sprintf("image changed since it was queued (now %s)", shortID(report.Metadata.ImageID)))
		return
	}

	vulns, odd := report.vulnerabilities(job.ID)
	if len(odd) > 0 {
		log.Warn("scan: unexpected severities stored as UNKNOWN", "values", odd)
	}
	step("INFO", "Saving the results")
	if err := w.Queue.store.finishSucceeded(parent, job.ID, db, vulns, w.now()); err != nil {
		log.Error("scan: save results", "err", err)
		fail("could not save results: " + err.Error())
		return
	}
	step("INFO", "Scan succeeded: %d vulnerabilities", len(vulns))
	log.Info("scan succeeded", "vulnerabilities", len(vulns), "db_updated_at", db.UpdatedAt)
}

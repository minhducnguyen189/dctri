package schedule

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/natural"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// maxLate is how late a run may start. An older one counts as missed.
const maxLate = 5 * time.Minute

// Images is the part of engine.Runtime a run needs.
type Images interface {
	ListImages(ctx context.Context) ([]engine.Image, error)
}

// Scans is the part of scan.Queue a run needs.
type Scans interface {
	Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error)
}

// Runner queues the scans of schedules as they come due.
type Runner struct {
	Schedules *Service
	Images    Images
	Scans     Scans
	Logger    *slog.Logger // nil means slog.Default()
}

// Run checks once a minute, just after the minute starts, until ctx is
// cancelled. Runs missed before it started are not replayed.
func (r *Runner) Run(ctx context.Context) {
	last := r.clock()
	for {
		now := r.clock()
		timer := time.NewTimer(now.Truncate(time.Minute).Add(time.Minute).Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			last = r.tick(ctx, last)
		}
	}
}

// clock is the current time in the timezone schedules run in. Round(0) drops
// the monotonic reading, which stands still while the host is suspended.
func (r *Runner) clock() time.Time {
	return r.Schedules.now().Round(0).In(r.Schedules.loc)
}

func (r *Runner) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}

// tick runs what came due in (last, now] and returns the next tick's last.
func (r *Runner) tick(ctx context.Context, last time.Time) time.Time {
	now := r.clock()
	switch gap := now.Sub(last); {
	case gap > maxLate, gap < -maxLate:
		r.logger().Warn("clock jumped; schedules due in between are skipped", "from", last, "to", now)
		return now
	case gap <= 0:
		// A small step back: wait for the clock to pass last again, so no
		// schedule runs twice.
		return last
	}

	list, err := r.Schedules.List(ctx)
	if err != nil {
		if ctx.Err() == nil {
			r.logger().Error("list due schedules", "err", err)
		}
		return last // the next tick tries again
	}

	var (
		images []engine.Image
		imgErr error
		listed bool
	)
	for _, sc := range list {
		if !sc.Enabled {
			continue
		}
		at, ok := due(sc.Input, last, now)
		if !ok {
			continue
		}
		if !listed {
			images, imgErr = r.Images.ListImages(ctx)
			listed = true
		}
		if ctx.Err() != nil {
			break // dctri is stopping: the run ends unrecorded
		}
		r.run(ctx, sc, at, images, imgErr)
	}
	return now
}

// run queues one scan per image in sc's scope and records the run. imgErr is
// the error of listing images, if that failed.
func (r *Runner) run(ctx context.Context, sc Schedule, at time.Time, images []engine.Image, imgErr error) {
	log := r.logger().With("schedule", sc.Name, "due", at)
	var (
		runErr  RunError
		scanIDs []string
		created int
		cause   = imgErr
	)
	switch {
	case errors.Is(imgErr, engine.ErrUnavailable):
		runErr = RunErrRuntime
	case imgErr != nil:
		runErr = RunErrListImages
	default:
		for _, img := range inScope(sc, images) {
			job, isNew, err := r.Scans.Enqueue(ctx, scan.Request{
				ImageID: img.ID, ImageRef: scan.TagRef(img.Tags), Trigger: scan.TriggerSchedule,
				ScheduleID: sc.ID, ScheduleName: sc.Name,
			})
			if err != nil {
				runErr, cause = RunErrInternal, err
				break
			}
			scanIDs = append(scanIDs, job.ID)
			if isNew {
				created++
			}
		}
	}
	if ctx.Err() != nil {
		return // dctri is stopping: the run ends unrecorded
	}

	// Recorded after its scans are queued, so nobody sees a partly built run.
	err := r.Schedules.store.recordRun(ctx, sc.ID, at, runErr, scanIDs)
	if errors.Is(err, ErrNotFound) {
		log.Info("schedule deleted during its run", "scans_queued", created)
		return
	}
	if err != nil {
		log.Error("record schedule run", "err", err)
	}
	switch runErr {
	case "":
		log.Info("schedule run", "images", len(scanIDs), "scans_queued", created)
	case RunErrRuntime:
		log.Warn("schedule run failed: container runtime unavailable", "reason", cause.Error())
	default:
		log.Error("schedule run failed", "reason", string(runErr), "scans_queued", created, "err", cause)
	}
}

// due returns the latest run of in within (last, now].
func due(in Input, last, now time.Time) (at time.Time, ok bool) {
	for {
		next, found := Next(in, last)
		if !found || next.After(now) {
			return at, ok
		}
		at, ok, last = next, true, next
	}
}

// inScope returns the images sc covers, each with only its tags in scope,
// sorted by reference.
func inScope(sc Schedule, images []engine.Image) []engine.Image {
	var out []engine.Image
	for _, img := range images {
		var tags []engine.ImageTag
		for _, t := range img.Tags {
			if sc.Scope == ScopeAll || slices.Contains(sc.Repositories, t.Repository) {
				tags = append(tags, t)
			}
		}
		if len(tags) > 0 {
			img.Tags = tags
			out = append(out, img)
		}
	}
	slices.SortFunc(out, func(a, b engine.Image) int {
		x, y := scan.TagRef(a.Tags), scan.TagRef(b.Tags)
		switch {
		case natural.Less(x, y):
			return -1
		case natural.Less(y, x):
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

package schedule

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// fakeImages is the host's image list.
type fakeImages struct {
	list  []engine.Image
	err   error
	calls int
}

func (f *fakeImages) ListImages(context.Context) ([]engine.Image, error) {
	f.calls++
	return f.list, f.err
}

// hookScans is the real queue, with before called ahead of each Enqueue.
type hookScans struct {
	*scan.Queue
	before func(n int) error
	n      int
}

func (h *hookScans) Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error) {
	h.n++
	if h.before != nil {
		if err := h.before(h.n); err != nil {
			return scan.Job{}, false, err
		}
	}
	return h.Queue.Enqueue(ctx, r)
}

type runEnv struct {
	*Runner
	images *fakeImages
	scans  *hookScans
	conn   *sql.DB
	now    time.Time
}

// newRunEnv has a runner whose clock is e.now, at first 01:59 in Berlin, and
// two images.
func newRunEnv(t *testing.T) *runEnv {
	t.Helper()
	s, conn := newService(t)
	e := &runEnv{conn: conn, now: berlinTime(t, "2026-12-09 01:59:00")}
	s.now = func() time.Time { return e.now }
	e.images = &fakeImages{list: []engine.Image{image("a", "nginx:1.27"), image("b", "redis:7")}}
	e.scans = &hookScans{Queue: scan.NewQueue(&scan.Store{DB: conn}, s.now)}
	e.Runner = &Runner{Schedules: s, Images: e.images, Scans: e.scans, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return e
}

func berlinTime(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.ParseInLocation(time.DateTime, s, berlin(t))
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// image is the image whose id is made of the hex digit d.
func image(d string, refs ...string) engine.Image {
	img := engine.Image{ID: "sha256:" + strings.Repeat(d, 64)}
	for _, ref := range refs {
		repo, tag, _ := strings.Cut(ref, ":")
		img.Tags = append(img.Tags, engine.ImageTag{Repository: repo, Tag: tag})
	}
	return img
}

// tickAt moves the clock to at and ticks with the window (last, at].
func (e *runEnv) tickAt(t *testing.T, last, at string) time.Time {
	t.Helper()
	e.now = berlinTime(t, at)
	return e.tick(context.Background(), berlinTime(t, last))
}

// tick0200 runs what is due at 02:00.
func (e *runEnv) tick0200(t *testing.T) {
	t.Helper()
	e.tickAt(t, "2026-12-09 01:59:00", "2026-12-09 02:00:00")
}

// jobs lists every scan as "ref trigger schedule-name status".
func (e *runEnv) jobs(t *testing.T) []string {
	t.Helper()
	rows, err := e.conn.Query(`SELECT image_ref, trigger, schedule_name, status FROM scan_jobs ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var ref, trigger, name, status string
		if err := rows.Scan(&ref, &trigger, &name, &status); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s %s %s %s", ref, trigger, name, status))
	}
	return out
}

func (e *runEnv) wantJobs(t *testing.T, want ...string) {
	t.Helper()
	if got := e.jobs(t); !slices.Equal(got, want) {
		t.Fatalf("scans = %q\nwant    %q", got, want)
	}
}

// finish ends the scans of ref that are queued.
func (e *runEnv) finish(t *testing.T, ref, status string) {
	t.Helper()
	if _, err := e.conn.Exec(`UPDATE scan_jobs SET status = ? WHERE image_ref = ? AND status = 'queued'`, status, ref); err != nil {
		t.Fatal(err)
	}
}

func (e *runEnv) lastRun(t *testing.T, name string) *LastRun {
	t.Helper()
	list, err := e.Schedules.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Name == name {
			return s.LastRun
		}
	}
	t.Fatalf("no schedule %q", name)
	return nil
}

// wantLast checks nightly's last run, due at 02:00.
func (e *runEnv) wantLast(t *testing.T, runErr RunError, succeeded, failed, pending int) {
	t.Helper()
	l := e.lastRun(t, "nightly")
	if l == nil || l.At.Format(time.RFC3339) != "2026-12-09T02:00:00+01:00" ||
		l.Error != runErr || l.Succeeded != succeeded || l.Failed != failed || l.Pending != pending {
		t.Fatalf("last run = %+v, want %q %d/%d/%d", l, runErr, succeeded, failed, pending)
	}
}

// AC 1
func TestTick_QueuesOneScanPerImage(t *testing.T) {
	e := newRunEnv(t)
	sc := mustCreate(t, e.Schedules, daily("02:00"))
	e.images.list = []engine.Image{image("c", "redis:7"), image("a", "nginx:1.27", "nginx:1.9"), image("b")}
	if next := e.tickAt(t, "2026-12-09 01:59:00", "2026-12-09 02:00:00"); !next.Equal(e.now) {
		t.Fatalf("next last = %s, want %s", next, e.now)
	}
	e.wantJobs(t, "nginx:1.9 schedule nightly queued", "redis:7 schedule nightly queued")
	e.wantLast(t, "", 0, 0, 2)
	var n int
	if err := e.conn.QueryRow(`SELECT count(*) FROM scan_jobs WHERE schedule_id = ? AND triggered_by_user_id IS NULL`, sc.ID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("scans of the schedule without a user = %d (%v), want 2", n, err)
	}
	// The next minute has nothing due.
	e.tickAt(t, "2026-12-09 02:00:00", "2026-12-09 02:01:00")
	if e.images.calls != 1 {
		t.Fatalf("ListImages calls = %d, want 1", e.images.calls)
	}
}

// AC 2
func TestTick_ResolvesImagesAtRunTime(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	e.tick0200(t)
	e.finish(t, "nginx:1.27", "succeeded")
	e.finish(t, "redis:7", "succeeded")
	e.images.list = []engine.Image{image("a", "nginx:1.27"), image("c", "postgres:17")}
	e.tickAt(t, "2026-12-10 01:59:00", "2026-12-10 02:00:00")
	e.wantJobs(t,
		"nginx:1.27 schedule nightly succeeded", "redis:7 schedule nightly succeeded",
		"nginx:1.27 schedule nightly queued", "postgres:17 schedule nightly queued")
}

func TestTick_SelectedScope(t *testing.T) {
	e := newRunEnv(t)
	in := daily("02:00")
	in.Scope, in.Repositories = ScopeSelected, []string{"nginx", "gone"}
	mustCreate(t, e.Schedules, in)
	e.images.list = []engine.Image{image("a", "app:1", "nginx:1.27"), image("b", "nginx-extra:1"), image("c", "redis:7")}
	e.tick0200(t)
	e.wantJobs(t, "nginx:1.27 schedule nightly queued")
}

// AC 3
func TestTick_MissedRunsAreNotReplayed(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	// Started at 02:00:30, after the scheduled time.
	e.tickAt(t, "2026-12-09 02:00:30", "2026-12-09 02:01:00")
	// Suspended across it for longer than maxLate.
	if next := e.tickAt(t, "2026-12-10 01:59:00", "2026-12-10 02:04:01"); !next.Equal(e.now) {
		t.Fatalf("next last = %s, want now", next)
	}
	e.wantJobs(t)
	if l := e.lastRun(t, "nightly"); l != nil {
		t.Fatalf("last run = %+v, want none", l)
	}
	// A short delay still runs it.
	e.tickAt(t, "2026-12-11 01:59:00", "2026-12-11 02:03:00")
	if n := len(e.jobs(t)); n != 2 {
		t.Fatalf("scans after a short delay = %d, want 2", n)
	}
}

func TestTick_ClockWentBack(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	e.tick0200(t)
	e.finish(t, "nginx:1.27", "succeeded")
	e.finish(t, "redis:7", "succeeded")
	last := e.tickAt(t, "2026-12-09 02:00:00", "2026-12-09 01:59:30")
	if !last.Equal(berlinTime(t, "2026-12-09 02:00:00")) {
		t.Fatalf("a small step back moved last to %s", last)
	}
	e.tickAt(t, last.Format(time.DateTime), "2026-12-09 02:00:30")
	if n := len(e.jobs(t)); n != 2 {
		t.Fatalf("scans = %d, want 2: the schedule ran twice", n)
	}
	if last := e.tickAt(t, "2026-12-09 02:00:00", "2026-12-09 01:00:00"); !last.Equal(e.now) {
		t.Fatalf("a large step back kept last at %s", last)
	}
}

// AC 4
func TestTick_NoDuplicates(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, cronInput("* * * * *"))
	e.tickAt(t, "2026-12-09 01:59:00", "2026-12-09 02:00:00")
	e.finish(t, "nginx:1.27", "failed")
	e.tickAt(t, "2026-12-09 02:00:00", "2026-12-09 02:01:00")
	e.wantJobs(t, "nginx:1.27 schedule custom failed", "redis:7 schedule custom queued", "nginx:1.27 schedule custom queued")
	if l := e.lastRun(t, "custom"); l.Pending != 2 || l.Failed != 0 || l.At.Minute() != 1 {
		t.Fatalf("last run = %+v, want the second run with 2 pending", l)
	}
}

func TestTick_CountsAnotherTriggersScan(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	bob, err := (&auth.UserStore{DB: e.conn}).Create(context.Background(), "bob", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.scans.Queue.Enqueue(context.Background(), scan.Request{
		ImageID: image("a").ID, ImageRef: "nginx:1.27", Trigger: scan.TriggerUser, UserID: &bob.ID,
	}); err != nil {
		t.Fatal(err)
	}
	e.tick0200(t)
	e.wantJobs(t, "nginx:1.27 user  queued", "redis:7 schedule nightly queued")
	e.wantLast(t, "", 0, 0, 2)
}

func TestTick_SkipsDisabled(t *testing.T) {
	e := newRunEnv(t)
	in := daily("02:00")
	in.Enabled = false
	mustCreate(t, e.Schedules, in)
	e.tick0200(t)
	if e.wantJobs(t); e.images.calls != 0 || e.lastRun(t, "nightly") != nil {
		t.Fatal("a disabled schedule ran")
	}
}

func TestTick_RuntimeUnavailable(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	e.images.err = fmt.Errorf("%w: no socket", engine.ErrUnavailable)
	e.tick0200(t)
	e.wantJobs(t)
	e.wantLast(t, RunErrRuntime, 0, 0, 0)
}

func TestTick_ListImagesFails(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	e.images.err = errors.New("HTTP 500")
	e.tick0200(t)
	e.wantJobs(t)
	e.wantLast(t, RunErrListImages, 0, 0, 0)
}

func TestTick_EnqueueFails(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	e.images.list = append(e.images.list, image("c", "zoo:1"))
	e.scans.before = func(n int) error {
		if n == 2 {
			return errors.New("disk full")
		}
		return nil
	}
	e.tick0200(t)
	e.wantJobs(t, "nginx:1.27 schedule nightly queued") // stopped at the second
	e.wantLast(t, RunErrInternal, 0, 0, 1)
}

func TestTick_NoImages(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	e.images.list = []engine.Image{image("a")}
	e.tick0200(t)
	e.wantJobs(t)
	e.wantLast(t, "", 0, 0, 0)
}

func TestTick_DeletedDuringRun(t *testing.T) {
	e := newRunEnv(t)
	sc := mustCreate(t, e.Schedules, daily("02:00"))
	e.scans.before = func(n int) error {
		if n == 2 {
			_, err := e.Schedules.Delete(context.Background(), sc.ID)
			return err
		}
		return nil
	}
	e.tick0200(t)
	e.wantJobs(t, "nginx:1.27 schedule nightly queued")
}

func TestTick_StoppedDuringRun(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	ctx, cancel := context.WithCancel(context.Background())
	e.scans.before = func(n int) error {
		if n == 2 {
			cancel()
		}
		return nil
	}
	e.now = berlinTime(t, "2026-12-09 02:00:00")
	e.tick(ctx, berlinTime(t, "2026-12-09 01:59:00"))
	e.wantJobs(t, "nginx:1.27 schedule nightly queued")
	if l := e.lastRun(t, "nightly"); l != nil {
		t.Fatalf("last run = %+v, want none", l)
	}
}

func TestTick_ListsImagesOnce(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	mustCreate(t, e.Schedules, cronInput("0 2 * * *"))
	e.tick0200(t)
	if e.images.calls != 1 {
		t.Fatalf("ListImages calls = %d, want 1", e.images.calls)
	}
	e.wantJobs(t, "nginx:1.27 schedule custom queued", "redis:7 schedule custom queued")
	e.wantLast(t, "", 0, 0, 2) // nightly counts custom's scans
}

func TestTick_RetriesAfterStoreError(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	good := e.Schedules.store
	closed, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	e.Schedules.store = store{db: closed}
	last := e.tickAt(t, "2026-12-09 01:59:00", "2026-12-09 02:00:00")
	if !last.Equal(berlinTime(t, "2026-12-09 01:59:00")) {
		t.Fatalf("last = %s, want it kept", last)
	}
	e.Schedules.store = good
	e.tickAt(t, "2026-12-09 01:59:00", "2026-12-09 02:01:00")
	e.wantLast(t, "", 0, 0, 2)
}

// AC 5
func TestLastRun_FollowsScans(t *testing.T) {
	e := newRunEnv(t)
	mustCreate(t, e.Schedules, daily("02:00"))
	e.tick0200(t)
	e.wantLast(t, "", 0, 0, 2)
	e.finish(t, "nginx:1.27", "succeeded")
	e.wantLast(t, "", 1, 0, 1)
	e.finish(t, "redis:7", "failed")
	e.wantLast(t, "", 1, 1, 0)
}

func TestDue_LatestInWindow(t *testing.T) {
	at, ok := due(cronInput("* * * * *"), berlinTime(t, "2026-12-09 02:00:00"), berlinTime(t, "2026-12-09 02:03:30"))
	if !ok || !at.Equal(berlinTime(t, "2026-12-09 02:03:00")) {
		t.Fatalf("due = %s, %v; want 02:03", at, ok)
	}
}

func TestRun_StopsOnCancel(t *testing.T) {
	e := newRunEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.Run(ctx) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

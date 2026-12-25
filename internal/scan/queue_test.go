package scan

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/db"
)

// scheduleID is the "nightly" schedule every test database holds.
const scheduleID = "01900000-0000-7000-8000-000000000030"

var testStart = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

// clock is a settable test clock.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Open(ctx, filepath.Join(t.TempDir(), "dctri.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		t.Fatal(err)
	}
	at := testStart.Format(timeLayout)
	if _, err := conn.Exec(`INSERT INTO schedules (id, name, frequency, time_of_day, scope, created_at, updated_at)
		VALUES (?, 'nightly', 'daily', '02:00', 'all', ?, ?)`, scheduleID, at, at); err != nil {
		t.Fatal(err)
	}
	return conn
}

func newTestQueue(t *testing.T) (*Queue, *clock, *sql.DB) {
	t.Helper()
	conn := openDB(t)
	c := &clock{t: testStart}
	return NewQueue(&Store{DB: conn}, c.now), c, conn
}

// imageID returns a valid "sha256:…" id made of the hex digit d.
func imageID(d string) string { return "sha256:" + strings.Repeat(d, 64) }

func scheduleReq(id string) Request {
	return refReq(id, "nginx:1.27")
}

func createUser(t *testing.T, conn *sql.DB, name string) string {
	t.Helper()
	u, err := (&auth.UserStore{DB: conn}).Create(context.Background(), name, "hash")
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func mustEnqueue(t *testing.T, q *Queue, r Request) Job {
	t.Helper()
	j, created, err := q.Enqueue(context.Background(), r)
	if err != nil || !created {
		t.Fatalf("Enqueue = %v, created %v", err, created)
	}
	return j
}

func TestEnqueue_CreatesQueuedJob(t *testing.T) {
	q, _, conn := newTestQueue(t)
	bob := createUser(t, conn, "bob")
	j, created, err := q.Enqueue(context.Background(), Request{
		ImageID: imageID("a"), ImageRef: "nginx:1.27", Trigger: TriggerUser, UserID: &bob,
	})
	if err != nil || !created {
		t.Fatalf("Enqueue = %v, created %v", err, created)
	}
	if len(j.ID) != 36 || j.ImageID != imageID("a") || j.ImageRef != "nginx:1.27" || j.Status != StatusQueued ||
		j.Trigger != TriggerUser || j.TriggeredByUserID == nil || *j.TriggeredByUserID != bob ||
		!j.QueuedAt.Equal(testStart) || j.StartedAt != nil || j.FinishedAt != nil || j.Error != "" {
		t.Fatalf("job = %+v", j)
	}
	got, err := q.Get(context.Background(), j.ID)
	if err != nil || got.ID != j.ID || got.Status != StatusQueued {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	select {
	case <-q.wake:
	default:
		t.Fatal("Enqueue did not wake the worker")
	}
}

func TestEnqueue_DuplicateQueued_ReturnsExisting(t *testing.T) {
	q, _, conn := newTestQueue(t)
	first := mustEnqueue(t, q, scheduleReq(imageID("a")))
	again, created, err := q.Enqueue(context.Background(), scheduleReq(imageID("a")))
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("second Enqueue = %s, created %v, %v; want %s, false", again.ID, created, err, first.ID)
	}
	if n := countJobs(t, conn); n != 1 {
		t.Fatalf("jobs = %d, want 1", n)
	}
}

func TestEnqueue_DuplicateRunning_ReturnsExisting(t *testing.T) {
	q, c, conn := newTestQueue(t)
	first := mustEnqueue(t, q, scheduleReq(imageID("a")))
	if _, ok, err := q.store.claimNext(context.Background(), c.now()); !ok || err != nil {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	again, created, err := q.Enqueue(context.Background(), scheduleReq(imageID("a")))
	if err != nil || created || again.ID != first.ID || again.Status != StatusRunning {
		t.Fatalf("Enqueue while running = %+v, created %v, %v", again, created, err)
	}
	if n := countJobs(t, conn); n != 1 {
		t.Fatalf("jobs = %d, want 1", n)
	}
}

func TestEnqueue_AfterFinish_CreatesNew(t *testing.T) {
	q, c, _ := newTestQueue(t)
	first := mustEnqueue(t, q, scheduleReq(imageID("a")))
	ctx := context.Background()
	if _, _, err := q.store.claimNext(ctx, c.now()); err != nil {
		t.Fatal(err)
	}
	if err := q.store.finishFailed(ctx, first.ID, "boom", c.now()); err != nil {
		t.Fatal(err)
	}
	second := mustEnqueue(t, q, scheduleReq(imageID("a")))
	if second.ID == first.ID {
		t.Fatal("got the finished job back")
	}
}

func TestEnqueue_SameImageDifferentRef_Deduplicates(t *testing.T) {
	q, _, _ := newTestQueue(t)
	first := mustEnqueue(t, q, scheduleReq(imageID("a")))
	r := scheduleReq(imageID("a"))
	r.ImageRef = "nginx:latest"
	again, created, err := q.Enqueue(context.Background(), r)
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("Enqueue under another tag = %s, created %v, %v", again.ID, created, err)
	}
}

func TestEnqueue_Validation(t *testing.T) {
	q, _, _ := newTestQueue(t)
	bob := "01900000-0000-7000-8000-000000000001"
	empty := ""
	for name, r := range map[string]Request{
		"no prefix":              {ImageID: strings.Repeat("a", 64), Trigger: TriggerSchedule},
		"short id":               {ImageID: "sha256:abc", Trigger: TriggerSchedule},
		"upper-case hex":         {ImageID: "sha256:" + strings.Repeat("A", 64), Trigger: TriggerSchedule},
		"unknown trigger":        {ImageID: imageID("a"), Trigger: "cron"},
		"user without user":      {ImageID: imageID("a"), Trigger: TriggerUser},
		"user with empty user":   {ImageID: imageID("a"), Trigger: TriggerUser, UserID: &empty},
		"upgrade without user":   {ImageID: imageID("a"), Trigger: TriggerUpgrade},
		"candidate without user": {ImageID: imageID("a"), Trigger: TriggerCandidate},
		"pull without user":      {ImageID: imageID("a"), Trigger: TriggerPull},
		"schedule with a user": {ImageID: imageID("a"), Trigger: TriggerSchedule, UserID: &bob,
			ScheduleID: scheduleID, ScheduleName: "nightly"},
		"empty request":          {},
		"sha256 with non-hex id": {ImageID: "sha256:" + strings.Repeat("g", 64), Trigger: TriggerSchedule},
	} {
		if _, _, err := q.Enqueue(context.Background(), r); !errors.Is(err, ErrBadRequest) {
			t.Errorf("%s: err = %v, want ErrBadRequest", name, err)
		}
	}
}

func TestEnqueue_Schedule(t *testing.T) {
	q, _, conn := newTestQueue(t)
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	var id, name string
	if err := conn.QueryRow(`SELECT schedule_id, schedule_name FROM scan_jobs WHERE id = ?`, j.ID).Scan(&id, &name); err != nil {
		t.Fatal(err)
	}
	if id != scheduleID || name != "nightly" || j.Trigger != TriggerSchedule || j.TriggeredByUserID != nil {
		t.Fatalf("schedule = %q %q, job = %+v", id, name, j)
	}
}

func TestEnqueue_ScheduleValidation(t *testing.T) {
	q, _, conn := newTestQueue(t)
	bob := createUser(t, conn, "bob")
	for name, r := range map[string]Request{
		"no schedule":      {ImageID: imageID("a"), Trigger: TriggerSchedule},
		"no name":          {ImageID: imageID("a"), Trigger: TriggerSchedule, ScheduleID: scheduleID},
		"no id":            {ImageID: imageID("a"), Trigger: TriggerSchedule, ScheduleName: "nightly"},
		"user with an id":  {ImageID: imageID("a"), Trigger: TriggerUser, UserID: &bob, ScheduleID: scheduleID},
		"user with a name": {ImageID: imageID("a"), Trigger: TriggerUser, UserID: &bob, ScheduleName: "nightly"},
	} {
		if _, _, err := q.Enqueue(context.Background(), r); !errors.Is(err, ErrBadRequest) {
			t.Errorf("%s: err = %v, want ErrBadRequest", name, err)
		}
	}
}

func TestClaimNext_FIFO(t *testing.T) {
	q, c, _ := newTestQueue(t)
	var want []string
	for _, d := range []string{"c", "a", "b"} { // ids, not image ids, decide the order
		want = append(want, mustEnqueue(t, q, scheduleReq(imageID(d))).ID)
	}
	for i, id := range want {
		j, ok, err := q.store.claimNext(context.Background(), c.now())
		if err != nil || !ok || j.ID != id || j.Status != StatusRunning || j.StartedAt == nil {
			t.Fatalf("claim %d = %+v, %v, %v; want %s running", i, j, ok, err, id)
		}
	}
	if _, ok, err := q.store.claimNext(context.Background(), c.now()); ok || err != nil {
		t.Fatalf("claim on empty queue = %v, %v", ok, err)
	}
}

func TestClaimNext_Empty(t *testing.T) {
	q, c, _ := newTestQueue(t)
	if _, ok, err := q.store.claimNext(context.Background(), c.now()); ok || err != nil {
		t.Fatalf("claim = %v, %v; want nothing", ok, err)
	}
}

func TestFinish_OnlyFromRunning(t *testing.T) {
	q, c, _ := newTestQueue(t)
	ctx := context.Background()
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	if err := q.store.finishFailed(ctx, j.ID, "x", c.now()); !errors.Is(err, errNotRunning) {
		t.Fatalf("finishFailed on queued = %v, want errNotRunning", err)
	}
	if err := q.store.finishSucceeded(ctx, j.ID, DBInfo{}, nil, c.now()); !errors.Is(err, errNotRunning) {
		t.Fatalf("finishSucceeded on queued = %v, want errNotRunning", err)
	}
	if _, _, err := q.store.claimNext(ctx, c.now()); err != nil {
		t.Fatal(err)
	}
	if err := q.store.finishFailed(ctx, j.ID, "x", c.now()); err != nil {
		t.Fatal(err)
	}
	if err := q.store.finishFailed(ctx, j.ID, "y", c.now()); !errors.Is(err, errNotRunning) {
		t.Fatalf("finishFailed on failed = %v, want errNotRunning", err)
	}
}

func TestRecoverInterrupted(t *testing.T) {
	q, c, _ := newTestQueue(t)
	ctx := context.Background()
	done := mustEnqueue(t, q, scheduleReq(imageID("a")))
	running := mustEnqueue(t, q, scheduleReq(imageID("b")))
	queued := mustEnqueue(t, q, scheduleReq(imageID("c")))
	for range 2 {
		if _, _, err := q.store.claimNext(ctx, c.now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.store.finishSucceeded(ctx, done.ID, DBInfo{TrivyVersion: "0.77.0"}, nil, c.now()); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)

	n, err := q.RecoverInterrupted(ctx)
	if err != nil || n != 1 {
		t.Fatalf("RecoverInterrupted = %d, %v; want 1", n, err)
	}
	want := map[string]Status{done.ID: StatusSucceeded, running.ID: StatusFailed, queued.ID: StatusQueued}
	for id, st := range want {
		j, err := q.Get(ctx, id)
		if err != nil || j.Status != st {
			t.Fatalf("job %s = %s, %v; want %s", id, j.Status, err, st)
		}
	}
	j, _ := q.Get(ctx, running.ID)
	if j.Error != "interrupted by restart" || j.FinishedAt == nil || !j.FinishedAt.Equal(c.t) {
		t.Fatalf("recovered job = %+v", j)
	}
}

func TestGet_NotFound(t *testing.T) {
	q, _, _ := newTestQueue(t)
	if _, err := q.Get(context.Background(), "01900000-0000-7000-8000-000000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get = %v, want ErrNotFound", err)
	}
}

// The deleted-user rule (design #5, AC 3): deleting the user who triggered a
// scan keeps the job and its vulnerabilities, with the user reference NULL.
func TestQueue_DeletedUser_JobKept(t *testing.T) {
	q, c, conn := newTestQueue(t)
	ctx := context.Background()
	bob := createUser(t, conn, "bob")
	j := mustEnqueue(t, q, Request{ImageID: imageID("a"), ImageRef: "nginx:1.27", Trigger: TriggerUser, UserID: &bob})
	if _, _, err := q.store.claimNext(ctx, c.now()); err != nil {
		t.Fatal(err)
	}
	vulns := []Vulnerability{
		{Target: "t", VulnerabilityID: "CVE-1", PkgName: "p", InstalledVersion: "1", Severity: SeverityHigh},
		{Target: "t", VulnerabilityID: "CVE-2", PkgName: "p", InstalledVersion: "1", Severity: SeverityLow},
		{Target: "t", VulnerabilityID: "CVE-3", PkgName: "p", InstalledVersion: "1", Severity: SeverityUnknown},
	}
	if err := q.store.finishSucceeded(ctx, j.ID, DBInfo{}, vulns, c.now()); err != nil {
		t.Fatal(err)
	}

	if _, err := (&auth.UserStore{DB: conn}).Delete(ctx, bob); err != nil {
		t.Fatal(err)
	}

	got, err := q.Get(ctx, j.ID)
	if err != nil || got.Status != StatusSucceeded || got.Trigger != TriggerUser || got.TriggeredByUserID != nil {
		t.Fatalf("job after deleting bob = %+v, %v; want it kept with no user", got, err)
	}
	if v, err := q.Vulnerabilities(ctx, j.ID); err != nil || len(v) != 3 {
		t.Fatalf("vulnerabilities after deleting bob = %d, %v; want 3", len(v), err)
	}
}

func countJobs(t *testing.T, conn *sql.DB) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM scan_jobs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

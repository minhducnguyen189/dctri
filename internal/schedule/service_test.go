package schedule

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/ids"
)

// newService returns a service at 2026-12-08 10:00 in Berlin.
func newService(t *testing.T) (*Service, *sql.DB) {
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
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	return New(conn, berlin(t), func() time.Time { return now }), conn
}

func mustCreate(t *testing.T, s *Service, in Input) Schedule {
	t.Helper()
	in, errs := Validate(in)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	sc, err := s.Create(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func names(list []Schedule) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.Name)
	}
	return out
}

func TestStore_CRUD(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if list, err := s.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("empty list = %v, %v", list, err)
	}
	weekly := Input{Name: "Weekly", Frequency: Weekly, Time: "03:30", Weekday: day(0), Scope: ScopeSelected,
		Repositories: []string{"redis", "postgres"}, Enabled: true}
	w := mustCreate(t, s, weekly)
	mustCreate(t, s, daily("02:00"))
	mustCreate(t, s, cronInput("0 */6 * * *"))
	if !ids.Valid(w.ID) {
		t.Fatalf("id = %q", w.ID)
	}
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(list), []string{"custom", "nightly", "Weekly"}; !slices.Equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	got := list[2]
	if got.ID != w.ID || *got.Weekday != 0 || got.Time != "03:30" || !got.Enabled || got.LastRun != nil ||
		!slices.Equal(got.Repositories, []string{"postgres", "redis"}) || list[1].Repositories != nil {
		t.Fatalf("weekly = %+v", got)
	}

	in := cronInput("0 5 * * *")
	in.Scope, in.Repositories = ScopeSelected, []string{"nginx"}
	if _, err := s.Update(ctx, w.ID, in); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("update to a taken name: %v, want ErrNameTaken", err)
	}
	in.Name = "weekly" // its own name in another case is fine
	up, err := s.Update(ctx, w.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if up.ID != w.ID || up.Name != "weekly" || up.Weekday != nil || up.Time != "" || !slices.Equal(up.Repositories, []string{"nginx"}) {
		t.Fatalf("updated = %+v", up)
	}

	if name, err := s.Delete(ctx, w.ID); err != nil || name != "weekly" {
		t.Fatalf("delete = %q, %v", name, err)
	}
	if list, _ = s.List(ctx); len(list) != 2 {
		t.Fatalf("after delete: %v", names(list))
	}
}

func TestStore_NameTakenIgnoresCase(t *testing.T) {
	s, conn := newService(t)
	mustCreate(t, s, daily("02:00"))
	in := daily("03:00")
	in.Name, in.Scope, in.Repositories = "NIGHTLY", ScopeSelected, []string{"nginx"}
	if _, err := s.Create(context.Background(), in); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("err = %v, want ErrNameTaken", err)
	}
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM schedule_repositories`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("repositories left behind: %d (%v)", n, err)
	}
}

func TestStore_NotFound(t *testing.T) {
	s, _ := newService(t)
	const id = "01900000-0000-7000-8000-000000000001"
	if _, err := s.Update(context.Background(), id, daily("02:00")); !errors.Is(err, ErrNotFound) {
		t.Errorf("update: %v", err)
	}
	if _, err := s.Delete(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
}

func TestStore_UpdateKeepsLastRun(t *testing.T) {
	s, conn := newService(t)
	sc := mustCreate(t, s, daily("02:00"))
	const scanID = "01900000-0000-7000-8000-000000000001"
	if _, err := conn.Exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
		VALUES (?, 'sha256:01', 'nginx:1', 'succeeded', 'schedule', '2026-12-08T01:00:00.000Z')`, scanID); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	if err := s.store.recordRun(context.Background(), sc.ID, at, RunErrInternal, []string{scanID}); err != nil {
		t.Fatal(err)
	}
	up, err := s.Update(context.Background(), sc.ID, daily("04:00"))
	if err != nil {
		t.Fatal(err)
	}
	if up.LastRun == nil || up.LastRun.Succeeded != 1 || up.LastRun.Error != RunErrInternal ||
		up.LastRun.At.Format(time.RFC3339) != "2026-12-08T02:00:00+01:00" {
		t.Fatalf("last run = %+v", up.LastRun)
	}
}

// AC 4
func TestService_UpdateRecalculatesNextRun(t *testing.T) {
	s, _ := newService(t)
	sc := mustCreate(t, s, daily("02:00"))
	if got := sc.NextRun.Format(time.RFC3339); got != "2026-12-09T02:00:00+01:00" {
		t.Fatalf("next run = %s", got)
	}
	up, err := s.Update(context.Background(), sc.ID, daily("11:15"))
	if err != nil {
		t.Fatal(err)
	}
	if got := up.NextRun.Format(time.RFC3339); got != "2026-12-08T11:15:00+01:00" {
		t.Fatalf("next run after the edit = %s", got)
	}
}

// AC 4
func TestService_DisabledHasNoNextRun(t *testing.T) {
	s, _ := newService(t)
	sc := mustCreate(t, s, daily("02:00"))
	in := daily("02:00")
	in.Enabled = false
	up, err := s.Update(context.Background(), sc.ID, in)
	if err != nil || up.NextRun != nil || up.Enabled {
		t.Fatalf("disabled = %+v, %v", up, err)
	}
}

// AC 5
func TestDelete_KeepsScansAndName(t *testing.T) {
	s, conn := newService(t)
	sc := mustCreate(t, s, daily("02:00"))
	if _, err := conn.Exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at, schedule_id, schedule_name)
		VALUES ('01900000-0000-7000-8000-000000000001', 'sha256:01', 'nginx:1', 'succeeded', 'schedule', '2026-12-08T01:00:00.000Z', ?, 'nightly')`, sc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(context.Background(), sc.ID); err != nil {
		t.Fatal(err)
	}
	var ref sql.NullString
	var name string
	if err := conn.QueryRow(`SELECT schedule_id, schedule_name FROM scan_jobs`).Scan(&ref, &name); err != nil {
		t.Fatal(err)
	}
	if ref.Valid || name != "nightly" {
		t.Fatalf("scan keeps schedule %v, name %q; want NULL, nightly", ref, name)
	}
}

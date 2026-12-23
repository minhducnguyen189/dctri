package schedule

import (
	"context"
	"database/sql"
	"time"
)

// Service manages the stored schedules and adds each one's next run.
type Service struct {
	store store
	loc   *time.Location
	now   func() time.Time
}

// New returns a Service whose schedules run in loc. now defaults to time.Now.
func New(db *sql.DB, loc *time.Location, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store{db: db}, loc: loc, now: now}
}

// Timezone is the name of the timezone schedules run in, "Europe/Berlin".
func (s *Service) Timezone() string { return s.loc.String() }

// List returns every schedule by name, ignoring case.
func (s *Service) List(ctx context.Context) ([]Schedule, error) {
	list, err := s.store.list(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i] = s.localize(list[i])
	}
	return list, nil
}

// Create stores in, which must have passed Validate, or returns ErrNameTaken.
func (s *Service) Create(ctx context.Context, in Input) (Schedule, error) {
	sc, err := s.store.create(ctx, in, s.now())
	if err != nil {
		return Schedule{}, err
	}
	return s.localize(sc), nil
}

// Update replaces a schedule's settings with in, which must have passed
// Validate. It keeps the last run. ErrNotFound, ErrNameTaken.
func (s *Service) Update(ctx context.Context, id string, in Input) (Schedule, error) {
	sc, err := s.store.update(ctx, id, in, s.now())
	if err != nil {
		return Schedule{}, err
	}
	return s.localize(sc), nil
}

// Delete removes a schedule and returns its name, or ErrNotFound. The scans
// it triggered stay in history.
func (s *Service) Delete(ctx context.Context, id string) (string, error) {
	return s.store.delete(ctx, id)
}

// localize puts the last run in the server's timezone and adds the next run,
// which is never stored, so it can't be out of date.
func (s *Service) localize(sc Schedule) Schedule {
	if sc.LastRun != nil {
		sc.LastRun.At = sc.LastRun.At.In(s.loc)
	}
	if sc.Enabled {
		if next, ok := Next(sc.Input, s.now().In(s.loc)); ok {
			sc.NextRun = &next
		}
	}
	return sc
}

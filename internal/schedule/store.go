package schedule

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/minhducnguyen189/dctri/internal/ids"
)

// timeLayout is the fixed-width UTC layout every dctri table uses.
const timeLayout = "2006-01-02T15:04:05.000Z"

func format(t time.Time) string { return t.UTC().Format(timeLayout) }

// store reads and writes schedules, schedule_repositories and
// schedule_run_scans. It knows nothing about the next run.
type store struct{ db *sql.DB }

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const selectSchedules = `SELECT id, name, frequency, time_of_day, weekday, cron_expr, scope, enabled,
	last_run_at, last_run_error FROM schedules`

// list returns every schedule by name, ignoring case.
func (s *store) list(ctx context.Context) ([]Schedule, error) {
	return query(ctx, s.db, "list schedules", selectSchedules+` ORDER BY name`)
}

// query reads schedules, then their repositories and last run's counts. Each
// result set is closed before the next query: the pool has a single connection.
func query(ctx context.Context, q querier, what, stmt string, args ...any) ([]Schedule, error) {
	list, err := scanSchedules(ctx, q, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	byID := make(map[string]*Schedule, len(list))
	for i := range list {
		byID[list[i].ID] = &list[i]
	}
	if err := addRepositories(ctx, q, byID); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if err := addRunCounts(ctx, q, byID); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return list, nil
}

func scanSchedules(ctx context.Context, q querier, stmt string, args ...any) ([]Schedule, error) {
	rows, err := q.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Schedule{}
	for rows.Next() {
		var (
			sc      Schedule
			weekday sql.NullInt64
			lastAt  sql.NullString
			last    LastRun
		)
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.Frequency, &sc.Time, &weekday, &sc.Cron, &sc.Scope, &sc.Enabled,
			&lastAt, &last.Error); err != nil {
			return nil, err
		}
		if weekday.Valid {
			d := int(weekday.Int64)
			sc.Weekday = &d
		}
		if lastAt.Valid {
			if last.At, err = time.Parse(timeLayout, lastAt.String); err != nil {
				return nil, err
			}
			sc.LastRun = &last
		}
		list = append(list, sc)
	}
	return list, rows.Err()
}

func addRepositories(ctx context.Context, q querier, byID map[string]*Schedule) error {
	rows, err := q.QueryContext(ctx, `SELECT schedule_id, repository FROM schedule_repositories ORDER BY repository`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, repo string
		if err := rows.Scan(&id, &repo); err != nil {
			return err
		}
		if sc := byID[id]; sc != nil {
			sc.Repositories = append(sc.Repositories, repo)
		}
	}
	return rows.Err()
}

// addRunCounts counts each last run's scans by status.
func addRunCounts(ctx context.Context, q querier, byID map[string]*Schedule) error {
	rows, err := q.QueryContext(ctx, `
		SELECT r.schedule_id,
		       SUM(j.status = 'succeeded'),
		       SUM(j.status = 'failed'),
		       SUM(j.status IN ('queued', 'running'))
		FROM schedule_run_scans r JOIN scan_jobs j ON j.id = r.scan_id
		GROUP BY r.schedule_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var succeeded, failed, pending int
		if err := rows.Scan(&id, &succeeded, &failed, &pending); err != nil {
			return err
		}
		if sc := byID[id]; sc != nil && sc.LastRun != nil {
			sc.LastRun.Succeeded, sc.LastRun.Failed, sc.LastRun.Pending = succeeded, failed, pending
		}
	}
	return rows.Err()
}

// recordRun replaces the schedule's last run with the one due at, which
// queued or joined scanIDs. ErrNotFound when the schedule was deleted.
func (s *store) recordRun(ctx context.Context, id string, at time.Time, runErr RunError, scanIDs []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("record schedule run: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit

	res, err := tx.ExecContext(ctx, `UPDATE schedules SET last_run_at = ?, last_run_error = ? WHERE id = ?`, format(at), runErr, id)
	if err != nil {
		return fmt.Errorf("record schedule run: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("record schedule run: %w", err)
	} else if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM schedule_run_scans WHERE schedule_id = ?`, id); err != nil {
		return fmt.Errorf("record schedule run: %w", err)
	}
	for _, scanID := range scanIDs {
		rowID, err := ids.New()
		if err != nil {
			return fmt.Errorf("record schedule run: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_run_scans (id, schedule_id, scan_id) VALUES (?, ?, ?)`,
			rowID, id, scanID); err != nil {
			return fmt.Errorf("record schedule run: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("record schedule run: %w", err)
	}
	return nil
}

// create stores a valid in. A name another schedule has returns ErrNameTaken;
// the unique index decides, so concurrent creates are safe.
func (s *store) create(ctx context.Context, in Input, now time.Time) (Schedule, error) {
	id, err := ids.New()
	if err != nil {
		return Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	return s.write(ctx, "create schedule", id, in, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO schedules (id, name, frequency, time_of_day, weekday, cron_expr, scope, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.Name, in.Frequency, in.Time, in.Weekday, in.Cron, in.Scope, in.Enabled, format(now), format(now))
		return err
	})
}

// update replaces everything but the last run. ErrNotFound, ErrNameTaken.
func (s *store) update(ctx context.Context, id string, in Input, now time.Time) (Schedule, error) {
	return s.write(ctx, "update schedule", id, in, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE schedules SET name = ?, frequency = ?, time_of_day = ?, weekday = ?, cron_expr = ?, scope = ?,
				enabled = ?, updated_at = ? WHERE id = ?`,
			in.Name, in.Frequency, in.Time, in.Weekday, in.Cron, in.Scope, in.Enabled, format(now), id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM schedule_repositories WHERE schedule_id = ?`, id)
		return err
	})
}

// write runs save and stores in's repositories in one transaction, and
// returns the schedule as stored.
func (s *store) write(ctx context.Context, what, id string, in Input, save func(*sql.Tx) error) (Schedule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Schedule{}, fmt.Errorf("%s: %w", what, err)
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit

	if err := save(tx); err != nil {
		if errors.Is(err, ErrNotFound) {
			return Schedule{}, ErrNotFound
		}
		if isUniqueViolation(err) {
			return Schedule{}, ErrNameTaken
		}
		return Schedule{}, fmt.Errorf("%s: %w", what, err)
	}
	for _, repo := range in.Repositories {
		rowID, err := ids.New()
		if err != nil {
			return Schedule{}, fmt.Errorf("%s: %w", what, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_repositories (id, schedule_id, repository) VALUES (?, ?, ?)`,
			rowID, id, repo); err != nil {
			return Schedule{}, fmt.Errorf("%s: %w", what, err)
		}
	}
	stored, err := query(ctx, tx, what, selectSchedules+` WHERE id = ?`, id)
	if err != nil {
		return Schedule{}, err
	}
	if len(stored) != 1 {
		return Schedule{}, fmt.Errorf("%s: stored row not found", what)
	}
	if err := tx.Commit(); err != nil {
		return Schedule{}, fmt.Errorf("%s: %w", what, err)
	}
	return stored[0], nil
}

// delete removes the schedule and its repositories and returns its name, or
// ErrNotFound. Its scans stay: scan_jobs.schedule_id becomes NULL.
func (s *store) delete(ctx context.Context, id string) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `DELETE FROM schedules WHERE id = ? RETURNING name`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("delete schedule: %w", err)
	}
	return name, nil
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

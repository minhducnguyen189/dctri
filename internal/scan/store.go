package scan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/minhducnguyen189/dctri/internal/ids"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// timeLayout is the fixed-width UTC layout every dctri table uses.
const timeLayout = "2006-01-02T15:04:05.000Z"

// Store reads and writes scan_jobs and scan_vulnerabilities. All of the
// package's SQL is here.
type Store struct {
	DB *sql.DB
}

const jobColumns = `id, image_id, image_ref, status, trigger, triggered_by_user_id,
	queued_at, started_at, finished_at, error, trivy_version, db_version, db_updated_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanJob(r rowScanner) (Job, error) {
	var (
		j                          Job
		queued                     string
		started, finished, dbBuilt sql.NullString
		userID                     sql.NullString
	)
	if err := r.Scan(&j.ID, &j.ImageID, &j.ImageRef, &j.Status, &j.Trigger, &userID,
		&queued, &started, &finished, &j.Error, &j.TrivyVersion, &j.DBVersion, &dbBuilt); err != nil {
		return Job{}, err
	}
	if userID.Valid {
		j.TriggeredByUserID = &userID.String
	}
	var err error
	if j.QueuedAt, err = time.Parse(timeLayout, queued); err != nil {
		return Job{}, err
	}
	for _, f := range []struct {
		src sql.NullString
		dst **time.Time
	}{{started, &j.StartedAt}, {finished, &j.FinishedAt}, {dbBuilt, &j.DBUpdatedAt}} {
		if !f.src.Valid {
			continue
		}
		t, err := time.Parse(timeLayout, f.src.String)
		if err != nil {
			return Job{}, err
		}
		*f.dst = &t
	}
	return j, nil
}

func format(t time.Time) string { return t.UTC().Format(timeLayout) }

// enqueue inserts a queued job, or returns the image's queued or running job
// with created == false.
func (s *Store) enqueue(ctx context.Context, r Request, now time.Time) (Job, bool, error) {
	id, err := ids.New()
	if err != nil {
		return Job{}, false, fmt.Errorf("enqueue scan: %w", err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, false, fmt.Errorf("enqueue scan: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit

	if j, err := activeJob(ctx, tx, r.ImageID); err == nil {
		return j, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Job{}, false, fmt.Errorf("enqueue scan: %w", err)
	}

	row := tx.QueryRowContext(ctx, `
		INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, triggered_by_user_id, queued_at)
		VALUES (?, ?, ?, 'queued', ?, ?, ?)
		RETURNING `+jobColumns,
		id, r.ImageID, r.ImageRef, r.Trigger, r.UserID, format(now))
	j, err := scanJob(row)
	if err != nil {
		if isUniqueViolation(err) { // another enqueue won the race
			_ = tx.Rollback()
			j, err := activeJob(ctx, s.DB, r.ImageID)
			if err != nil {
				return Job{}, false, fmt.Errorf("enqueue scan: %w", err)
			}
			return j, false, nil
		}
		return Job{}, false, fmt.Errorf("enqueue scan: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Job{}, false, fmt.Errorf("enqueue scan: %w", err)
	}
	return j, true, nil
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func activeJob(ctx context.Context, q queryRower, imageID string) (Job, error) {
	j, err := scanJob(q.QueryRowContext(ctx,
		`SELECT `+jobColumns+` FROM scan_jobs WHERE image_id = ? AND status IN ('queued', 'running')`, imageID))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	return j, err
}

// claimNext moves the oldest queued job to running and returns it; ok is
// false when nothing is queued.
func (s *Store) claimNext(ctx context.Context, now time.Time) (job Job, ok bool, err error) {
	j, err := scanJob(s.DB.QueryRowContext(ctx, `
		UPDATE scan_jobs SET status = 'running', started_at = ?
		WHERE id = (SELECT id FROM scan_jobs WHERE status = 'queued' ORDER BY id LIMIT 1)
		RETURNING `+jobColumns, format(now)))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("claim scan: %w", err)
	}
	return j, true, nil
}

// errNotRunning means a finish targeted a job that is not running.
var errNotRunning = errors.New("scan job is not running")

// finishFailed ends a running job as failed with msg.
func (s *Store) finishFailed(ctx context.Context, id, msg string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE scan_jobs SET status = 'failed', error = ?, finished_at = ?
		WHERE id = ? AND status = 'running'`, msg, format(now), id)
	if err != nil {
		return fmt.Errorf("finish scan %s: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("finish scan %s: %w", id, err)
	} else if n == 0 {
		return fmt.Errorf("finish scan %s: %w", id, errNotRunning)
	}
	return nil
}

// finishSucceeded saves the vulnerabilities and ends a running job as
// succeeded, in one transaction.
func (s *Store) finishSucceeded(ctx context.Context, id string, db DBInfo, vulns []Vulnerability, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save scan %s: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit

	var dbBuilt any // NULL when Trivy didn't report it
	if !db.UpdatedAt.IsZero() {
		dbBuilt = format(db.UpdatedAt)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE scan_jobs SET status = 'succeeded', finished_at = ?, trivy_version = ?, db_version = ?, db_updated_at = ?
		WHERE id = ? AND status = 'running'`,
		format(now), db.TrivyVersion, db.Version, dbBuilt, id)
	if err != nil {
		return fmt.Errorf("save scan %s: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("save scan %s: %w", id, err)
	} else if n == 0 {
		return fmt.Errorf("save scan %s: %w", id, errNotRunning)
	}

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name,
			installed_version, fixed_version, severity, title, primary_url)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("save scan %s: %w", id, err)
	}
	defer stmt.Close()
	for _, v := range vulns {
		vid, err := ids.New()
		if err != nil {
			return fmt.Errorf("save scan %s: %w", id, err)
		}
		if _, err := stmt.ExecContext(ctx, vid, id, v.Target, v.VulnerabilityID, v.PkgName,
			v.InstalledVersion, v.FixedVersion, v.Severity, v.Title, v.PrimaryURL); err != nil {
			return fmt.Errorf("save scan %s: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save scan %s: %w", id, err)
	}
	return nil
}

// recoverRunning marks every running job failed with "interrupted by restart".
func (s *Store) recoverRunning(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE scan_jobs SET status = 'failed', error = 'interrupted by restart', finished_at = ?
		WHERE status = 'running'`, format(now))
	if err != nil {
		return 0, fmt.Errorf("recover interrupted scans: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("recover interrupted scans: %w", err)
	}
	return n, nil
}

// Get returns one job, or ErrNotFound.
func (s *Store) Get(ctx context.Context, id string) (Job, error) {
	j, err := scanJob(s.DB.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM scan_jobs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, fmt.Errorf("get scan %s: %w", id, err)
	}
	return j, nil
}

// Vulnerabilities returns a scan's findings in the order Trivy reported them.
func (s *Store) Vulnerabilities(ctx context.Context, scanID string) ([]Vulnerability, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, scan_id, target, vulnerability_id, pkg_name, installed_version,
			fixed_version, severity, title, primary_url
		FROM scan_vulnerabilities WHERE scan_id = ? ORDER BY id`, scanID)
	if err != nil {
		return nil, fmt.Errorf("list vulnerabilities: %w", err)
	}
	defer rows.Close()
	vulns := []Vulnerability{}
	for rows.Next() {
		var v Vulnerability
		if err := rows.Scan(&v.ID, &v.ScanID, &v.Target, &v.VulnerabilityID, &v.PkgName,
			&v.InstalledVersion, &v.FixedVersion, &v.Severity, &v.Title, &v.PrimaryURL); err != nil {
			return nil, fmt.Errorf("list vulnerabilities: %w", err)
		}
		vulns = append(vulns, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list vulnerabilities: %w", err)
	}
	return vulns, nil
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

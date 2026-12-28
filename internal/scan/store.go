package scan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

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
		INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, triggered_by_user_id, queued_at, schedule_id, schedule_name)
		VALUES (?, ?, ?, 'queued', ?, ?, ?, NULLIF(?, ''), ?)
		RETURNING `+jobColumns,
		id, r.ImageID, r.ImageRef, r.Trigger, r.UserID, format(now), r.ScheduleID, r.ScheduleName)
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
	c := countFindings(vulns)
	if _, err := tx.ExecContext(ctx, `
		UPDATE scan_jobs SET critical_count = ?, high_count = ?, medium_count = ?, low_count = ?, unknown_count = ?
		WHERE id = ?`, c.Critical, c.High, c.Medium, c.Low, c.Unknown, id); err != nil {
		return fmt.Errorf("save scan %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save scan %s: %w", id, err)
	}
	return nil
}

// countFindings counts vulns by severity; one found in several targets counts
// once, as in Findings.
func countFindings(vulns []Vulnerability) Counts {
	type finding struct {
		severity           Severity
		id, pkg, installed string
	}
	seen := make(map[finding]bool, len(vulns))
	var c Counts
	for _, v := range vulns {
		f := finding{v.Severity, v.VulnerabilityID, v.PkgName, v.InstalledVersion}
		if seen[f] {
			continue
		}
		seen[f] = true
		switch v.Severity {
		case SeverityCritical:
			c.Critical++
		case SeverityHigh:
			c.High++
		case SeverityMedium:
			c.Medium++
		case SeverityLow:
			c.Low++
		default:
			c.Unknown++
		}
	}
	return c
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

// CloseUnfinished fails every queued and running job in conn, a restored
// backup that isn't in use yet (story 025): the images may not be on this host.
func CloseUnfinished(ctx context.Context, conn *sql.DB, now time.Time) error {
	if _, err := conn.ExecContext(ctx, `
		UPDATE scan_jobs SET status = 'failed', error = 'unfinished when the backup was made', finished_at = ?
		WHERE status IN ('queued', 'running')`, format(now)); err != nil {
		return fmt.Errorf("close unfinished scans: %w", err)
	}
	return nil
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

// delete removes a queued or finished job and, by cascade, its vulnerabilities.
// It returns ErrNotFound, or ErrRunning for a running job. The status check is
// part of the DELETE, so a job the worker claims meanwhile is kept.
func (s *Store) delete(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM scan_jobs WHERE id = ? AND status <> 'running'`, id)
	if err != nil {
		return fmt.Errorf("delete scan %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete scan %s: %w", id, err)
	}
	if n > 0 {
		return nil
	}
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return ErrRunning
}

// saveLog stores a scan's console log. A scan deleted meanwhile is no error.
func (s *Store) saveLog(ctx context.Context, id, log string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE scan_jobs SET log = ? WHERE id = ?`, log, id); err != nil {
		return fmt.Errorf("save log of scan %s: %w", id, err)
	}
	return nil
}

// log returns a scan's stored console log, or ErrNotFound.
func (s *Store) log(ctx context.Context, id string) (string, error) {
	var log string
	err := s.DB.QueryRowContext(ctx, `SELECT log FROM scan_jobs WHERE id = ?`, id).Scan(&log)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get log of scan %s: %w", id, err)
	}
	return log, nil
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

// jobsWithUser is scan_jobs joined with the triggering user's name. A
// deleted user leaves triggered_by_user_id NULL, so username is NULL too.
// viewColumns are the columns listViews reads from it; schedule_name was
// copied when the scan was queued, so it outlives its schedule (story 022).
const jobsWithUser = `(SELECT scan_jobs.*, users.username AS username
	FROM scan_jobs LEFT JOIN users ON users.id = scan_jobs.triggered_by_user_id)`

const viewColumns = jobColumns + `, username, NULLIF(schedule_name, ''),
	critical_count, high_count, medium_count, low_count, unknown_count`

// ListActive returns every queued and running job: running first, then
// queued in FIFO order.
func (s *Store) ListActive(ctx context.Context) ([]JobView, error) {
	return s.listViews(ctx, "list active scans", `
		SELECT `+viewColumns+` FROM `+jobsWithUser+`
		WHERE status IN ('queued', 'running')
		ORDER BY CASE status WHEN 'running' THEN 0 ELSE 1 END, id`)
}

// ListRecent returns the newest limit finished jobs, newest first.
func (s *Store) ListRecent(ctx context.Context, limit int) ([]JobView, error) {
	return s.listViews(ctx, "list recent scans", `
		SELECT `+viewColumns+` FROM `+jobsWithUser+`
		WHERE status IN ('succeeded', 'failed')
		ORDER BY finished_at DESC, id DESC LIMIT ?`, limit)
}

// LatestPerImage returns each image's newest job. Ids are UUIDv7 in enqueue
// order, so an image's queued or running job is always its newest.
func (s *Store) LatestPerImage(ctx context.Context) ([]JobView, error) {
	return s.listViews(ctx, "list latest scans", `
		SELECT `+viewColumns+` FROM `+jobsWithUser+`
		WHERE id IN (SELECT max(id) FROM scan_jobs GROUP BY image_id)
		ORDER BY id`)
}

// LatestSucceededPerImage returns each image's newest succeeded job, with its
// counts (story 013): the summary the Images page keeps showing while a newer
// job is queued, running or failed. The worker runs one job at a time in id
// order, so the max succeeded id is also the most recently finished success.
func (s *Store) LatestSucceededPerImage(ctx context.Context) ([]JobView, error) {
	return s.listViews(ctx, "list latest succeeded scans", `
		SELECT `+viewColumns+` FROM `+jobsWithUser+`
		WHERE id IN (SELECT max(id) FROM scan_jobs WHERE status = 'succeeded' GROUP BY image_id)
		ORDER BY id`)
}

// LatestSucceededFor returns one image's newest succeeded job, with its
// counts; ok is false when the image has none (story 017).
func (s *Store) LatestSucceededFor(ctx context.Context, imageID string) (JobView, bool, error) {
	views, err := s.listViews(ctx, "latest succeeded scan of image", `
		SELECT `+viewColumns+` FROM `+jobsWithUser+`
		WHERE id = (SELECT max(id) FROM scan_jobs WHERE image_id = ? AND status = 'succeeded')`, imageID)
	if err != nil || len(views) == 0 {
		return JobView{}, false, err
	}
	return views[0], true, nil
}

// ListByRepository returns every job of one image repository, across all its
// tags and statuses, newest first (story 014). A job belongs to repo when its
// image_ref is repo + ":" + a tag with no '/': so "nginx" never matches
// "nginx-proxy:1", and "localhost" never matches "localhost:5000/app:1".
// Untagged jobs (image_ref ”) never match. SQLite's substr counts
// characters, so the prefix length is in runes.
func (s *Store) ListByRepository(ctx context.Context, repo string) ([]JobView, error) {
	n := utf8.RuneCountInString(repo) + 1
	return s.listViews(ctx, "list repository scans", `
		SELECT `+viewColumns+` FROM `+jobsWithUser+`
		WHERE substr(image_ref, 1, ?) = ? AND instr(substr(image_ref, ? + 1), '/') = 0
		ORDER BY id DESC`, n, repo+":", n)
}

// GetView returns one job as the UI shows it (with username and counts), or
// ErrNotFound.
func (s *Store) GetView(ctx context.Context, id string) (JobView, error) {
	views, err := s.listViews(ctx, "get scan", `
		SELECT `+viewColumns+` FROM `+jobsWithUser+` WHERE id = ?`, id)
	if err != nil {
		return JobView{}, err
	}
	if len(views) == 0 {
		return JobView{}, ErrNotFound
	}
	return views[0], nil
}

func (s *Store) listViews(ctx context.Context, what, query string, args ...any) ([]JobView, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	defer rows.Close()
	views := []JobView{}
	for rows.Next() {
		var name, schedule sql.NullString
		var c Counts
		j, err := scanJob(withExtra{rows, []any{&name, &schedule, &c.Critical, &c.High, &c.Medium, &c.Low, &c.Unknown}})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		v := JobView{Job: j}
		if name.Valid {
			v.Username = &name.String
		}
		if schedule.Valid {
			v.ScheduleName = &schedule.String
		}
		if v.Status == StatusSucceeded {
			v.Counts = &c
		}
		views = append(views, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return views, nil
}

// withExtra lets scanJob read a row that has extra columns after jobColumns.
type withExtra struct {
	r     rowScanner
	extra []any
}

func (w withExtra) Scan(dest ...any) error { return w.r.Scan(append(dest, w.extra...)...) }

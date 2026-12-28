package evaluate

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

// listLimit caps the Upgrade tab's Evaluated tags list.
const listLimit = 20

// store reads and writes candidate_evaluations. All of the package's SQL is here.
type store struct{ db *sql.DB }

const columns = `id, image_id, repository, current_tag, candidate_tag, status, step,
	current_scan_id, current_scan_reused, candidate_scan_id, candidate_image_id, pulled_size, downloaded,
	error_code, error, triggered_by_user_id, queued_at, started_at, finished_at`

// withUser is candidate_evaluations joined with the triggering user's name.
const withUser = `(SELECT candidate_evaluations.*, users.username AS username
	FROM candidate_evaluations LEFT JOIN users ON users.id = candidate_evaluations.triggered_by_user_id)`

type rowScanner interface{ Scan(dest ...any) error }

func format(t time.Time) string { return t.UTC().Format(timeLayout) }

func scanEval(r rowScanner, username *sql.NullString) (Evaluation, error) {
	var (
		e                                    Evaluation
		curScan, candScan, candImage, userID sql.NullString
		queued                               string
		started, finished                    sql.NullString
		dest                                 []any
	)
	dest = []any{&e.ID, &e.ImageID, &e.Repository, &e.CurrentTag, &e.CandidateTag, &e.Status, &e.Step,
		&curScan, &e.CurrentScanReused, &candScan, &candImage, &e.PulledSize, &e.Downloaded,
		&e.ErrorCode, &e.Error, &userID, &queued, &started, &finished}
	if username != nil {
		dest = append(dest, username)
	}
	if err := r.Scan(dest...); err != nil {
		return Evaluation{}, err
	}
	for _, f := range []struct {
		src sql.NullString
		dst **string
	}{{curScan, &e.CurrentScanID}, {candScan, &e.CandidateScanID}, {candImage, &e.CandidateImageID}, {userID, &e.TriggeredByUserID}} {
		if f.src.Valid {
			v := f.src.String
			*f.dst = &v
		}
	}
	var err error
	if e.QueuedAt, err = time.Parse(timeLayout, queued); err != nil {
		return Evaluation{}, err
	}
	for _, f := range []struct {
		src sql.NullString
		dst **time.Time
	}{{started, &e.StartedAt}, {finished, &e.FinishedAt}} {
		if !f.src.Valid {
			continue
		}
		t, err := time.Parse(timeLayout, f.src.String)
		if err != nil {
			return Evaluation{}, err
		}
		*f.dst = &t
	}
	return e, nil
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func active(ctx context.Context, q queryRower, imageID, tag string) (Evaluation, error) {
	e, err := scanEval(q.QueryRowContext(ctx, `SELECT `+columns+` FROM candidate_evaluations
		WHERE image_id = ? AND candidate_tag = ? AND status IN ('queued', 'running')`, imageID, tag), nil)
	if errors.Is(err, sql.ErrNoRows) {
		return Evaluation{}, ErrNotFound
	}
	return e, err
}

// enqueue inserts a queued evaluation, or returns the active one for the
// same image and tag with created == false.
func (s *store) enqueue(ctx context.Context, e Evaluation) (Evaluation, bool, error) {
	id, err := ids.New()
	if err != nil {
		return Evaluation{}, false, fmt.Errorf("enqueue evaluation: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Evaluation{}, false, fmt.Errorf("enqueue evaluation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if cur, err := active(ctx, tx, e.ImageID, e.CandidateTag); err == nil {
		return cur, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Evaluation{}, false, fmt.Errorf("enqueue evaluation: %w", err)
	}
	out, err := scanEval(tx.QueryRowContext(ctx, `
		INSERT INTO candidate_evaluations (id, image_id, repository, current_tag, candidate_tag, status, triggered_by_user_id, queued_at)
		VALUES (?, ?, ?, ?, ?, 'queued', ?, ?) RETURNING `+columns,
		id, e.ImageID, e.Repository, e.CurrentTag, e.CandidateTag, e.TriggeredByUserID, format(e.QueuedAt)), nil)
	if err != nil {
		if isUniqueViolation(err) {
			_ = tx.Rollback()
			cur, err := active(ctx, s.db, e.ImageID, e.CandidateTag)
			if err != nil {
				return Evaluation{}, false, fmt.Errorf("enqueue evaluation: %w", err)
			}
			return cur, false, nil
		}
		return Evaluation{}, false, fmt.Errorf("enqueue evaluation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Evaluation{}, false, fmt.Errorf("enqueue evaluation: %w", err)
	}
	return out, true, nil
}

// claimNext moves the oldest queued evaluation to running.
func (s *store) claimNext(ctx context.Context, now time.Time) (Evaluation, bool, error) {
	e, err := scanEval(s.db.QueryRowContext(ctx, `
		UPDATE candidate_evaluations SET status = 'running', started_at = ?
		WHERE id = (SELECT id FROM candidate_evaluations WHERE status = 'queued' ORDER BY id LIMIT 1)
		RETURNING `+columns, format(now)), nil)
	if errors.Is(err, sql.ErrNoRows) {
		return Evaluation{}, false, nil
	}
	if err != nil {
		return Evaluation{}, false, fmt.Errorf("claim evaluation: %w", err)
	}
	return e, true, nil
}

// update sets columns of a running evaluation.
// errNotRunning means the row ended or is gone: trying again is no use.
var errNotRunning = errors.New("not running")

func (s *store) update(ctx context.Context, id, set string, args ...any) error {
	res, err := s.db.ExecContext(ctx, `UPDATE candidate_evaluations SET `+set+` WHERE id = ? AND status = 'running'`,
		append(args, id)...)
	if err != nil {
		return fmt.Errorf("update evaluation %s: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("update evaluation %s: %w", id, err)
	} else if n == 0 {
		return fmt.Errorf("update evaluation %s: %w", id, errNotRunning)
	}
	return nil
}

func (s *store) setStep(ctx context.Context, id string, step Step) error {
	return s.update(ctx, id, `step = ?`, step)
}

func (s *store) setCurrentScan(ctx context.Context, id, scanID string, reused bool) error {
	return s.update(ctx, id, `current_scan_id = ?, current_scan_reused = ?`, scanID, reused)
}

func (s *store) setPulled(ctx context.Context, id, imageID string, size int64, downloaded bool) error {
	return s.update(ctx, id, `candidate_image_id = ?, pulled_size = ?, downloaded = ?`, imageID, size, downloaded)
}

func (s *store) setCandidateScan(ctx context.Context, id, scanID string) error {
	return s.update(ctx, id, `candidate_scan_id = ?`, scanID)
}

func (s *store) finishSucceeded(ctx context.Context, id string, now time.Time) error {
	return s.update(ctx, id, `status = 'succeeded', step = '', finished_at = ?`, format(now))
}

// finishFailed keeps the step, so the UI can say which one failed.
func (s *store) finishFailed(ctx context.Context, id, code, msg string, now time.Time) error {
	return s.update(ctx, id, `status = 'failed', error_code = ?, error = ?, finished_at = ?`, code, msg, format(now))
}

// recoverRunning fails every running evaluation as interrupted.
func (s *store) recoverRunning(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE candidate_evaluations SET status = 'failed', error_code = ?, error = 'interrupted by restart', finished_at = ?
		WHERE status = 'running'`, CodeInterrupted, format(now))
	if err != nil {
		return 0, fmt.Errorf("recover interrupted evaluations: %w", err)
	}
	return res.RowsAffected()
}

// CloseUnfinished fails every queued and running evaluation in conn, a
// restored backup that isn't in use yet (story 025).
func CloseUnfinished(ctx context.Context, conn *sql.DB, now time.Time) error {
	if _, err := conn.ExecContext(ctx, `
		UPDATE candidate_evaluations SET status = 'failed', error_code = ?, error = 'unfinished when the backup was made', finished_at = ?
		WHERE status IN ('queued', 'running')`, CodeInterrupted, format(now)); err != nil {
		return fmt.Errorf("close unfinished evaluations: %w", err)
	}
	return nil
}

// get returns one evaluation and its user's name, or ErrNotFound.
func (s *store) get(ctx context.Context, id string) (Evaluation, *string, error) {
	var username sql.NullString
	e, err := scanEval(s.db.QueryRowContext(ctx, `SELECT `+columns+`, username FROM `+withUser+` WHERE id = ?`, id), &username)
	if errors.Is(err, sql.ErrNoRows) {
		return Evaluation{}, nil, ErrNotFound
	}
	if err != nil {
		return Evaluation{}, nil, fmt.Errorf("get evaluation: %w", err)
	}
	return e, nullable(username), nil
}

func nullable(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

// listForImage returns the newest evaluation per candidate tag of one
// current image, newest first, at most listLimit.
func (s *store) listForImage(ctx context.Context, imageID string) ([]Evaluation, []*string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+`, username FROM `+withUser+`
		WHERE id IN (SELECT max(id) FROM candidate_evaluations WHERE image_id = ? GROUP BY candidate_tag)
		ORDER BY id DESC LIMIT ?`, imageID, listLimit)
	if err != nil {
		return nil, nil, fmt.Errorf("list evaluations: %w", err)
	}
	defer rows.Close()
	evals, users := []Evaluation{}, []*string{}
	for rows.Next() {
		var username sql.NullString
		e, err := scanEval(rows, &username)
		if err != nil {
			return nil, nil, fmt.Errorf("list evaluations: %w", err)
		}
		evals, users = append(evals, e), append(users, nullable(username))
	}
	return evals, users, rows.Err()
}

func (s *store) listActive(ctx context.Context) ([]Evaluation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM candidate_evaluations
		WHERE status IN ('queued', 'running') ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list active evaluations: %w", err)
	}
	defer rows.Close()
	var out []Evaluation
	for rows.Next() {
		e, err := scanEval(rows, nil)
		if err != nil {
			return nil, fmt.Errorf("list active evaluations: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// blockedBy returns the candidate tag a queued evaluation waits for: the
// running one, else the queued one just ahead of it.
func (s *store) blockedBy(ctx context.Context, id string) (string, error) {
	var tag string
	err := s.db.QueryRowContext(ctx, `SELECT candidate_tag FROM candidate_evaluations
		WHERE id < ? AND status IN ('queued', 'running')
		ORDER BY status = 'running' DESC, id DESC LIMIT 1`, id).Scan(&tag)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return tag, err
}

package upgrade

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

// listLimit caps List; more are returned only if more are running.
const listLimit = 10

// store reads and writes container_upgrades. All of the package's SQL is here.
type store struct{ db *sql.DB }

// selectUpgrade reads upgrades with the user's name; %s is the log_tail expression.
const selectUpgrade = `SELECT u.id, u.container_name, u.old_container_id, u.new_container_id, u.old_image_ref, u.old_image_id,
	u.new_image_ref, u.new_image_id, u.status, u.step, u.has_health, u.ready_within_ms, u.old_kept, u.error, u.rollback_error,
	%s, u.log_tail <> '', u.scan_id, u.scan_error, u.triggered_by_user_id, users.username, u.started_at, u.finished_at
	FROM container_upgrades u LEFT JOIN users ON users.id = u.triggered_by_user_id `

type rowScanner interface{ Scan(dest ...any) error }

func format(t time.Time) string { return t.UTC().Format(timeLayout) }

func scanUpgrade(r rowScanner) (Upgrade, error) {
	var (
		u                              Upgrade
		readyMS                        int64
		scanID, userID, name, finished sql.NullString
		started                        string
	)
	if err := r.Scan(&u.ID, &u.ContainerName, &u.OldContainerID, &u.NewContainerID, &u.OldImageRef, &u.OldImageID,
		&u.NewImageRef, &u.NewImageID, &u.Status, &u.Step, &u.HasHealth, &readyMS, &u.OldKept, &u.Error, &u.RollbackError,
		&u.LogTail, &u.HasLog, &scanID, &u.ScanError, &userID, &name, &started, &finished); err != nil {
		return Upgrade{}, err
	}
	u.ReadyWithin = time.Duration(readyMS) * time.Millisecond
	u.ScanID, u.UserID, u.Username = nullable(scanID), nullable(userID), nullable(name)
	var err error
	if u.StartedAt, err = time.Parse(timeLayout, started); err != nil {
		return Upgrade{}, err
	}
	if finished.Valid {
		t, err := time.Parse(timeLayout, finished.String)
		if err != nil {
			return Upgrade{}, err
		}
		u.FinishedAt = &t
	}
	return u, nil
}

func nullable(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

// insert stores a new running upgrade, or returns ErrBusy when the container
// already has one.
func (s *store) insert(ctx context.Context, u Upgrade) (string, error) {
	id, err := ids.New()
	if err != nil {
		return "", fmt.Errorf("insert upgrade: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO container_upgrades (id, container_name, old_container_id, old_image_ref, old_image_id, new_image_ref, new_image_id,
			status, step, has_health, ready_within_ms, triggered_by_user_id, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'running', ?, ?, ?, ?, ?)`,
		id, u.ContainerName, u.OldContainerID, u.OldImageRef, u.OldImageID, u.NewImageRef, u.NewImageID,
		u.Step, u.HasHealth, u.ReadyWithin.Milliseconds(), u.UserID, format(u.StartedAt))
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return "", ErrBusy
	}
	if err != nil {
		return "", fmt.Errorf("insert upgrade: %w", err)
	}
	return id, nil
}

// update sets columns of a running upgrade.
// errNotRunning means the row ended or is gone: trying again is no use.
var errNotRunning = errors.New("not running")

func (s *store) update(ctx context.Context, id, set string, args ...any) error {
	res, err := s.db.ExecContext(ctx, `UPDATE container_upgrades SET `+set+` WHERE id = ? AND status = 'running'`, append(args, id)...)
	if err != nil {
		return fmt.Errorf("update upgrade %s: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("update upgrade %s: %w", id, err)
	} else if n == 0 {
		return fmt.Errorf("update upgrade %s: %w", id, errNotRunning)
	}
	return nil
}

func (s *store) setStep(ctx context.Context, id string, step Step) error {
	return s.update(ctx, id, `step = ?`, step)
}

func (s *store) setNewContainer(ctx context.Context, id, containerID string) error {
	return s.update(ctx, id, `new_container_id = ?`, containerID)
}

// setFailure records why the upgrade is being rolled back.
func (s *store) setFailure(ctx context.Context, id, msg string) error {
	return s.update(ctx, id, `error = ?`, msg)
}

func (s *store) setLogTail(ctx context.Context, id, log string) error {
	return s.update(ctx, id, `log_tail = ?`, log)
}

// finish stores how u ended.
func (s *store) finish(ctx context.Context, u Upgrade, now time.Time) error {
	return s.update(ctx, u.ID, `status = ?, old_kept = ?, error = ?, rollback_error = ?, scan_id = ?, scan_error = ?, finished_at = ?`,
		u.Status, u.OldKept, u.Error, u.RollbackError, u.ScanID, u.ScanError, format(now))
}

// busy reports whether the container is the old or new one of a running upgrade.
func (s *store) busy(ctx context.Context, containerID string) (bool, error) {
	var busy bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM container_upgrades
		WHERE status = 'running' AND ? IN (old_container_id, new_container_id))`, containerID).Scan(&busy)
	if err != nil {
		return false, fmt.Errorf("check running upgrades: %w", err)
	}
	return busy, nil
}

// anyRunning reports whether any upgrade is running.
func (s *store) anyRunning(ctx context.Context) (bool, error) {
	var running bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM container_upgrades WHERE status = 'running')`).Scan(&running); err != nil {
		return false, fmt.Errorf("check running upgrades: %w", err)
	}
	return running, nil
}

// CloseUnfinished ends every running upgrade in conn, a restored backup that
// isn't in use yet (story 025). RecoverInterrupted would otherwise roll them
// back, on a host where these containers may be others or gone.
func CloseUnfinished(ctx context.Context, conn *sql.DB, now time.Time) error {
	if _, err := conn.ExecContext(ctx, `
		UPDATE container_upgrades SET status = 'rollback_failed', error = 'Unfinished when the backup was made.',
			rollback_error = 'dctri didn’t roll it back after the restore.', finished_at = ?
		WHERE status = 'running'`, format(now)); err != nil {
		return fmt.Errorf("close unfinished upgrades: %w", err)
	}
	return nil
}

func (s *store) get(ctx context.Context, id string) (Upgrade, error) {
	u, err := scanUpgrade(s.db.QueryRowContext(ctx, fmt.Sprintf(selectUpgrade, `u.log_tail`)+`WHERE u.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Upgrade{}, ErrNotFound
	}
	if err != nil {
		return Upgrade{}, fmt.Errorf("get upgrade: %w", err)
	}
	return u, nil
}

// list returns running upgrades first, then the newest, without log lines.
func (s *store) list(ctx context.Context) ([]Upgrade, error) {
	return s.query(ctx, fmt.Sprintf(selectUpgrade, `''`)+`ORDER BY u.status = 'running' DESC, u.id DESC
		LIMIT max(?, (SELECT count(*) FROM container_upgrades WHERE status = 'running'))`, listLimit)
}

func (s *store) running(ctx context.Context) ([]Upgrade, error) {
	return s.query(ctx, fmt.Sprintf(selectUpgrade, `u.log_tail`)+`WHERE u.status = 'running' ORDER BY u.id`)
}

func (s *store) query(ctx context.Context, q string, args ...any) ([]Upgrade, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list upgrades: %w", err)
	}
	defer rows.Close()
	out := []Upgrade{}
	for rows.Next() {
		u, err := scanUpgrade(rows)
		if err != nil {
			return nil, fmt.Errorf("list upgrades: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

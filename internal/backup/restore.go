package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/ids"
)

const (
	restoreDirPattern = "tmp-restore-*"
	maxManifest       = 64 << 10 // 64 KiB
	// stagedTTL is how long an uploaded backup waits for its confirmation.
	stagedTTL = 30 * time.Minute
)

var (
	// ErrNotABackup means the file is something else than a dctri backup.
	ErrNotABackup = errors.New("not a dctri backup")
	// ErrCorrupted means the backup is damaged or its data is inconsistent.
	ErrCorrupted = errors.New("backup is damaged")
	// ErrNoStaged means no uploaded backup has this ID: it expired, or a newer
	// upload replaced it.
	ErrNoStaged = errors.New("no such uploaded backup")
)

// Outcomes of the swap, besides success and ErrNoStaged.
var (
	// ErrRestoring means another restore is replacing the data right now.
	ErrRestoring = errors.New("a restore is running")
	// ErrUpgradeRunning means a container upgrade would lose its record, and
	// with it the way to roll it back. Nothing was changed.
	ErrUpgradeRunning = errors.New("a container upgrade is running")
	// ErrNotRestored means the swap failed and the previous data is in use again.
	ErrNotRestored = errors.New("backup not restored")
)

// NewerError means the backup needs a newer dctri than this one.
type NewerError struct{ AppVersion string }

func (e *NewerError) Error() string { return "backup was made by a newer dctri (" + e.AppVersion + ")" }

// Prepare changes the database of an uploaded backup before it can go live.
type Prepare func(ctx context.Context, conn *sql.DB) error

// Staged is an uploaded backup, checked and migrated, ready to take the place
// of the live database.
type Staged struct {
	ID       string // UUIDv7
	Manifest Manifest

	dir   string
	timer *time.Timer
}

// DatabasePath is the closed database file to swap in.
func (s *Staged) DatabasePath() string { return filepath.Join(s.dir, DatabaseName) }

// Discard deletes the backup's files.
func (s *Staged) Discard() error { return os.RemoveAll(s.dir) }

// Restorer checks uploaded backups and keeps the newest one until it is taken
// or expires (story 025). It never touches the live database.
type Restorer struct {
	dataDir string
	prepare []Prepare
	ttl     time.Duration

	mu     sync.Mutex
	staged *Staged
}

// NewRestorer returns a Restorer that unpacks into dataDir, the live
// database's directory, so that the swap is a rename. prepare runs on every
// uploaded database, after its migrations.
func NewRestorer(dataDir string, prepare ...Prepare) *Restorer {
	return &Restorer{dataDir: dataDir, prepare: prepare, ttl: stagedTTL}
}

// RemoveLeftovers deletes working directories an earlier process left behind.
// Call it at startup, before serving.
func (r *Restorer) RemoveLeftovers() error { return removeDirs(r.dataDir, restoreDirPattern) }

// Stage unpacks the archive in body, checks and migrates its database, and
// keeps it for Take in place of an earlier one. A refused file is
// ErrNotABackup, ErrCorrupted or a *NewerError.
func (r *Restorer) Stage(ctx context.Context, body io.Reader) (*Staged, error) {
	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	// In the data volume, and private (0700): see Service.fill.
	dir, err := os.MkdirTemp(r.dataDir, restoreDirPattern)
	if err != nil {
		return nil, diskFull(err)
	}
	s := &Staged{ID: id, dir: dir}
	if err := r.fill(ctx, s, body); err != nil {
		return nil, errors.Join(diskFull(err), s.Discard())
	}
	r.keep(s)
	return s, nil
}

// Take hands over the staged backup. The caller must Discard or Return it.
func (r *Restorer) Take(id string) (*Staged, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.staged == nil || r.staged.ID != id {
		return nil, ErrNoStaged
	}
	s := r.staged
	r.staged = nil
	s.timer.Stop()
	return s, nil
}

// Return puts back a backup from Take that wasn't used.
func (r *Restorer) Return(s *Staged) { r.keep(s) }

func (r *Restorer) keep(s *Staged) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old := r.staged; old != nil {
		old.timer.Stop()
		_ = old.Discard() // what is left goes at the next start
	}
	r.staged = s
	s.timer = time.AfterFunc(r.ttl, func() {
		if expired, err := r.Take(s.ID); err == nil {
			_ = expired.Discard()
		}
	})
}

func (r *Restorer) fill(ctx context.Context, s *Staged, body io.Reader) error {
	if err := unpack(s, body); err != nil {
		return err
	}
	if err := r.ready(ctx, s); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isDiskFull(err) {
			return err
		}
		return fmt.Errorf("%w: %w", ErrCorrupted, err)
	}
	return syncFile(s.DatabasePath())
}

// unpack reads the manifest into s and writes the database to its directory.
// Only that one, fixed name is ever written: names in the archive are compared
// but never used as paths.
func unpack(s *Staged, body io.Reader) error {
	src := &sourceReader{r: body}
	// refused explains why the archive can't be read, unless the upload itself broke.
	refused := func(reason, err error) error {
		if src.err != nil {
			return fmt.Errorf("read upload: %w", src.err)
		}
		return fmt.Errorf("%w: %w", reason, err)
	}

	gz, err := gzip.NewReader(src)
	if err != nil {
		return refused(ErrNotABackup, err)
	}
	tr := tar.NewReader(gz)
	if err := nextEntry(tr, ManifestName); err != nil {
		return refused(ErrNotABackup, err)
	}
	data, err := io.ReadAll(io.LimitReader(tr, maxManifest+1))
	if err != nil {
		return refused(ErrCorrupted, err)
	}
	if err := json.Unmarshal(data, &s.Manifest); err != nil || len(data) > maxManifest || s.Manifest.Format < 1 {
		return refused(ErrNotABackup, fmt.Errorf("unusable %s (%v)", ManifestName, err))
	}
	latest, err := db.LatestVersion(db.Migrations)
	if err != nil {
		return err
	}
	if s.Manifest.Format > Format || s.Manifest.SchemaVersion > latest {
		return &NewerError{AppVersion: s.Manifest.AppVersion}
	}

	switch err := nextEntry(tr, DatabaseName); {
	case errors.Is(err, errOtherEntry):
		return refused(ErrNotABackup, err)
	case err != nil:
		return refused(ErrCorrupted, err)
	}
	f, err := os.OpenFile(s.DatabasePath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	dst := &targetWriter{w: f}
	_, err = io.Copy(dst, tr)
	if cerr := f.Close(); dst.err == nil {
		dst.err = cerr
	}
	if dst.err != nil {
		return fmt.Errorf("write %s: %w", DatabaseName, dst.err)
	}
	if err != nil {
		return refused(ErrCorrupted, err)
	}

	switch _, err := tr.Next(); {
	case err == nil:
		return refused(ErrNotABackup, errOtherEntry)
	case err != io.EOF:
		return refused(ErrCorrupted, err)
	}
	// To the end, so that gzip verifies its checksum.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return refused(ErrCorrupted, err)
	}
	return nil
}

var errOtherEntry = errors.New("unexpected entry")

func nextEntry(tr *tar.Reader, name string) error {
	h, err := tr.Next()
	if err != nil {
		return err
	}
	if h.Name != name || h.Typeflag != tar.TypeReg {
		return fmt.Errorf("%w %q", errOtherEntry, h.Name)
	}
	return nil
}

// ready checks the unpacked database, brings it to the current schema and
// clears what must not come back.
func (r *Restorer) ready(ctx context.Context, s *Staged) (err error) {
	conn, err := db.Open(ctx, s.DatabasePath())
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, conn.Close())
		if err == nil {
			err = db.CheckClosed(s.DatabasePath())
		}
	}()
	// Before any write: a trigger would run on it.
	if err := inspect(ctx, conn, s.Manifest.SchemaVersion); err != nil {
		return err
	}
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		return err
	}
	for _, p := range r.prepare {
		if err := p(ctx, conn); err != nil {
			return err
		}
	}
	for _, table := range omitted {
		if _, err := conn.ExecContext(ctx, `DELETE FROM "`+table+`"`); err != nil {
			return fmt.Errorf("empty %s: %w", table, err)
		}
	}
	var admins int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE is_admin = 1`).Scan(&admins); err != nil {
		return err
	}
	if admins != 1 {
		return fmt.Errorf("%d admin accounts, want 1", admins)
	}
	return nil
}

func inspect(ctx context.Context, conn *sql.DB, wantSchema int) error {
	var integrity string
	if err := conn.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return fmt.Errorf("integrity check: %s", integrity)
	}
	var orphans, foreign int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&orphans); err != nil {
		return err
	}
	if orphans > 0 {
		return fmt.Errorf("%d broken references", orphans)
	}
	// dctri has no triggers, views or virtual tables, and a planted one could
	// change what its own statements do.
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema
		WHERE type IN ('trigger', 'view') OR (type = 'table' AND rootpage = 0)`).Scan(&foreign); err != nil {
		return err
	}
	if foreign > 0 {
		return errors.New("has triggers, views or virtual tables")
	}
	got, err := db.CurrentVersion(ctx, conn)
	if err != nil {
		return err
	}
	if got < 1 || got != wantSchema {
		return fmt.Errorf("schema version %d, but the manifest says %d", got, wantSchema)
	}
	return nil
}

// sourceReader remembers a failure of the upload itself, as opposed to a
// failure to make sense of what arrived.
type sourceReader struct {
	r   io.Reader
	err error
}

func (s *sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && err != io.EOF {
		s.err = err
	}
	return n, err
}

// targetWriter remembers a write failure, so io.Copy's errors can be told apart.
type targetWriter struct {
	w   io.Writer
	err error
}

func (t *targetWriter) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	t.err = err
	return n, err
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

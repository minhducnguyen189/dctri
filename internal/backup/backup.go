// Package backup makes the downloadable backup of dctri's data (story 024): a
// .tar.gz with a manifest and a snapshot of the database. It also checks an
// uploaded one and gets it ready to be restored (story 025).
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/minhducnguyen189/dctri/internal/db"
)

// Archive entries, in order. The manifest comes first so a restore can reject
// a wrong file before it reads the database.
const (
	ManifestName = "manifest.json"
	DatabaseName = "dctri.db"
)

// Format is the version of the archive's layout.
const Format = 1

const (
	workDirPattern = "tmp-backup-*"
	fileTimeLayout = "20060102-150405"
	timeLayout     = "2006-01-02T15:04:05.000Z"
)

// omitted are the tables a backup leaves empty: sessions, and the short-lived
// sign-in throttling, so a restore can't bring back an old lockout.
var omitted = []string{"sessions", "login_failures", "login_lockouts"}

// ErrDiskFull means the data volume has no room for the snapshot or upload.
var ErrDiskFull = errors.New("not enough disk space")

// Manifest describes a backup.
type Manifest struct {
	Format        int    `json:"format"`
	AppVersion    string `json:"appVersion"` // "dev" for local builds; for display only
	SchemaVersion int    `json:"schemaVersion"`
	CreatedAt     string `json:"createdAt"` // "2006-01-02T15:04:05.000Z", UTC
}

// Service makes backups, one at a time.
type Service struct {
	dbPath, dataDir, appVersion string
	loc                         *time.Location
	now                         func() time.Time
	slot                        chan struct{} // holds a token while a backup is open
}

// New returns a Service for the database at dbPath. Snapshots are kept in
// dataDir while they are downloaded; filenames use loc. A nil now is time.Now.
func New(dbPath, dataDir, appVersion string, loc *time.Location, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{dbPath: dbPath, dataDir: dataDir, appVersion: appVersion, loc: loc, now: now, slot: make(chan struct{}, 1)}
}

// RemoveLeftovers deletes working directories a crash left behind. Call it at
// startup, before serving.
func (s *Service) RemoveLeftovers() error { return removeDirs(s.dataDir, workDirPattern) }

func removeDirs(parent, pattern string) error {
	dirs, err := filepath.Glob(filepath.Join(parent, pattern))
	if err != nil {
		return err
	}
	var errs []error
	for _, dir := range dirs {
		errs = append(errs, os.RemoveAll(dir))
	}
	return errors.Join(errs...)
}

// Backup is a finished snapshot, ready to be written as an archive.
type Backup struct {
	Filename string // dctri-backup-20261225-143005.tar.gz
	Manifest Manifest

	dir     string
	created time.Time
	release func()
}

// Create takes the snapshot. It waits while another backup is open. The caller
// must Close the result.
func (s *Service) Create(ctx context.Context) (*Backup, error) {
	select {
	case s.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	b := &Backup{release: func() { <-s.slot }}
	if err := s.fill(ctx, b); err != nil {
		return nil, errors.Join(diskFull(err), b.Close())
	}
	return b, nil
}

func (s *Service) fill(ctx context.Context, b *Backup) error {
	// In the data volume, so a large copy never fills the container's own
	// layer. MkdirTemp makes it private (0700): the copy has password hashes.
	dir, err := os.MkdirTemp(s.dataDir, workDirPattern)
	if err != nil {
		return err
	}
	b.dir = dir
	b.created = s.now()
	schema, err := db.Snapshot(ctx, s.dbPath, b.databasePath(), omitted...)
	if err != nil {
		return err
	}
	b.Filename = "dctri-backup-" + b.created.In(s.loc).Format(fileTimeLayout) + ".tar.gz"
	b.Manifest = Manifest{
		Format: Format, AppVersion: s.appVersion, SchemaVersion: schema,
		CreatedAt: b.created.UTC().Format(timeLayout),
	}
	return nil
}

func (b *Backup) databasePath() string { return filepath.Join(b.dir, DatabaseName) }

// Write streams the .tar.gz to w: the manifest, then the database.
func (b *Backup) Write(w io.Writer) error {
	manifest, err := json.MarshalIndent(b.Manifest, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.Open(b.databasePath())
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	header := func(name string, size int64) error {
		return tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, ModTime: b.created})
	}
	if err := header(ManifestName, int64(len(manifest))); err != nil {
		return err
	}
	if _, err := tw.Write(manifest); err != nil {
		return err
	}
	if err := header(DatabaseName, info.Size()); err != nil {
		return err
	}
	if _, err := io.Copy(tw, f); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// Close deletes the snapshot and lets the next backup start. Calls after the
// first do nothing.
func (b *Backup) Close() error {
	if b.release == nil {
		return nil
	}
	defer func() { b.release(); b.release = nil }()
	if b.dir == "" {
		return nil
	}
	return os.RemoveAll(b.dir)
}

// diskFull marks err as ErrDiskFull when that is its cause.
func diskFull(err error) error {
	if isDiskFull(err) {
		return fmt.Errorf("%w: %w", ErrDiskFull, err)
	}
	return err
}

func isDiskFull(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_FULL {
		return true
	}
	return errors.Is(err, syscall.ENOSPC)
}

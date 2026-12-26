package db

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// PreviousSuffix is added to the name of a replaced database file while its
// replacement can still be undone.
const PreviousSuffix = ".previous"

// ErrInUse means a database file still has a write-ahead log: some connection
// is open, or was not closed cleanly.
var ErrInUse = errors.New("database is still in use")

// Replacement is a database file that has taken the place of another.
type Replacement struct{ live string }

// Replace puts the closed database at staged in place of the closed one at
// live, which must be on the same filesystem. The change is one rename, so a
// crash leaves either the old or the new file. The old one stays beside it
// until Commit or Undo. After an error, live is unchanged.
func Replace(live, staged string) (*Replacement, error) {
	for _, path := range []string{live, staged} {
		if err := CheckClosed(path); err != nil {
			return nil, err
		}
	}
	previous := live + PreviousSuffix
	if err := os.Remove(previous); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("replace database: %w", err)
	}
	if err := os.Link(live, previous); err != nil {
		return nil, fmt.Errorf("replace database: %w", err)
	}
	if err := os.Rename(staged, live); err != nil {
		return nil, fmt.Errorf("replace database: %w", errors.Join(err, os.Remove(previous)))
	}
	r := &Replacement{live: live}
	if err := syncDir(filepath.Dir(live)); err != nil {
		return nil, fmt.Errorf("replace database: %w", errors.Join(err, r.Undo()))
	}
	return r, nil
}

// Undo puts the old file back. The replacement must be closed; its data,
// with any write-ahead log it left, is discarded.
func (r *Replacement) Undo() error {
	// The log belongs to the replacement: SQLite must not apply it to the old file.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(r.live + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("undo database replacement: %w", err)
		}
	}
	if err := os.Rename(r.live+PreviousSuffix, r.live); err != nil {
		return fmt.Errorf("undo database replacement: %w", err)
	}
	return syncDir(filepath.Dir(r.live))
}

// Commit deletes the old file.
func (r *Replacement) Commit() error { return RemovePrevious(r.live) }

// RemovePrevious deletes the replaced file that a crash between Replace and
// Commit left beside live, if there is one.
func RemovePrevious(live string) error {
	if err := os.Remove(live + PreviousSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// CheckClosed returns ErrInUse when the database at path has a write-ahead
// log. Closing the last connection removes it.
func CheckClosed(path string) error {
	switch _, err := os.Stat(path + "-wal"); {
	case err == nil:
		return fmt.Errorf("%s: %w", filepath.Base(path), ErrInUse)
	case errors.Is(err, fs.ErrNotExist):
		return nil
	default:
		return err
	}
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Copy writes a complete copy of the database at live to dst, replacing an
// earlier one. dst only ever holds a finished copy: it is written beside it
// first. Both must be in the same filesystem as their directory.
func Copy(ctx context.Context, live, dst string) error {
	partial := dst + ".partial"
	for _, path := range []string{partial, dst} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("copy database: %w", err)
		}
	}
	if _, err := Snapshot(ctx, live, partial); err != nil {
		return errors.Join(err, removeIfExists(partial))
	}
	if err := syncFile(partial); err != nil {
		return fmt.Errorf("copy database: %w", err)
	}
	if err := os.Rename(partial, dst); err != nil {
		return fmt.Errorf("copy database: %w", err)
	}
	return syncDir(filepath.Dir(dst))
}

// PutBack moves the copy at src over the database at live, which nothing may
// have open. The live database's write-ahead log goes first: it belongs to the
// data that is dropped. When src doesn't exist it changes nothing and returns
// an fs.ErrNotExist error, so it can be repeated after a crash.
func PutBack(live, src string) error {
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("put database back: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := removeIfExists(live + suffix); err != nil {
			return fmt.Errorf("put database back: %w", err)
		}
	}
	if err := os.Rename(src, live); err != nil {
		return fmt.Errorf("put database back: %w", err)
	}
	return syncDir(filepath.Dir(live))
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
)

// Snapshot writes a consistent copy of the database at src to dst, which must
// not exist, empties the tables in omit, and returns the copy's schema
// version. It uses its own read-only connection, so the app keeps reading and
// writing meanwhile. The names in omit go into SQL as they are: pass constants.
func Snapshot(ctx context.Context, src, dst string, omit ...string) (schemaVersion int, err error) {
	if err := vacuumInto(ctx, src, dst); err != nil {
		return 0, fmt.Errorf("copy database: %w", err)
	}

	// Not Open: it would switch the copy to WAL and leave files beside it.
	// secure_delete overwrites the omitted rows, so the file keeps no trace.
	conn, err := sql.Open("sqlite", dsn(dst, url.Values{"_pragma": {"secure_delete(1)"}}))
	if err != nil {
		return 0, fmt.Errorf("open database copy: %w", err)
	}
	defer func() {
		if cerr := conn.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("close database copy: %w", cerr)
		}
	}()
	conn.SetMaxOpenConns(1)
	for _, table := range omit {
		if _, err := conn.ExecContext(ctx, `DELETE FROM "`+table+`"`); err != nil {
			return 0, fmt.Errorf("empty %s in database copy: %w", table, err)
		}
	}
	return CurrentVersion(ctx, conn)
}

func vacuumInto(ctx context.Context, src, dst string) error {
	conn, err := sql.Open("sqlite", dsn(src, url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}))
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.ExecContext(ctx, `VACUUM INTO ?`, dst)
	return err
}

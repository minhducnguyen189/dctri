package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrAlreadySetUp means a user already exists, so first-run setup is closed.
var ErrAlreadySetUp = errors.New("already set up")

// ErrNoUser means no account has the requested username.
var ErrNoUser = errors.New("no such user")

// timeLayout matches strftime('%Y-%m-%dT%H:%M:%fZ') used in SQL defaults.
const timeLayout = "2006-01-02T15:04:05.000Z"

// User is an account. The password hash never leaves this package.
type User struct {
	ID        int64
	Username  string
	IsAdmin   bool
	CreatedAt time.Time
}

// UserStore reads and writes the users table.
type UserStore struct {
	DB  *sql.DB
	Now func() time.Time // defaults to time.Now
}

func (s *UserStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Any reports whether at least one user exists.
func (s *UserStore) Any(ctx context.Context) (bool, error) {
	var exists bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return false, fmt.Errorf("check users: %w", err)
	}
	return exists, nil
}

// ByUsername returns the account with this username (compared
// case-insensitively) and its password hash, or ErrNoUser.
func (s *UserStore) ByUsername(ctx context.Context, username string) (User, string, error) {
	var (
		u       User
		hash    string
		created string
	)
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, username, is_admin, created_at, password_hash FROM users WHERE username = ?`,
		username).Scan(&u.ID, &u.Username, &u.IsAdmin, &created, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrNoUser
	}
	if err != nil {
		return User{}, "", fmt.Errorf("find user: %w", err)
	}
	if u.CreatedAt, err = time.Parse(timeLayout, created); err != nil {
		return User{}, "", fmt.Errorf("find user: %w", err)
	}
	return u, hash, nil
}

// CreateFirstAdmin inserts the admin account only if no user exists yet. The
// check and the insert are one statement, so concurrent calls create exactly
// one admin; the losers get ErrAlreadySetUp.
func (s *UserStore) CreateFirstAdmin(ctx context.Context, username, passwordHash string) (User, error) {
	created := s.now().Truncate(time.Millisecond)
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, is_admin, created_at)
		SELECT ?, ?, 1, ?
		WHERE NOT EXISTS (SELECT 1 FROM users)`,
		username, passwordHash, created.Format(timeLayout))
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrAlreadySetUp
		}
		return User{}, fmt.Errorf("create admin: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return User{}, fmt.Errorf("create admin: %w", err)
	}
	if n == 0 {
		return User{}, ErrAlreadySetUp
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("create admin: %w", err)
	}
	return User{ID: id, Username: username, IsAdmin: true, CreatedAt: created}, nil
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

package auth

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

// ErrAlreadySetUp means a user already exists, so first-run setup is closed.
var ErrAlreadySetUp = errors.New("already set up")

// ErrNoUser means no account has the requested username or id.
var ErrNoUser = errors.New("no such user")

// ErrUsernameTaken means another account already has this username (compared
// case-insensitively).
var ErrUsernameTaken = errors.New("username taken")

// timeLayout matches strftime('%Y-%m-%dT%H:%M:%fZ') used in SQL defaults.
const timeLayout = "2006-01-02T15:04:05.000Z"

// User is an account. The password hash never leaves this package.
type User struct {
	ID       string // UUIDv7
	Username string
	IsAdmin  bool
	// MustChangePassword is set on accounts the admin creates, until their
	// owner chooses their own password.
	MustChangePassword bool
	CreatedAt          time.Time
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
		`SELECT id, username, is_admin, must_change_password, created_at, password_hash FROM users WHERE username = ?`,
		username).Scan(&u.ID, &u.Username, &u.IsAdmin, &u.MustChangePassword, &created, &hash)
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
	id, err := ids.New()
	if err != nil {
		return User{}, fmt.Errorf("create admin: %w", err)
	}
	created := s.now().Truncate(time.Millisecond)
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, is_admin, created_at)
		SELECT ?, ?, ?, 1, ?
		WHERE NOT EXISTS (SELECT 1 FROM users)`,
		id, username, passwordHash, created.Format(timeLayout))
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
	return User{ID: id, Username: username, IsAdmin: true, CreatedAt: created}, nil
}

// List returns every account, oldest first.
func (s *UserStore) List(ctx context.Context) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, username, is_admin, must_change_password, created_at FROM users ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		var (
			u       User
			created string
		)
		if err := rows.Scan(&u.ID, &u.Username, &u.IsAdmin, &u.MustChangePassword, &created); err != nil {
			return nil, fmt.Errorf("list users: %w", err)
		}
		if u.CreatedAt, err = time.Parse(timeLayout, created); err != nil {
			return nil, fmt.Errorf("list users: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return users, nil
}

// Create inserts a regular (non-admin) account that must change its password
// at first sign-in. A clash with an existing username, ignoring case, returns
// ErrUsernameTaken; the unique index decides, so concurrent creates are safe.
func (s *UserStore) Create(ctx context.Context, username, passwordHash string) (User, error) {
	id, err := ids.New()
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	created := s.now().Truncate(time.Millisecond)
	if _, err := s.DB.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, is_admin, must_change_password, created_at)
		VALUES (?, ?, ?, 0, 1, ?)`,
		id, username, passwordHash, created.Format(timeLayout)); err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrUsernameTaken
		}
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return User{ID: id, Username: username, MustChangePassword: true, CreatedAt: created}, nil
}

// PasswordHash returns the stored hash for the account, or ErrNoUser.
func (s *UserStore) PasswordHash(ctx context.Context, userID string) (string, error) {
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoUser
	}
	if err != nil {
		return "", fmt.Errorf("read password hash: %w", err)
	}
	return hash, nil
}

// ChangePassword stores a new hash, clears must_change_password and ends every
// other session of the user, in one transaction. keepTokenHash is the caller's
// own session (see HashToken), which stays signed in; nil ends them all. It
// returns how many sessions it ended, or ErrNoUser for an unknown id.
func (s *UserStore) ChangePassword(ctx context.Context, userID, newHash string, keepTokenHash []byte) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("change password: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit

	res, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, must_change_password = 0 WHERE id = ?`, newHash, userID)
	if err != nil {
		return 0, fmt.Errorf("change password: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("change password: %w", err)
	}
	if n == 0 {
		return 0, ErrNoUser
	}
	// IS NOT, not <>: a nil hash binds as NULL and must match every row.
	res, err = tx.ExecContext(ctx,
		`DELETE FROM sessions WHERE user_id = ? AND token_hash IS NOT ?`, userID, keepTokenHash)
	if err != nil {
		return 0, fmt.Errorf("change password: end other sessions: %w", err)
	}
	ended, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("change password: end other sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("change password: %w", err)
	}
	return ended, nil
}

// Delete removes a non-admin account and, through ON DELETE CASCADE, all its
// sessions, in one statement. It returns the deleted username. The admin row
// never matches, so deleting it (or an unknown id) returns ErrNoUser.
func (s *UserStore) Delete(ctx context.Context, id string) (string, error) {
	var name string
	err := s.DB.QueryRowContext(ctx,
		`DELETE FROM users WHERE id = ? AND is_admin = 0 RETURNING username`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoUser
	}
	if err != nil {
		return "", fmt.Errorf("delete user: %w", err)
	}
	return name, nil
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

// SessionTTL is how long a session lasts after its last renewal.
const SessionTTL = 7 * 24 * time.Hour

// SessionRenewInterval throttles sliding renewal: Lookup extends a session
// at most this often, so most requests stay read-only.
const SessionRenewInterval = time.Hour

// ErrNoSession means the token names no live session (unknown or expired).
var ErrNoSession = errors.New("no session")

const tokenBytes = 32

// Session is a stored login. The raw token only exists in the cookie.
type Session struct {
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// SessionStore reads and writes the sessions table.
type SessionStore struct {
	DB  *sql.DB
	Now func() time.Time // defaults to time.Now
}

// Create starts a session for userID. It returns the token for the cookie;
// only its SHA-256 hash is stored.
func (s *SessionStore) Create(ctx context.Context, userID string) (string, Session, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", Session{}, fmt.Errorf("create session: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	created := s.now().Truncate(time.Millisecond)
	sess := Session{UserID: userID, CreatedAt: created, ExpiresAt: created.Add(SessionTTL)}

	ts := created.Format(timeLayout)
	if _, err := s.DB.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at)
		VALUES (?, ?, ?, ?, ?)`,
		HashToken(token), userID, ts, ts, sess.ExpiresAt.Format(timeLayout)); err != nil {
		return "", Session{}, fmt.Errorf("create session: %w", err)
	}
	return token, sess, nil
}

func (s *SessionStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Lookup returns the live session for token and its user. When the session
// was last renewed at least SessionRenewInterval ago, it slides expires_at to
// now + SessionTTL and reports refreshed, so the caller re-issues the cookie.
func (s *SessionStore) Lookup(ctx context.Context, token string) (Session, User, bool, error) {
	now := s.now().Truncate(time.Millisecond)
	hash := HashToken(token)
	var (
		sess                       Session
		u                          User
		created, lastSeen, expires string
		userCreated                string
	)
	err := s.DB.QueryRowContext(ctx, `
		SELECT s.user_id, s.created_at, s.last_seen_at, s.expires_at,
		       u.id, u.username, u.is_admin, u.must_change_password, u.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`,
		hash, now.Format(timeLayout)).Scan(&sess.UserID, &created, &lastSeen, &expires,
		&u.ID, &u.Username, &u.IsAdmin, &u.MustChangePassword, &userCreated)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, User{}, false, ErrNoSession
	}
	if err != nil {
		return Session{}, User{}, false, fmt.Errorf("lookup session: %w", err)
	}
	var seen time.Time
	for _, f := range []struct {
		src string
		dst *time.Time
	}{{created, &sess.CreatedAt}, {lastSeen, &seen}, {expires, &sess.ExpiresAt}, {userCreated, &u.CreatedAt}} {
		if *f.dst, err = time.Parse(timeLayout, f.src); err != nil {
			return Session{}, User{}, false, fmt.Errorf("lookup session: %w", err)
		}
	}
	if now.Sub(seen) < SessionRenewInterval {
		return sess, u, false, nil
	}
	sess.ExpiresAt = now.Add(SessionTTL)
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?`,
		now.Format(timeLayout), sess.ExpiresAt.Format(timeLayout), hash); err != nil {
		return Session{}, User{}, false, fmt.Errorf("renew session: %w", err)
	}
	return sess, u, true, nil
}

// Delete ends the session for token. Deleting an unknown token is not an error.
func (s *SessionStore) Delete(ctx context.Context, token string) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, HashToken(token)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteExpired removes expired sessions and returns how many it removed.
func (s *SessionStore) DeleteExpired(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, s.now().Format(timeLayout))
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return res.RowsAffected()
}

// HashToken is the stored form of a session token.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

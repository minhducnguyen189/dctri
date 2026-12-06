package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"time"
)

// SessionTTL is how long a session lasts. Story 003 makes it sliding.
const SessionTTL = 7 * 24 * time.Hour

const tokenBytes = 32

// Session is a stored login. The raw token only exists in the cookie.
type Session struct {
	UserID    int64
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
func (s *SessionStore) Create(ctx context.Context, userID int64) (string, Session, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", Session{}, fmt.Errorf("create session: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	created := now().UTC().Truncate(time.Millisecond)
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

// HashToken is the stored form of a session token.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
